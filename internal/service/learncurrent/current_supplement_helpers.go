package learncurrent

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// currentChangeProfileInitial 表示尚未建立既有模式的首次模块合成。
	currentChangeProfileInitial = "initial"
	// currentChangeProfileIncremental 表示对既有模块知识的增量演进合成。
	currentChangeProfileIncremental = "incremental"
)

// verifySupplementPatterns 校验候选模式的语义价值、证据路径/行号覆盖及能力入口签名，执行业务主证据源码优先级门禁，并回填内容指纹。
func verifySupplementPatterns(patterns []domain.Pattern, input *agent.LearningSupplement) []domain.Pattern {
	return verifySupplementPatternsWithIndex(patterns, input, nil)
}

// verifySupplementPatternsWithIndex 结合 CodeGraph 索引执行补充模式校验，使 Stage 2 与 Stage 3 对纯示例仓及核心引用 demo 目录口径完全一致。
func verifySupplementPatternsWithIndex(patterns []domain.Pattern, input *agent.LearningSupplement, index *codegraph.Index) []domain.Pattern {
	if input == nil {
		return patterns
	}
	evidenceOpts := supplementBusinessEvidenceOptions(index, input)
	fallbacks := sameModuleSourceFallbacksFromSupplement(input, evidenceOpts)
	verified := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		pattern.BusinessMethod = verifiedSupplementMethod(pattern.BusinessMethod, input)
		// 统一以 domain.Pattern.IsSemanticKnowledge() 作为上下游单一语义判据：
		// 业务模式、声明式/模板/IDL 契约与高置信非 business 契约在剥离可选 BusinessMethod 后仍自然保留，
		// 同时杜绝下游 generator/navigation.go 僵尸模式与幻觉 BusinessMethod 绕过低置信样板门控。
		valid := pattern.IsSemanticKnowledge() && len(pattern.EvidenceLocations) > 0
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
		if !valid {
			continue
		}
		if !pattern.AllowsHardConstraint() && pattern.Category == domain.CategoryBusiness {
			var keep bool
			pattern, keep = knowledge.EnforceBusinessPrimaryEvidenceWithOptions(pattern, fallbacks, evidenceOpts)
			if !keep {
				continue
			}
			// 为重选补位的源码主证据补齐本轮已校验的 ContentHash。
			for i, ev := range pattern.EvidenceLocations {
				if ev.ContentHash == "" {
					if hash := input.SourceHashes[ev.Path]; hash != "" {
						pattern.EvidenceLocations[i].ContentHash = hash
					}
				}
			}
		}
		verified = append(verified, pattern)
	}
	return verified
}

func sameModuleSourceFallbacksFromSupplement(input *agent.LearningSupplement, opts knowledge.BusinessEvidenceOptions) []domain.PatternEvidenceLocation {
	if input == nil {
		return nil
	}
	var out []domain.PatternEvidenceLocation
	seenFile := make(map[string]bool)
	paths := make([]string, 0, len(input.Symbols))
	for p := range input.Symbols {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if knowledge.EvidencePriorityTierWithOptions(p, opts) != 0 || input.SourceHashes[p] == "" {
			continue
		}
		for _, sym := range input.Symbols[p] {
			if sym.Line <= 0 || strings.TrimSpace(sym.Name) == "" {
				continue
			}
			out = append(out, domain.PatternEvidenceLocation{
				Path:        p,
				Symbol:      strings.TrimSpace(sym.Name),
				Kind:        "function",
				Line:        sym.Line,
				ContentHash: input.SourceHashes[p],
			})
			seenFile[p] = true
		}
	}
	hashPaths := make([]string, 0, len(input.SourceHashes))
	for p := range input.SourceHashes {
		hashPaths = append(hashPaths, p)
	}
	sort.Strings(hashPaths)
	for _, p := range hashPaths {
		if seenFile[p] || knowledge.EvidencePriorityTierWithOptions(p, opts) != 0 || input.SourceHashes[p] == "" {
			continue
		}
		out = append(out, domain.PatternEvidenceLocation{
			Path:        p,
			Kind:        "file",
			ContentHash: input.SourceHashes[p],
		})
	}
	return out
}

func supplementBusinessEvidenceOptions(index *codegraph.Index, input *agent.LearningSupplement) knowledge.BusinessEvidenceOptions {
	indexMatcher := knowledge.NewDemoPathAllowMatcher(index)
	allInputDemo := false
	if input != nil && len(input.SourceHashes) > 0 {
		count := 0
		allDemo := true
		for p := range input.SourceHashes {
			clean := normalizeModuleRelPath(p)
			if clean == "" || sourcecode.IsDocument(clean) || sourcecode.IsProcedureSource(clean) {
				continue
			}
			count++
			if !sourcecode.IsDemoOrPlaceholderPath(clean) {
				allDemo = false
				break
			}
		}
		allInputDemo = count > 0 && allDemo
	}
	if indexMatcher == nil && !allInputDemo {
		return knowledge.BusinessEvidenceOptions{}
	}
	return knowledge.BusinessEvidenceOptions{
		IsAllowedDemoPath: func(path string) bool {
			if indexMatcher != nil && indexMatcher(path) {
				return true
			}
			return allInputDemo
		},
	}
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
