package learncurrent

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	// modulePackMaxBytes 控制单个模块结构包的硬上限（适度放宽至 14 KB 以容纳类型字段声明、Top-K 核心入口全函数控制流与调用骨架摘要及契约大纲）。
	modulePackMaxBytes = 14 * 1024
	// modulePackReservedGraphBytes 为跨模块调用与依赖关系预留字节预算。
	modulePackReservedGraphBytes = 1800
	// modulePackReadPrefixLimit 流式读取超大源码文件提取头注释、声明与入口摘要时的最大内存读取量。
	modulePackReadPrefixLimit = 512 * 1024
	// modulePackMaxRepresentativeFiles 每个模块展示的代表性文件基础上限。
	modulePackMaxRepresentativeFiles = 24
	// modulePackMaxRepresentativeFilesCap 超大模块自适应放宽后的代表性文件硬上限。
	modulePackMaxRepresentativeFilesCap = 32
	// modulePackMaxDetailedFiles 每个模块提取详细符号签名与注释的文件基础上限。
	modulePackMaxDetailedFiles = 18
	// modulePackMaxDetailedFilesCap 超大模块自适应放宽后的详细符号文件硬上限。
	modulePackMaxDetailedFilesCap = 24
	// modulePackMaxSymbolsPerFile 单个文件最多提取的关键导出符号数。
	modulePackMaxSymbolsPerFile = 16
	// modulePackMaxDocCommentLines 单个符号最多提取的文档注释行数。
	modulePackMaxDocCommentLines = 3
	// modulePackMaxCrossModuleEdges 每个方向（出/入）最多展示的跨模块调用目标数。
	modulePackMaxCrossModuleEdges = 10
	// modulePackMaxTypeMemberLines 单个 struct/interface 类型最多保留的成员字段或方法签名行数。
	modulePackMaxTypeMemberLines = 12
	// modulePackTopEntryBodyCount 每个模块附带全函数控制流与调用骨架摘要的核心入口上限。
	modulePackTopEntryBodyCount = 5
	// modulePackMaxEntryBodyScanLines 单个核心入口函数体全量扫描的最大行数保护阈值（超长函数自动采用头尾分段扫描）。
	modulePackMaxEntryBodyScanLines = 1200
	// modulePackMaxEntryBodyDigestLines 单个核心入口最多保留的高信噪比控制流与调用骨架行数。
	modulePackMaxEntryBodyDigestLines = 36
	// modulePackMaxEntryBodyBytes 单个核心入口骨架摘要的最大字节预算，防止单函数挤爆模块包。
	modulePackMaxEntryBodyBytes = 3800
)

// moduleStructuralPack 是纯本地从 CodeGraph 与源码头提取的精炼模块结构包（无函数体全文）。
type moduleStructuralPack struct {
	Module           candidateModule
	Summary          string
	SourceHashes     map[string]string
	SourceRanges     map[string][]agent.SourceRange
	Symbols          map[string][]agent.SupplementSymbol
	CrossModuleCalls []string
	ExistingPatterns []domain.Pattern
	Focus            domain.EvidenceFocus
}

// moduleGraphIndex 预构建一次全仓 CodeGraph 的节点、文件调用与文件依赖索引，
// 供模块循环只读复用，消除 O(M × (N + C + D)) 的全仓图重复遍历。
type moduleGraphIndex struct {
	fileToModule   map[string]string
	nodesByFile    map[string][]codegraph.Node
	callsByFile    map[string][]resolvedModuleCall
	depsByFile     map[string][]resolvedModuleDep
	inCallsByNode  map[string]int
	outCallsByNode map[string]int
	reach          *repoGraphReachability
}

type resolvedModuleCall struct {
	seq      int
	srcPath  string
	dstPath  string
	srcName  string
	dstName  string
	srcLabel string
	dstLabel string
}

type resolvedModuleDep struct {
	seq     int
	srcPath string
	dstPath string
}

func newModuleGraphIndex(index *codegraph.Index, fileToModule map[string]string) *moduleGraphIndex {
	g := &moduleGraphIndex{
		fileToModule:   fileToModule,
		nodesByFile:    make(map[string][]codegraph.Node),
		callsByFile:    make(map[string][]resolvedModuleCall),
		depsByFile:     make(map[string][]resolvedModuleDep),
		inCallsByNode:  make(map[string]int),
		outCallsByNode: make(map[string]int),
		reach:          computeRepoGraphReachability(index),
	}
	if index == nil {
		return g
	}
	nodeByID := make(map[string]codegraph.Node, len(index.Nodes))
	for _, node := range index.Nodes {
		nodeByID[node.ID] = node
		p := normalizeModuleRelPath(node.Path)
		if p != "" && isMeaningfulCodeGraphKind(node.Kind) {
			g.nodesByFile[p] = append(g.nodesByFile[p], node)
		}
		if node.CrossFileInDegree > g.inCallsByNode[node.ID] {
			g.inCallsByNode[node.ID] = node.CrossFileInDegree
		}
	}

	enforceDepFilter := index.Dependencies != nil
	fileDeps, dirDeps := buildVerifiedDependencySets(index.Dependencies)
	for seq, dep := range index.Dependencies {
		srcPath := normalizeModuleRelPath(dep.Source)
		dstPath := normalizeModuleRelPath(dep.Target)
		if srcPath == "" || dstPath == "" || srcPath == dstPath {
			continue
		}
		item := resolvedModuleDep{
			seq:     seq,
			srcPath: srcPath,
			dstPath: dstPath,
		}
		g.depsByFile[srcPath] = append(g.depsByFile[srcPath], item)
		g.depsByFile[dstPath] = append(g.depsByFile[dstPath], item)
	}

	for seq, call := range index.Calls {
		src, srcOK := nodeByID[call.Source]
		dst, dstOK := nodeByID[call.Target]
		if !srcOK || !dstOK {
			continue
		}
		srcPath := normalizeModuleRelPath(src.Path)
		dstPath := normalizeModuleRelPath(dst.Path)
		if srcPath == "" || dstPath == "" || srcPath == dstPath {
			continue
		}
		// 强制用真实 import 依赖图过滤跨目录符号调用，剔除 tree-sitter 同名方法撞名误连假边。
		if enforceDepFilter && !isDependencyBackedCall(srcPath, dstPath, fileDeps, dirDeps) {
			continue
		}
		g.outCallsByNode[src.ID]++
		g.inCallsByNode[dst.ID]++
		item := resolvedModuleCall{
			seq:      seq,
			srcPath:  srcPath,
			dstPath:  dstPath,
			srcName:  src.Name,
			dstName:  dst.Name,
			srcLabel: formatQualifiedCallEndpoint(src, srcPath),
			dstLabel: formatQualifiedCallEndpoint(dst, dstPath),
		}
		g.callsByFile[srcPath] = append(g.callsByFile[srcPath], item)
		g.callsByFile[dstPath] = append(g.callsByFile[dstPath], item)
	}
	return g
}

func formatQualifiedCallEndpoint(node codegraph.Node, relPath string) string {
	name := strings.TrimSpace(node.Name)
	if name == "" {
		return relPath
	}
	parent := strings.TrimSpace(node.Parent)
	if node.ParentKind == "file" || parent == name {
		parent = ""
	}
	pkg := ""
	dir := filepath.ToSlash(filepath.Dir(relPath))
	if dir != "" && dir != "." && dir != "/" {
		pkg = filepath.Base(dir)
	}
	switch {
	case parent != "" && pkg != "" && !strings.EqualFold(pkg, parent):
		return pkg + "." + parent + "." + name
	case parent != "":
		return parent + "." + name
	case pkg != "" && !strings.EqualFold(pkg, name):
		return pkg + "." + name
	default:
		return name
	}
}

// buildModuleStructuralPack 为单个模块提取 2~6 KB 级精炼结构摘要包：
// 包含模块路径与代表文件、文件/类型级文档注释、导出类型/接口/函数完整签名、入口/路由特征、
// 跨模块出/入调用关系与增量签名变更摘要；绝不塞入函数体源码。
func buildModuleStructuralPack(
	root string,
	index *codegraph.Index,
	mod candidateModule,
	fileToModule map[string]string,
	patterns []domain.Pattern,
	sigDiff *codegraph.SignatureDiff,
) (*moduleStructuralPack, error) {
	return buildModuleStructuralPackWithGraph(root, newModuleGraphIndex(index, fileToModule), mod, patterns, sigDiff)
}

func buildModuleStructuralPackWithGraph(
	root string,
	graphIdx *moduleGraphIndex,
	mod candidateModule,
	patterns []domain.Pattern,
	sigDiff *codegraph.SignatureDiff,
) (*moduleStructuralPack, error) {
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if graphIdx == nil {
		graphIdx = newModuleGraphIndex(nil, nil)
	}
	fileToModule := graphIdx.fileToModule

	modFileSet := make(map[string]bool, len(mod.Files))
	for _, f := range mod.Files {
		modFileSet[f] = true
	}

	// 1. 收集模块关联的既有语义模式。
	relatedPatterns := selectModuleExistingPatterns(mod, modFileSet, patterns)
	existingFileSet := make(map[string]bool)
	for _, p := range relatedPatterns {
		for _, ev := range p.EvidenceLocations {
			if norm := normalizeModuleRelPath(ev.Path); norm != "" {
				existingFileSet[norm] = true
			}
		}
	}

	// 2. 直接读取预构建的模块内文件符号、跨模块调用与文件级依赖。
	nodesByFile := graphIdx.nodesByFile

	crossCallsByFile := make(map[string]int)
	outgoingEdges := make(map[string][]string)
	incomingEdges := make(map[string][]string)
	outgoingCounts := make(map[string]int)
	incomingCounts := make(map[string]int)

	var moduleCallEdges []resolvedModuleCall
	for _, f := range mod.Files {
		for _, call := range graphIdx.callsByFile[f] {
			if modFileSet[call.srcPath] != modFileSet[call.dstPath] {
				moduleCallEdges = append(moduleCallEdges, call)
			}
		}
	}
	sort.Slice(moduleCallEdges, func(i, j int) bool { return moduleCallEdges[i].seq < moduleCallEdges[j].seq })
	for _, call := range moduleCallEdges {
		srcPath := call.srcPath
		dstPath := call.dstPath
		srcMod := fileToModule[srcPath]
		dstMod := fileToModule[dstPath]

		if modFileSet[srcPath] && !modFileSet[dstPath] {
			crossCallsByFile[srcPath]++
			targetMod := dstMod
			if targetMod == "" {
				targetMod = filepath.ToSlash(filepath.Dir(dstPath))
			}
			outgoingCounts[targetMod]++
			edge := call.srcLabel + " -> " + call.dstLabel
			if len(outgoingEdges[targetMod]) < 4 && !containsString(outgoingEdges[targetMod], edge) {
				outgoingEdges[targetMod] = append(outgoingEdges[targetMod], edge)
			}
		}
		if modFileSet[dstPath] && !modFileSet[srcPath] {
			crossCallsByFile[dstPath]++
			sourceMod := srcMod
			if sourceMod == "" {
				sourceMod = filepath.ToSlash(filepath.Dir(srcPath))
			}
			incomingCounts[sourceMod]++
			edge := call.srcLabel + " -> " + call.dstLabel
			if len(incomingEdges[sourceMod]) < 4 && !containsString(incomingEdges[sourceMod], edge) {
				incomingEdges[sourceMod] = append(incomingEdges[sourceMod], edge)
			}
		}
	}

	// 依赖边补充（跨模块文件级 imports）。
	outDepCounts := make(map[string]int)
	inDepCounts := make(map[string]int)
	for _, f := range mod.Files {
		for _, dep := range graphIdx.depsByFile[f] {
			if modFileSet[dep.srcPath] && !modFileSet[dep.dstPath] {
				targetMod := fileToModule[dep.dstPath]
				if targetMod == "" {
					targetMod = filepath.ToSlash(filepath.Dir(dep.dstPath))
				}
				outDepCounts[targetMod]++
			}
			if modFileSet[dep.dstPath] && !modFileSet[dep.srcPath] {
				sourceMod := fileToModule[dep.srcPath]
				if sourceMod == "" {
					sourceMod = filepath.ToSlash(filepath.Dir(dep.srcPath))
				}
				inDepCounts[sourceMod]++
			}
		}
	}

	// 3. 按「入口可达性与入度 + 文件行数与符号密度 + 路由/组件 + 跨模块调用 + 既有模式/增量变更」对模块内文件排序，
	// 确保核心大文件与高密度入口必进前排，同时降权 0 入度且入口不可达的孤立文件。
	hasImplFiles := false
	for _, f := range mod.Files {
		if sourcecode.IsImplementationSourcePath(f) && !sourcecode.IsDemoOrPlaceholderPath(f) {
			hasImplFiles = true
			break
		}
	}

	rankedFiles := append([]string(nil), mod.Files...)
	fileScores := make(map[string]int, len(rankedFiles))
	for _, f := range rankedFiles {
		score := min(crossCallsByFile[f], 12) * 3
		hasRouteOrComponent := false
		isOpenAPISpec := sourcecode.IsOpenAPIOrSwaggerSpecPath(f)
		exportedCallableScore := 0
		exportedTypeScore := 0
		unexportedCallableScore := 0
		meaningfulCount := len(nodesByFile[f])
		for _, node := range nodesByFile[f] {
			switch {
			case node.Kind == "route":
				if hasImplFiles && isOpenAPISpec {
					// 当同模块已有真实业务实现源码时，阻止 OpenAPI/Swagger 契约因路由数暴涨挤掉实现源码（契约由 idl-contracts.md 承载）。
					continue
				}
				score += 20
				hasRouteOrComponent = true
			case node.Kind == "component":
				score += 12
				hasRouteOrComponent = true
			case node.Exported && isCallableCodeGraphKind(node.Kind) && !isTrivialAccessorSymbol(node.Name):
				exportedCallableScore += 4
			case node.Exported && isTypeCodeGraphKind(node.Kind):
				exportedTypeScore += 3
			case isCallableCodeGraphKind(node.Kind) && !isTrivialAccessorSymbol(node.Name):
				unexportedCallableScore += 1
			}
		}
		score += min(exportedCallableScore, 40) + min(exportedTypeScore, 24) + min(unexportedCallableScore, 10)
		// 符号密度与文件行数加权，保证同模块内核心大文件稳定排在细碎薄文件之前。
		score += min(meaningfulCount, 20) * 2
		lineCount := countModuleFileLines(canonicalRoot, f, nodesByFile[f])
		score += min(lineCount/25, 24)

		isDecl := sourcecode.IsDeclarativeContractOrTemplate(f)
		if isDecl && !(hasImplFiles && isOpenAPISpec) {
			score += 8
		}
		if hasImplFiles && isOpenAPISpec {
			score = min(score, 4)
		}
		if existingFileSet[f] {
			score += 15
		}
		if sigDiff != nil && sigDiff.HasBaseline && sigDiff.HasStructuralChange(f) {
			score += 15
		}
		if graphIdx.reach != nil {
			if graphIdx.reach.entryReachable[f] {
				score += 28
				if graphIdx.reach.entryDistance[f] <= 2 {
					score += 12
				}
			}
			score += min(graphIdx.reach.fileInDegree[f], 12) * 6
			score += min(graphIdx.reach.maxNodeInDegree[f], 10) * 4
			if graphIdx.reach.connectedDirs >= 2 &&
				!graphIdx.reach.entryReachable[f] &&
				graphIdx.reach.fileInDegree[f] == 0 &&
				!isDecl && !existingFileSet[f] && !hasRouteOrComponent {
				score = max(0, score-15)
			}
		}
		fileScores[f] = score
	}
	sort.Slice(rankedFiles, func(i, j int) bool {
		if fileScores[rankedFiles[i]] != fileScores[rankedFiles[j]] {
			return fileScores[rankedFiles[i]] > fileScores[rankedFiles[j]]
		}
		return rankedFiles[i] < rankedFiles[j]
	})
	rankedFiles = interleaveTiedSubdirFiles(rankedFiles, fileScores)

	// 4. 读取代表性文件元数据（校验路径归属项目根、计算 SHA-256 与总行数、仅提取头部与声明行）。
	hashes := make(map[string]string)
	ranges := make(map[string][]agent.SourceRange)
	verifiedSymbols := make(map[string][]agent.SupplementSymbol)
	repCap := adaptiveRepresentativeFileLimit(len(rankedFiles))
	detailCap := adaptiveDetailedFileLimit(len(rankedFiles))
	rankedFiles = rebalanceMultiSubpackageRanking(mod.Path, rankedFiles, fileScores, detailCap)
	entryPaths := make([]string, 0, min(len(rankedFiles), repCap))

	type inspectedFile = inspectedModuleFile
	inspected := make([]inspectedFile, 0, min(len(rankedFiles), repCap))

	repLimit := min(len(rankedFiles), repCap)
	// 确保所有含既有模式或发生签名变更的文件都被纳入代表文件集合（避免漏掉增量锚点）。
	selectedSet := make(map[string]bool, repLimit+len(existingFileSet))
	orderedInspect := make([]string, 0, repLimit+len(existingFileSet))
	for i := 0; i < repLimit; i++ {
		f := rankedFiles[i]
		selectedSet[f] = true
		orderedInspect = append(orderedInspect, f)
	}
	for _, f := range rankedFiles[repLimit:] {
		if existingFileSet[f] || (sigDiff != nil && sigDiff.HasBaseline && sigDiff.HasStructuralChange(f)) {
			if !selectedSet[f] {
				selectedSet[f] = true
				orderedInspect = append(orderedInspect, f)
			}
		}
	}

	for _, relPath := range orderedInspect {
		fileHash, totalLines, prefixBytes, err := readModuleFileHead(canonicalRoot, relPath)
		if err != nil {
			return nil, err
		}
		if totalLines < 1 {
			totalLines = 1
		}
		hashes[relPath] = fileHash
		ranges[relPath] = []agent.SourceRange{{Start: 1, End: totalLines}}
		entryPaths = append(entryPaths, relPath)

		lines := strings.Split(strings.ReplaceAll(string(prefixBytes), "\r\n", "\n"), "\n")
		headerDoc, pkgLine := extractFileHeaderSummary(lines)
		inspected = append(inspected, inspectedFile{
			path:       relPath,
			headerDoc:  headerDoc,
			pkgLine:    pkgLine,
			lines:      lines,
			totalLines: totalLines,
		})
	}

	// 5. 渲染精炼模块结构包 Markdown（严格控制在 modulePackMaxBytes 内）。
	var out strings.Builder
	fmt.Fprintf(&out, "## Module `%s` (focus_id: `%s`)\n", mod.Path, mod.ID)
	fmt.Fprintf(&out, "- Files: %d | Exported symbols: %d | Routes: %d\n", len(mod.Files), mod.ExportedCount, mod.RouteCount)
	if len(mod.Subpackages) > 0 {
		shown := mod.Subpackages
		suffix := ""
		if len(shown) > 12 {
			suffix = fmt.Sprintf(" (+%d more)", len(shown)-12)
			shown = shown[:12]
		}
		fmt.Fprintf(&out, "- Subdirectories: %s%s\n", strings.Join(shown, ", "), suffix)
	}

	// 增量签名变更提示（如有基线）。
	if sigDiff != nil && sigDiff.HasBaseline {
		var deltaLines []string
		for _, f := range mod.Files {
			fd, ok := sigDiff.FileDiff(f)
			if !ok || !fd.StructurallyChanged {
				continue
			}
			var parts []string
			if fd.FileAdded {
				parts = append(parts, "added")
			}
			if len(fd.AddedSymbols) > 0 {
				parts = append(parts, "+["+strings.Join(limitStrings(fd.AddedSymbols, 5), ", ")+"]")
			}
			if len(fd.ModifiedSymbols) > 0 {
				parts = append(parts, "~["+strings.Join(limitStrings(fd.ModifiedSymbols, 5), ", ")+"]")
			}
			if len(fd.RemovedSymbols) > 0 {
				parts = append(parts, "-["+strings.Join(limitStrings(fd.RemovedSymbols, 5), ", ")+"]")
			}
			if len(parts) > 0 {
				deltaLines = append(deltaLines, fmt.Sprintf("- `%s`: %s", f, strings.Join(parts, " ")))
			}
			if len(deltaLines) >= 8 {
				break
			}
		}
		if len(deltaLines) > 0 {
			out.WriteString("\n### Structural Signature Changes\n")
			for _, line := range deltaLines {
				out.WriteString(line)
				out.WriteByte('\n')
			}
		}
	}

	// 代表文件清单。
	out.WriteString("\n### Representative Files\n")
	for _, info := range inspected {
		if info.headerDoc != "" {
			fmt.Fprintf(&out, "- `%s` (%dL): %s\n", info.path, info.totalLines, info.headerDoc)
		} else {
			fmt.Fprintf(&out, "- `%s` (%dL)\n", info.path, info.totalLines)
		}
	}

	// 导出类型/接口/路由/组件/函数签名、类型字段声明、Top-K 核心入口全函数控制流与调用骨架摘要及契约大纲。
	bodyBudget := modulePackMaxBytes - modulePackReservedGraphBytes
	topEntryIDs := selectTopModuleEntryNodeIDs(inspected, nodesByFile, graphIdx, detailCap, modulePackTopEntryBodyCount)
	perEntryByteCap := modulePackMaxEntryBodyBytes
	if len(topEntryIDs) > 1 {
		fairShare := (bodyBudget * 2 / 3) / len(topEntryIDs)
		if fairShare < perEntryByteCap {
			perEntryByteCap = max(1400, fairShare)
		}
	}
	out.WriteString("\n### Key Exported Types, Entries & Signatures\n")
	detailedCount := 0
	for _, info := range inspected {
		if detailedCount >= detailCap || out.Len() >= bodyBudget {
			break
		}
		fileNodes := selectKeyModuleNodesForFile(info.path, nodesByFile[info.path], modulePackMaxSymbolsPerFile)
		if len(fileNodes) == 0 {
			// 若 Go 文件原本存在 AST 节点但全部被导出性/进程入口门控过滤（如仅含 func main() 的 main.go），
			// 不再通过文本兜底把 func main() 重新漏回 module_pack。
			if strings.EqualFold(filepath.Ext(info.path), ".go") && len(nodesByFile[info.path]) > 0 {
				continue
			}
			// 无 CodeGraph AST 节点时（如 .proto/.api/.graphql/.sql/.tpl/.tmpl 或显式 --focus 单文件），提取结构化声明或模板大纲。
			decls := extractDeclarativeOrFallbackOutline(info.path, info.lines)
			if len(decls) == 0 {
				continue
			}
			fmt.Fprintf(&out, "\n#### `%s`\n", info.path)
			for _, decl := range decls {
				if out.Len() >= bodyBudget {
					break
				}
				out.WriteString(decl)
				out.WriteByte('\n')
			}
			detailedCount++
			continue
		}

		detailedCount++
		if info.pkgLine != "" {
			fmt.Fprintf(&out, "\n#### `%s` (%s)\n", info.path, info.pkgLine)
		} else {
			fmt.Fprintf(&out, "\n#### `%s`\n", info.path)
		}
		for _, node := range fileNodes {
			if out.Len() >= bodyBudget {
				out.WriteString("- ... (truncated to module summary budget)\n")
				break
			}
			fullSig := extractNodeDeclarationSignature(info.lines, node)
			doc := extractNodeDocSummary(info.lines, node.Line)
			kindLabel := canonicalPromptSymbolKind(node.Kind)
			routeTag := ""
			if node.Kind == "route" {
				routeTag = " (route)"
			} else if node.Kind == "component" {
				routeTag = " (component)"
			}
			if node.Line > 0 {
				if doc != "" {
					fmt.Fprintf(&out, "- L%d [%s]%s `%s`: `%s` — %s\n", node.Line, kindLabel, routeTag, node.Name, fullSig, doc)
				} else {
					fmt.Fprintf(&out, "- L%d [%s]%s `%s`: `%s`\n", node.Line, kindLabel, routeTag, node.Name, fullSig)
				}
			} else {
				fmt.Fprintf(&out, "- [%s]%s `%s`: `%s`\n", kindLabel, routeTag, node.Name, fullSig)
			}
			if shouldExtractTypeMemberOutline(node.Kind) && out.Len() < bodyBudget {
				for _, memberLine := range extractTypeMemberOutline(info.lines, node, modulePackMaxTypeMemberLines) {
					if out.Len()+len(memberLine)+12 >= bodyBudget {
						break
					}
					fmt.Fprintf(&out, "  - `%s`\n", memberLine)
				}
			}
			if topEntryIDs[node.ID] && out.Len() < bodyBudget {
				writtenEntryBytes := 0
				for _, stmt := range extractEntryBodySkeleton(info.path, info.lines, node, modulePackMaxEntryBodyScanLines, modulePackMaxEntryBodyDigestLines) {
					lineBytes := len(stmt) + 8
					if out.Len()+lineBytes >= bodyBudget || writtenEntryBytes+lineBytes > perEntryByteCap {
						break
					}
					fmt.Fprintf(&out, "  - %s\n", stmt)
					writtenEntryBytes += lineBytes
				}
			}
			fileExtIn := 0
			if graphIdx.reach != nil {
				fileExtIn = graphIdx.reach.fileInDegree[info.path]
			}
			if isEligibleBusinessMethodNode(info.path, node, fullSig, graphIdx.inCallsByNode[node.ID], fileExtIn) {
				verifiedSymbols[info.path] = append(verifiedSymbols[info.path], agent.SupplementSymbol{
					Name:      node.Name,
					Line:      node.Line,
					Signature: fullSig,
				})
			}
		}
	}

	// 跨模块出/入调用与依赖关系。
	crossCalls := formatCrossModuleCalls(mod.Path, outgoingCounts, outgoingEdges, incomingCounts, incomingEdges)
	crossDeps := formatCrossModuleDeps(outDepCounts, inDepCounts)
	if len(crossCalls) > 0 || len(crossDeps) > 0 {
		out.WriteString("\n### Cross-Module Calls & Dependencies\n")
		for _, line := range crossCalls {
			if out.Len() >= modulePackMaxBytes-128 {
				break
			}
			out.WriteString("- ")
			out.WriteString(line)
			out.WriteByte('\n')
		}
		for _, line := range crossDeps {
			if out.Len() >= modulePackMaxBytes-128 {
				break
			}
			out.WriteString("- ")
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}

	summary := out.String()
	if len(summary) > modulePackMaxBytes {
		summary = truncateUTF8ByBytes(summary, modulePackMaxBytes)
	}

	sort.Strings(entryPaths)
	focus := domain.EvidenceFocus{
		ID:            mod.ID,
		Name:          mod.Path,
		EntryPaths:    entryPaths,
		Purpose:       domain.EvidenceFocusPurposeCoverage,
		ScopeReason:   mod.Reason,
		AnalysisDepth: domain.EvidenceFocusDepthCareful,
	}

	return &moduleStructuralPack{
		Module:           mod,
		Summary:          summary,
		SourceHashes:     hashes,
		SourceRanges:     ranges,
		Symbols:          verifiedSymbols,
		CrossModuleCalls: crossCalls,
		ExistingPatterns: relatedPatterns,
		Focus:            focus,
	}, nil
}

func selectModuleExistingPatterns(mod candidateModule, modFileSet map[string]bool, patterns []domain.Pattern) []domain.Pattern {
	var out []domain.Pattern
	for _, pattern := range domain.RetainedPatterns(patterns) {
		if pattern.AllowsHardConstraint() || !pattern.IsSemanticKnowledge() {
			continue
		}
		matched := normalizeModuleRelPath(pattern.ScopePath) == mod.Path
		if !matched {
			for _, ev := range pattern.EvidenceLocations {
				if modFileSet[normalizeModuleRelPath(ev.Path)] {
					matched = true
					break
				}
			}
		}
		if matched {
			out = append(out, pattern)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// readModuleFileHead 校验文件严格位于项目根内，流式计算全文件 SHA-256 与总行数，
// 并仅保留受限前缀用于提取文档注释与声明行（避免将超大文件整份加载入内存）。
func readModuleFileHead(canonicalRoot, relPath string) (hash string, totalLines int, prefix []byte, err error) {
	if !filepath.IsLocal(relPath) {
		return "", 0, nil, fmt.Errorf("unsafe evidence path: %s", relPath)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", 0, nil, err
	}
	rel, err := filepath.Rel(canonicalRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return "", 0, nil, fmt.Errorf("evidence leaves project: %s", relPath)
	}
	file, err := os.Open(resolved)
	if err != nil {
		return "", 0, nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", 0, nil, err
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	lines := 1
	capSize := int(min(info.Size(), int64(modulePackReadPrefixLimit)))
	if capSize < 0 {
		capSize = 0
	}
	prefix = make([]byte, 0, capSize)
	truncatedPrefix := false
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = hasher.Write(chunk)
			for _, b := range chunk {
				if b == '\n' {
					lines++
				}
			}
			if len(prefix) < modulePackReadPrefixLimit {
				remain := modulePackReadPrefixLimit - len(prefix)
				if n <= remain {
					prefix = append(prefix, chunk...)
				} else {
					prefix = append(prefix, chunk[:remain]...)
					truncatedPrefix = true
				}
			} else {
				truncatedPrefix = true
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", 0, nil, readErr
		}
	}
	if truncatedPrefix {
		prefix = trimIncompleteUTF8Tail(prefix)
	}
	return fmt.Sprintf("%x", hasher.Sum(nil)), lines, prefix, nil
}

// trimIncompleteUTF8Tail 回退裁剪流式字节上限截断处可能残留的 1~3 个不完整多字节 UTF-8 尾字节。
func trimIncompleteUTF8Tail(b []byte) []byte {
	n := len(b)
	if n == 0 {
		return b
	}
	start := n - 1
	for start >= 0 && n-start < utf8.UTFMax && !utf8.RuneStart(b[start]) {
		start--
	}
	if start >= 0 && n-start < utf8.UTFMax && utf8.RuneStart(b[start]) && !utf8.FullRune(b[start:]) {
		return b[:start]
	}
	return b
}

// countModuleFileLines 快速统计模块内文件行数（用于排位核心大文件），安全校验项目边界并受 256KB 读取上限保护。
func countModuleFileLines(canonicalRoot, relPath string, nodes []codegraph.Node) int {
	maxEnd := 0
	for _, n := range nodes {
		if n.EndLine > maxEnd {
			maxEnd = n.EndLine
		} else if n.Line > maxEnd {
			maxEnd = n.Line
		}
	}
	if canonicalRoot == "" || !filepath.IsLocal(relPath) {
		return maxEnd
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return maxEnd
	}
	rel, err := filepath.Rel(canonicalRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return maxEnd
	}
	f, err := os.Open(resolved)
	if err != nil {
		return maxEnd
	}
	defer f.Close()

	const maxLineCountScanBytes = 256 * 1024
	buf := make([]byte, 32*1024)
	lines := 1
	scanned := 0
	for scanned < maxLineCountScanBytes {
		n, readErr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if scanned+n > maxLineCountScanBytes {
				chunk = chunk[:maxLineCountScanBytes-scanned]
			}
			for _, b := range chunk {
				if b == '\n' {
					lines++
				}
			}
			scanned += len(chunk)
		}
		if readErr != nil {
			break
		}
	}
	if maxEnd > lines {
		return maxEnd
	}
	return lines
}

func selectKeyModuleNodesForFile(path string, nodes []codegraph.Node, limit int) []codegraph.Node {
	if len(nodes) == 0 {
		return nil
	}
	isGo := strings.EqualFold(filepath.Ext(path), ".go")
	ranked := make([]codegraph.Node, 0, len(nodes))
	for _, n := range nodes {
		if !isMeaningfulCodeGraphKind(n.Kind) {
			continue
		}
		filePath := path
		if filePath == "" {
			filePath = n.Path
			isGo = strings.EqualFold(filepath.Ext(filePath), ".go")
		}
		// 全链路剔除 Go 顶层进程入口 func main() / func init()（绝不误杀 TS export function main() 或 Go 结构体方法）。
		if sourcecode.IsGoProcessEntrypointSymbol(filePath, sourcecode.Symbol{
			Name:      n.Name,
			Kind:      n.Kind,
			Signature: n.Signature,
		}) {
			continue
		}
		if isGo && !n.Exported && n.Kind != "route" && n.Kind != "component" {
			continue
		}
		if !n.Exported && n.Kind != "route" && n.Kind != "component" && isTrivialAccessorSymbol(n.Name) {
			continue
		}
		ranked = append(ranked, n)
	}
	sort.Slice(ranked, func(i, j int) bool {
		pi, pj := moduleNodePriority(ranked[i]), moduleNodePriority(ranked[j])
		if pi != pj {
			return pi > pj
		}
		if ranked[i].Line != ranked[j].Line {
			return ranked[i].Line < ranked[j].Line
		}
		return ranked[i].Name < ranked[j].Name
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
	}
	// 输出按文件内行号顺序排列，便于阅读。
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].Line != ranked[j].Line {
			return ranked[i].Line < ranked[j].Line
		}
		return ranked[i].Name < ranked[j].Name
	})
	return ranked
}

func isEligibleBusinessMethodNode(path string, node codegraph.Node, fullSig string, graphInDegree, fileExternalInDegree int) bool {
	if node.DeclarationOnly || node.Line < 1 || !isCallableCodeGraphKind(node.Kind) {
		return false
	}
	crossIn := max(node.CrossFileInDegree, graphInDegree)
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))))
	name := strings.TrimSpace(node.Name)
	if ext == ".go" && node.Kind == "function" && (name == "main" || name == "init") {
		return false
	}
	if ext != ".go" && node.Kind != "route" && node.Kind != "component" &&
		crossIn == 0 && node.TopLevelSelfInvoked {
		if !node.Exported || ((ext == ".py" || ext == ".pyi") && fileExternalInDegree == 0) {
			return false
		}
	}
	return sourcecode.IsEligibleBusinessMethodSymbol(path, sourcecode.Symbol{
		Name:                     node.Name,
		Kind:                     node.Kind,
		Line:                     node.Line,
		Signature:                fullSig,
		Exported:                 node.Exported || node.Kind == "route" || node.Kind == "component",
		TopLevelSelfInvoked:      node.TopLevelSelfInvoked,
		CrossFileInDegree:        crossIn,
		FileHasExternalImporters: fileExternalInDegree > 0,
	})
}

func moduleNodePriority(node codegraph.Node) int {
	switch {
	case node.Kind == "route":
		return 7
	case node.Kind == "component":
		return 6
	case node.Exported && isCallableCodeGraphKind(node.Kind) && !isTrivialAccessorSymbol(node.Name):
		return 5
	case node.Exported && (node.Kind == "interface" || node.Kind == "trait" || node.Kind == "protocol"):
		return 4
	case node.Exported && isTypeCodeGraphKind(node.Kind):
		return 3
	case isCallableCodeGraphKind(node.Kind) && !isTrivialAccessorSymbol(node.Name):
		return 2
	case node.Exported:
		return 1
	default:
		return 0
	}
}

// extractNodeDeclarationSignature 提取符号的完整真实声明签名（单行归一化声明头），
// 复用 sourcecode.ExtractNodeDeclaration 的跨行括号/泛型/解构与返回类型配对解析，杜绝跨行截断。
func extractNodeDeclarationSignature(lines []string, node codegraph.Node) string {
	sig := strings.TrimSpace(sourcecode.ExtractNodeDeclaration(lines, node))
	if sig != "" {
		return truncateSummaryLine(sig, 260)
	}
	return node.Name
}

func extractNodeDocSummary(lines []string, symbolLine int) string {
	if symbolLine <= 1 || symbolLine > len(lines) {
		return ""
	}
	collected := make([]string, 0, modulePackMaxDocCommentLines)
	for i := symbolLine - 2; i >= 0 && len(collected) < modulePackMaxDocCommentLines; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if isSummaryCommentLine(trimmed) {
			cleaned := cleanCommentText(trimmed)
			if cleaned != "" && !isBoilerplateComment(cleaned) {
				collected = append(collected, cleaned)
			}
			continue
		}
		break
	}
	if len(collected) == 0 {
		return ""
	}
	for i, j := 0, len(collected)-1; i < j; i, j = i+1, j-1 {
		collected[i], collected[j] = collected[j], collected[i]
	}
	return truncateSummaryLine(strings.Join(collected, " "), 160)
}

func extractFileHeaderSummary(lines []string) (doc string, pkgLine string) {
	var docs []string
	for i := 0; i < len(lines) && i < 24; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			if len(docs) > 0 && pkgLine != "" {
				break
			}
			continue
		}
		if isSummaryCommentLine(trimmed) {
			if len(docs) < 2 {
				cleaned := cleanCommentText(trimmed)
				if cleaned != "" && !isBoilerplateComment(cleaned) {
					docs = append(docs, cleaned)
				}
			}
			continue
		}
		if strings.HasPrefix(trimmed, "package ") || strings.HasPrefix(trimmed, "module ") {
			pkgLine = truncateSummaryLine(trimmed, 80)
			break
		}
		break
	}
	if len(docs) > 0 {
		doc = truncateSummaryLine(strings.Join(docs, " "), 140)
	}
	return doc, pkgLine
}

func extractFallbackDeclarations(lines []string, limit int) []string {
	var out []string
	for idx, line := range lines {
		if len(out) >= limit {
			break
		}
		trimmed := strings.TrimSpace(line)
		if !isLikelyTopLevelDeclaration(trimmed) {
			continue
		}
		if brace := strings.IndexByte(trimmed, '{'); brace >= 0 {
			trimmed = strings.TrimSpace(trimmed[:brace])
		}
		if trimmed == "" {
			continue
		}
		out = append(out, fmt.Sprintf("- L%d: `%s`", idx+1, truncateSummaryLine(trimmed, 200)))
	}
	return out
}

type inspectedModuleFile = struct {
	path       string
	headerDoc  string
	pkgLine    string
	lines      []string
	totalLines int
}

func selectTopModuleEntryNodeIDs(
	inspected []inspectedModuleFile,
	nodesByFile map[string][]codegraph.Node,
	graphIdx *moduleGraphIndex,
	detailedLimit int,
	limit int,
) map[string]bool {
	selected := make(map[string]bool)
	if limit <= 0 || len(inspected) == 0 {
		return selected
	}
	if detailedLimit <= 0 {
		detailedLimit = modulePackMaxDetailedFiles
	}
	type candidate struct {
		id    string
		score int
		line  int
	}
	var pool []candidate
	detailed := min(len(inspected), detailedLimit)
	for i := 0; i < detailed; i++ {
		info := inspected[i]
		nodes := selectKeyModuleNodesForFile(info.path, nodesByFile[info.path], modulePackMaxSymbolsPerFile)
		for _, n := range nodes {
			if n.ID == "" || n.DeclarationOnly || n.Kind == "component" || !isCallableCodeGraphKind(n.Kind) {
				continue
			}
			if n.EndLine <= n.Line || isTrivialAccessorSymbol(n.Name) {
				continue
			}
			score := 0
			if n.Kind == "route" {
				score += 30
			}
			if graphIdx != nil {
				crossIn := max(n.CrossFileInDegree, graphIdx.inCallsByNode[n.ID])
				score += crossIn*8 + graphIdx.outCallsByNode[n.ID]*4
				if graphIdx.reach != nil && graphIdx.reach.entryReachable[info.path] {
					score += 15
				}
				if !n.Exported && crossIn == 0 && n.TopLevelSelfInvoked &&
					!strings.EqualFold(filepath.Ext(info.path), ".go") {
					score -= 20
				}
			}
			if !strings.HasPrefix(n.Name, "New") {
				score += 10
			}
			span := n.EndLine - n.Line
			if span >= 3 {
				score += 3
			}
			if span >= 40 {
				score += 6
			}
			if span >= 120 {
				score += 6
			}
			pool = append(pool, candidate{id: n.ID, score: score, line: n.Line})
		}
	}
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].score != pool[j].score {
			return pool[i].score > pool[j].score
		}
		if pool[i].line != pool[j].line {
			return pool[i].line < pool[j].line
		}
		return pool[i].id < pool[j].id
	})
	if len(pool) > limit {
		pool = pool[:limit]
	}
	for _, c := range pool {
		selected[c.id] = true
	}
	return selected
}

func adaptiveRepresentativeFileLimit(totalModFiles int) int {
	if totalModFiles <= modulePackMaxRepresentativeFiles {
		return modulePackMaxRepresentativeFiles
	}
	if totalModFiles >= 60 {
		return modulePackMaxRepresentativeFilesCap
	}
	return min(modulePackMaxRepresentativeFilesCap, modulePackMaxRepresentativeFiles+(totalModFiles-modulePackMaxRepresentativeFiles)/4)
}

func adaptiveDetailedFileLimit(totalModFiles int) int {
	if totalModFiles <= modulePackMaxDetailedFiles {
		return modulePackMaxDetailedFiles
	}
	if totalModFiles >= 60 {
		return modulePackMaxDetailedFilesCap
	}
	return min(modulePackMaxDetailedFilesCap, modulePackMaxDetailedFiles+(totalModFiles-modulePackMaxDetailedFiles)/6)
}

// interleaveTiedSubdirFiles 在文件重要度得分相同时按子目录轮询交错排列，
// 避免包含多个同分模板或子目录的模块仅暴露按字母序排在最前的单个子目录。
func interleaveTiedSubdirFiles(ranked []string, scores map[string]int) []string {
	if len(ranked) <= 2 {
		return ranked
	}
	out := make([]string, 0, len(ranked))
	for i := 0; i < len(ranked); {
		j := i + 1
		for j < len(ranked) && scores[ranked[j]] == scores[ranked[i]] {
			j++
		}
		group := ranked[i:j]
		if len(group) <= 2 {
			out = append(out, group...)
			i = j
			continue
		}
		byDir := make(map[string][]string)
		var dirs []string
		for _, f := range group {
			dir := filepath.ToSlash(filepath.Dir(f))
			if _, exists := byDir[dir]; !exists {
				dirs = append(dirs, dir)
			}
			byDir[dir] = append(byDir[dir], f)
		}
		if len(dirs) <= 1 {
			out = append(out, group...)
			i = j
			continue
		}
		sort.Strings(dirs)
		remaining := len(group)
		for remaining > 0 {
			for _, d := range dirs {
				if len(byDir[d]) == 0 {
					continue
				}
				out = append(out, byDir[d][0])
				byDir[d] = byDir[d][1:]
				remaining--
			}
		}
		i = j
	}
	return out
}

// rebalanceMultiSubpackageRanking 在多直属子包模块超出详细采样上限时，先按直属子包 round-robin
// 各保底 1 个最高分入口文件，剩余配额再严格按原得分顺序回填，避免少数大子包垄断全部采样位。
func rebalanceMultiSubpackageRanking(modPath string, ranked []string, scores map[string]int, detailCap int) []string {
	if len(ranked) <= detailCap || len(ranked) <= 2 {
		return ranked
	}

	type subpkgBucket struct {
		key      string
		topFile  string
		topScore int
	}
	seenBucket := make(map[string]bool)
	buckets := make([]subpkgBucket, 0)
	subpkgCount := 0

	// ranked 已按得分降序与同分轮询排好序，每个直属子包首次遇到的文件即为其最高分入口文件。
	for _, f := range ranked {
		subpkg := directModuleSubpackage(modPath, f)
		if seenBucket[subpkg] {
			continue
		}
		seenBucket[subpkg] = true
		if subpkg != "" {
			subpkgCount++
		}
		buckets = append(buckets, subpkgBucket{
			key:      subpkg,
			topFile:  f,
			topScore: scores[f],
		})
	}
	if subpkgCount < 2 {
		return ranked
	}

	// 各桶保底入口按得分降序（同分按子包名与路径升序）排列，确保高热子包优先占据前排预算。
	sort.Slice(buckets, func(i, j int) bool {
		if buckets[i].topScore != buckets[j].topScore {
			return buckets[i].topScore > buckets[j].topScore
		}
		if buckets[i].key != buckets[j].key {
			return buckets[i].key < buckets[j].key
		}
		return buckets[i].topFile < buckets[j].topFile
	})

	out := make([]string, 0, len(ranked))
	picked := make(map[string]bool, len(buckets))
	for _, b := range buckets {
		picked[b.topFile] = true
		out = append(out, b.topFile)
	}
	for _, f := range ranked {
		if !picked[f] {
			out = append(out, f)
		}
	}
	return out
}

// directModuleSubpackage 返回文件相对于模块根目录的直属子包名；位于模块根或无子目录时返回空串。
func directModuleSubpackage(modPath, relFile string) string {
	cleanFile := normalizeModuleRelPath(relFile)
	if cleanFile == "" {
		return ""
	}
	cleanMod := strings.Trim(normalizeModuleRelPath(modPath), "/")
	rel := cleanFile
	if cleanMod != "" && cleanMod != "." && cleanMod != "root" {
		prefix := cleanMod + "/"
		if !strings.HasPrefix(cleanFile, prefix) {
			return ""
		}
		rel = strings.TrimPrefix(cleanFile, prefix)
	}
	idx := strings.IndexByte(rel, '/')
	if idx <= 0 {
		return ""
	}
	return rel[:idx]
}

func shouldExtractTypeMemberOutline(kind string) bool {
	switch kind {
	case "struct", "interface", "trait", "protocol", "enum":
		return true
	default:
		return false
	}
}

// extractTypeMemberOutline 提取 struct/interface/enum 内部前 maxLines 条字段或方法契约声明行（不在 '{' 处截断为空壳）。
func extractTypeMemberOutline(lines []string, node codegraph.Node, maxLines int) []string {
	if maxLines <= 0 || len(lines) == 0 || node.Line < 1 || node.Line > len(lines) {
		return nil
	}
	endLine := node.EndLine
	if endLine <= node.Line {
		return nil
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}

	openIdx := -1
	for idx := node.Line - 1; idx < endLine && idx < node.Line+3; idx++ {
		if strings.Contains(lines[idx], "{") {
			openIdx = idx
			break
		}
	}
	if openIdx < 0 {
		return nil
	}

	var members []string
	braceDepth := 0
	for idx := openIdx; idx < endLine && len(members) < maxLines; idx++ {
		raw := lines[idx]
		for i := 0; i < len(raw); i++ {
			switch raw[i] {
			case '{':
				braceDepth++
			case '}':
				if braceDepth > 0 {
					braceDepth--
				}
			}
		}
		if idx == openIdx {
			continue
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || trimmed == "}" || trimmed == "};" || isSummaryCommentLine(trimmed) {
			if braceDepth == 0 {
				break
			}
			continue
		}
		members = append(members, truncateSummaryLine(trimmed, 160))
		if braceDepth == 0 {
			break
		}
	}
	return members
}

type skeletonCandidate struct {
	lineIdx     int
	text        string
	normKey     string
	priority    int
	isDecorator bool
	isExit      bool
}

// extractEntryBodySkeleton 跨语言扫描完整核心函数体（原生兼顾花括号语言与 Python/Ruby 缩进语言），
// 保留控制流守卫、分支调度、跨包/对象方法调用、错误处理与返回、关键状态变更及装饰器，
// 跳过纯局部变量声明与普通日志样板；超长函数按全函数区间分层压缩，确保头/中/尾核心主干均不丢失。
func extractEntryBodySkeleton(path string, lines []string, node codegraph.Node, scanLines, maxOut int) []string {
	if scanLines <= 0 || maxOut <= 0 || len(lines) == 0 || node.Line < 1 || node.Line > len(lines) || node.EndLine <= node.Line {
		return nil
	}
	endLine := min(node.EndLine, len(lines))
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(node.Path))))
	}
	bodyStart, decorators := findEntryBodyStartAndDecorators(lines, node, endLine, ext)
	if bodyStart >= endLine {
		return nil
	}

	// 超大函数（> scanLines）自动采用前 2/3 + 后 1/3 分段扫描，兼顾内存/性能保护与末尾主干覆盖。
	type lineWindow struct{ start, end int }
	var windows []lineWindow
	totalSpan := endLine - bodyStart
	if totalSpan <= scanLines {
		windows = []lineWindow{{start: bodyStart, end: endLine}}
	} else {
		headLen := (scanLines * 2) / 3
		tailLen := scanLines - headLen
		windows = []lineWindow{
			{start: bodyStart, end: bodyStart + headLen},
			{start: endLine - tailLen, end: endLine},
		}
	}

	isPython := ext == ".py" || ext == ".pyi"
	isRuby := ext == ".rb"

	cands := make([]skeletonCandidate, 0, min(totalSpan, maxOut*3)+len(decorators))
	cands = append(cands, decorators...)

	for _, win := range windows {
		inBlockComment := false
		pyTripleQuote := ""
		inRubyBlockDoc := false

		for idx := win.start; idx < win.end; idx++ {
			raw := lines[idx]
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" {
				continue
			}

			// 过滤跨行块注释、行内 /* ... */ 注释及 Python 三引号 docstring / Ruby =begin...=end 文档块。
			var codePart string
			if isPython {
				if pyTripleQuote != "" {
					if strings.Contains(trimmed, pyTripleQuote) {
						pyTripleQuote = ""
					}
					continue
				}
				if strings.HasPrefix(trimmed, `"""`) || strings.HasPrefix(trimmed, `'''`) {
					q := trimmed[:3]
					if !strings.Contains(trimmed[3:], q) {
						pyTripleQuote = q
					}
					continue
				}
				codePart, _ = stripSkeletonComments(trimmed, true, false, false)
			} else if isRuby {
				if inRubyBlockDoc {
					if strings.HasPrefix(trimmed, "=end") {
						inRubyBlockDoc = false
					}
					continue
				}
				if strings.HasPrefix(trimmed, "=begin") {
					inRubyBlockDoc = true
					continue
				}
				codePart, _ = stripSkeletonComments(trimmed, true, false, false)
			} else {
				codePart, inBlockComment = stripSkeletonComments(trimmed, false, inBlockComment, false)
			}

			if codePart == "" {
				continue
			}
			priority, isDec, isExit, ok := classifySkeletonStatement(codePart, ext)
			if !ok {
				continue
			}
			cands = append(cands, skeletonCandidate{
				lineIdx:     idx,
				text:        truncateSummaryLine(trimmed, 150),
				normKey:     normalizeSkeletonKey(codePart),
				priority:    priority,
				isDecorator: isDec,
				isExit:      isExit,
			})
		}
	}

	if len(cands) == 0 {
		return nil
	}
	selected := selectStratifiedSkeleton(cands, bodyStart, endLine, maxOut)
	digest := make([]string, 0, len(selected))
	for _, item := range selected {
		digest = append(digest, fmt.Sprintf("body L%d: `%s`", item.lineIdx+1, item.text))
	}
	return digest
}

func findEntryBodyStartAndDecorators(lines []string, node codegraph.Node, endLine int, ext string) (int, []skeletonCandidate) {
	isPython := ext == ".py" || ext == ".pyi"
	isRuby := ext == ".rb"
	isHashLang := isPython || isRuby
	isTSLike := ext == ".ts" || ext == ".tsx" || ext == ".mts" || ext == ".cts" || ext == ".vue"

	var decorators []skeletonCandidate
	seenDecLine := make(map[int]bool)
	addDecorator := func(idx int, trimmed string) {
		if seenDecLine[idx] || len(decorators) >= 2 {
			return
		}
		seenDecLine[idx] = true
		decorators = append(decorators, skeletonCandidate{
			lineIdx:     idx,
			text:        truncateSummaryLine(trimmed, 150),
			normKey:     normalizeSkeletonKey(trimmed),
			priority:    5,
			isDecorator: true,
		})
	}

	// 向上回溯紧邻函数声明的装饰器/注解（Python @router.post / Java @Transactional / Rust #[...]）。
	for i := node.Line - 2; i >= 0 && i >= node.Line-4; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" {
			break
		}
		if isSkeletonDecoratorLine(t) {
			addDecorator(i, t)
			continue
		}
		break
	}
	for i, j := 0, len(decorators)-1; i < j; i, j = i+1, j-1 {
		decorators[i], decorators[j] = decorators[j], decorators[i]
	}

	headerLimit := min(endLine, node.Line+20)
	parenDepth := 0
	bracketDepth := 0
	angleDepth := 0
	returnTypeBraceDepth := 0
	sawParamsOpen := false
	sawParamsClosed := false
	sawDef := !isHashLang
	inBlockComment := false

	for idx := node.Line - 1; idx < headerLimit; idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		if isSkeletonDecoratorLine(trimmed) && !sawDef && !inBlockComment {
			addDecorator(idx, trimmed)
			continue
		}
		// 词法级剥离行内/跨行注释与字符串字面量，防止默认参数值（如 open_ch="(" 或 sep="{"）污染括号与花括号深度。
		code, nextBlock := stripSkeletonComments(trimmed, isHashLang, inBlockComment, true)
		inBlockComment = nextBlock
		if code == "" {
			continue
		}
		if isHashLang && (strings.HasPrefix(code, "def ") || strings.HasPrefix(code, "async def ")) {
			sawDef = true
		}

		// 若当前行仍处于 TS 匿名对象返回类型（如 `): {\n ok: boolean;\n} {`）内，先闭合该返回类型块再寻找函数体 '{'。
		lineOpenedBody := false
		inlineTypeBraceDepth := 0
		for i := 0; i < len(code); i++ {
			ch := code[i]
			switch ch {
			case '(':
				parenDepth++
				sawParamsOpen = true
			case ')':
				if parenDepth > 0 {
					parenDepth--
					if parenDepth == 0 && sawParamsOpen {
						sawParamsClosed = true
					}
				}
			case '[':
				bracketDepth++
			case ']':
				if bracketDepth > 0 {
					bracketDepth--
				}
			case '<':
				// 仅在参数列表闭合后的返回类型区域追踪泛型尖括号（如 TS `Promise<{\n ok: boolean;\n}> {`），忽略 <= 比较符。
				if !isHashLang && sawParamsClosed && parenDepth == 0 && bracketDepth == 0 {
					if !(i+1 < len(code) && code[i+1] == '=') {
						angleDepth++
					}
				}
			case '>':
				// 忽略箭头 `=>`、`->` 与 `>=` 比较符。
				if !isHashLang && angleDepth > 0 && parenDepth == 0 && bracketDepth == 0 {
					prev := byte(0)
					if i > 0 {
						prev = code[i-1]
					}
					if prev != '=' && prev != '-' && !(i+1 < len(code) && code[i+1] == '=') {
						angleDepth--
					}
				}
			case '{':
				if isHashLang || parenDepth > 0 || bracketDepth > 0 || angleDepth > 0 {
					continue
				}
				if returnTypeBraceDepth > 0 {
					returnTypeBraceDepth++
					continue
				}
				// TS 匿名对象返回类型（如 `): {` 后接字段行），不误判为函数体起点。
				if isTSLike && sawParamsClosed && isTSInlineReturnTypeOpenBrace(code, i) {
					returnTypeBraceDepth = 1
					continue
				}
				inlineTypeBraceDepth++
			case '}':
				if isHashLang || parenDepth > 0 || bracketDepth > 0 || angleDepth > 0 {
					continue
				}
				if returnTypeBraceDepth > 0 {
					returnTypeBraceDepth--
					continue
				}
				if inlineTypeBraceDepth > 0 {
					inlineTypeBraceDepth--
				}
			}
		}
		if inlineTypeBraceDepth > 0 {
			lineOpenedBody = true
		}

		if isPython {
			if sawDef && parenDepth == 0 && bracketDepth == 0 && strings.HasSuffix(code, ":") {
				return idx + 1, decorators
			}
			continue
		}
		if isRuby {
			if sawDef && parenDepth == 0 && bracketDepth == 0 {
				return idx + 1, decorators
			}
			continue
		}
		if parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && returnTypeBraceDepth == 0 && lineOpenedBody {
			return idx + 1, decorators
		}
	}
	return node.Line, decorators
}

// isTSInlineReturnTypeOpenBrace 判断位于 `:` 之后且其后不存在未闭合函数体 `{` 的 TypeScript 对象返回类型起始 `{`。
func isTSInlineReturnTypeOpenBrace(code string, braceIdx int) bool {
	before := strings.TrimSpace(code[:braceIdx])
	if !strings.HasSuffix(before, ":") {
		return false
	}
	// 若同一行后续存在闭合 `}` 与函数体 `{`（如 `): { ok: boolean } {`），交由 inlineTypeBraceDepth 正常配对即可。
	return !strings.Contains(code[braceIdx+1:], "}")
}

func isSkeletonDecoratorLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "@") && len(trimmed) > 1 {
		return true
	}
	if strings.HasPrefix(trimmed, "#[") && strings.HasSuffix(trimmed, "]") {
		return true
	}
	return false
}

// stripSkeletonComments 按词法状态剥离行内/跨行 `/* ... */`、`//`、`#` 注释；
// 当 maskStrings 为 true 时同时将字符串字面量内容替换为空格，确保字符串内的括号与花括号不会干扰函数头边界判定。
func stripSkeletonComments(line string, hashLang bool, inBlock bool, maskStrings bool) (string, bool) {
	var b strings.Builder
	b.Grow(len(line))
	n := len(line)
	for i := 0; i < n; {
		if inBlock {
			if i+1 < n && line[i] == '*' && line[i+1] == '/' {
				inBlock = false
				i += 2
				b.WriteByte(' ')
				continue
			}
			i++
			continue
		}
		ch := line[i]
		if !hashLang && ch == '/' && i+1 < n && line[i+1] == '/' {
			break
		}
		if !hashLang && ch == '/' && i+1 < n && line[i+1] == '*' {
			inBlock = true
			i += 2
			b.WriteByte(' ')
			continue
		}
		if hashLang && ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			break
		}
		if ch == '"' || ch == '\'' || (!hashLang && ch == '`') {
			quote := ch
			if maskStrings {
				b.WriteByte(' ')
			} else {
				b.WriteByte(ch)
			}
			i++
			for i < n {
				c := line[i]
				if quote != '`' && c == '\\' && i+1 < n {
					if !maskStrings {
						b.WriteByte(c)
						b.WriteByte(line[i+1])
					}
					i += 2
					continue
				}
				if !maskStrings {
					b.WriteByte(c)
				}
				i++
				if c == quote {
					break
				}
			}
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return strings.TrimSpace(b.String()), inBlock
}

func classifySkeletonStatement(code string, ext string) (priority int, isDec bool, isExit bool, ok bool) {
	// 1. 跳过纯结构标点、空块、无实质载荷的跳转与裸返回。
	switch code {
	case "{", "}", "};", "});", ");", "),", "],", "},", "end", "pass", "...",
		"else {", "else{", "else:", "try {", "try{", "try:", "do {", "begin",
		"break", "break;", "continue", "continue;",
		"return", "return;", "return nil", "return nil;", "return null", "return null;",
		"return None", "return undefined", "return undefined;", "return ()", "return ();":
		return 0, false, false, false
	}
	if strings.HasPrefix(code, "} else {") || strings.HasPrefix(code, "}else{") {
		return 0, false, false, false
	}

	// 2. 装饰器 / 注解（Python/TS/Java/Rust）。
	if isSkeletonDecoratorLine(code) {
		return 4, true, false, true
	}

	// 3. 识别异常抛出 / 错误终止 / 关键返回。
	for _, kw := range []string{"throw ", "raise ", "panic(", "bail!("} {
		if strings.HasPrefix(code, kw) {
			return 5, false, true, true
		}
	}
	if code == "raise" {
		return 5, false, true, true
	}
	if strings.HasPrefix(code, "return ") || strings.HasPrefix(code, "return(") {
		if isErrorBearingReturn(code) {
			return 5, false, true, true
		}
		return 4, false, true, true
	}
	if code == "yield" || strings.HasPrefix(code, "yield ") || strings.HasPrefix(code, "yield(") {
		return 4, false, false, true
	}

	// 4. 识别跨语言控制流守卫与分支调度（花括号语言 + Python/Ruby 缩进语言）。
	if isBareErrorIfCheck(code) {
		return 2, false, false, true
	}
	for _, kw := range []string{
		"if ", "if(", "} else if ", "} else if(", "else if ", "else if(",
		"elif ", "elif(", "elsif ", "unless ",
		"switch ", "switch(", "match ", "case ", "when ", "default:",
		"select {", "select{",
		"for ", "for(", "async for ", "while ", "while(", "loop {",
		"catch ", "catch(", "} catch ", "} catch(",
		"except ", "except:", "rescue ", "rescue",
		"finally:", "finally {", "ensure",
		"with ", "async with ",
		"defer ", "go ",
	} {
		if strings.HasPrefix(code, kw) {
			return 5, false, false, true
		}
	}
	// Rust / C# / Scala 模式匹配分支（如 `Action::Sign => ...`、`Some(v) => {`）。
	if (ext == ".rs" || ext == ".cs" || ext == ".scala") && strings.Contains(code, "=>") && !strings.HasPrefix(code, "let ") && !strings.HasPrefix(code, "var ") {
		return 5, false, false, true
	}
	if strings.HasPrefix(code, "await ") || strings.Contains(code, " await ") || strings.Contains(code, ".await") || strings.Contains(code, "<-") {
		if isLoggingBoilerplate(code, ext) {
			return 0, false, false, false
		}
		return 4, false, false, true
	}

	// 5. 跳过普通日志与调试输出样板，避免挤占核心逻辑预算。
	if isLoggingBoilerplate(code, ext) {
		return 0, false, false, false
	}

	// 6. 优先保留外部/跨包/对象方法调用行（排除纯格式化或容器构造内置调用）。
	if hasQualifiedCallInvocation(code) {
		if isTrivialUtilityCallOnly(code) {
			return 0, false, false, false
		}
		return 4, false, false, true
	}

	// 7. 保留关键对象字段/协议/状态变更赋值行，跳过纯局部变量声明与简单常量初始化。
	if isKeyStateOrProtocolMutation(code, ext) {
		return 3, false, false, true
	}

	// 8. 保留非平凡直接函数调用（排除 len/make/append/int/str 等内置样板）。
	if hasCallInvocation(code) && !isTrivialUtilityCallOnly(code) {
		return 2, false, false, true
	}

	return 0, false, false, false
}

func isBareErrorIfCheck(code string) bool {
	compact := strings.Join(strings.Fields(code), " ")
	switch compact {
	case "if err != nil {", "if err != nil{", "if err != nil":
		return true
	default:
		return false
	}
}

func isErrorBearingReturn(code string) bool {
	lower := strings.ToLower(code)
	for _, marker := range []string{"err", "error", "fmt.errorf", "errors.new", "err(", "status."} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isLoggingBoilerplate(code, ext string) bool {
	lower := strings.ToLower(strings.TrimSpace(code))
	// 去除 Go/Rust/Python 忽略返回值前缀如 `_ = fmt.Println(...)`。
	if strings.HasPrefix(lower, "_ = ") {
		lower = strings.TrimSpace(lower[4:])
	}
	for _, prefix := range []string{
		"fmt.print", "log.print", "log.debug", "log.info", "log.warn",
		"logger.debug", "logger.info", "logger.warn", "logger.trace",
		"slog.debug", "slog.info", "slog.warn",
		"logx.debug", "logx.info", "logx.slow",
		"klog.info", "klog.v(",
		"logrus.debug", "logrus.info", "logrus.warn",
		"console.log(", "console.debug(", "console.info(", "console.warn(", "console.trace(", "console.dir(",
		"print(", "logging.debug(", "logging.info(", "logging.warning(",
		"system.out.print", "system.err.print",
		"console.writeline(", "_logger.logdebug(", "_logger.loginformation(", "_logger.logtrace(",
		"println!(", "eprintln!(", "dbg!(", "debug!(", "info!(", "trace!(",
		"log::debug!(", "log::info!(", "log::trace!(",
		"tracing::debug!(", "tracing::info!(", "tracing::trace!(",
		"printf(", "std::cout", "spdlog_debug(", "spdlog_info(", "log(info)",
		"rails.logger.debug", "rails.logger.info",
		"error_log(", "var_dump(",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	// 语言专属无括号打印语句：严格限定语言且排除赋值/运算，绝不误杀 `p := ...` / `p = ...` 业务语句。
	if ext == ".rb" {
		if strings.HasPrefix(lower, "puts ") || isRubyBareDebugPrint(lower) {
			return true
		}
	}
	if (ext == ".php" || ext == ".sh") && strings.HasPrefix(lower, "echo ") {
		return true
	}
	// 匹配对象日志调用如 s.logger.Debug(...), l.Logger.Infof(...), this.logger.info(...), self.log.debug(...).
	for _, sub := range []string{
		".logger.debug", ".logger.info", ".logger.trace", ".logger.warn",
		".log.debug", ".log.info", ".log.trace",
		".debugf(", ".infof(", ".tracef(",
		"zap.l().debug", "zap.l().info", "zap.s().debug", "zap.s().info",
	} {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return false
}

// isRubyBareDebugPrint 仅在 Ruby 文件中识别 `p expr` 调试打印，严格排除 `p = ...` / `p += ...` 等赋值或成员访问语句。
func isRubyBareDebugPrint(lower string) bool {
	if !strings.HasPrefix(lower, "p ") {
		return false
	}
	rest := strings.TrimSpace(lower[2:])
	if rest == "" {
		return false
	}
	switch rest[0] {
	case '=', '+', '-', '*', '/', '%', '&', '|', '^', '<', '>', '!', '?', '.', '[', ',':
		return false
	}
	return true
}

// hasQualifiedCallInvocation 检测跨包、对象方法或命名空间限定调用（如 pkg.Fn(、obj.Method(、ns::fn(、ptr->call(）。
func hasQualifiedCallInvocation(line string) bool {
	for i := 1; i < len(line); i++ {
		if line[i] != '(' {
			continue
		}
		// 向前扫描方法名标识符，确认其前紧邻 '.', '::' 或 '->'。
		end := i
		start := end
		for start > 0 && isSkeletonIdentChar(line[start-1]) {
			start--
		}
		if start == end || start == 0 {
			continue
		}
		if line[start-1] == '.' {
			return true
		}
		if start >= 2 && (line[start-2:start] == "::" || line[start-2:start] == "->") {
			return true
		}
	}
	return false
}

func isSkeletonIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '!'
}

// isTrivialUtilityCallOnly 过滤纯容器初始化、简单类型转换或字符串格式化等低信噪比赋值语句。
func isTrivialUtilityCallOnly(code string) bool {
	rhs := code
	for _, op := range []string{":=", "="} {
		if idx := strings.Index(rhs, op); idx >= 0 {
			if op == "=" && idx > 0 && (rhs[idx-1] == '=' || rhs[idx-1] == '!' || rhs[idx-1] == '<' || rhs[idx-1] == '>') {
				continue
			}
			if op == "=" && idx+1 < len(rhs) && rhs[idx+1] == '=' {
				continue
			}
			rhs = strings.TrimSpace(rhs[idx+len(op):])
			break
		}
	}
	// 若语句包含多个链式调用或复杂嵌套，保守保留。
	if strings.Count(rhs, "(") > 1 {
		return false
	}
	paren := strings.IndexByte(rhs, '(')
	if paren <= 0 {
		return false
	}
	callee := strings.TrimSpace(rhs[:paren])
	callee = strings.TrimLeft(callee, "*&!~")
	switch callee {
	case "len", "cap", "make", "new", "append", "delete", "copy", "close", "min", "max", "abs",
		"int", "int8", "int16", "int32", "int64", "uint", "uint32", "uint64", "float32", "float64", "string", "byte", "rune", "bool", "[]byte",
		"str", "list", "dict", "set", "tuple", "range", "enumerate", "isinstance", "type", "getattr", "setattr",
		"Number", "String", "Boolean", "Array", "parseInt", "parseFloat", "sizeof",
		"fmt.Sprintf", "strings.TrimSpace", "strings.ToLower", "strings.ToUpper", "strconv.Itoa",
		"Vec::new", "String::new", "String::from", "HashMap::new":
		return true
	}
	return false
}

// isKeyStateOrProtocolMutation 识别接收者/对象字段、映射/请求头或状态常量赋值，
// 严格排除普通局部变量声明（如 secretBodyToken := 1、var tmp string、const n = 0、count = 0）。
func isKeyStateOrProtocolMutation(code string, ext string) bool {
	_ = ext
	// 排除显式局部变量声明前缀。
	for _, declPrefix := range []string{"var ", "let ", "const ", "val ", "local ", "int ", "long ", "float ", "double ", "bool ", "boolean ", "char ", "auto ", "String "} {
		if strings.HasPrefix(code, declPrefix) {
			return false
		}
	}
	// Go 短变量声明 `x := ...` 属于局部变量初始化，不作为对象状态变更（若含调用已由调用规则捕获）。
	if strings.Contains(code, ":=") {
		return false
	}
	eqIdx := findSimpleAssignmentIndex(code)
	if eqIdx <= 0 {
		return false
	}
	lhs := strings.TrimSpace(code[:eqIdx])
	rhs := strings.TrimSpace(code[eqIdx+1:])
	if lhs == "" || rhs == "" || lhs == "_" {
		return false
	}
	// 对象字段 / 接收者属性 / 映射或头字段赋值（如 s.state = ..., this.status = ..., self.phase = ..., headers["X-Role"] = ...）。
	if strings.ContainsAny(lhs, ".[") || strings.Contains(lhs, "->") {
		return true
	}
	// 局部状态变量被赋予协议/状态常量（如 status = StatusApproved 或 phase = PHASE_COMMITTED）。
	if isConstantLikeExpr(rhs) && isStateLikeIdent(lhs) {
		return true
	}
	return false
}

func findSimpleAssignmentIndex(code string) int {
	for i := 0; i < len(code); i++ {
		if code[i] != '=' {
			continue
		}
		if i+1 < len(code) && code[i+1] == '=' {
			i++
			continue
		}
		if i > 0 {
			prev := code[i-1]
			if prev == '!' || prev == '<' || prev == '>' || prev == ':' || prev == '=' {
				continue
			}
		}
		return i
	}
	return -1
}

func isConstantLikeExpr(rhs string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(rhs), ";,")
	if strings.Contains(trimmed, ".") || strings.Contains(trimmed, "::") {
		return true
	}
	upperCount := 0
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] >= 'A' && trimmed[i] <= 'Z' {
			upperCount++
		}
	}
	return upperCount >= 3 && strings.Contains(trimmed, "_")
}

func isStateLikeIdent(lhs string) bool {
	lower := strings.ToLower(lhs)
	for _, token := range []string{"state", "status", "phase", "mode", "stage", "code", "role", "action", "op", "result", "err"} {
		if lower == token || strings.HasSuffix(lower, "_"+token) || strings.HasSuffix(lower, token) {
			return true
		}
	}
	return false
}

func normalizeSkeletonKey(code string) string {
	return strings.Join(strings.Fields(code), " ")
}

// selectStratifiedSkeleton 在超长核心函数候选语句超过 maxOut 时，
// 先抑制重复样板语句，再沿函数头/中/尾区间分层按优先级采样并锚定末尾返回，保证全函数主干完整可见。
func selectStratifiedSkeleton(cands []skeletonCandidate, bodyStart, endLine, maxOut int) []skeletonCandidate {
	if len(cands) <= maxOut {
		return cands
	}

	// 1. 去重高频完全相同语句（如重复的 `if err != nil {` 或 `return nil, err`），保留首尾最多 2 次。
	counts := make(map[string]int, len(cands))
	lastIdxByKey := make(map[string]int, len(cands))
	for i, c := range cands {
		counts[c.normKey]++
		lastIdxByKey[c.normKey] = i
	}
	seen := make(map[string]int, len(cands))
	deduped := make([]skeletonCandidate, 0, len(cands))
	for i, c := range cands {
		seen[c.normKey]++
		if counts[c.normKey] <= 2 || seen[c.normKey] == 1 || i == lastIdxByKey[c.normKey] {
			deduped = append(deduped, c)
		}
	}
	if len(deduped) <= maxOut {
		return deduped
	}

	// 2. 固定保留函数装饰器（最多 2 条）与末尾最后一条有意义的退出/返回语句。
	pinned := make(map[int]bool)
	pinnedCount := 0
	for i, c := range deduped {
		if c.isDecorator && pinnedCount < 2 {
			pinned[i] = true
			pinnedCount++
		}
	}
	for i := len(deduped) - 1; i >= 0; i-- {
		if deduped[i].isExit && !pinned[i] {
			pinned[i] = true
			pinnedCount++
			break
		}
	}

	// 3. 按函数行区间均分 S 段，确保头/中/尾各段均获得配额，不因前半段密集检查饿死后半段主干。
	span := max(1, endLine-bodyStart)
	numSegs := min(6, max(3, span/70))
	buckets := make([][]int, numSegs)
	for i, c := range deduped {
		if pinned[i] {
			continue
		}
		seg := 0
		if c.lineIdx >= bodyStart {
			seg = (c.lineIdx - bodyStart) * numSegs / span
			if seg >= numSegs {
				seg = numSegs - 1
			}
		}
		buckets[seg] = append(buckets[seg], i)
	}

	for seg := range buckets {
		sort.Slice(buckets[seg], func(a, b int) bool {
			ca, cb := deduped[buckets[seg][a]], deduped[buckets[seg][b]]
			if ca.priority != cb.priority {
				return ca.priority > cb.priority
			}
			return ca.lineIdx < cb.lineIdx
		})
	}

	remainBudget := maxOut - pinnedCount
	chosen := make([]skeletonCandidate, 0, maxOut)
	for idx := range pinned {
		chosen = append(chosen, deduped[idx])
	}

	// 轮询从每个非空段按优先级取最高信噪比语句，天然保证全函数区间均衡覆盖。
	cursors := make([]int, numSegs)
	for remainBudget > 0 {
		progressed := false
		for seg := 0; seg < numSegs && remainBudget > 0; seg++ {
			if cursors[seg] < len(buckets[seg]) {
				chosen = append(chosen, deduped[buckets[seg][cursors[seg]]])
				cursors[seg]++
				remainBudget--
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}

	sort.Slice(chosen, func(i, j int) bool {
		return chosen[i].lineIdx < chosen[j].lineIdx
	})
	return chosen
}

func hasCallInvocation(line string) bool {
	for i := 1; i < len(line); i++ {
		if line[i] != '(' {
			continue
		}
		prev := line[i-1]
		if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' || prev == ']' || prev == '!' {
			return true
		}
	}
	return false
}

// extractDeclarativeOrFallbackOutline 对 .proto/.api/.graphql/.sql/.tpl/.tmpl 提取通用声明式契约或模板结构大纲。
func extractDeclarativeOrFallbackOutline(path string, lines []string) []string {
	if sourcecode.IsTemplateSource(path) {
		return extractTemplateOutline(path, lines, 10)
	}
	if sourcecode.IsDeclarativeContractOrTemplate(path) {
		return extractDeclarativeContractOutline(lines, 14)
	}
	return extractFallbackDeclarations(lines, 6)
}

func extractTemplateOutline(path string, lines []string, limit int) []string {
	var out []string
	base := filepath.Base(filepath.ToSlash(path))
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if targetExt := filepath.Ext(stem); targetExt != "" {
		out = append(out, fmt.Sprintf("- template target extension: `%s` (from `%s`)", targetExt, base))
	}
	var fallbackLines []string
	for idx, raw := range lines {
		if len(out) >= limit {
			break
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if len(fallbackLines) < 3 {
			fallbackLines = append(fallbackLines, fmt.Sprintf("- L%d: `%s`", idx+1, truncateSummaryLine(trimmed, 180)))
		}
		if strings.Contains(trimmed, "{{") || strings.Contains(trimmed, "<%") || strings.Contains(trimmed, "${") || isLikelyTopLevelDeclaration(trimmed) {
			out = append(out, fmt.Sprintf("- L%d: `%s`", idx+1, truncateSummaryLine(trimmed, 180)))
		}
	}
	if len(out) <= 1 && len(fallbackLines) > 0 {
		out = append(out, fallbackLines...)
	}
	return out
}

func extractDeclarativeContractOutline(lines []string, limit int) []string {
	var out []string
	inBlockComment := false
	for idx, raw := range lines {
		if len(out) >= limit {
			break
		}
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if inBlockComment {
			if strings.Contains(trimmed, "*/") {
				inBlockComment = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if !strings.Contains(trimmed, "*/") {
				inBlockComment = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "--") {
			continue
		}
		if !isDeclarativeContractHeader(trimmed) {
			continue
		}
		display := trimmed
		if brace := strings.IndexByte(display, '{'); brace > 0 {
			display = strings.TrimSpace(display[:brace])
		}
		if display != "" {
			out = append(out, fmt.Sprintf("- L%d: `%s`", idx+1, truncateSummaryLine(display, 180)))
		}
	}
	return out
}

func isDeclarativeContractHeader(trimmed string) bool {
	lower := strings.ToLower(trimmed)
	for _, prefix := range []string{
		"syntax ", "syntax=", "package ", "service ", "rpc ", "message ", "enum ",
		"type ", "input ", "interface ", "union ", "scalar ", "extend ",
		"query ", "mutation ", "subscription ",
		"@server", "@handler", "@doc", "info(", "info (",
		"get ", "post ", "put ", "delete ", "patch ", "head ", "options ",
		"create table", "create unique index", "create index", "alter table", "create view",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func formatCrossModuleCalls(
	modPath string,
	outCounts map[string]int,
	outEdges map[string][]string,
	inCounts map[string]int,
	inEdges map[string][]string,
) []string {
	var lines []string
	appendDir := func(prefix string, counts map[string]int, edges map[string][]string) {
		targets := make([]string, 0, len(counts))
		for target := range counts {
			if target != "" && target != modPath {
				targets = append(targets, target)
			}
		}
		sort.Slice(targets, func(i, j int) bool {
			if counts[targets[i]] != counts[targets[j]] {
				return counts[targets[i]] > counts[targets[j]]
			}
			return targets[i] < targets[j]
		})
		if len(targets) > modulePackMaxCrossModuleEdges {
			targets = targets[:modulePackMaxCrossModuleEdges]
		}
		for _, target := range targets {
			sample := ""
			if len(edges[target]) > 0 {
				sample = ": " + strings.Join(edges[target], "; ")
			}
			lines = append(lines, fmt.Sprintf("%s `%s` (%d calls)%s", prefix, target, counts[target], sample))
		}
	}
	appendDir("calls ->", outCounts, outEdges)
	appendDir("called-by <-", inCounts, inEdges)
	return lines
}

func formatCrossModuleDeps(outDeps, inDeps map[string]int) []string {
	var lines []string
	formatDir := func(prefix string, counts map[string]int) {
		if len(counts) == 0 {
			return
		}
		targets := make([]string, 0, len(counts))
		for target := range counts {
			if target != "" {
				targets = append(targets, target)
			}
		}
		sort.Slice(targets, func(i, j int) bool {
			if counts[targets[i]] != counts[targets[j]] {
				return counts[targets[i]] > counts[targets[j]]
			}
			return targets[i] < targets[j]
		})
		if len(targets) > 8 {
			targets = targets[:8]
		}
		parts := make([]string, 0, len(targets))
		for _, target := range targets {
			parts = append(parts, fmt.Sprintf("`%s`(%d)", target, counts[target]))
		}
		lines = append(lines, prefix+" "+strings.Join(parts, ", "))
	}
	formatDir("imports ->", outDeps)
	formatDir("imported-by <-", inDeps)
	return lines
}

func cleanCommentText(line string) string {
	s := strings.TrimSpace(line)
	for _, prefix := range []string{"///", "//", "/*", "*/", "*", "#", `"""`, `'''`} {
		s = strings.TrimPrefix(s, prefix)
	}
	s = strings.TrimSuffix(s, "*/")
	return strings.TrimSpace(s)
}

func isBoilerplateComment(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range []string{
		"copyright", "spdx-license", "licensed under", "code generated", "do not edit",
		"go:build", "+build", "nolint", "@author", "all rights reserved",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func canonicalPromptSymbolKind(kind string) string {
	switch kind {
	case "type_alias":
		return "type"
	default:
		return kind
	}
}

func isSummaryCommentLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "/*") ||
		strings.HasPrefix(trimmed, "*") ||
		strings.HasPrefix(trimmed, "*/") ||
		strings.HasPrefix(trimmed, "#") ||
		strings.HasPrefix(trimmed, `"""`) ||
		strings.HasPrefix(trimmed, `'''`)
}

func isLikelyTopLevelDeclaration(trimmed string) bool {
	for _, prefix := range []string{
		"func ", "type ", "export ", "class ", "interface ", "enum ",
		"def ", "async def ", "public ", "protected ", "struct ", "trait ", "fn ", "pub ",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func limitStrings(items []string, limit int) []string {
	if len(items) <= limit {
		return items
	}
	return append(append([]string(nil), items[:limit]...), fmt.Sprintf("+%d", len(items)-limit))
}

func truncateSummaryLine(line string, maxBytes int) string {
	line = strings.TrimRight(line, "\r\n")
	if len(line) <= maxBytes {
		return line
	}
	return truncateUTF8ByBytes(line, maxBytes) + "..."
}

// truncateUTF8ByBytes 按合法 UTF-8 rune 边界安全截断字符串，避免截断中文等多字节字符产生乱码。
func truncateUTF8ByBytes(text string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(text) <= maxBytes {
		return text
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	for end > 0 && !utf8.ValidString(text[:end]) {
		_, size := utf8.DecodeLastRuneInString(text[:end])
		if size <= 0 {
			end--
		} else {
			end -= size
		}
	}
	return text[:end]
}
