package generator

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// moduleCodeGraphMaxEntries 限制单个模块页底部 CodeGraph 未覆盖目录索引的最大行数，防止大目录膨胀。
	moduleCodeGraphMaxEntries = 10
	// moduleCodeGraphMaxSymbolsPerEntry 限制单行（子包或扁平文件）最多列出的核心导出入口数量。
	moduleCodeGraphMaxSymbolsPerEntry = 2
	// moduleCodeGraphMinSubdirsForSubpackageMode 模块下至少包含该数量的直属子目录时，按直属子包聚合展示。
	moduleCodeGraphMinSubdirsForSubpackageMode = 2
)

// moduleCodeGraphSymbol 描述未覆盖条目的单个导出入口及其相对位置。
type moduleCodeGraphSymbol struct {
	Name    string // 导出入口名称（如 KmcSignature、AuthAppMiddleware）
	RelPath string // 相对直属子包目录的文件路径（子包模式填充，扁平文件模式留空）
}

// moduleCodeGraphEntry 描述模块页底部 CodeGraph 未覆盖目录索引的单行条目。
type moduleCodeGraphEntry struct {
	Label         string                  // 展示标签：子包模式为 "connverify/"，扁平文件模式为 "authappmiddleware.go"
	IsSubpackage  bool                    // true 表示直属子包，false 表示扁平文件
	Symbols       []moduleCodeGraphSymbol // Top 1-2 核心导出入口（按重要度降序）
	Score         int                     // 综合重要度分（用于稳定排序）
	TotalInDegree int                     // 跨文件入度总和（次级排序键）
	ExportedCount int                     // 覆盖范围内有效导出符号总数（三级排序键）
	SignalToken   string                  // 反哺外层 SKILL.md 检索表关键词列的紧凑信号词
}

// moduleCodeGraphIndex 保存单个模块未被已学模式覆盖的确定性 CodeGraph 目录索引。
type moduleCodeGraphIndex struct {
	BySubpackage bool                   // true 表示按直属子包聚合展示，false 表示按扁平文件展示
	Entries      []moduleCodeGraphEntry // 排序并截断后的未覆盖条目
	OmittedCount int                    // 超出上限被省略的未覆盖条目数
}

type moduleCodeGraphMetrics struct {
	files          []string
	nodesByFile    map[string][]codegraph.Node
	inCallsByNode  map[string]int
	outCallsByNode map[string]int
	fileInDegree   map[string]int
}

type rankedExportedCandidate struct {
	name     string
	relPath  string
	filePath string
	line     int
	score    int
	inDegree int
}

// populateModuleCodeGraphIndexes 基于已有 opts.Navigation（.codegraph 索引）为每个业务模块补全
// 未被上方已学模式（business + 同目录非 business）覆盖的子包或扁平文件导出入口索引（零 LLM、多语言通用）。
func populateModuleCodeGraphIndexes(modules []businessModuleGroup, nav *codegraph.Index) {
	if len(modules) == 0 || nav == nil || (len(nav.Files) == 0 && len(nav.Nodes) == 0) {
		return
	}
	metrics := buildModuleCodeGraphMetrics(nav)
	if len(metrics.files) == 0 {
		return
	}

	// 采用最长模块目录前缀归属规则，避免父模块重复列出已被独立子模块页承载的子目录。
	ownedFiles := assignFilesToLongestModulePrefix(modules, metrics.files)
	for i := range modules {
		files := ownedFiles[i]
		if len(files) == 0 {
			continue
		}
		modules[i].UncoveredIndex = buildSingleModuleCodeGraphIndex(modules[i], files, metrics)
	}
}

func buildModuleCodeGraphMetrics(nav *codegraph.Index) moduleCodeGraphMetrics {
	m := moduleCodeGraphMetrics{
		nodesByFile:    make(map[string][]codegraph.Node),
		inCallsByNode:  make(map[string]int),
		outCallsByNode: make(map[string]int),
		fileInDegree:   make(map[string]int),
	}
	if nav == nil {
		return m
	}

	fileSet := make(map[string]bool, len(nav.Files))
	for _, f := range nav.Files {
		norm := pathx.CleanRelative(f.Path)
		if isEligibleModuleCodeGraphFile(norm) {
			fileSet[norm] = true
		}
	}

	nodeByID := make(map[string]codegraph.Node, len(nav.Nodes))
	for _, n := range nav.Nodes {
		norm := pathx.CleanRelative(n.Path)
		if n.ID != "" {
			nodeByID[n.ID] = n
		}
		if n.CrossFileInDegree > m.inCallsByNode[n.ID] {
			m.inCallsByNode[n.ID] = n.CrossFileInDegree
		}
		if !isEligibleModuleCodeGraphFile(norm) {
			continue
		}
		fileSet[norm] = true
		if isCodeGraphEntryKind(n.Kind) {
			m.nodesByFile[norm] = append(m.nodesByFile[norm], n)
		}
	}

	// 统计文件外部入度，并仅在依赖图存在时用真实跨文件/跨目录依赖过滤同名误连调用边。
	enforceDepFilter := nav.Dependencies != nil
	fileDeps := make(map[string]map[string]bool)
	dirDeps := make(map[string]map[string]bool)
	fileImporters := make(map[string]map[string]bool)
	recordImporter := func(dst, src string) {
		if dst == "" || src == "" || dst == src {
			return
		}
		if fileImporters[dst] == nil {
			fileImporters[dst] = make(map[string]bool)
		}
		fileImporters[dst][src] = true
	}

	for _, dep := range nav.Dependencies {
		src := pathx.CleanRelative(dep.Source)
		dst := pathx.CleanRelative(dep.Target)
		if src == "" || dst == "" || src == dst {
			continue
		}
		recordImporter(dst, src)
		if fileDeps[src] == nil {
			fileDeps[src] = make(map[string]bool)
		}
		fileDeps[src][dst] = true
		srcDir := filepath.ToSlash(filepath.Dir(src))
		dstDir := filepath.ToSlash(filepath.Dir(dst))
		if srcDir != dstDir {
			if dirDeps[srcDir] == nil {
				dirDeps[srcDir] = make(map[string]bool)
			}
			dirDeps[srcDir][dstDir] = true
		}
	}

	for _, call := range nav.Calls {
		src, srcOK := nodeByID[call.Source]
		dst, dstOK := nodeByID[call.Target]
		if !srcOK || !dstOK {
			continue
		}
		srcPath := pathx.CleanRelative(src.Path)
		dstPath := pathx.CleanRelative(dst.Path)
		if srcPath == "" || dstPath == "" || srcPath == dstPath {
			continue
		}
		if enforceDepFilter {
			srcDir := filepath.ToSlash(filepath.Dir(srcPath))
			dstDir := filepath.ToSlash(filepath.Dir(dstPath))
			if srcDir != dstDir && !fileDeps[srcPath][dstPath] && !dirDeps[srcDir][dstDir] {
				continue
			}
		}
		m.outCallsByNode[src.ID]++
		m.inCallsByNode[dst.ID]++
		recordImporter(dstPath, srcPath)
	}

	for dst, srcs := range fileImporters {
		m.fileInDegree[dst] = len(srcs)
	}

	m.files = make([]string, 0, len(fileSet))
	for f := range fileSet {
		m.files = append(m.files, f)
	}
	sort.Strings(m.files)
	return m
}

func assignFilesToLongestModulePrefix(modules []businessModuleGroup, files []string) [][]string {
	owned := make([][]string, len(modules))
	validPrefixes := make([]string, len(modules))
	for i, mod := range modules {
		p := pathx.CleanRelative(mod.SourcePath)
		if p == "" || p == "general" || p == "root" {
			continue
		}
		validPrefixes[i] = p + "/"
	}

	for _, f := range files {
		bestIdx := -1
		bestLen := -1
		for i, prefix := range validPrefixes {
			if prefix == "" || !strings.HasPrefix(f, prefix) {
				continue
			}
			if len(prefix) > bestLen {
				bestLen = len(prefix)
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			owned[bestIdx] = append(owned[bestIdx], f)
		}
	}
	return owned
}

func buildSingleModuleCodeGraphIndex(module businessModuleGroup, files []string, metrics moduleCodeGraphMetrics) moduleCodeGraphIndex {
	modPrefix := pathx.CleanRelative(module.SourcePath)
	if modPrefix == "" || len(files) == 0 {
		return moduleCodeGraphIndex{}
	}
	prefixSlash := modPrefix + "/"

	coveredFiles := collectModuleCoveredFiles(module)
	coveredSubdirs := make(map[string]bool)
	for covered := range coveredFiles {
		if !strings.HasPrefix(covered, prefixSlash) {
			continue
		}
		rel := strings.TrimPrefix(covered, prefixSlash)
		if slash := strings.IndexByte(rel, '/'); slash > 0 {
			coveredSubdirs[rel[:slash]] = true
		}
	}

	filesBySubdir := make(map[string][]string)
	var rootFiles []string
	for _, f := range files {
		rel := strings.TrimPrefix(f, prefixSlash)
		if rel == "" || rel == f {
			continue
		}
		if slash := strings.IndexByte(rel, '/'); slash > 0 {
			subdir := rel[:slash]
			filesBySubdir[subdir] = append(filesBySubdir[subdir], f)
		} else {
			rootFiles = append(rootFiles, f)
		}
	}

	bySubpackage := len(filesBySubdir) >= moduleCodeGraphMinSubdirsForSubpackageMode
	entries := make([]moduleCodeGraphEntry, 0)

	if bySubpackage {
		subdirs := make([]string, 0, len(filesBySubdir))
		for subdir := range filesBySubdir {
			subdirs = append(subdirs, subdir)
		}
		sort.Strings(subdirs)

		for _, subdir := range subdirs {
			if coveredSubdirs[subdir] {
				continue
			}
			entry, ok := buildSubpackageCodeGraphEntry(modPrefix, subdir, filesBySubdir[subdir], metrics)
			if ok {
				entries = append(entries, entry)
			}
		}
		for _, f := range rootFiles {
			if coveredFiles[f] {
				continue
			}
			rel := strings.TrimPrefix(f, prefixSlash)
			if entry, ok := buildFlatFileCodeGraphEntry(f, rel, metrics); ok {
				entries = append(entries, entry)
			}
		}
	} else {
		for _, f := range files {
			if coveredFiles[f] {
				continue
			}
			rel := strings.TrimPrefix(f, prefixSlash)
			if entry, ok := buildFlatFileCodeGraphEntry(f, rel, metrics); ok {
				entries = append(entries, entry)
			}
		}
	}

	if len(entries) == 0 {
		return moduleCodeGraphIndex{}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Score != entries[j].Score {
			return entries[i].Score > entries[j].Score
		}
		if entries[i].TotalInDegree != entries[j].TotalInDegree {
			return entries[i].TotalInDegree > entries[j].TotalInDegree
		}
		if entries[i].ExportedCount != entries[j].ExportedCount {
			return entries[i].ExportedCount > entries[j].ExportedCount
		}
		return entries[i].Label < entries[j].Label
	})

	omitted := 0
	if len(entries) > moduleCodeGraphMaxEntries {
		omitted = len(entries) - moduleCodeGraphMaxEntries
		entries = entries[:moduleCodeGraphMaxEntries]
	}
	// 当全部直属子包均已被覆盖、实际仅剩模块根目录未覆盖文件时，退回扁平文件视图避免误展示子包标题与省略文案。
	if bySubpackage {
		hasSubpackageEntry := false
		for _, entry := range entries {
			if entry.IsSubpackage {
				hasSubpackageEntry = true
				break
			}
		}
		bySubpackage = hasSubpackageEntry
	}
	return moduleCodeGraphIndex{
		BySubpackage: bySubpackage,
		Entries:      entries,
		OmittedCount: omitted,
	}
}

func collectModuleCoveredFiles(module businessModuleGroup) map[string]bool {
	covered := make(map[string]bool)
	addPattern := func(pat domain.Pattern) {
		for _, ev := range pat.EvidenceLocations {
			if p := pathx.CleanEvidenceLocationPath(ev.Path); p != "" {
				covered[p] = true
			}
		}
		if pat.BusinessMethod != nil {
			if p := pathx.CleanEvidenceLocationPath(pat.BusinessMethod.DisplayLocation()); p != "" {
				covered[p] = true
			}
		}
	}
	for _, item := range module.Items {
		addPattern(item.Pattern)
	}
	for _, rel := range module.RelatedPatterns {
		addPattern(rel.Pattern)
	}
	return covered
}

func buildSubpackageCodeGraphEntry(modPrefix, subdir string, files []string, metrics moduleCodeGraphMetrics) (moduleCodeGraphEntry, bool) {
	subPrefix := modPrefix + "/" + subdir + "/"
	candidates, exportedCount, totalIn, totalFileIn := collectExportedCandidates(files, subPrefix, metrics)
	selected := pickTopExportedSymbols(candidates, moduleCodeGraphMaxSymbolsPerEntry, true)
	if len(selected) == 0 {
		return moduleCodeGraphEntry{}, false
	}

	topScore := 0
	symbols := make([]moduleCodeGraphSymbol, 0, len(selected))
	for _, cand := range selected {
		topScore += cand.score
		symbols = append(symbols, moduleCodeGraphSymbol{
			Name:    cand.name,
			RelPath: cand.relPath,
		})
	}
	label := subdir + "/"
	return moduleCodeGraphEntry{
		Label:         label,
		IsSubpackage:  true,
		Symbols:       symbols,
		Score:         topScore + min(exportedCount, 12)*2 + min(totalFileIn, 10)*4,
		TotalInDegree: totalIn,
		ExportedCount: exportedCount,
		SignalToken:   label,
	}, true
}

func buildFlatFileCodeGraphEntry(filePath, relLabel string, metrics moduleCodeGraphMetrics) (moduleCodeGraphEntry, bool) {
	candidates, exportedCount, totalIn, totalFileIn := collectExportedCandidates([]string{filePath}, "", metrics)
	selected := pickTopExportedSymbols(candidates, moduleCodeGraphMaxSymbolsPerEntry, false)
	if len(selected) == 0 {
		return moduleCodeGraphEntry{}, false
	}

	topScore := 0
	symbols := make([]moduleCodeGraphSymbol, 0, len(selected))
	for _, cand := range selected {
		topScore += cand.score
		symbols = append(symbols, moduleCodeGraphSymbol{
			Name: cand.name,
		})
	}
	return moduleCodeGraphEntry{
		Label:         relLabel,
		IsSubpackage:  false,
		Symbols:       symbols,
		Score:         topScore + min(exportedCount, 12)*2 + min(totalFileIn, 10)*4,
		TotalInDegree: totalIn,
		ExportedCount: exportedCount,
		SignalToken:   symbols[0].Name,
	}, true
}

func collectExportedCandidates(files []string, relPrefix string, metrics moduleCodeGraphMetrics) (candidates []rankedExportedCandidate, exportedCount int, totalIn int, totalFileIn int) {
	for _, f := range files {
		nodes := metrics.nodesByFile[f]
		if len(nodes) == 0 {
			continue
		}
		fileIn := metrics.fileInDegree[f]
		totalFileIn += fileIn

		relPath := ""
		if relPrefix != "" {
			relPath = strings.TrimPrefix(f, relPrefix)
		}

		// 先识别同文件内已导出容器类型（struct/class/interface/trait/protocol/component），
		// 以便把同名方法、通用动词方法（如 Handle/Run/Execute）及同文件构造工厂函数
		// （含 PascalCase/camelCase 与 Python/Rust snake_case）的跨文件引用热度统一聚合回所属入口类型。
		typeIdxByLower := make(map[string]int)
		typeIdxByIdent := make(map[string]int)
		fileCandidates := make([]rankedExportedCandidate, 0, len(nodes))
		var standaloneMethods []codegraph.Node
		var factoryFunctions []codegraph.Node

		for _, n := range nodes {
			name := strings.TrimSpace(n.Name)
			if name == "" || n.DeclarationOnly {
				continue
			}
			if !n.Exported && n.Kind != "route" && n.Kind != "component" {
				continue
			}
			if isExcludedCodeGraphEntryNode(f, n, metrics.inCallsByNode[n.ID], fileIn) {
				continue
			}
			exportedCount++
			inDeg := max(n.CrossFileInDegree, metrics.inCallsByNode[n.ID])
			outDeg := metrics.outCallsByNode[n.ID]
			totalIn += inDeg

			if n.Kind == "method" {
				standaloneMethods = append(standaloneMethods, n)
				continue
			}
			if n.Kind == "function" && isLikelyFactoryFunctionName(name) {
				factoryFunctions = append(factoryFunctions, n)
				continue
			}

			isType := isCodeGraphContainerKind(n.Kind)
			lowPriorityAccessor := n.Kind == "function" && inDeg == 0 && isAccessorPrefixedName(name)
			score := scoreCodeGraphCandidate(n.Kind, inDeg, outDeg, fileIn, false, lowPriorityAccessor)

			lower := strings.ToLower(name)
			if existingIdx, dup := typeIdxByLower[lower]; dup && isType {
				if score > fileCandidates[existingIdx].score {
					fileCandidates[existingIdx].score = score
				}
				fileCandidates[existingIdx].inDegree += inDeg
				continue
			}
			idx := len(fileCandidates)
			fileCandidates = append(fileCandidates, rankedExportedCandidate{
				name:     name,
				relPath:  relPath,
				filePath: f,
				line:     n.Line,
				score:    score,
				inDegree: inDeg,
			})
			if isType {
				typeIdxByLower[lower] = idx
				if ident := canonicalFactoryIdent(name); ident != "" {
					if _, exists := typeIdxByIdent[ident]; !exists {
						typeIdxByIdent[ident] = idx
					}
				}
			}
		}

		// 若构造工厂函数（New<T>/create<T>/make<T>/new_<t>/create_<t>/make_<t>）对应的导出类型 <T> 位于同文件，
		// 将工厂调用热度折叠进 <T>；若 <T> 未导出或不在本文件，则保留该工厂函数为独立导出入口。
		for _, fn := range factoryFunctions {
			name := strings.TrimSpace(fn.Name)
			inDeg := max(fn.CrossFileInDegree, metrics.inCallsByNode[fn.ID])
			outDeg := metrics.outCallsByNode[fn.ID]
			if targetIdx, matched := matchFactoryTargetTypeIndex(name, typeIdxByIdent); matched {
				fileCandidates[targetIdx].inDegree += inDeg
				fileCandidates[targetIdx].score += inDeg*10 + min(outDeg, 10)*2
				continue
			}
			fileCandidates = append(fileCandidates, rankedExportedCandidate{
				name:     name,
				relPath:  relPath,
				filePath: f,
				line:     fn.Line,
				score:    scoreCodeGraphCandidate(fn.Kind, inDeg, outDeg, fileIn, true, false),
				inDegree: inDeg,
			})
		}

		for _, m := range standaloneMethods {
			name := strings.TrimSpace(m.Name)
			inDeg := max(m.CrossFileInDegree, metrics.inCallsByNode[m.ID])
			outDeg := metrics.outCallsByNode[m.ID]
			parent := strings.TrimSpace(m.Parent)
			if m.ParentKind == "file" {
				parent = ""
			}

			// 先完成方法向同文件已导出父类型的热度折叠（含 Get*/Set*/Is*/Has* 与 Handle 等业务方法），
			// 再仅对未折叠的裸方法过滤纯样板方法（String/Error/toString/hashCode/equals/__str__/__repr__）。
			if parent != "" {
				if parentIdx, ok := typeIdxByLower[strings.ToLower(parent)]; ok {
					fileCandidates[parentIdx].inDegree += inDeg
					fileCandidates[parentIdx].score += inDeg*10 + min(outDeg, 10)*2
					continue
				}
			}

			if isBoilerplateMethodName(name) {
				continue
			}
			displayName := name
			if isGenericEntryMethodName(name) {
				if parent == "" {
					continue
				}
				displayName = parent + "." + name
			}
			lowPriorityAccessor := inDeg == 0 && isAccessorPrefixedName(name)
			fileCandidates = append(fileCandidates, rankedExportedCandidate{
				name:     displayName,
				relPath:  relPath,
				filePath: f,
				line:     m.Line,
				score:    scoreCodeGraphCandidate(m.Kind, inDeg, outDeg, fileIn, false, lowPriorityAccessor),
				inDegree: inDeg,
			})
		}

		candidates = append(candidates, fileCandidates...)
	}
	return candidates, exportedCount, totalIn, totalFileIn
}

func pickTopExportedSymbols(candidates []rankedExportedCandidate, limit int, preferDistinctFiles bool) []rankedExportedCandidate {
	if len(candidates) == 0 || limit <= 0 {
		return nil
	}
	// 严格全序比较（score DESC -> inDegree DESC -> filePath ASC -> line ASC -> name ASC），杜绝非传递比较环。
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		if candidates[i].inDegree != candidates[j].inDegree {
			return candidates[i].inDegree > candidates[j].inDegree
		}
		if candidates[i].filePath != candidates[j].filePath {
			return candidates[i].filePath < candidates[j].filePath
		}
		if candidates[i].line != candidates[j].line {
			return candidates[i].line < candidates[j].line
		}
		return candidates[i].name < candidates[j].name
	})

	selected := make([]rankedExportedCandidate, 0, limit)
	seenNames := make(map[string]bool, limit)
	seenFiles := make(map[string]bool, limit)

	tryAdd := func(cand rankedExportedCandidate, requireNewFile bool) bool {
		lower := strings.ToLower(cand.name)
		if seenNames[lower] {
			return false
		}
		if requireNewFile && seenFiles[cand.filePath] {
			return false
		}
		for _, prev := range selected {
			if cand.filePath == prev.filePath && isFactoryOfType(cand.name, prev.name) {
				return false
			}
			if cand.filePath == prev.filePath && isFactoryOfType(prev.name, cand.name) {
				return false
			}
		}
		seenNames[lower] = true
		seenFiles[cand.filePath] = true
		selected = append(selected, cand)
		return true
	}

	// 多文件子包优先从不同文件挑选核心入口，提升单行索引的信息覆盖面。
	if preferDistinctFiles {
		for _, cand := range candidates {
			if len(selected) >= limit {
				return selected
			}
			tryAdd(cand, true)
		}
	}
	for _, cand := range candidates {
		if len(selected) >= limit {
			break
		}
		tryAdd(cand, false)
	}
	return selected
}

func scoreCodeGraphCandidate(kind string, inDeg, outDeg, fileIn int, isFactory, lowPriorityAccessor bool) int {
	kindWeight := 4
	switch kind {
	case "route", "component":
		kindWeight = 12
	case "struct", "class", "interface", "trait", "protocol":
		kindWeight = 10
	case "function":
		switch {
		case lowPriorityAccessor:
			kindWeight = 3
		case isFactory:
			kindWeight = 6
		default:
			kindWeight = 9
		}
	case "method":
		if lowPriorityAccessor {
			kindWeight = 2
		} else {
			kindWeight = 5
		}
	}
	return inDeg*10 + min(outDeg, 10)*2 + min(fileIn, 8)*3 + kindWeight
}

func isExcludedCodeGraphEntryNode(path string, n codegraph.Node, graphIn, fileIn int) bool {
	if n.Kind == "route" || n.Kind == "component" {
		return false
	}
	sym := sourcecode.Symbol{
		Name:                     n.Name,
		Kind:                     n.Kind,
		Line:                     n.Line,
		Signature:                n.Signature,
		Exported:                 n.Exported,
		TopLevelSelfInvoked:      n.TopLevelSelfInvoked,
		CrossFileInDegree:        max(n.CrossFileInDegree, graphIn),
		FileHasExternalImporters: fileIn > 0,
	}
	return sourcecode.IsProcessEntrypointSymbol(path, sym) || sourcecode.IsStandaloneScriptEntrypointSymbol(path, sym)
}

func isEligibleModuleCodeGraphFile(path string) bool {
	if path == "" || path == "." || path == ".." || strings.HasPrefix(path, "../") {
		return false
	}
	if sourcecode.DeterministicExcludeReason(path) != "" || sourcecode.IsContractOrGeneratedEvidencePath(path) {
		return false
	}
	if sourcecode.IsDocument(path) || sourcecode.IsProcedureSource(path) || sourcecode.IsDeclarativeContractOrTemplate(path) {
		return false
	}
	return true
}

func isCodeGraphEntryKind(kind string) bool {
	switch kind {
	case "function", "method", "route", "component", "struct", "interface", "class", "type_alias", "enum", "trait", "protocol":
		return true
	default:
		return false
	}
}

func isCodeGraphContainerKind(kind string) bool {
	switch kind {
	case "struct", "interface", "class", "trait", "protocol", "component":
		return true
	default:
		return false
	}
}

func isLikelyFactoryFunctionName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	for _, prefix := range []string{"new", "create", "make"} {
		if len(name) > len(prefix) && strings.HasPrefix(lower, prefix) {
			next := name[len(prefix)]
			if (next >= 'A' && next <= 'Z') || next == '_' {
				return true
			}
		}
	}
	return false
}

// canonicalFactoryIdent 将符号名归一化为去下划线小写键，使 snake_case 工厂函数
// （如 Python create_rate_guard、Rust new_key_store）可准确折叠回 PascalCase 类型（RateGuard、KeyStore）。
func canonicalFactoryIdent(raw string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(raw)), "_", "")
}

func matchFactoryTargetTypeIndex(fnName string, typeIdxByIdent map[string]int) (int, bool) {
	fn := strings.ToLower(strings.TrimSpace(fnName))
	if fn == "" || len(typeIdxByIdent) == 0 {
		return 0, false
	}
	for _, prefix := range []string{"new_", "create_", "make_", "new", "create", "make"} {
		if strings.HasPrefix(fn, prefix) {
			target := canonicalFactoryIdent(strings.TrimPrefix(fn, prefix))
			if target != "" {
				if idx, ok := typeIdxByIdent[target]; ok {
					return idx, true
				}
			}
		}
	}
	return 0, false
}

func isFactoryOfType(fnName, typeName string) bool {
	fn := strings.ToLower(strings.TrimSpace(fnName))
	ty := canonicalFactoryIdent(typeName)
	if fn == "" || ty == "" || canonicalFactoryIdent(fn) == ty {
		return false
	}
	for _, prefix := range []string{"new_", "create_", "make_", "new", "create", "make"} {
		if strings.HasPrefix(fn, prefix) && canonicalFactoryIdent(strings.TrimPrefix(fn, prefix)) == ty {
			return true
		}
	}
	return false
}

func isGenericEntryMethodName(name string) bool {
	return genericModuleSignalSymbols[strings.ToLower(strings.TrimSpace(name))]
}

func isBoilerplateMethodName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return true
	}
	switch trimmed {
	case "String", "GoString", "Error", "TableName", "Reset", "ProtoMessage", "Descriptor",
		"toString", "hashCode", "equals", "__str__", "__repr__":
		return true
	}
	return false
}

func isAccessorPrefixedName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{"get", "set", "is", "has"} {
		if len(trimmed) > len(prefix) && strings.HasPrefix(lower, prefix) {
			next := trimmed[len(prefix)]
			if (next >= 'A' && next <= 'Z') || next == '_' {
				return true
			}
		}
	}
	return false
}
