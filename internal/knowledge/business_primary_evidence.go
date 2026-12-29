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

// BusinessEvidenceOptions 控制业务模式主证据源码优先级门禁的可选上下文策略。
type BusinessEvidenceOptions struct {
	// IsAllowedDemoPath 为纯示例/教程仓或已被核心业务引用的演示目录放行，避免上下游行为不一致。
	IsAllowedDemoPath func(path string) bool
}

// EvidencePriorityTier 返回证据路径在业务模式主证据排序中的优先级（数值越小越优先）：
//   - 0: 真实非演示实现源码（.go/.ts/.vue/.py/.java/.rs 等）
//   - 1: 非契约/非文档/非演示声明式或模板配置（如迁移 .sql、.tpl/.tmpl、常规配置）
//   - 2: 契约/IDL/Swagger/OpenAPI、生成产物、文档或演示目录
func EvidencePriorityTier(path string) int {
	return evidencePriorityTierWithOptions(path, BusinessEvidenceOptions{})
}

// EvidencePriorityTierWithOptions 结合上下文演示放行策略计算证据路径优先级。
func EvidencePriorityTierWithOptions(path string, opts BusinessEvidenceOptions) int {
	return evidencePriorityTierWithOptions(path, opts)
}

func evidencePriorityTierWithOptions(path string, opts BusinessEvidenceOptions) int {
	clean := pathx.CleanEvidenceLocationPath(path)
	if clean == "" {
		return 2
	}
	isDemo := sourcecode.IsDemoOrPlaceholderPath(clean)
	if isDemo && (opts.IsAllowedDemoPath == nil || !opts.IsAllowedDemoPath(clean)) {
		return 2
	}
	if sourcecode.IsContractOrGeneratedEvidencePath(clean) {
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
//  3. 若整条业务模式仅靠纯生成/Swagger/演示文件支撑且无任何源码锚点，将其剔出 business 主模式
//     （契约交由 idl-contracts.md 承载）；纯手写 IDL/OpenAPI YAML（.proto/.graphql/.api/openapi.yaml）无源码时降级归口至 api 分类。
func EnforceBusinessPrimaryEvidence(pattern domain.Pattern, sameModuleFallbacks []domain.PatternEvidenceLocation) (domain.Pattern, bool) {
	return EnforceBusinessPrimaryEvidenceWithOptions(pattern, sameModuleFallbacks, BusinessEvidenceOptions{})
}

// EnforceBusinessPrimaryEvidenceWithOptions 允许调用方为纯示例仓或被核心业务引用的演示目录传入显式放行策略。
func EnforceBusinessPrimaryEvidenceWithOptions(pattern domain.Pattern, sameModuleFallbacks []domain.PatternEvidenceLocation, opts BusinessEvidenceOptions) (domain.Pattern, bool) {
	if pattern.AllowsHardConstraint() || pattern.Category != domain.CategoryBusiness {
		return pattern, true
	}

	// 1. 清理指向契约/生成/演示文件的 BusinessMethod；若 BusinessMethod 指向真实实现源码则保留并作为候选锚点。
	var methodEvidence *domain.PatternEvidenceLocation
	if pattern.BusinessMethod != nil {
		bmLoc := pattern.BusinessMethod.DisplayLocation()
		bmPath := pathx.CleanEvidenceLocationPath(bmLoc)
		switch evidencePriorityTierWithOptions(bmPath, opts) {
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
		switch evidencePriorityTierWithOptions(ev.Path, opts) {
		case 0:
			hasTier0 = true
		case 1:
			hasTier1 = true
		}
	}

	// 2. 已有真实实现源码证据（或来自 BusinessMethod 的真实源码证据）：稳定重排至首位。
	if hasTier0 {
		pattern.EvidenceLocations = reorderEvidenceBySourcePriorityWithOptions(pattern.EvidenceLocations, opts)
		return pattern, true
	}
	if methodEvidence != nil {
		combined := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations)+1)
		combined = append(combined, *methodEvidence)
		combined = append(combined, pattern.EvidenceLocations...)
		pattern.EvidenceLocations = reorderEvidenceBySourcePriorityWithOptions(combined, opts)
		return pattern, true
	}

	// 3. 含非契约声明式/模板文件（如纯模板仓或迁移脚本模块）：保留并置于契约/文档之前。
	if hasTier1 {
		pattern.EvidenceLocations = reorderEvidenceBySourcePriorityWithOptions(pattern.EvidenceLocations, opts)
		return pattern, true
	}

	// 4. 全部证据均为契约/生成/文档/演示文件：优先从同模块真实实现源码中自动重选主证据。
	if best, ok := selectBestSourceFallbackWithOptions(pattern, sameModuleFallbacks, opts); ok {
		reanchored := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations)+1)
		reanchored = append(reanchored, best)
		reanchored = append(reanchored, pattern.EvidenceLocations...)
		pattern.EvidenceLocations = reorderEvidenceBySourcePriorityWithOptions(reanchored, opts)
		return pattern, true
	}

	// 5. 无任何实现源码锚点：
	//    - 若含手写 IDL / OpenAPI YAML 契约（.proto/.graphql/.api/openapi.yaml|yml）且非受禁演示目录，降级归口至 api 分类；
	//    - 若全部证据是生成 Swagger JSON / 生成产物 / 文档 / 未引用演示目录，直接剔出 business 主模式（契约留给 idl-contracts.md）。
	if hasHandwrittenNonDemoIDL(pattern.EvidenceLocations, opts) {
		pattern.Category = domain.CategoryAPI
		return pattern, true
	}
	return pattern, false
}

func reorderEvidenceBySourcePriorityWithOptions(locations []domain.PatternEvidenceLocation, opts BusinessEvidenceOptions) []domain.PatternEvidenceLocation {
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
			tier: evidencePriorityTierWithOptions(loc.Path, opts),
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

func selectBestSourceFallbackWithOptions(pattern domain.Pattern, fallbacks []domain.PatternEvidenceLocation, opts BusinessEvidenceOptions) (domain.PatternEvidenceLocation, bool) {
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
		if cleanPath == "" || evidencePriorityTierWithOptions(cleanPath, opts) != 0 {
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

func hasHandwrittenNonDemoIDL(locations []domain.PatternEvidenceLocation, opts BusinessEvidenceOptions) bool {
	if len(locations) == 0 {
		return false
	}
	foundIDL := false
	for _, ev := range locations {
		clean := pathx.CleanEvidenceLocationPath(ev.Path)
		if clean == "" {
			return false
		}
		if sourcecode.IsDemoOrPlaceholderPath(clean) && (opts.IsAllowedDemoPath == nil || !opts.IsAllowedDemoPath(clean)) {
			return false
		}
		if isHandwrittenOpenAPIYAML(clean) {
			foundIDL = true
			continue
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

func isHandwrittenOpenAPIYAML(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(filepath.ToSlash(path))))
	switch base {
	case "openapi.yaml", "openapi.yml":
		return true
	}
	return strings.HasSuffix(base, ".openapi.yaml") || strings.HasSuffix(base, ".openapi.yml")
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

// sameModuleSourceFallbacksFromIndexWithOptions 从 CodeGraph 索引中收集与模式同模块/同目录的真实实现源码证据候选。
func sameModuleSourceFallbacksFromIndexWithOptions(index *codegraph.Index, pattern domain.Pattern, opts BusinessEvidenceOptions) []domain.PatternEvidenceLocation {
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
		if p == "" || evidencePriorityTierWithOptions(p, opts) != 0 || !matchesScope(p) {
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
		if p == "" || seenFile[p] || evidencePriorityTierWithOptions(p, opts) != 0 || !matchesScope(p) {
			continue
		}
		out = append(out, domain.PatternEvidenceLocation{
			Path: p,
			Kind: "file",
		})
	}
	return out
}

// NewDemoPathAllowMatcher 基于 CodeGraph 索引构建演示/示例目录放行判定器（纯示例仓或被核心非 demo 代码依赖/调用的演示目录），
// 供 Stage 2（learncurrent）与 Stage 3（VerifyProjectKnowledge）共享同一放行口径。
func NewDemoPathAllowMatcher(index *codegraph.Index) func(string) bool {
	return newDemoPathAllowMatcher(nil, nil, index)
}

// newDemoPathAllowMatcher 保持下游校验与上游学习筛查对两类合法演示路径的完全一致：
//  1. 纯示例/教程仓库（全部已知源码、模块与模式证据均位于 demo/examples/samples 等路径下）；
//  2. 被仓内非演示核心代码直接依赖或调用的演示目录（存在外部非 demo 入边）。
func newDemoPathAllowMatcher(profile *domain.ProjectProfile, patterns []domain.Pattern, index *codegraph.Index) func(string) bool {
	allPathsCount := 0
	allPathsDemo := true
	observe := func(raw string) {
		p := normalizeRelScope(pathx.CleanEvidenceLocationPath(raw))
		if p == "" || sourcecode.IsDocument(p) || sourcecode.IsProcedureSource(p) {
			return
		}
		allPathsCount++
		if !sourcecode.IsDemoOrPlaceholderPath(p) {
			allPathsDemo = false
		}
	}
	if index != nil {
		for _, f := range index.Files {
			observe(f.Path)
		}
		for _, u := range index.Unindexed {
			observe(u)
		}
	}
	if allPathsCount == 0 {
		if profile != nil {
			for _, m := range profile.KeyModules {
				observe(m.Path)
			}
		}
		for _, pat := range patterns {
			if pat.ScopePath != "" {
				observe(pat.ScopePath)
			}
			for _, ev := range pat.EvidenceLocations {
				observe(ev.Path)
			}
		}
	}
	if allPathsCount > 0 && allPathsDemo {
		return func(string) bool { return true }
	}

	referencedDemoDirs := make(map[string]bool)
	recordEdge := func(srcRaw, dstRaw string) {
		src := normalizeRelScope(srcRaw)
		dst := normalizeRelScope(dstRaw)
		if src == "" || dst == "" || src == dst {
			return
		}
		if sourcecode.HasBackupOrCopyName(filepath.Base(src)) || sourcecode.IsDemoOrPlaceholderPath(src) {
			return
		}
		if demoRoot := outermostDemoDirPath(dst); demoRoot != "" {
			referencedDemoDirs[demoRoot] = true
		}
	}
	if index != nil {
		for _, dep := range index.Dependencies {
			recordEdge(dep.Source, dep.Target)
		}
		if len(index.Calls) > 0 && len(index.Nodes) > 0 {
			nodePath := make(map[string]string, len(index.Nodes))
			for _, n := range index.Nodes {
				nodePath[n.ID] = n.Path
			}
			for _, c := range index.Calls {
				recordEdge(nodePath[c.Source], nodePath[c.Target])
			}
		}
	}
	if len(referencedDemoDirs) == 0 {
		return nil
	}
	return func(path string) bool {
		clean := normalizeRelScope(pathx.CleanEvidenceLocationPath(path))
		if clean == "" {
			return false
		}
		demoRoot := outermostDemoDirPath(clean)
		return demoRoot != "" && referencedDemoDirs[demoRoot]
	}
}

func outermostDemoDirPath(relPath string) string {
	slash := strings.Trim(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./"), "/")
	if slash == "" || slash == "." {
		return ""
	}
	parts := strings.Split(slash, "/")
	limit := len(parts)
	if limit > 0 && filepath.Ext(parts[limit-1]) != "" {
		limit--
	}
	for i := 0; i < limit; i++ {
		if sourcecode.IsDemoOrPlaceholderSegment(parts[i]) {
			return strings.Join(parts[:i+1], "/")
		}
	}
	return ""
}
