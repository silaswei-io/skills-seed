package learncurrent

import (
	"crypto/sha256"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	moduleAggregationMinTarget     = 6
	moduleAggregationMaxTarget     = 18
	moduleDominancePercent         = 85
	moduleFlatSplitMinFiles        = 16
	moduleSmallRepoThreshold       = 20
	moduleSmallRepoMaxBuckets      = 6
	moduleMaxSlugLen               = 56
)

// candidateModule 表示由本地 CodeGraph 与目录结构聚合出的稳定模块单元。
type candidateModule struct {
	ID            string   `json:"id"`
	Path          string   `json:"path"`
	Files         []string `json:"files"`
	Subpackages   []string `json:"subpackages,omitempty"`
	ExportedCount int      `json:"exported_count"`
	RouteCount    int      `json:"route_count"`
	Existing      bool     `json:"existing,omitempty"`
	Reason        string   `json:"reason,omitempty"`
}

// moduleAggregationResult 保存全仓稳定模块划分及文件到模块的映射，供跨模块调用聚合与增量门控复用。
type moduleAggregationResult struct {
	Modules        []candidateModule
	FileToModule   map[string]string
	FilteredReason map[string]string
}

// aggregateCodeModules 基于 CodeGraph 与目录结构将候选代码文件聚合为稳定、适中粒度的模块单元。
// 算法 100% 通用（零业务硬编码），自动合并过细叶子目录并剔除纯样板/生成/测试文件：
// 对于 1000~2000 文件规模的项目，模块数自然收敛在 8~20 个核心模块。
func aggregateCodeModules(index *codegraph.Index, existingPatterns []domain.Pattern) moduleAggregationResult {
	res := moduleAggregationResult{
		FileToModule:   make(map[string]string),
		FilteredReason: make(map[string]string),
	}
	if index == nil {
		return res
	}

	existingPaths := existingSemanticPatternPaths(existingPatterns)
	fileStats := collectFileSymbolStats(index)

	seenFiles := make(map[string]struct{}, len(index.Files))
	candidates := make([]string, 0, len(index.Files))
	for _, file := range index.Files {
		path := normalizeModuleRelPath(file.Path)
		if path == "" {
			continue
		}
		if _, dup := seenFiles[path]; dup {
			continue
		}
		seenFiles[path] = struct{}{}

		if existingPaths[path] {
			candidates = append(candidates, path)
			continue
		}
		if reason := deterministicExcludedCandidateReason(path); reason != "" {
			res.FilteredReason[path] = reason
			continue
		}
		if sourcecode.IsProcedureSource(path) {
			res.FilteredReason[path] = "procedure or documentation source"
			continue
		}
		stat := fileStats[path]
		if stat.meaningfulSymbols == 0 {
			res.FilteredReason[path] = "no meaningful code symbols in CodeGraph"
			continue
		}
		if !stat.hasRoute && !stat.hasType && !stat.hasCrossFileCall && !stat.hasNonTrivialCallable {
			res.FilteredReason[path] = "trivial accessor symbols without cross-file behavior"
			continue
		}
		candidates = append(candidates, path)
	}
	// 补齐仅在 Nodes 中出现但未出现在 Files 的路径（如单测构造的最小索引）。
	for _, node := range index.Nodes {
		path := normalizeModuleRelPath(node.Path)
		if path == "" {
			continue
		}
		if _, dup := seenFiles[path]; dup {
			continue
		}
		seenFiles[path] = struct{}{}
		if existingPaths[path] {
			candidates = append(candidates, path)
			continue
		}
		if reason := deterministicExcludedCandidateReason(path); reason != "" {
			res.FilteredReason[path] = reason
			continue
		}
		if sourcecode.IsProcedureSource(path) {
			res.FilteredReason[path] = "procedure or documentation source"
			continue
		}
		stat := fileStats[path]
		if stat.meaningfulSymbols == 0 {
			continue
		}
		if !stat.hasRoute && !stat.hasType && !stat.hasCrossFileCall && !stat.hasNonTrivialCallable {
			res.FilteredReason[path] = "trivial accessor symbols without cross-file behavior"
			continue
		}
		candidates = append(candidates, path)
	}

	sort.Strings(candidates)
	if len(candidates) == 0 {
		return res
	}

	rawBuckets := partitionDirectoryTree(candidates)
	usedIDs := make(map[string]int, len(rawBuckets))
	modules := make([]candidateModule, 0, len(rawBuckets))
	for _, bucket := range rawBuckets {
		files := append([]string(nil), bucket.files...)
		sort.Strings(files)
		modPath := bucket.path
		if modPath == "" {
			modPath = "."
		}
		id := allocateModuleID(modPath, usedIDs)
		exportedCount, routeCount := 0, 0
		hasExisting := false
		subpkgSet := make(map[string]struct{})
		for _, f := range files {
			stat := fileStats[f]
			exportedCount += stat.exportedSymbols
			routeCount += stat.routeCount
			if existingPaths[f] {
				hasExisting = true
			}
			res.FileToModule[f] = modPath
			dir := filepath.ToSlash(filepath.Dir(f))
			if dir != "" && dir != "." && dir != modPath {
				subpkgSet[dir] = struct{}{}
			}
		}
		subpkgs := make([]string, 0, len(subpkgSet))
		for sp := range subpkgSet {
			subpkgs = append(subpkgs, sp)
		}
		sort.Strings(subpkgs)

		modules = append(modules, candidateModule{
			ID:            id,
			Path:          modPath,
			Files:         files,
			Subpackages:   subpkgs,
			ExportedCount: exportedCount,
			RouteCount:    routeCount,
			Existing:      hasExisting,
		})
	}

	// 按路径稳定排序，确保兄弟模块在批处理中天然相邻。
	sort.Slice(modules, func(i, j int) bool {
		return modules[i].Path < modules[j].Path
	})
	res.Modules = modules
	return res
}

type dirPartitionBucket struct {
	path         string
	files        []string
	splittableAt string
}

// partitionDirectoryTree 对候选文件路径执行自适应自顶向下目录划分：
//   - 单 Dominant 子目录（占比 >= 85%）自动下钻透传，不浪费模块预算；
//   - 均匀分散的细碎叶子目录（如每表一个 3 文件子目录）自动折叠保留在父模块内；
//   - 1000~2000 文件项目自然收敛在 8~18 个核心模块，小仓库自然保持 1~6 个模块。
func partitionDirectoryTree(candidates []string) []dirPartitionBucket {
	direct := make(map[string][]string)
	children := make(map[string]map[string]struct{})

	for _, file := range candidates {
		dir := filepath.ToSlash(filepath.Dir(file))
		if dir == "" || dir == "." {
			dir = "."
		}
		direct[dir] = append(direct[dir], file)
		if dir != "." {
			cur := dir
			for {
				parent := filepath.ToSlash(filepath.Dir(cur))
				if parent == "" || parent == cur {
					parent = "."
				}
				if children[parent] == nil {
					children[parent] = make(map[string]struct{})
				}
				children[parent][cur] = struct{}{}
				if parent == "." {
					break
				}
				cur = parent
			}
		}
	}

	sortedChildren := func(dir string) []string {
		set := children[dir]
		if len(set) == 0 {
			return nil
		}
		out := make([]string, 0, len(set))
		for c := range set {
			out = append(out, c)
		}
		sort.Strings(out)
		return out
	}

	subtreeFiles := make(map[string][]string)
	var collectSubtree func(dir string) []string
	collectSubtree = func(dir string) []string {
		if cached, ok := subtreeFiles[dir]; ok {
			return cached
		}
		files := append([]string(nil), direct[dir]...)
		for _, ch := range sortedChildren(dir) {
			files = append(files, collectSubtree(ch)...)
		}
		subtreeFiles[dir] = files
		return files
	}
	collectSubtree(".")

	total := len(candidates)
	maxModules, minChild := modulePartitionTargets(total, len(direct))

	buckets := []dirPartitionBucket{{
		path:         ".",
		files:        append([]string(nil), subtreeFiles["."]...),
		splittableAt: ".",
	}}

	splitLoop := func(minChildThreshold int) {
		for {
			bestIdx := -1
			bestSize := -1
			bestAction := ""

			for i, b := range buckets {
				sd := b.splittableAt
				if sd == "" {
					continue
				}
				chList := sortedChildren(sd)
				if len(chList) == 0 {
					continue
				}
				largestCh := chList[0]
				for _, ch := range chList[1:] {
					if len(subtreeFiles[ch]) > len(subtreeFiles[largestCh]) ||
						(len(subtreeFiles[ch]) == len(subtreeFiles[largestCh]) && ch < largestCh) {
						largestCh = ch
					}
				}
				// 真正的单子目录透传（占比 >= 85%）：下钻不增加模块数量，优先执行。
				if len(subtreeFiles[largestCh])*100 >= len(b.files)*moduleDominancePercent {
					if bestAction != "descend" || len(b.files) > bestSize {
						bestIdx = i
						bestSize = len(b.files)
						bestAction = "descend"
					}
					continue
				}
				if bestAction == "descend" || len(buckets) >= maxModules {
					continue
				}

				major := make([]string, 0, len(chList))
				for _, ch := range chList {
					if len(subtreeFiles[ch]) >= minChildThreshold {
						major = append(major, ch)
					}
				}
				if len(major) >= 2 {
					if len(b.files) > bestSize {
						bestIdx = i
						bestSize = len(b.files)
						bestAction = "split"
					}
				} else if len(major) == 1 {
					restCount := len(b.files) - len(subtreeFiles[major[0]])
					if restCount >= minChildThreshold && len(b.files) > bestSize {
						bestIdx = i
						bestSize = len(b.files)
						bestAction = "split"
					}
				}
			}

			if bestIdx < 0 {
				break
			}

			b := buckets[bestIdx]
			buckets = append(buckets[:bestIdx], buckets[bestIdx+1:]...)
			sd := b.splittableAt
			chList := sortedChildren(sd)

			ownedSet := make(map[string]struct{}, len(subtreeFiles[sd]))
			for _, f := range subtreeFiles[sd] {
				ownedSet[f] = struct{}{}
			}
			extraFiles := make([]string, 0)
			for _, f := range b.files {
				if _, ok := ownedSet[f]; !ok {
					extraFiles = append(extraFiles, f)
				}
			}

			if bestAction == "descend" {
				largestCh := chList[0]
				for _, ch := range chList[1:] {
					if len(subtreeFiles[ch]) > len(subtreeFiles[largestCh]) ||
						(len(subtreeFiles[ch]) == len(subtreeFiles[largestCh]) && ch < largestCh) {
						largestCh = ch
					}
				}
				minorFiles := append([]string(nil), direct[sd]...)
				minorFiles = append(minorFiles, extraFiles...)
				for _, ch := range chList {
					if ch != largestCh {
						minorFiles = append(minorFiles, subtreeFiles[ch]...)
					}
				}
				merged := append([]string(nil), subtreeFiles[largestCh]...)
				merged = append(merged, minorFiles...)
				buckets = append(buckets, dirPartitionBucket{
					path:         largestCh,
					files:        merged,
					splittableAt: largestCh,
				})
				continue
			}

			major := make([]string, 0, len(chList))
			majorSet := make(map[string]struct{}, len(chList))
			for _, ch := range chList {
				if len(subtreeFiles[ch]) >= minChildThreshold {
					major = append(major, ch)
					majorSet[ch] = struct{}{}
				}
			}
			minorFiles := append([]string(nil), direct[sd]...)
			minorFiles = append(minorFiles, extraFiles...)
			for _, ch := range chList {
				if _, ok := majorSet[ch]; !ok {
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
			}

			slots := maxModules - len(buckets)
			needRemainder := 0
			if len(minorFiles) > 0 {
				needRemainder = 1
			}
			if len(major)+needRemainder > slots {
				sort.Slice(major, func(i, j int) bool {
					li, lj := len(subtreeFiles[major[i]]), len(subtreeFiles[major[j]])
					if li != lj {
						return li > lj
					}
					return major[i] < major[j]
				})
				keepN := max(1, slots-1)
				if keepN > len(major) {
					keepN = len(major)
				}
				kept := make(map[string]struct{}, keepN)
				for _, ch := range major[:keepN] {
					kept[ch] = struct{}{}
				}
				for _, ch := range major[keepN:] {
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
				major = major[:keepN]
				sort.Strings(major)
			}

			for _, ch := range major {
				buckets = append(buckets, dirPartitionBucket{
					path:         ch,
					files:        append([]string(nil), subtreeFiles[ch]...),
					splittableAt: ch,
				})
			}
			if len(minorFiles) > 0 {
				buckets = append(buckets, dirPartitionBucket{
					path:         sd,
					files:        minorFiles,
					splittableAt: "",
				})
			}
		}
	}

	splitLoop(minChild)
	// 极扁平仓库兜底：若存在大量小型顶层目录导致完全未拆分，则放宽阈值执行一次拆分。
	if len(buckets) == 1 && total >= moduleFlatSplitMinFiles && buckets[0].splittableAt != "" && len(children[buckets[0].splittableAt]) >= 2 {
		splitLoop(1)
	}
	return buckets
}

func modulePartitionTargets(totalFiles, distinctDirs int) (maxModules, minChild int) {
	if totalFiles <= moduleSmallRepoThreshold {
		maxModules = max(1, min(moduleSmallRepoMaxBuckets, distinctDirs))
		return maxModules, 1
	}
	computed := int(math.Round(math.Sqrt(float64(totalFiles)) * 0.55))
	maxModules = max(moduleAggregationMinTarget, min(moduleAggregationMaxTarget, computed))
	minChild = max(4, totalFiles/(maxModules*3))
	return maxModules, minChild
}

type fileSymbolStats struct {
	meaningfulSymbols     int
	exportedSymbols       int
	routeCount            int
	hasRoute              bool
	hasType               bool
	hasCrossFileCall      bool
	hasNonTrivialCallable bool
}

func collectFileSymbolStats(index *codegraph.Index) map[string]fileSymbolStats {
	stats := make(map[string]fileSymbolStats)
	if index == nil {
		return stats
	}
	nodeByID := make(map[string]codegraph.Node, len(index.Nodes))
	for _, node := range index.Nodes {
		nodeByID[node.ID] = node
	}
	crossFileFiles := make(map[string]bool)
	for _, call := range index.Calls {
		src, srcOK := nodeByID[call.Source]
		dst, dstOK := nodeByID[call.Target]
		if srcOK && dstOK && src.Path != dst.Path {
			crossFileFiles[normalizeModuleRelPath(src.Path)] = true
			crossFileFiles[normalizeModuleRelPath(dst.Path)] = true
		}
	}
	for _, node := range index.Nodes {
		path := normalizeModuleRelPath(node.Path)
		if path == "" {
			continue
		}
		if !isMeaningfulCodeGraphKind(node.Kind) {
			continue
		}
		st := stats[path]
		st.meaningfulSymbols++
		if node.Exported || node.Kind == "route" {
			st.exportedSymbols++
		}
		if node.Kind == "route" {
			st.routeCount++
			st.hasRoute = true
		}
		if isTypeCodeGraphKind(node.Kind) {
			st.hasType = true
		}
		if isCallableCodeGraphKind(node.Kind) && !isTrivialAccessorSymbol(node.Name) {
			st.hasNonTrivialCallable = true
		}
		if crossFileFiles[path] {
			st.hasCrossFileCall = true
		}
		stats[path] = st
	}
	return stats
}

func isMeaningfulCodeGraphKind(kind string) bool {
	switch kind {
	case "function", "method", "route", "struct", "interface", "class", "type_alias", "enum", "trait", "protocol":
		return true
	default:
		return false
	}
}

func isTypeCodeGraphKind(kind string) bool {
	switch kind {
	case "struct", "interface", "class", "type_alias", "enum", "trait", "protocol":
		return true
	default:
		return false
	}
}

func isCallableCodeGraphKind(kind string) bool {
	switch kind {
	case "function", "method", "route":
		return true
	default:
		return false
	}
}

func existingSemanticPatternPaths(patterns []domain.Pattern) map[string]bool {
	paths := make(map[string]bool)
	for _, pattern := range domain.RetainedPatterns(patterns) {
		if pattern.AllowsHardConstraint() || !pattern.IsSemanticKnowledge() {
			continue
		}
		for _, evidence := range pattern.EvidenceLocations {
			if path := normalizeModuleRelPath(evidence.Path); path != "" {
				paths[path] = true
			}
		}
	}
	return paths
}

func normalizeModuleRelPath(path string) string {
	cleaned := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(path))), "./")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func allocateModuleID(modPath string, used map[string]int) string {
	slug := stableModuleIDSlug(modPath)
	base := "mod-" + slug
	if _, exists := used[base]; !exists {
		used[base] = 1
		return base
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(modPath)))[:6]
	candidate := base + "-" + hash
	used[candidate] = 1
	return candidate
}

func stableModuleIDSlug(raw string) string {
	cleaned := strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "/")
	if cleaned == "" || cleaned == "." {
		return "root"
	}
	var b strings.Builder
	prevHyphen := false
	for _, r := range strings.ToLower(cleaned) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevHyphen = false
		case unicode.Is(unicode.Han, r):
			b.WriteRune(r)
			prevHyphen = false
		default:
			if !prevHyphen && b.Len() > 0 {
				b.WriteByte('-')
				prevHyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "root"
	}
	if len(slug) > moduleMaxSlugLen {
		parts := strings.Split(slug, "-")
		var tail []string
		total := 0
		for i := len(parts) - 1; i >= 0; i-- {
			part := parts[i]
			if part == "" {
				continue
			}
			extra := len(part)
			if len(tail) > 0 {
				extra++
			}
			if total+extra > moduleMaxSlugLen && len(tail) > 0 {
				break
			}
			tail = append([]string{part}, tail...)
			total += extra
		}
		if len(tail) > 0 {
			slug = strings.Join(tail, "-")
		} else {
			slug = truncateUTF8ByBytes(slug, moduleMaxSlugLen)
		}
		slug = strings.Trim(slug, "-")
	}
	if slug == "" {
		return "root"
	}
	return slug
}

// moduleSelectionRequest 封装增量语义模块筛选所需的全部本地事实。
type moduleSelectionRequest struct {
	Index             *codegraph.Index
	Aggregation       moduleAggregationResult
	ChangedPaths      map[string]bool
	DeletedPaths      []string
	PendingModules    map[string]bool
	PendingFilePaths  map[string]bool
	FocusScopePaths   map[string]bool
	Patterns          []domain.Pattern
	SigDiff           *codegraph.SignatureDiff
	Mode              config.SemanticMode
	SemanticCfg       config.SemanticConfig
	Force             bool
	Initial           bool
	ExplicitSemantic  bool
}

// moduleSelectionResult 记录需要执行语义合成的模块、因仅函数体修改而保留 stale 的路径及筛选原因。
type moduleSelectionResult struct {
	SelectedModules         []candidateModule
	SignatureUnchangedPaths map[string]bool
	SkippedModuleReasons    map[string]string
}

// selectModulesForSynthesis 使用纯本地签名级/变更级确定性门控选出本轮需要语义合成的模块。
func selectModulesForSynthesis(req moduleSelectionRequest) moduleSelectionResult {
	res := moduleSelectionResult{
		SignatureUnchangedPaths: make(map[string]bool),
		SkippedModuleReasons:    make(map[string]string),
	}
	if req.Mode == config.SemanticModeOff || req.Index == nil {
		for path := range req.ChangedPaths {
			res.SignatureUnchangedPaths[path] = true
		}
		return res
	}

	// 1. 显式 --focus：聚焦命中的模块或显式文件。
	if len(req.FocusScopePaths) > 0 {
		res.SelectedModules = selectFocusedModules(req)
		return res
	}

	// 2. 构建删除文件关联集合，确保删除含既有模式的文件时对应模块或模式被复核。
	deletedSet := make(map[string]bool, len(req.DeletedPaths))
	for _, p := range req.DeletedPaths {
		if norm := normalizeModuleRelPath(p); norm != "" {
			deletedSet[norm] = true
		}
	}
	patternModulesWithDeleted := make(map[string]bool)
	for _, pattern := range domain.RetainedPatterns(req.Patterns) {
		if pattern.AllowsHardConstraint() || !pattern.IsSemanticKnowledge() {
			continue
		}
		for _, ev := range pattern.EvidenceLocations {
			if deletedSet[normalizeModuleRelPath(ev.Path)] {
				if scope := normalizeModuleRelPath(pattern.ScopePath); scope != "" {
					patternModulesWithDeleted[scope] = true
				}
			}
		}
	}

	applySignatureGate := req.Mode == config.SemanticModeSignature && req.SigDiff != nil && req.SigDiff.HasBaseline && !req.Force && !req.Initial
	minDelta := req.SemanticCfg.EffectiveMinExportedDelta()

	for _, mod := range req.Aggregation.Modules {
		if req.Force || req.Initial {
			mod.Reason = "cold-start or forced module synthesis: extract core responsibilities, call chains, contracts, and reusable capabilities"
			res.SelectedModules = append(res.SelectedModules, mod)
			continue
		}

		// 若该模块或其文件在上次运行失败挂起，必须继续重试。
		if req.PendingModules[mod.ID] || req.PendingModules[mod.Path] || moduleHasAnyPath(mod, req.PendingFilePaths) {
			mod.Reason = "retry previously pending module synthesis"
			res.SelectedModules = append(res.SelectedModules, mod)
			continue
		}

		// 统计模块内的文件变化与导出签名变化。
		changedInMod := 0
		structuralDelta := 0
		hasFileAddedOrDeleted := patternModulesWithDeleted[mod.Path]
		hasRouteChange := false
		bodyOnlyPaths := make([]string, 0)

		for _, file := range mod.Files {
			if req.ChangedPaths[file] {
				changedInMod++
			}
			if applySignatureGate {
				if fileDiff, ok := req.SigDiff.FileDiff(file); ok && fileDiff.StructurallyChanged {
					structuralDelta += fileDiff.ExportedDelta
					if fileDiff.FileAdded || fileDiff.FileDeleted {
						hasFileAddedOrDeleted = true
					}
					if fileDiff.HasRouteChange {
						hasRouteChange = true
					}
				} else if req.ChangedPaths[file] {
					bodyOnlyPaths = append(bodyOnlyPaths, file)
				}
			}
		}
		// 若模块目录下有文件被删除，也视为结构变化。
		for delPath := range deletedSet {
			if fileBelongsToModulePath(delPath, mod.Path) {
				hasFileAddedOrDeleted = true
				break
			}
		}

		if applySignatureGate {
			meetsThreshold := hasFileAddedOrDeleted || hasRouteChange || structuralDelta >= minDelta
			if meetsThreshold {
				mod.Reason = fmt.Sprintf("incremental module signature change (exported_delta=%d)", structuralDelta)
				res.SelectedModules = append(res.SelectedModules, mod)
				// 同模块内即使有仅体修改文件，也将在本轮模块合成中一并更新，不标 stale。
				continue
			}
			if len(bodyOnlyPaths) > 0 {
				for _, p := range bodyOnlyPaths {
					res.SignatureUnchangedPaths[p] = true
				}
				res.SkippedModuleReasons[mod.Path] = "body-only edit without exported signature change"
			}
			continue
		}

		// full 模式（有基线）：模块内任意文件变更或删除即重跑，不降级为 signature 门控。
		if changedInMod > 0 || hasFileAddedOrDeleted {
			mod.Reason = fmt.Sprintf("full-mode module synthesis (%d changed files)", changedInMod)
			res.SelectedModules = append(res.SelectedModules, mod)
		}
	}

	// 对于不属于任何聚合模块但已被修改且签名未变的文件（例如被过滤的辅助文件上挂着旧模式），同样记录 stale。
	if applySignatureGate {
		for path := range req.ChangedPaths {
			if _, inMod := req.Aggregation.FileToModule[path]; inMod {
				continue
			}
			if !req.SigDiff.HasStructuralChange(path) {
				res.SignatureUnchangedPaths[path] = true
			}
		}
	}

	return res
}

func selectFocusedModules(req moduleSelectionRequest) []candidateModule {
	var selected []candidateModule
	matchedFiles := make(map[string]bool)

	for _, mod := range req.Aggregation.Modules {
		var hit []string
		for _, f := range mod.Files {
			if req.FocusScopePaths[f] && (req.ChangedPaths[f] || req.Force || req.ExplicitSemantic || req.Initial) {
				hit = append(hit, f)
				matchedFiles[f] = true
			}
		}
		if len(hit) == 0 {
			continue
		}
		focused := mod
		focused.Files = hit
		focused.Reason = "explicit focus request: synthesize module semantics for targeted paths"
		selected = append(selected, focused)
	}

	// 兜底：若用户显式 --focus 了被默认规则过滤的文件（如纯 helper 或未索引文件），按目录构造聚焦模块。
	extraByDir := make(map[string][]string)
	for path := range req.FocusScopePaths {
		if matchedFiles[path] {
			continue
		}
		if !(req.ChangedPaths[path] || req.Force || req.ExplicitSemantic || req.Initial) {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(path))
		if dir == "" {
			dir = "."
		}
		extraByDir[dir] = append(extraByDir[dir], path)
	}
	if len(extraByDir) > 0 {
		dirs := make([]string, 0, len(extraByDir))
		for dir := range extraByDir {
			dirs = append(dirs, dir)
		}
		sort.Strings(dirs)
		usedIDs := make(map[string]int, len(selected)+len(dirs))
		for _, m := range selected {
			usedIDs[m.ID] = 1
		}
		for _, dir := range dirs {
			files := extraByDir[dir]
			sort.Strings(files)
			selected = append(selected, candidateModule{
				ID:     allocateModuleID(dir, usedIDs),
				Path:   dir,
				Files:  files,
				Reason: "explicit focus request: confirm business semantics for targeted files",
			})
		}
	}

	sort.Slice(selected, func(i, j int) bool { return selected[i].Path < selected[j].Path })
	return selected
}

func moduleHasAnyPath(mod candidateModule, paths map[string]bool) bool {
	if len(paths) == 0 {
		return false
	}
	for _, f := range mod.Files {
		if paths[f] {
			return true
		}
	}
	return false
}

func fileBelongsToModulePath(filePath, modPath string) bool {
	if modPath == "." || modPath == "" {
		return true
	}
	return filePath == modPath || strings.HasPrefix(filePath, modPath+"/")
}

// deterministicExcludedCandidateReason 对通用生成代码、测试夹具和 mock/stub 文件执行确定性排除。
func deterministicExcludedCandidateReason(path string) string {
	slash := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./"))
	if slash == "" {
		return "empty path"
	}
	base := filepath.Base(slash)

	for _, segment := range strings.Split(slash, "/") {
		switch segment {
		case "testdata", "fixtures", "fixture", "__tests__", "__mocks__", "mocks", "stubs":
			return "test or mock fixture directory"
		}
	}

	for _, suffix := range []string{
		"_gen.go", ".pb.go", ".pb.gw.go", "_string.go", "wire_gen.go",
		"_generated.go", ".generated.go", ".generated.ts", ".generated.js",
		"_generated.ts", "_generated.js", ".gen.go", ".gen.ts", ".gen.js", ".d.ts",
	} {
		if strings.HasSuffix(base, suffix) {
			return "generated source artifact"
		}
	}
	if strings.HasPrefix(base, "zz_generated.") {
		return "generated source artifact"
	}

	for _, suffix := range []string{
		"_test.go", ".test.ts", ".test.tsx", ".test.js", ".test.jsx",
		".spec.ts", ".spec.tsx", ".spec.js", ".spec.jsx",
		"_mock.go", ".mock.ts", ".mock.js",
	} {
		if strings.HasSuffix(base, suffix) {
			return "test or mock source file"
		}
	}
	if strings.HasPrefix(base, "mock_") && strings.HasSuffix(base, ".go") {
		return "mock source file"
	}
	return ""
}

func isTrivialAccessorSymbol(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	switch trimmed {
	case "String", "GoString", "Error", "TableName", "Reset", "ProtoMessage", "Descriptor":
		return true
	}
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"get", "set", "is", "has"} {
		if len(trimmed) > len(prefix) && strings.HasPrefix(lower, prefix) {
			next := trimmed[len(prefix)]
			if next >= 'A' && next <= 'Z' || next == '_' {
				return true
			}
		}
	}
	return false
}
