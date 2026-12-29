package knowledge

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// EvidencePriorityTier 返回证据路径在业务模式主证据排序中的优先级（数值越小越优先）：
//   - 0: 真实非演示实现源码（.go/.ts/.vue/.py/.java/.rs 等）
//   - 1: 非契约/非文档/非演示声明式或模板配置（如迁移 .sql、.tpl/.tmpl、常规配置）
//   - 2: 契约/IDL/Swagger/OpenAPI、生成产物、文档或演示目录
func EvidencePriorityTier(path string) int {
	clean := pathx.CleanEvidenceLocationPath(path)
	if clean == "" {
		return 2
	}
	if sourcecode.IsDemoOrPlaceholderPath(clean) || sourcecode.IsContractOrGeneratedEvidencePath(clean) {
		return 2
	}
	if sourcecode.IsImplementationSourcePath(clean) {
		return 0
	}
	return 1
}

// IsPrimarySourceEvidence 判断一条证据位置是否指向真实非演示实现源码。
func IsPrimarySourceEvidence(loc domain.PatternEvidenceLocation) bool {
	return EvidencePriorityTier(loc.Path) == 0
}

// EnforceBusinessPrimaryEvidence 执行业务模式主证据源码优先级门禁（零 LLM）：
//  1. 业务模式存在真实实现源码证据时，将实现源码自动重排至主证据首位（EvidenceLocations[0]），
//     并清理指向契约/生成/演示文件的 BusinessMethod；
//  2. 若当前仅引用了契约/生成/演示文件，但同模块（sameModuleFallbacks）存在真实实现源码证据，
//     自动选择最匹配的同模块源码锚点补位为主证据；
//  3. 若整条业务模式仅靠纯生成/Swagger/OpenAPI/演示文件支撑且无任何源码锚点，将其剔出 business 主模式
//     （契约交由 idl-contracts.md 承载）；纯手写 IDL（如 .proto/.graphql/.api）无源码时降级归口至 api 分类。
func EnforceBusinessPrimaryEvidence(pattern domain.Pattern, sameModuleFallbacks []domain.PatternEvidenceLocation) (domain.Pattern, bool) {
	if pattern.AllowsHardConstraint() || pattern.Category != domain.CategoryBusiness {
		return pattern, true
	}

	// 1. 清理指向契约/生成/演示文件的 BusinessMethod；若 BusinessMethod 指向真实实现源码则保留并作为候选锚点。
	var methodEvidence *domain.PatternEvidenceLocation
	if pattern.BusinessMethod != nil {
		bmLoc := pattern.BusinessMethod.DisplayLocation()
		bmPath := pathx.CleanEvidenceLocationPath(bmLoc)
		switch EvidencePriorityTier(bmPath) {
		case 2:
			pattern.BusinessMethod = nil
		case 0:
			ev := evidenceLocationFromBusinessMethod(*pattern.BusinessMethod)
			if ev.Path != "" {
				methodEvidence = &ev
			}
		}
	}

	if len(pattern.EvidenceLocations) == 0 {
		if methodEvidence != nil {
			pattern.EvidenceLocations = []domain.PatternEvidenceLocation{*methodEvidence}
			return pattern, true
		}
		return pattern, true
	}

	hasTier0 := false
	hasTier1 := false
	for _, ev := range pattern.EvidenceLocations {
		switch EvidencePriorityTier(ev.Path) {
		case 0:
			hasTier0 = true
		case 1:
			hasTier1 = true
		}
	}

	// 2. 已有真实实现源码证据（或来自 BusinessMethod 的真实源码证据）：稳定重排至首位。
	if hasTier0 {
		pattern.EvidenceLocations = reorderEvidenceBySourcePriority(pattern.EvidenceLocations)
		return pattern, true
	}
	if methodEvidence != nil {
		combined := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations)+1)
		combined = append(combined, *methodEvidence)
		combined = append(combined, pattern.EvidenceLocations...)
		pattern.EvidenceLocations = reorderEvidenceBySourcePriority(combined)
		return pattern, true
	}

	// 3. 含非契约声明式/模板文件（如纯模板仓或迁移脚本模块）：保留并置于契约/文档之前。
	if hasTier1 {
		pattern.EvidenceLocations = reorderEvidenceBySourcePriority(pattern.EvidenceLocations)
		return pattern, true
	}

	// 4. 全部证据均为契约/生成/文档/演示文件：优先从同模块真实实现源码中自动重选主证据。
	if best, ok := selectBestSourceFallback(pattern, sameModuleFallbacks); ok {
		reanchored := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations)+1)
		reanchored = append(reanchored, best)
		reanchored = append(reanchored, pattern.EvidenceLocations...)
		pattern.EvidenceLocations = reorderEvidenceBySourcePriority(reanchored)
		return pattern, true
	}

	// 5. 无任何实现源码锚点：
	//    - 若全部证据是 Swagger/OpenAPI/生成产物/文档/演示目录，直接剔出 business 主模式（契约留给 idl-contracts.md）；
	//    - 若含手写 IDL 契约（.proto/.graphql/.api）且非演示目录，降级归口至 api 分类。
	if hasHandwrittenNonDemoIDL(pattern.EvidenceLocations) {
		pattern.Category = domain.CategoryAPI
		return pattern, true
	}
	return pattern, false
}

func reorderEvidenceBySourcePriority(locations []domain.PatternEvidenceLocation) []domain.PatternEvidenceLocation {
	if len(locations) <= 1 {
		return locations
	}
	type indexed struct {
		loc  domain.PatternEvidenceLocation
		tier int
		sym  bool
		idx  int
	}
	items := make([]indexed, len(locations))
	for i, loc := range locations {
		items[i] = indexed{
			loc:  loc,
			tier: EvidencePriorityTier(loc.Path),
			sym:  strings.TrimSpace(loc.Symbol) != "" && loc.Line > 0,
			idx:  i,
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].tier != items[j].tier {
			return items[i].tier < items[j].tier
		}
		if items[i].tier == 0 && items[i].sym != items[j].sym {
			return items[i].sym
		}
		return items[i].idx < items[j].idx
	})
	out := make([]domain.PatternEvidenceLocation, len(items))
	for i, item := range items {
		out[i] = item.loc
	}
	return out
}

func selectBestSourceFallback(pattern domain.Pattern, fallbacks []domain.PatternEvidenceLocation) (domain.PatternEvidenceLocation, bool) {
	if len(fallbacks) == 0 {
		return domain.PatternEvidenceLocation{}, false
	}
	corpus := strings.ToLower(pattern.Name + "\n" + pattern.Description + "\n" + pattern.Rule + "\n" + pattern.GoodExample)
	scope := normalizeRelScope(pattern.ScopePath)
	evDirs := make(map[string]bool, len(pattern.EvidenceLocations))
	for _, ev := range pattern.EvidenceLocations {
		if d := normalizeRelScope(filepath.Dir(pathx.CleanEvidenceLocationPath(ev.Path))); d != "" {
			evDirs[d] = true
		}
	}

	bestScore := -1
	var best domain.PatternEvidenceLocation
	for _, fb := range fallbacks {
		cleanPath := pathx.CleanEvidenceLocationPath(fb.Path)
		if cleanPath == "" || EvidencePriorityTier(cleanPath) != 0 {
			continue
		}
		dir := normalizeRelScope(filepath.Dir(cleanPath))
		inScope := scope == "" || dir == scope || strings.HasPrefix(cleanPath, scope+"/")
		inSameEvDir := evDirs[dir]
		if !inScope && !inSameEvDir {
			continue
		}
		score := 1
		if inSameEvDir {
			score += 4
		}
		if fb.Line > 0 && strings.TrimSpace(fb.Symbol) != "" {
			score += 3
		}
		symLower := strings.ToLower(strings.TrimSpace(fb.Symbol))
		if len(symLower) >= 3 && strings.Contains(corpus, symLower) {
			score += 10
		}
		stemLower := strings.ToLower(strings.TrimSuffix(filepath.Base(cleanPath), filepath.Ext(cleanPath)))
		if len(stemLower) >= 3 && strings.Contains(corpus, stemLower) {
			score += 5
		}
		if score > bestScore || (score == bestScore && cleanPath < best.Path) {
			bestScore = score
			best = fb
			best.Path = cleanPath
		}
	}
	if bestScore < 0 {
		return domain.PatternEvidenceLocation{}, false
	}
	return best, true
}

func hasHandwrittenNonDemoIDL(locations []domain.PatternEvidenceLocation) bool {
	if len(locations) == 0 {
		return false
	}
	foundIDL := false
	for _, ev := range locations {
		clean := pathx.CleanEvidenceLocationPath(ev.Path)
		if clean == "" || sourcecode.IsDemoOrPlaceholderPath(clean) {
			return false
		}
		if sourcecode.IsOpenAPIOrSwaggerSpecPath(clean) || sourcecode.DeterministicExcludeReason(clean) == "generated source artifact" || sourcecode.IsDocument(clean) {
			continue
		}
		switch strings.ToLower(filepath.Ext(clean)) {
		case ".proto", ".graphql", ".gql", ".api":
			foundIDL = true
		}
	}
	return foundIDL
}

func evidenceLocationFromBusinessMethod(method domain.BusinessMethod) domain.PatternEvidenceLocation {
	loc := strings.TrimSpace(method.DisplayLocation())
	path := pathx.CleanEvidenceLocationPath(loc)
	if path == "" {
		return domain.PatternEvidenceLocation{}
	}
	line := 0
	if sep := strings.LastIndex(loc, ":"); sep > 0 && sep < len(loc)-1 {
		if parsed, err := strconv.Atoi(loc[sep+1:]); err == nil && parsed > 0 {
			line = parsed
		}
	}
	return domain.PatternEvidenceLocation{
		Path:   path,
		Symbol: strings.TrimSpace(method.Name),
		Kind:   "function",
		Line:   line,
	}
}

func normalizeRelScope(raw string) string {
	cleaned := strings.Trim(filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(raw), "./")), "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

// sameModuleSourceFallbacksFromIndex 从 CodeGraph 索引中收集与模式同模块/同目录的真实实现源码证据候选。
func sameModuleSourceFallbacksFromIndex(index *codegraph.Index, pattern domain.Pattern) []domain.PatternEvidenceLocation {
	if index == nil {
		return nil
	}
	scope := normalizeRelScope(pattern.ScopePath)
	dirs := make(map[string]bool)
	if scope != "" {
		dirs[scope] = true
	}
	for _, ev := range pattern.EvidenceLocations {
		if d := normalizeRelScope(filepath.Dir(pathx.CleanEvidenceLocationPath(ev.Path))); d != "" {
			dirs[d] = true
		}
	}
	if len(dirs) == 0 {
		return nil
	}
	matchesScope := func(p string) bool {
		if scope != "" && (p == scope || strings.HasPrefix(p, scope+"/")) {
			return true
		}
		d := normalizeRelScope(filepath.Dir(p))
		return dirs[d]
	}

	var out []domain.PatternEvidenceLocation
	seenFile := make(map[string]bool)
	for _, node := range index.Nodes {
		p := normalizeRelScope(node.Path)
		if p == "" || EvidencePriorityTier(p) != 0 || !matchesScope(p) {
			continue
		}
		if !node.Exported && node.Kind != "route" && node.Kind != "component" {
			continue
		}
		if node.Line <= 0 || strings.TrimSpace(node.Name) == "" {
			continue
		}
		out = append(out, domain.PatternEvidenceLocation{
			Path:   p,
			Symbol: strings.TrimSpace(node.Name),
			Kind:   strings.TrimSpace(node.Kind),
			Line:   node.Line,
		})
		seenFile[p] = true
	}
	for _, f := range index.Files {
		p := normalizeRelScope(f.Path)
		if p == "" || seenFile[p] || EvidencePriorityTier(p) != 0 || !matchesScope(p) {
			continue
		}
		out = append(out, domain.PatternEvidenceLocation{
			Path: p,
			Kind: "file",
		})
	}
	return out
}
