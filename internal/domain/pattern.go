package domain

import (
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// AllowsHardConstraint 表示模式来源是否具备直接约束代码修改的权威性。
// AI 学习结果可提供有证据的复用建议，但不能自行提升为项目规则。
func (p Pattern) AllowsHardConstraint() bool {
	return p.Source == SourceUserDefined || p.Source == SourceDefault
}

// ActivePatterns 返回参与默认知识投影的有效模式，并保留原有顺序。
func ActivePatterns(patterns []Pattern) []Pattern {
	active := make([]Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		if pattern.IsActive() && IsValidPatternCategory(pattern.Category) {
			active = append(active, pattern)
		}
	}
	return active
}

// RetainedPatterns 返回应保留在投影与增量门控中的模式（含 active 与签名未变保留的 stale）。
func RetainedPatterns(patterns []Pattern) []Pattern {
	retained := make([]Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		status := NormalizePatternStatus(pattern.Status)
		if (status == PatternStatusActive || status == PatternStatusStale) && IsValidPatternCategory(pattern.Category) {
			retained = append(retained, pattern)
		}
	}
	return retained
}

// PatternEvidenceFileCount 统计模式覆盖的不同源码文件。
// 同一文件中的多个符号通常属于同一实现，不能重复计算覆盖度。
func PatternEvidenceFileCount(locations []PatternEvidenceLocation) int {
	paths := make(map[string]struct{}, len(locations))
	for _, location := range locations {
		path := strings.TrimSpace(location.Path)
		if path == "" {
			continue
		}
		paths[path] = struct{}{}
	}

	return len(paths)
}

// RenderableEvidenceLocations 返回去重后的可渲染源码证据位置；
// 同文件同非空符号在一条带行号、一条无行号时自动合并为带行号条目；
// 当单条源码证据与当前已验证能力入口指向同一符号位置时省略源码列表，避免模块详情页双行重复打印。
func (p Pattern) RenderableEvidenceLocations() []PatternEvidenceLocation {
	if len(p.EvidenceLocations) == 0 {
		return nil
	}
	deduped := make([]PatternEvidenceLocation, 0, len(p.EvidenceLocations))
	indexByKey := make(map[string]int, len(p.EvidenceLocations))
	for _, loc := range p.EvidenceLocations {
		normLoc, normFile, hasLine := canonicalEvidenceLocationParts(loc.DisplayLocation())
		if normLoc == "" {
			continue
		}
		normSym := strings.ToLower(strings.TrimSpace(loc.Symbol))
		key := normLoc + "\x00" + normSym
		if _, exists := indexByKey[key]; exists {
			continue
		}
		if normSym != "" && normFile != "" {
			merged := false
			for i := range deduped {
				existingLoc, existingFile, existingHasLine := canonicalEvidenceLocationParts(deduped[i].DisplayLocation())
				existingSym := strings.ToLower(strings.TrimSpace(deduped[i].Symbol))
				if existingFile != normFile || existingSym != normSym {
					continue
				}
				if existingHasLine && !hasLine {
					if strings.TrimSpace(deduped[i].Description) == "" && strings.TrimSpace(loc.Description) != "" {
						deduped[i].Description = loc.Description
					}
					merged = true
					break
				}
				if !existingHasLine && hasLine {
					delete(indexByKey, existingLoc+"\x00"+existingSym)
					if strings.TrimSpace(loc.Description) == "" && strings.TrimSpace(deduped[i].Description) != "" {
						loc.Description = deduped[i].Description
					}
					deduped[i] = loc
					indexByKey[key] = i
					merged = true
					break
				}
			}
			if merged {
				continue
			}
		}
		if normSym == "" {
			alreadyCovered := false
			for i := range deduped {
				existingLoc, existingFile, _ := canonicalEvidenceLocationParts(deduped[i].DisplayLocation())
				if (existingLoc == normLoc || (!hasLine && existingFile == normFile && normFile != "")) && strings.TrimSpace(deduped[i].Symbol) != "" {
					alreadyCovered = true
					break
				}
			}
			if alreadyCovered {
				continue
			}
		} else if bareIdx, hasBare := indexByKey[normLoc+"\x00"]; hasBare {
			delete(indexByKey, normLoc+"\x00")
			deduped[bareIdx] = loc
			indexByKey[key] = bareIdx
			continue
		}
		indexByKey[key] = len(deduped)
		deduped = append(deduped, loc)
	}
	if len(deduped) == 0 {
		return nil
	}
	if p.BusinessMethod != nil && len(deduped) == 1 && isSameMethodAndEvidence(deduped[0], *p.BusinessMethod) {
		return nil
	}
	return deduped
}

func isSameMethodAndEvidence(loc PatternEvidenceLocation, method BusinessMethod) bool {
	evLoc, evFile, evHasLine := canonicalEvidenceLocationParts(loc.DisplayLocation())
	bmLoc, bmFile, bmHasLine := canonicalEvidenceLocationParts(method.DisplayLocation())
	if evLoc == "" || bmLoc == "" {
		return false
	}
	evSym := strings.TrimSpace(loc.Symbol)
	bmSym := strings.TrimSpace(method.Name)
	if evLoc == bmLoc {
		return evSym == "" || bmSym == "" || strings.EqualFold(evSym, bmSym)
	}
	// 同文件同非空符号且其中一方无行号（Line == 0）时，视为同一符号证据，避免双行重复打印。
	if evFile != "" && evFile == bmFile && (!evHasLine || !bmHasLine) && evSym != "" && bmSym != "" {
		return strings.EqualFold(evSym, bmSym)
	}
	return false
}

func canonicalEvidenceLocationParts(raw string) (normLoc string, normFile string, hasLine bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	if cleaned := pathx.CleanEvidenceLocation(trimmed); cleaned != "" {
		normLoc = strings.ToLower(cleaned)
	} else {
		normLoc = strings.ToLower(trimmed)
	}
	if cleanedFile := pathx.CleanEvidenceLocationPath(trimmed); cleanedFile != "" {
		normFile = strings.ToLower(cleanedFile)
	} else {
		normFile = normLoc
	}
	hasLine = normLoc != normFile && strings.HasPrefix(normLoc, normFile+":")
	return normLoc, normFile, hasLine
}

// StrongestPatterns 按 confidence 和 frequency 排序后取 top N
func StrongestPatterns(patterns []Pattern, limit int) []Pattern {
	filtered := make([]Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		if pattern.Name == "" {
			continue
		}
		filtered = append(filtered, pattern)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].Confidence == filtered[j].Confidence {
			if filtered[i].Frequency == filtered[j].Frequency {
				return filtered[i].Name < filtered[j].Name
			}
			return filtered[i].Frequency > filtered[j].Frequency
		}
		return filtered[i].Confidence > filtered[j].Confidence
	})
	if limit > 0 && len(filtered) > limit {
		return filtered[:limit]
	}
	return filtered
}

// PatternNames 提取模式名称列表
func PatternNames(patterns []Pattern) []string {
	names := make([]string, 0, len(patterns))
	for _, pattern := range patterns {
		if pattern.Name != "" {
			names = append(names, pattern.Name)
		}
	}
	return names
}

// CategoryNamesWithPatterns 返回有模式的分类名（去重排序）
func CategoryNamesWithPatterns(patterns []Pattern) []string {
	seen := make(map[string]bool)
	for _, pattern := range patterns {
		category := string(pattern.Category)
		if category == "" {
			continue
		}
		seen[category] = true
	}

	categories := make([]string, 0, len(seen))
	for category := range seen {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	return categories
}

// PatternInsight 记录单个模式在生成阶段的辅助信息
type PatternInsight struct {
	GenerationRank float64
}

// RankPatternsForGeneration 根据洞察分数对模式排序，用于生成优先级
func RankPatternsForGeneration(patterns []Pattern, insights map[string]PatternInsight) []Pattern {
	ranked := append([]Pattern(nil), patterns...)
	for i, pattern := range ranked {
		insight := insights[pattern.ID]
		insight.GenerationRank = patternGenerationRank(pattern)
		insights[pattern.ID] = insight
		ranked[i] = pattern
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		left := insights[ranked[i].ID].GenerationRank
		right := insights[ranked[j].ID].GenerationRank
		if left != right {
			return left > right
		}
		if ranked[i].Metrics.EffectiveScore != ranked[j].Metrics.EffectiveScore {
			return ranked[i].Metrics.EffectiveScore > ranked[j].Metrics.EffectiveScore
		}
		if ranked[i].Confidence != ranked[j].Confidence {
			return ranked[i].Confidence > ranked[j].Confidence
		}
		return ranked[i].ID < ranked[j].ID
	})
	return ranked
}

func patternGenerationRank(pattern Pattern) float64 {
	return roundFloat(pattern.Metrics.EffectiveScore*0.85 + pattern.Confidence*0.15)
}

func roundFloat(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}
