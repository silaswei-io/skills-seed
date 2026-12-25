package learncurrent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// currentChangeProfileInitial 表示尚未建立既有模式的首次模块合成。
	currentChangeProfileInitial = "initial"
	// currentChangeProfileIncremental 表示对既有模块知识的增量演进合成。
	currentChangeProfileIncremental = "incremental"
)

// verifySupplementPatterns 校验候选模式的语义价值、证据路径/行号覆盖及能力入口签名，并回填内容指纹。
func verifySupplementPatterns(patterns []domain.Pattern, input *agent.LearningSupplement) []domain.Pattern {
	if input == nil {
		return patterns
	}
	verified := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		hadMethod := pattern.BusinessMethod != nil
		hadSemanticBeforeStrip := pattern.IsSemanticKnowledge()
		pattern.BusinessMethod = verifiedSupplementMethod(pattern.BusinessMethod, input)
		// BusinessMethod 是可选可复用能力入口；若因符号门控或行号偏差被剥离，
		// 仅移除入口卡片，不得反杀原本已具语义价值且证据完备的模式本体。
		valid := (pattern.IsSemanticKnowledge() || (hadMethod && hadSemanticBeforeStrip)) && len(pattern.EvidenceLocations) > 0
		for i, evidence := range pattern.EvidenceLocations {
			hash := input.SourceHashes[evidence.Path]
			if hash == "" {
				valid = false
				break
			}
			if evidence.Line > 0 {
				covered := false
				for _, sourceRange := range input.SourceRanges[evidence.Path] {
					covered = covered || sourceRange.Start <= evidence.Line && evidence.Line <= sourceRange.End
				}
				if !covered {
					valid = false
					break
				}
			}
			pattern.EvidenceLocations[i].ContentHash = hash
		}
		if valid {
			verified = append(verified, pattern)
		}
	}
	return verified
}

// verifiedSupplementMethod 用本轮 CodeGraph 符号事实覆盖 AI 声明的入口签名。
func verifiedSupplementMethod(method *domain.BusinessMethod, input *agent.LearningSupplement) *domain.BusinessMethod {
	if method == nil || input == nil {
		return nil
	}
	location := method.DisplayLocation()
	path := pathx.CleanEvidenceLocationPath(location)
	separator := strings.LastIndex(location, ":")
	if path == "" || separator < 0 {
		return nil
	}
	line, err := strconv.Atoi(location[separator+1:])
	if err != nil || line < 1 {
		return nil
	}
	for _, symbol := range input.Symbols[path] {
		if symbol.Line == line && supplementSymbolNameMatches(method.Name, symbol.Name) {
			verified := *method
			if strings.TrimSpace(symbol.Signature) != "" {
				verified.Function = symbol.Signature
			}
			return &verified
		}
	}
	return nil
}

func supplementSymbolNameMatches(methodName, symbolName string) bool {
	methodName = strings.TrimSpace(methodName)
	symbolName = strings.TrimSpace(symbolName)
	if methodName == "" || symbolName == "" {
		return false
	}
	if methodName == symbolName {
		return true
	}
	return strings.HasSuffix(methodName, "."+symbolName)
}

func relatedPatternCanBeRetired(patterns []domain.Pattern, patternID string) bool {
	patternID = strings.TrimSpace(patternID)
	if patternID == "" {
		return false
	}
	for _, pattern := range patterns {
		if pattern.ID == patternID && pattern.CanBeRetiredFromCurrentLearning() {
			return true
		}
	}
	return false
}

type deltaFocusResolver struct {
	byID    map[string]domain.EvidenceFocus
	byName  map[string]domain.EvidenceFocus
	byFocus map[string]domain.EvidenceFocus
}

func newDeltaFocusResolver(projectRoot string, focuses []analyzer.AnalyzeCurrentEvidenceFocus) deltaFocusResolver {
	resolver := deltaFocusResolver{
		byID:    make(map[string]domain.EvidenceFocus, len(focuses)),
		byName:  make(map[string]domain.EvidenceFocus, len(focuses)),
		byFocus: make(map[string]domain.EvidenceFocus),
	}
	for _, input := range focuses {
		focus := input.EvidenceFocus
		if focus.ID != "" {
			resolver.byID[focus.ID] = focus
		}
		if focus.Name != "" {
			resolver.byName[focus.Name] = focus
		}
		for _, path := range relativeEvidenceFocusPaths(projectRoot, input.FocusAbsPaths) {
			resolver.byFocus[normalizeFocusRelPath(path)] = focus
		}
		for _, path := range focus.EntryPaths {
			resolver.byFocus[normalizeFocusRelPath(path)] = focus
		}
	}
	return resolver
}

func (r deltaFocusResolver) resolve(change domain.KnowledgeChange) (domain.EvidenceFocus, bool) {
	if focus, ok := r.byID[change.FocusID]; ok {
		return focus, true
	}
	if change.FocusName != "" {
		if focus, ok := r.byName[change.FocusName]; ok {
			return focus, true
		}
	}
	for _, anchor := range change.Anchors {
		if focus, ok := r.byFocus[normalizeFocusRelPath(anchor.Path)]; ok {
			return focus, true
		}
	}
	return domain.EvidenceFocus{}, false
}

func relativeEvidenceFocusPaths(projectRoot string, absPaths []string) []string {
	paths := make([]string, 0, len(absPaths))
	for _, path := range absPaths {
		rel, err := filepath.Rel(projectRoot, path)
		if err != nil {
			continue
		}
		paths = append(paths, filepath.ToSlash(rel))
	}
	sort.Strings(paths)
	return paths
}

func normalizeFocusRelPath(path string) string {
	path = strings.TrimSpace(filepath.ToSlash(path))
	path = strings.TrimPrefix(path, "./")
	if path == "." {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(path))
}

func appendUniquePatternIDs(dst []string, ids ...string) []string {
	seen := make(map[string]bool, len(dst)+len(ids))
	for _, id := range dst {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			seen[trimmed] = true
		}
	}
	for _, id := range ids {
		trimmed := strings.TrimSpace(id)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		dst = append(dst, trimmed)
	}
	return dst
}

func resolveIncrementalFocusPaths(projectRoot string, relPaths []string) []string {
	paths := make([]string, 0, len(relPaths))
	for _, relPath := range relPaths {
		paths = append(paths, filepath.Join(projectRoot, filepath.FromSlash(relPath)))
	}
	return paths
}

func resolveFocusPaths(projectRoot string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}

	projectAbs, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	projectAbs = filepath.Clean(projectAbs)

	resolved := make([]string, 0, len(paths))
	seen := make(map[string]bool)
	for _, rawPath := range paths {
		rawPath = strings.TrimSpace(rawPath)
		if rawPath == "" {
			continue
		}

		path, err := projectpath.Resolve(projectAbs, rawPath)
		if err != nil {
			return nil, err
		}
		path, err = filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		path = filepath.Clean(path)

		relPath, err := filepath.Rel(projectAbs, path)
		if err != nil {
			return nil, err
		}
		if relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || filepath.IsAbs(relPath) {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("LearnCurrentFocusOutsideRoot", map[string]interface{}{"Path": rawPath}))
		}
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.GetWithParams("LearnCurrentFocusNotAccessible", map[string]interface{}{"Path": rawPath}), err)
		}
		if seen[path] {
			continue
		}
		resolved = append(resolved, path)
		seen[path] = true
	}
	return resolved, nil
}
