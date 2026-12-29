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
	// moduleAggregationMinTarget 控制大中型项目模块聚合的下限目标。
	moduleAggregationMinTarget = 6
	// moduleAggregationBaseMaxTarget 控制中大型多业务子域项目的高信号基础模块聚合上限（16~22 模块 -> 每大仓 4~6 批）。
	moduleAggregationBaseMaxTarget = 18
	// moduleAggregationAdaptiveHardCap 控制超大型多子域项目自适应扩展后的模块硬上限，确保大仓稳定收敛在 4~6 批。
	moduleAggregationAdaptiveHardCap = 22
	// moduleDeclarativeMaxTarget 控制纯模板/声明式契约仓的紧凑模块上限，确保模板仓稳定在 3~4 批并优先覆盖根脚手架与顶层子树。
	moduleDeclarativeMaxTarget = 22
	// moduleDominancePercent 单子目录占比达到该阈值时直接下钻透传，不消耗模块配额。
	moduleDominancePercent = 85
	// moduleFlatSplitMinFiles 扁平仓库触发放宽阈值二次拆分的最小文件数。
	moduleFlatSplitMinFiles = 16
	// moduleSmallRepoThreshold 小型仓库的文件数判定阈值。
	moduleSmallRepoThreshold = 20
	// moduleSmallRepoMaxBuckets 小型仓库的最大模块桶数。
	moduleSmallRepoMaxBuckets = 8
	// moduleMaxSlugLen 模块稳定 ID 的最大 slug 字节长度。
	moduleMaxSlugLen = 56
	// moduleUniformMicroLeafMinSiblings 识别同构细碎叶子目录群（如每表独立小目录）的最小兄弟目录数。
	moduleUniformMicroLeafMinSiblings = 15
	// moduleUniformMicroLeafMaxFiles 同构细碎叶子目录的单目录最大文件数阈值。
	moduleUniformMicroLeafMaxFiles = 3
	// moduleDeclarativeDominantPercent 判定仓库或子树属于纯模板/声明式契约主导的最小声明式文件占比。
	moduleDeclarativeDominantPercent = 70
	// moduleSubdomainMaxSiblings 非同构细碎叶子场景下允许按 2 文件粒度独立拆分的业务子域最大兄弟数。
	moduleSubdomainMaxSiblings = 24
	// moduleTemplateSubdirSplitMinFiles 已拆分模板域内部继续按子目录细分的最小文件数阈值，避免模板域过度碎片化。
	moduleTemplateSubdirSplitMinFiles = 20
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
func aggregateCodeModules(index *codegraph.Index, existingPatterns []domain.Pattern) moduleAggregationResult {
	return aggregateCodeModulesWithRoot("", index, existingPatterns)
}

// aggregateCodeModulesWithRoot 基于 CodeGraph、声明式契约/模板文件与文件头生成代码检测，
// 将候选源码聚合为稳定模块单元。算法 100% 通用（零业务或框架路径硬编码）。
func aggregateCodeModulesWithRoot(root string, index *codegraph.Index, existingPatterns []domain.Pattern) moduleAggregationResult {
	res := moduleAggregationResult{
		FileToModule:   make(map[string]string),
		FilteredReason: make(map[string]string),
	}
	if index == nil {
		return res
	}

	existingPaths := existingSemanticPatternPaths(existingPatterns)
	reach := computeRepoGraphReachability(index)
	fileStats := collectFileSymbolStatsWithReachability(index, reach)

	seenFiles := make(map[string]struct{}, len(index.Files)+len(index.Unindexed))
	candidates := make([]string, 0, len(index.Files)+len(index.Unindexed))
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
		if reason := candidateExcludeReason(root, path); reason != "" {
			res.FilteredReason[path] = reason
			continue
		}
		if sourcecode.IsProcedureSource(path) {
			res.FilteredReason[path] = "procedure or documentation source"
			continue
		}
		stat := fileStats[path]
		if sourcecode.IsDeclarativeContractOrTemplate(path) || isContractIndexLanguage(file.Language) {
			stat.isDeclarative = true
			if stat.exportedSymbols == 0 {
				stat.exportedSymbols = 1
			}
			fileStats[path] = stat
		}
		if stat.meaningfulSymbols == 0 {
			if stat.isDeclarative {
				candidates = append(candidates, path)
				continue
			}
			res.FilteredReason[path] = "no meaningful code symbols in CodeGraph"
			continue
		}
		if !stat.isDeclarative && !stat.hasRoute && !stat.hasComponent && !stat.hasType && !stat.hasCrossFileCall && !stat.hasNonTrivialCallable {
			res.FilteredReason[path] = "trivial accessor symbols without cross-file behavior"
			continue
		}
		if isUpfrontStandaloneScript(path, stat, reach) {
			res.FilteredReason[path] = "standalone unexported self-invoked script"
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
		if reason := candidateExcludeReason(root, path); reason != "" {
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
		if !stat.hasRoute && !stat.hasComponent && !stat.hasType && !stat.hasCrossFileCall && !stat.hasNonTrivialCallable {
			res.FilteredReason[path] = "trivial accessor symbols without cross-file behavior"
			continue
		}
		if isUpfrontStandaloneScript(path, stat, reach) {
			res.FilteredReason[path] = "standalone unexported self-invoked script"
			continue
		}
		candidates = append(candidates, path)
	}
	// 纳入未进入 AST 索引但承载接口契约、数据模式或模板结构的声明式源码（如 .proto/.api/.graphql/.sql/.tpl/.tmpl）。
	for _, rawPath := range index.Unindexed {
		path := normalizeModuleRelPath(rawPath)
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
		if reason := candidateExcludeReason(root, path); reason != "" {
			res.FilteredReason[path] = reason
			continue
		}
		if sourcecode.IsProcedureSource(path) {
			res.FilteredReason[path] = "procedure or documentation source"
			continue
		}
		if !sourcecode.IsDeclarativeContractOrTemplate(path) {
			continue
		}
		st := fileStats[path]
		st.isDeclarative = true
		if st.exportedSymbols == 0 {
			st.exportedSymbols = 1
		}
		fileStats[path] = st
		candidates = append(candidates, path)
	}

	candidates = filterDeadSiblingDirectoriesByRegistryReachability(root, index, candidates, fileStats, existingPaths, reach, res.FilteredReason)
	candidates = filterOrphanedHistoricalResourcesAndDemos(root, index, candidates, fileStats, existingPaths, reach, res.FilteredReason)
	candidates = filterIsolatedDeadDirectories(candidates, fileStats, existingPaths, reach, res.FilteredReason)
	sort.Strings(candidates)
	if len(candidates) == 0 {
		return res
	}

	rawBuckets := partitionDirectoryTreeWithStatsAndReach(candidates, fileStats, reach)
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
	splitDepth   int
}

// partitionDirectoryTreeWithStats 结合目录树扇出度、符号/路由/组件密度与跨文件调用内聚度执行通用自适应模块划分：
//   - 单 Dominant 子目录（占比 >= 85%）自动下钻透传，不浪费模块预算；
//   - 同构细碎叶子目录群（如 >=15 个 <=3 文件且无路由/组件的实体表子目录）自动折叠保留在父模块内；
//   - 含多个独立行为子域（2~14 个高符号/可调用子目录）的业务层自动按子域细分，避免多业务子域坍缩；
//   - 配额竞争时按真实调用连接度与导出行为密度排序，自然抑制孤立示例/辅助工具挤占核心领域配额。
func partitionDirectoryTreeWithStatsAndReach(candidates []string, fileStats map[string]fileSymbolStats, reach *repoGraphReachability) []dirPartitionBucket {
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

	type subtreeMetrics struct {
		files             int
		exportedCallables int
		routes            int
		components        int
		crossCalls        int
		declaratives      int
		reachableFiles    int
		inDegree          int
		entrySeeds        int
		extImporterDirs   int
	}
	hasConnectedGraph := false
	for _, st := range fileStats {
		if st.fileInDegree > 0 || st.entryReachable {
			hasConnectedGraph = true
			break
		}
	}
	// 统计每个候选子树被多少个外部目录导入/调用，用于识别真正的公共底座目录。
	extImporterDirSet := make(map[string]map[string]bool)
	if reach != nil && len(reach.fileEdges) > 0 {
		for _, e := range reach.fileEdges {
			srcDir := filepath.ToSlash(filepath.Dir(e.src))
			if srcDir == "" {
				srcDir = "."
			}
			dstDir := filepath.ToSlash(filepath.Dir(e.dst))
			if dstDir == "" || dstDir == "." || srcDir == dstDir {
				continue
			}
			cur := dstDir
			for cur != "" && cur != "." {
				prefix := cur + "/"
				if srcDir != cur && !strings.HasPrefix(srcDir, prefix) {
					if extImporterDirSet[cur] == nil {
						extImporterDirSet[cur] = make(map[string]bool)
					}
					extImporterDirSet[cur][srcDir] = true
				}
				parent := filepath.ToSlash(filepath.Dir(cur))
				if parent == "" || parent == cur {
					break
				}
				cur = parent
			}
		}
	}
	metricsByDir := make(map[string]subtreeMetrics, len(subtreeFiles))
	for dir, files := range subtreeFiles {
		var m subtreeMetrics
		m.files = len(files)
		for _, f := range files {
			st := fileStats[f]
			m.exportedCallables += st.exportedCallables
			m.routes += st.routeCount
			m.components += st.componentCount
			if st.hasCrossFileCall {
				m.crossCalls++
			}
			if st.isDeclarative {
				m.declaratives++
			}
			if st.entryReachable {
				m.reachableFiles++
			}
			if st.hasProcessEntrypoint || st.hasRoute {
				m.entrySeeds++
			}
			m.inDegree += st.fileInDegree
		}
		m.extImporterDirs = len(extImporterDirSet[dir])
		metricsByDir[dir] = m
	}

	isDeclarativeDominantSubtree := func(dir string) bool {
		m := metricsByDir[dir]
		return m.files > 0 && m.declaratives*100 >= m.files*moduleDeclarativeDominantPercent
	}
	repoIsDeclarative := isDeclarativeDominantSubtree(".")
	hasEntrySeeds := reach != nil && reach.entrySeedCount > 0 && len(reach.entryReachable) > 0 && reach.connectedDirs >= 2

	// isUnreachableDeadSubtree 仅在存在真实入口种子与跨目录连接图的应用仓中，
	// 识别 0 外部入边、0 入口可达、无路由/组件/入口种子/声明式契约的孤立死子树，
	// 防止其凭借庞大死文件数在拆分优先级与配额竞争中挤占路由可达活跃服务。
	isUnreachableDeadSubtree := func(dir string) bool {
		if !hasEntrySeeds {
			return false
		}
		m := metricsByDir[dir]
		if m.files == 0 {
			return false
		}
		return m.reachableFiles == 0 && m.inDegree == 0 && m.extImporterDirs == 0 &&
			m.routes == 0 && m.components == 0 && m.entrySeeds == 0 && m.declaratives == 0
	}

	// isCoreArchitecturalDir 通用识别应用启动、路由、中间件与高入度公共底座目录（零特定业务或框架路径硬编码），
	// 在配额竞争时强制为其预留前排模块槽位，避免核心架构层被大量业务叶子挤出。
	isCoreArchitecturalDir := func(dir string) bool {
		m := metricsByDir[dir]
		if m.files == 0 || isUnreachableDeadSubtree(dir) {
			return false
		}
		if m.routes > 0 || m.entrySeeds > 0 {
			return true
		}
		if m.extImporterDirs >= 2 {
			return true
		}
		base := strings.ToLower(filepath.Base(dir))
		if isArchitecturalRoleDirName(base) && (m.exportedCallables > 0 || m.declaratives > 0 || m.components > 0 || m.inDegree > 0 || len(fileStats) == 0) {
			return true
		}
		return false
	}

	// isUniformMicroLeafFanout 检测大量同构微型代码叶子目录（如 20~30 个每表 3 文件模型目录），防止碎片化爆炸；
	// 声明式/模板目录树（如纯 .tpl/.tmpl 模板仓）每个子目录承载独立模板域职责，绝不作为同构代码实体叶子折叠。
	isUniformMicroLeafFanout := func(chList []string) bool {
		if len(chList) < moduleUniformMicroLeafMinSiblings {
			return false
		}
		microLeaves := 0
		for _, ch := range chList {
			m := metricsByDir[ch]
			if len(children[ch]) == 0 && m.files <= moduleUniformMicroLeafMaxFiles && m.routes == 0 && m.components == 0 && m.declaratives == 0 {
				microLeaves++
			}
		}
		return microLeaves*100 >= len(chList)*80
	}

	// childQualifiesAsSubdomain 判断子目录是否构成值得独立成模块的业务/模板/契约子域。
	childQualifiesAsSubdomain := func(parentDir, ch string, siblingCount, minChildThreshold int, isRootSplit bool) bool {
		m := metricsByDir[ch]
		// 应用启动、路由、中间件与公共底座目录不受兄弟数阈值挤压，始终具备进入前排槽位竞争的资格。
		if isCoreArchitecturalDir(ch) {
			return m.files >= 1
		}
		// 应用仓存在入口种子时，0 入度入口不可达死子树不再继续下钻细分，且仅在无可达竞争压力时才保留单桶。
		if isUnreachableDeadSubtree(parentDir) {
			return false
		}
		if isUnreachableDeadSubtree(ch) {
			return m.files >= max(minChildThreshold*2, 8)
		}
		if m.files >= minChildThreshold {
			return true
		}
		if m.routes > 0 || m.components > 0 {
			return m.files >= 1 && siblingCount <= moduleSubdomainMaxSiblings
		}
		// 纯模板或声明式契约子树：在顶层目录树（含单主目录透传后的模板根）按自然子目录独立分域；
		// 已划分出的模板域内部仅当规模较大时才继续下钻，兼顾覆盖深度与域内聚。
		if isDeclarativeDominantSubtree(ch) {
			if isRootSplit {
				return m.files >= 1
			}
			return metricsByDir[parentDir].files >= moduleTemplateSubdirSplitMinFiles && m.files >= 2
		}
		// 非同构微叶的业务子域（2~24 个兄弟子目录）且具备真实可调用行为或契约时，允许以 2 文件粒度独立拆分。
		if siblingCount >= 2 && siblingCount <= moduleSubdomainMaxSiblings {
			if m.files >= 2 && (m.exportedCallables > 0 || m.declaratives > 0 || len(fileStats) == 0) {
				return true
			}
			if m.files == 1 && m.exportedCallables >= 2 && m.crossCalls > 0 {
				return true
			}
		}
		return false
	}

	// subtreeDomainScore 评估子树的领域重要度：优先保留应用启动/路由/中间件/公共底座、入口可达与高入度核心业务域，
	// 对 0 入度且入口不可达的孤立死子树强降权封顶，防止死代码凭借文件数量挤占核心领域配额。
	subtreeDomainScore := func(ch string) int {
		m := metricsByDir[ch]
		score := m.files*2 + m.exportedCallables*4 + m.routes*14 + m.components*10 + m.crossCalls*6 + m.declaratives*3 + m.reachableFiles*10 + min(m.inDegree, 24)*4 + m.entrySeeds*16 + min(m.extImporterDirs, 8)*10
		if isCoreArchitecturalDir(ch) {
			score += 40
		}
		if isUnreachableDeadSubtree(ch) {
			return max(1, min(score/10, 8))
		}
		if hasConnectedGraph && m.inDegree == 0 && m.reachableFiles == 0 && m.routes == 0 && m.components == 0 && m.declaratives == 0 && m.entrySeeds == 0 {
			score /= 4
		} else if len(fileStats) > 0 && m.crossCalls == 0 && m.routes == 0 && m.components == 0 && m.declaratives == 0 && m.entrySeeds == 0 && m.files <= 3 && !isCoreArchitecturalDir(ch) {
			score /= 3
		}
		return score
	}

	total := len(candidates)
	maxModules, minChild := modulePartitionTargets(total, len(direct), isDeclarativeDominantSubtree("."))

	buckets := []dirPartitionBucket{{
		path:         ".",
		files:        append([]string(nil), subtreeFiles["."]...),
		splittableAt: ".",
		splitDepth:   0,
	}}

	splitLoop := func(minChildThreshold int) {
		for {
			bestIdx := -1
			bestScore := -1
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
					if bestAction != "descend" || len(b.files) > bestScore {
						bestIdx = i
						bestScore = len(b.files)
						bestAction = "descend"
					}
					continue
				}
				if bestAction == "descend" || len(buckets) >= maxModules {
					continue
				}
				if isUniformMicroLeafFanout(chList) {
					continue
				}
				// 应用仓存在入口种子时，0 入度入口不可达死子树不再继续下钻消耗模块配额。
				if isUnreachableDeadSubtree(sd) {
					continue
				}

				major := make([]string, 0, len(chList))
				coreCount := 0
				liveMajorCount := 0
				liveFiles := 0
				reachableFiles := 0
				for _, ch := range chList {
					if childQualifiesAsSubdomain(sd, ch, len(chList), minChildThreshold, b.splitDepth == 0) {
						major = append(major, ch)
						if isCoreArchitecturalDir(ch) {
							coreCount++
						}
						if !isUnreachableDeadSubtree(ch) {
							liveMajorCount++
							liveFiles += len(subtreeFiles[ch])
							reachableFiles += metricsByDir[ch].reachableFiles
						}
					}
				}
				splitPriority := liveMajorCount*16 + liveFiles + reachableFiles*6 + coreCount*24
				if liveMajorCount == 0 {
					splitPriority = len(major)*2 + min(len(b.files), 10)
				}
				// 模板/声明式仓严格按广度优先（浅层优先）拆分，确保根脚手架与顶层子树必先占满前排配额，防止单一深子树吃光配额。
				if repoIsDeclarative {
					depthBonus := max(0, (4-b.splitDepth)*1000)
					splitPriority += depthBonus
				}
				if len(major) >= 2 {
					if splitPriority > bestScore {
						bestIdx = i
						bestScore = splitPriority
						bestAction = "split"
					}
				} else if len(major) == 1 {
					restCount := len(b.files) - len(subtreeFiles[major[0]])
					if restCount >= minChildThreshold && splitPriority > bestScore {
						bestIdx = i
						bestScore = splitPriority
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
				// 透传保护：同级应用启动/路由/中间件/公共底座目录（如根 `cmd/` 与 >=85% 的 `internal/` 并列）
				// 在配额允许时单独保留为独立核心槽位，绝不被大主目录透传吞并。
				var protectedSiblings []string
				for _, ch := range chList {
					if ch == largestCh {
						continue
					}
					if isCoreArchitecturalDir(ch) {
						protectedSiblings = append(protectedSiblings, ch)
						continue
					}
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
				availSlots := maxModules - len(buckets) - 1 // 预留 1 个槽位给 largestCh 本身
				if availSlots < 0 {
					availSlots = 0
				}
				if len(protectedSiblings) > availSlots {
					sort.Slice(protectedSiblings, func(i, j int) bool {
						si, sj := subtreeDomainScore(protectedSiblings[i]), subtreeDomainScore(protectedSiblings[j])
						if si != sj {
							return si > sj
						}
						return protectedSiblings[i] < protectedSiblings[j]
					})
					for _, dropped := range protectedSiblings[availSlots:] {
						minorFiles = append(minorFiles, subtreeFiles[dropped]...)
					}
					protectedSiblings = protectedSiblings[:availSlots]
				}
				for _, ch := range protectedSiblings {
					buckets = append(buckets, dirPartitionBucket{
						path:         ch,
						files:        append([]string(nil), subtreeFiles[ch]...),
						splittableAt: ch,
						splitDepth:   b.splitDepth + 1,
					})
				}
				merged := append([]string(nil), subtreeFiles[largestCh]...)
				merged = append(merged, minorFiles...)
				buckets = append(buckets, dirPartitionBucket{
					path:         largestCh,
					files:        merged,
					splittableAt: largestCh,
					splitDepth:   b.splitDepth,
				})
				continue
			}

			major := make([]string, 0, len(chList))
			majorSet := make(map[string]struct{}, len(chList))
			for _, ch := range chList {
				if childQualifiesAsSubdomain(sd, ch, len(chList), minChildThreshold, b.splitDepth == 0) {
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
				keepN := max(1, slots-1)
				if keepN > len(major) {
					keepN = len(major)
				}
				sortMajor := func(items []string) {
					sort.Slice(items, func(i, j int) bool {
						si, sj := subtreeDomainScore(items[i]), subtreeDomainScore(items[j])
						if si != sj {
							return si > sj
						}
						li, lj := len(subtreeFiles[items[i]]), len(subtreeFiles[items[j]])
						if li != lj {
							return li > lj
						}
						return items[i] < items[j]
					})
				}
				// 三层配额优先级：1) 应用启动/路由/中间件/公共底座目录预留前排槽位；2) 入口可达/高入度活跃业务域；
				// 3) 仅当仍有剩余空槽时才分配给 0 入度入口不可达死子树，杜绝死子树挤占活跃服务槽位。
				var coreMajor, liveMajor, deadMajor []string
				for _, ch := range major {
					switch {
					case isCoreArchitecturalDir(ch):
						coreMajor = append(coreMajor, ch)
					case isUnreachableDeadSubtree(ch):
						deadMajor = append(deadMajor, ch)
					default:
						liveMajor = append(liveMajor, ch)
					}
				}
				sortMajor(coreMajor)
				sortMajor(liveMajor)
				sortMajor(deadMajor)

				coreReserveCap := max(1, (keepN+1)/2)
				if len(liveMajor) < keepN-coreReserveCap {
					coreReserveCap = keepN - len(liveMajor)
				}
				takeCore := min(len(coreMajor), coreReserveCap)
				selected := make([]string, 0, keepN)
				selected = append(selected, coreMajor[:takeCore]...)

				remain := keepN - len(selected)
				takeLive := min(len(liveMajor), remain)
				selected = append(selected, liveMajor[:takeLive]...)

				if len(selected) < keepN && takeCore < len(coreMajor) {
					extraCore := min(len(coreMajor)-takeCore, keepN-len(selected))
					selected = append(selected, coreMajor[takeCore:takeCore+extraCore]...)
					takeCore += extraCore
				}

				takeDead := 0
				if len(selected) < keepN && len(deadMajor) > 0 {
					takeDead = min(len(deadMajor), keepN-len(selected))
					selected = append(selected, deadMajor[:takeDead]...)
				}

				for _, ch := range coreMajor[takeCore:] {
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
				for _, ch := range liveMajor[takeLive:] {
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
				for _, ch := range deadMajor[takeDead:] {
					minorFiles = append(minorFiles, subtreeFiles[ch]...)
				}
				major = selected
				sort.Strings(major)
			}

			for _, ch := range major {
				buckets = append(buckets, dirPartitionBucket{
					path:         ch,
					files:        append([]string(nil), subtreeFiles[ch]...),
					splittableAt: ch,
					splitDepth:   b.splitDepth + 1,
				})
			}
			if len(minorFiles) > 0 {
				buckets = append(buckets, dirPartitionBucket{
					path:         sd,
					files:        minorFiles,
					splittableAt: "",
					splitDepth:   b.splitDepth + 1,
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

func isContractIndexLanguage(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "protobuf", "graphql", "openapi":
		return true
	default:
		return false
	}
}

// modulePartitionTargets 按仓库文件规模、目录多样性与声明式/模板占比自适应计算候选模块覆盖预算与最小子目录阈值。
// 收紧大型代码仓至 16~22 个高信号核心模块（4~6 批）、模板/声明式仓至 <=22 模块（3~4 批），兼顾全覆盖与极低 Agent 批次数。
func modulePartitionTargets(totalFiles, distinctDirs int, isDeclarativeDominant bool) (maxModules, minChild int) {
	if isDeclarativeDominant {
		// 纯模板/声明式契约仓按目录树自然分域，同时控制在紧凑上限内，确保 3~4 批覆盖根脚手架与顶层子树。
		maxModules = max(1, min(moduleDeclarativeMaxTarget, max(distinctDirs, moduleSmallRepoMaxBuckets)))
		return maxModules, 1
	}
	if totalFiles <= moduleSmallRepoThreshold {
		maxModules = max(1, min(moduleSmallRepoMaxBuckets, distinctDirs))
		return maxModules, 1
	}
	computed := int(math.Round(math.Sqrt(float64(totalFiles)) * 1.0))
	if distinctDirs > computed {
		dirDriven := int(math.Round(math.Sqrt(float64(totalFiles)) * 1.5))
		computed = min(distinctDirs, max(computed, dirDriven))
	}
	adaptiveCap := moduleAggregationBaseMaxTarget
	if totalFiles > 400 {
		extra := (totalFiles - 400 + 199) / 200
		adaptiveCap = min(moduleAggregationAdaptiveHardCap, moduleAggregationBaseMaxTarget+extra)
	}
	if distinctDirs > adaptiveCap && totalFiles >= 150 {
		dirBoost := min(moduleAggregationAdaptiveHardCap, moduleAggregationBaseMaxTarget+(distinctDirs-moduleAggregationBaseMaxTarget)/6)
		if dirBoost > adaptiveCap {
			adaptiveCap = dirBoost
		}
	}
	maxModules = max(moduleAggregationMinTarget, min(adaptiveCap, computed))
	minChild = max(3, min(8, totalFiles/(maxModules*3)))
	return maxModules, minChild
}

// isArchitecturalRoleDirName 通用识别跨语言标准应用启动、路由、中间件与公共底座目录名（零特定业务或框架硬编码）。
func isArchitecturalRoleDirName(lowerBase string) bool {
	switch lowerBase {
	case "cmd", "boot", "bootstrap", "startup", "entry", "entrypoint", "entrypoints",
		"app", "server", "router", "routers", "routes", "route", "routing",
		"middleware", "middlewares", "interceptor", "interceptors", "filter", "filters", "guard", "guards",
		"pkg", "core", "common", "shared", "base", "foundation", "infra", "infrastructure",
		"framework", "runtime", "platform", "kernel", "svc", "config", "configs",
		"store", "stores", "composables":
		return true
	default:
		return false
	}
}

// isUpfrontStandaloneScript 判断文件是否为跨语言未导出、0 入度、顶层自调用的独立一次性脚本，
// 将其前移至模块候选池过滤（同时保护真正向应用内部模块接线的 Node/TS 应用启动入口如 src/server/index.ts）。
func isUpfrontStandaloneScript(path string, stat fileSymbolStats, reach *repoGraphReachability) bool {
	if !stat.standaloneScriptOnly || stat.fileInDegree > 0 || stat.isDeclarative || stat.hasRoute || stat.hasComponent {
		return false
	}
	if isScriptOrToolPath(path) {
		return true
	}
	outDeg := 0
	if reach != nil {
		outDeg = reach.fileOutDegree[path]
	}
	if !stat.hasCrossFileCall && outDeg == 0 {
		return true
	}
	// 无跨文件符号调用（仅零散导入或未向应用核心模块接线）也视为独立脚本。
	return !stat.hasCrossFileCall
}

func isScriptOrToolPath(path string) bool {
	dir := strings.ToLower(filepath.ToSlash(filepath.Dir(path)))
	if dir == "" || dir == "." {
		return false
	}
	for _, seg := range strings.Split(dir, "/") {
		switch seg {
		case "scripts", "script", "tools", "hack", "tasks", "cron", "jobs", "adhoc", "bin":
			return true
		}
	}
	return false
}

type fileSymbolStats struct {
	meaningfulSymbols     int
	exportedSymbols       int
	exportedCallables     int
	routeCount            int
	componentCount        int
	hasRoute              bool
	hasComponent          bool
	hasType               bool
	hasCrossFileCall      bool
	hasNonTrivialCallable bool
	hasProcessEntrypoint  bool
	standaloneScriptOnly  bool
	isDeclarative         bool
	fileInDegree          int
	entryReachable        bool
	entryDistance         int
}

type graphFileEdge struct {
	src string
	dst string
}

// repoGraphReachability 汇总全仓 CodeGraph 的文件级入度、符号最大入度与入口可达性（BFS 跳数）。
type repoGraphReachability struct {
	connectedDirs   int
	entrySeedCount  int
	fileInDegree    map[string]int
	fileOutDegree   map[string]int
	maxNodeInDegree map[string]int
	nodeInDegree    map[string]int
	entryReachable  map[string]bool
	entryDistance   map[string]int
	fileEdges       []graphFileEdge
}

func computeRepoGraphReachability(index *codegraph.Index) *repoGraphReachability {
	r := &repoGraphReachability{
		fileInDegree:    make(map[string]int),
		fileOutDegree:   make(map[string]int),
		maxNodeInDegree: make(map[string]int),
		nodeInDegree:    make(map[string]int),
		entryReachable:  make(map[string]bool),
		entryDistance:   make(map[string]int),
	}
	if index == nil {
		return r
	}

	nodeByID := make(map[string]codegraph.Node, len(index.Nodes))
	for _, node := range index.Nodes {
		if node.ID != "" {
			nodeByID[node.ID] = node
		}
		if node.CrossFileInDegree > 0 {
			r.nodeInDegree[node.ID] = node.CrossFileInDegree
		}
	}

	outAdj := make(map[string]map[string]bool)
	seenEdge := make(map[string]bool)
	connectedDirSet := make(map[string]bool)
	addFileEdge := func(srcPath, dstPath string) {
		if srcPath == "" || dstPath == "" || srcPath == dstPath {
			return
		}
		key := srcPath + "\x00" + dstPath
		if seenEdge[key] {
			return
		}
		seenEdge[key] = true
		if outAdj[srcPath] == nil {
			outAdj[srcPath] = make(map[string]bool)
		}
		outAdj[srcPath][dstPath] = true
		r.fileOutDegree[srcPath]++
		r.fileInDegree[dstPath]++
		r.fileEdges = append(r.fileEdges, graphFileEdge{src: srcPath, dst: dstPath})

		srcDir := filepath.ToSlash(filepath.Dir(srcPath))
		dstDir := filepath.ToSlash(filepath.Dir(dstPath))
		if srcDir != dstDir {
			connectedDirSet[srcDir] = true
			connectedDirSet[dstDir] = true
		}
	}

	enforceDepFilter := index.Dependencies != nil
	fileDeps, dirDeps := buildVerifiedDependencySets(index.Dependencies)
	for _, dep := range index.Dependencies {
		addFileEdge(normalizeModuleRelPath(dep.Source), normalizeModuleRelPath(dep.Target))
	}

	computedNodeIn := make(map[string]int)
	seenCall := make(map[string]bool, len(index.Calls))
	for _, call := range index.Calls {
		key := call.Source + "\x00" + call.Target
		if seenCall[key] {
			continue
		}
		seenCall[key] = true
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
		if enforceDepFilter && !isDependencyBackedCall(srcPath, dstPath, fileDeps, dirDeps) {
			continue
		}
		computedNodeIn[dst.ID]++
		addFileEdge(srcPath, dstPath)
	}
	for id, deg := range computedNodeIn {
		if deg > r.nodeInDegree[id] {
			r.nodeInDegree[id] = deg
		}
	}
	for _, node := range index.Nodes {
		p := normalizeModuleRelPath(node.Path)
		if p == "" {
			continue
		}
		if deg := r.nodeInDegree[node.ID]; deg > r.maxNodeInDegree[p] {
			r.maxNodeInDegree[p] = deg
		}
	}

	r.connectedDirs = len(connectedDirSet)

	// 入口种子：路由、前端组件，以及跨语言进程入口（如 Go/Rust/C/C++/Java/Kotlin/C#/Python 的 main）。
	seedSet := make(map[string]bool)
	for _, node := range index.Nodes {
		p := normalizeModuleRelPath(node.Path)
		if p == "" {
			continue
		}
		if node.Kind == "route" || node.Kind == "component" {
			seedSet[p] = true
			continue
		}
		if isCallableCodeGraphKind(node.Kind) && sourcecode.IsProcessEntrypointSymbol(p, sourcecode.Symbol{
			Name:      node.Name,
			Kind:      node.Kind,
			Line:      node.Line,
			Signature: node.Signature,
			Exported:  node.Exported,
		}) {
			seedSet[p] = true
		}
	}

	r.entrySeedCount = len(seedSet)
	if len(seedSet) == 0 {
		return r
	}
	queue := make([]string, 0, len(seedSet))
	for seed := range seedSet {
		queue = append(queue, seed)
	}
	sort.Strings(queue)
	for _, seed := range queue {
		r.entryReachable[seed] = true
		r.entryDistance[seed] = 0
	}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		nextDist := r.entryDistance[cur] + 1
		nexts := make([]string, 0, len(outAdj[cur]))
		for dst := range outAdj[cur] {
			if !r.entryReachable[dst] {
				nexts = append(nexts, dst)
			}
		}
		sort.Strings(nexts)
		for _, dst := range nexts {
			r.entryReachable[dst] = true
			r.entryDistance[dst] = nextDist
			queue = append(queue, dst)
		}
	}
	return r
}

// filterIsolatedDeadDirectories 在存在真实入口种子与跨目录图边的应用仓库中，
// 仅跳过叶子级、0 外部入度、入口不可达且无导出 API 的纯未导出/独立一次性脚本目录；
// 严禁在无入口种子时（如纯公共库、动态路由前端、Node/TS 服务）或对含导出符号的库/插件目录及高层祖先目录做物理删除。
func filterIsolatedDeadDirectories(
	candidates []string,
	fileStats map[string]fileSymbolStats,
	existingPaths map[string]bool,
	reach *repoGraphReachability,
	filteredReasons map[string]string,
) []string {
	if len(candidates) == 0 || reach == nil || reach.connectedDirs < 2 || reach.entrySeedCount == 0 || len(reach.entryReachable) == 0 {
		return candidates
	}

	directFiles := make(map[string][]string)
	hasChildCandidateDir := make(map[string]bool)
	for _, f := range candidates {
		dir := filepath.ToSlash(filepath.Dir(f))
		if dir == "" || dir == "." {
			continue
		}
		directFiles[dir] = append(directFiles[dir], f)
		cur := dir
		for {
			parent := filepath.ToSlash(filepath.Dir(cur))
			if parent == "" || parent == "." || parent == cur {
				break
			}
			hasChildCandidateDir[parent] = true
			cur = parent
		}
	}
	if len(directFiles) == 0 {
		return candidates
	}

	leafDirs := make([]string, 0, len(directFiles))
	for d := range directFiles {
		// 严禁对包含嵌套候选子目录的高层祖先目录（如 pkg/src/internal）整棵清空。
		if hasChildCandidateDir[d] {
			continue
		}
		leafDirs = append(leafDirs, d)
	}
	sort.Strings(leafDirs)

	deadFiles := make(map[string]bool)
	for _, dir := range leafDirs {
		files := directFiles[dir]
		if len(files) == 0 {
			continue
		}
		protected := false
		allPureUnexportedOrScript := true
		for _, f := range files {
			st := fileStats[f]
			if existingPaths[f] || st.isDeclarative || st.hasRoute || st.hasComponent || st.hasProcessEntrypoint || reach.entryReachable[f] {
				protected = true
				break
			}
			// 含导出符号的公共库、独立插件或动态加载模块绝不物理删除（仅在配额竞争时排序降权）。
			if !st.standaloneScriptOnly && (st.exportedSymbols > 0 || st.exportedCallables > 0) {
				allPureUnexportedOrScript = false
				break
			}
		}
		if protected || !allPureUnexportedOrScript {
			continue
		}

		prefix := dir + "/"
		inLeafDir := func(p string) bool {
			return filepath.ToSlash(filepath.Dir(p)) == dir || strings.HasPrefix(p, prefix)
		}
		extIn := 0
		for _, e := range reach.fileEdges {
			if !inLeafDir(e.src) && inLeafDir(e.dst) {
				extIn++
				break
			}
		}
		if extIn > 0 {
			continue
		}
		for _, f := range files {
			deadFiles[f] = true
			if filteredReasons != nil {
				filteredReasons[f] = "isolated 0-in-degree unreachable directory"
			}
		}
	}

	if len(deadFiles) == 0 {
		return candidates
	}
	kept := make([]string, 0, len(candidates)-len(deadFiles))
	for _, f := range candidates {
		if !deadFiles[f] {
			kept = append(kept, f)
		}
	}
	return kept
}

func collectFileSymbolStatsWithReachability(index *codegraph.Index, reach *repoGraphReachability) map[string]fileSymbolStats {
	stats := make(map[string]fileSymbolStats)
	if index == nil {
		return stats
	}
	nodeByID := make(map[string]codegraph.Node, len(index.Nodes))
	for _, node := range index.Nodes {
		nodeByID[node.ID] = node
	}
	enforceDepFilter := index.Dependencies != nil
	fileDeps, dirDeps := buildVerifiedDependencySets(index.Dependencies)
	crossFileFiles := make(map[string]bool)
	for _, call := range index.Calls {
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
		if enforceDepFilter && !isDependencyBackedCall(srcPath, dstPath, fileDeps, dirDeps) {
			continue
		}
		crossFileFiles[srcPath] = true
		crossFileFiles[dstPath] = true
	}

	type scriptTrack struct {
		callables         int
		standaloneScripts int
		exportedTypes     int
	}
	tracks := make(map[string]scriptTrack)

	for _, node := range index.Nodes {
		path := normalizeModuleRelPath(node.Path)
		if path == "" {
			continue
		}
		if !isMeaningfulCodeGraphKind(node.Kind) {
			continue
		}
		st := stats[path]
		tr := tracks[path]
		st.meaningfulSymbols++
		if node.Exported || node.Kind == "route" || node.Kind == "component" {
			st.exportedSymbols++
		}
		if node.Kind == "route" {
			st.routeCount++
			st.hasRoute = true
		}
		if node.Kind == "component" {
			st.componentCount++
			st.hasComponent = true
		}
		if isTypeCodeGraphKind(node.Kind) {
			st.hasType = true
			if node.Exported {
				tr.exportedTypes++
			}
		}
		if isCallableCodeGraphKind(node.Kind) {
			tr.callables++
			crossIn := node.CrossFileInDegree
			fileHasExtIn := false
			if reach != nil {
				if reach.nodeInDegree[node.ID] > crossIn {
					crossIn = reach.nodeInDegree[node.ID]
				}
				fileHasExtIn = reach.fileInDegree[path] > 0
			}
			sym := sourcecode.Symbol{
				Name:                     node.Name,
				Kind:                     node.Kind,
				Line:                     node.Line,
				Signature:                node.Signature,
				Exported:                 node.Exported || node.Kind == "route" || node.Kind == "component",
				TopLevelSelfInvoked:      node.TopLevelSelfInvoked,
				CrossFileInDegree:        crossIn,
				FileHasExternalImporters: fileHasExtIn,
			}
			if sourcecode.IsProcessEntrypointSymbol(path, sym) {
				st.hasProcessEntrypoint = true
			}
			isStandalone := sourcecode.IsStandaloneScriptEntrypointSymbol(path, sym)
			if isStandalone {
				tr.standaloneScripts++
			}
			if !isTrivialAccessorSymbol(node.Name) {
				st.hasNonTrivialCallable = true
				if !isStandalone && (node.Exported || node.Kind == "route" || node.Kind == "component") {
					st.exportedCallables++
				}
			}
		}
		if crossFileFiles[path] {
			st.hasCrossFileCall = true
		}
		if reach != nil {
			st.fileInDegree = reach.fileInDegree[path]
			st.entryReachable = reach.entryReachable[path]
			st.entryDistance = reach.entryDistance[path]
		}
		stats[path] = st
		tracks[path] = tr
	}
	for path, tr := range tracks {
		st := stats[path]
		if tr.callables > 0 && tr.callables == tr.standaloneScripts && tr.exportedTypes == 0 && st.exportedCallables == 0 && !st.hasRoute && !st.hasComponent {
			st.standaloneScriptOnly = true
			stats[path] = st
		}
	}
	return stats
}

func buildVerifiedDependencySets(deps []codegraph.Dependency) (fileDeps map[string]map[string]bool, dirDeps map[string]map[string]bool) {
	fileDeps = make(map[string]map[string]bool, len(deps))
	directDirDeps := make(map[string]map[string]bool, len(deps))
	dirDeps = make(map[string]map[string]bool, len(deps))
	for _, dep := range deps {
		srcPath := normalizeModuleRelPath(dep.Source)
		dstPath := normalizeModuleRelPath(dep.Target)
		if srcPath == "" || dstPath == "" || srcPath == dstPath {
			continue
		}
		if fileDeps[srcPath] == nil {
			fileDeps[srcPath] = make(map[string]bool)
		}
		fileDeps[srcPath][dstPath] = true

		srcDir := filepath.ToSlash(filepath.Dir(srcPath))
		dstDir := filepath.ToSlash(filepath.Dir(dstPath))
		if srcDir == dstDir {
			continue
		}
		if directDirDeps[srcDir] == nil {
			directDirDeps[srcDir] = make(map[string]bool)
		}
		directDirDeps[srcDir][dstDir] = true
		if dirDeps[srcDir] == nil {
			dirDeps[srcDir] = make(map[string]bool)
		}
		dirDeps[srcDir][dstDir] = true
	}

	// 计算目录级 2-hop 有向传递依赖闭包：兼容工厂/服务层返回跨包类型后的链式方法调用（如 A -> B -> C），
	// 同时严格阻断无声明依赖链支撑的同名方法与鸭子类型 interface-impl 跨包误连假边。
	for srcDir, mids := range directDirDeps {
		for midDir := range mids {
			for dstDir := range directDirDeps[midDir] {
				if dstDir == srcDir {
					continue
				}
				if dirDeps[srcDir] == nil {
					dirDeps[srcDir] = make(map[string]bool)
				}
				dirDeps[srcDir][dstDir] = true
			}
		}
	}
	return fileDeps, dirDeps
}

// isDependencyBackedCall 校验跨文件符号调用是否位于同目录（同包）或具有真实 import 依赖图支撑。
func isDependencyBackedCall(srcPath, dstPath string, fileDeps, dirDeps map[string]map[string]bool) bool {
	srcDir := filepath.ToSlash(filepath.Dir(srcPath))
	dstDir := filepath.ToSlash(filepath.Dir(dstPath))
	if srcDir == dstDir {
		return true
	}
	if fileDeps[srcPath][dstPath] {
		return true
	}
	return dirDeps[srcDir][dstDir]
}

func isMeaningfulCodeGraphKind(kind string) bool {
	switch kind {
	case "function", "method", "route", "component", "struct", "interface", "class", "type_alias", "enum", "trait", "protocol":
		return true
	default:
		return false
	}
}

func isTypeCodeGraphKind(kind string) bool {
	switch kind {
	case "struct", "interface", "class", "type_alias", "enum", "trait", "protocol", "component":
		return true
	default:
		return false
	}
}

func isCallableCodeGraphKind(kind string) bool {
	switch kind {
	case "function", "method", "route", "component":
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
	Index            *codegraph.Index
	Aggregation      moduleAggregationResult
	ChangedPaths     map[string]bool
	UnchangedPaths   map[string]bool
	DeletedPaths     []string
	PendingModules   map[string]bool
	PendingFilePaths map[string]bool
	FocusScopePaths  map[string]bool
	Patterns         []domain.Pattern
	SigDiff          *codegraph.SignatureDiff
	Mode             config.SemanticMode
	SemanticCfg      config.SemanticConfig
	Force            bool
	Initial          bool
	ExplicitSemantic bool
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
			if req.UnchangedPaths[file] {
				continue
			}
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

func candidateExcludeReason(root, path string) string {
	if strings.TrimSpace(root) != "" {
		return sourcecode.GeneratedFileExcludeReason(root, path)
	}
	return sourcecode.DeterministicExcludeReason(path)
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
