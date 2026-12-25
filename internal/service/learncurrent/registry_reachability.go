package learncurrent

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	// registryReachabilityMinSiblings 触发通用入口/配置注册表可达性去死模块的最小兄弟子目录数。
	registryReachabilityMinSiblings = 10
	// registryReachabilityMinReferenced 触发去死模块所需的最小被入口/路由/配置源码引用兄弟目录数（纯公共库无接线时绝不触发）。
	registryReachabilityMinReferenced = 3
	// registryWiringFileMaxReadBytes 扫描单份入口/路由/配置源码文件时的最大读取字节上限。
	registryWiringFileMaxReadBytes = 256 * 1024
)

// filterDeadSiblingDirectoriesByRegistryReachability 执行两项 100% 通用的目录级去死代码净化：
//  1. 孤立备份/副本目录：目录名含空格或明显备份后缀（如 `copy`/`_before`/`-old`/`_bak`/`-backup`），
//     且 0 外部入边、0 未注释引用时直接移出候选池；
//  2. 通用入口/配置注册表可达性去死兄弟目录：当某父目录含 >=10 个候选兄弟子目录，
//     且仓内入口/路由/配置源码（剥离注释后）通过静态 import 或字符串路径/动态 import/注册表引用了 >=3 个兄弟目录时，
//     将 0 内部入边且 0 未注释引用的死兄弟目录移出模块候选池；纯公共库无入口接线时绝不触发误杀。
func filterDeadSiblingDirectoriesByRegistryReachability(
	root string,
	index *codegraph.Index,
	candidates []string,
	fileStats map[string]fileSymbolStats,
	existingPaths map[string]bool,
	reach *repoGraphReachability,
	filteredReasons map[string]string,
) []string {
	if len(candidates) == 0 {
		return candidates
	}

	// 1. 收集每个候选文件所在目录及其所有祖先目录的直接子目录映射。
	//    parentSiblings[P][C] = 属于子目录 C 子树下的全部候选文件。
	parentSiblings := make(map[string]map[string][]string)
	candidateDirSubtree := make(map[string][]string)
	for _, f := range candidates {
		dir := filepath.ToSlash(filepath.Dir(f))
		if dir == "" || dir == "." {
			continue
		}
		cur := dir
		for cur != "" && cur != "." {
			candidateDirSubtree[cur] = append(candidateDirSubtree[cur], f)
			parent := filepath.ToSlash(filepath.Dir(cur))
			if parent == "" || parent == cur {
				parent = "."
			}
			if parentSiblings[parent] == nil {
				parentSiblings[parent] = make(map[string][]string)
			}
			parentSiblings[parent][cur] = append(parentSiblings[parent][cur], f)
			if parent == "." {
				break
			}
			cur = parent
		}
	}

	hasExternalInEdge := func(dir string) bool {
		if reach == nil || len(reach.fileEdges) == 0 {
			return false
		}
		prefix := dir + "/"
		inDir := func(p string) bool {
			return filepath.ToSlash(filepath.Dir(p)) == dir || strings.HasPrefix(p, prefix)
		}
		for _, e := range reach.fileEdges {
			if !inDir(e.src) && inDir(e.dst) {
				return true
			}
		}
		return false
	}

	dirProtected := func(files []string) bool {
		for _, f := range files {
			if existingPaths[f] || fileStats[f].hasProcessEntrypoint {
				return true
			}
		}
		return false
	}

	// 仅在存在真实需要扫描的目标（>=10 兄弟父目录 或 存在疑似备份名目录）时才读取入口/路由/配置源码。
	var largeParents []string
	for parent, sibMap := range parentSiblings {
		if len(sibMap) >= registryReachabilityMinSiblings {
			largeParents = append(largeParents, parent)
		}
	}
	sort.Strings(largeParents)

	var backupDirs []string
	for dir := range candidateDirSubtree {
		if hasBackupOrCopyDirName(filepath.Base(dir)) {
			backupDirs = append(backupDirs, dir)
		}
	}
	sort.Strings(backupDirs)

	if len(largeParents) == 0 && len(backupDirs) == 0 {
		return candidates
	}

	// 加载仓内入口/路由/配置接线文件的去注释源码（延迟按需加载一次，复用给所有父目录检查）。
	wiringSources := loadStrippedWiringSources(root, index, fileStats, reach, largeParents)

	deadFiles := make(map[string]string)

	// 2. 排除 0 外部入边且 0 未注释引用的明显备份/副本孤立目录（含空格、copy、_before、-old 等后缀）。
	for _, dir := range backupDirs {
		files := candidateDirSubtree[dir]
		if len(files) == 0 || dirProtected(files) || hasExternalInEdge(dir) {
			continue
		}
		parent := filepath.ToSlash(filepath.Dir(dir))
		if parent == "" || parent == dir {
			parent = "."
		}
		if isDirReferencedInWiringSources(parent, dir, wiringSources, fileStats, reach, false, false) {
			continue
		}
		for _, f := range files {
			if _, exists := deadFiles[f]; !exists {
				deadFiles[f] = "isolated backup/copy directory"
			}
		}
	}

	// 3. 对含 >=10 个兄弟子目录的父目录执行通用入口/配置注册表可达性去死模块。
	//    必须具备真实仓库根以剥离注释并读取入口/路由/配置源码，且仓库必须具备应用级入口/路由/前端组件特征，
	//    绝不允许纯公共库 barrel（如 `src/index.ts` / `mylib/__init__.py`）在无应用入口时触发误杀。
	if strings.TrimSpace(root) == "" || !repoHasApplicationEntryOrRoutingSignals(index, fileStats, reach) {
		largeParents = nil
	}
	for _, parent := range largeParents {
		sibMap := parentSiblings[parent]
		siblings := make([]string, 0, len(sibMap))
		for sib := range sibMap {
			siblings = append(siblings, sib)
		}
		sort.Strings(siblings)

		wiredSiblings := make(map[string]bool)

		// 3a. 静态 import 边：仅统计来自入口/路由/配置接线文件指向兄弟目录的边，防止纯公共库内部互调误触发。
		if reach != nil && len(reach.fileEdges) > 0 {
			for _, e := range reach.fileEdges {
				if !isWiringSourcePath(e.src, fileStats, reach, parent) {
					continue
				}
				for _, sib := range siblings {
					prefix := sib + "/"
					srcInSib := filepath.ToSlash(filepath.Dir(e.src)) == sib || strings.HasPrefix(e.src, prefix)
					dstInSib := filepath.ToSlash(filepath.Dir(e.dst)) == sib || strings.HasPrefix(e.dst, prefix)
					if !srcInSib && dstInSib {
						wiredSiblings[sib] = true
					}
				}
			}
		}

		// 3b. 去注释后的入口/路由/配置源码中的字符串路径 / 动态 import / 同文件批量注册表引用。
		if len(wiringSources) > 0 {
			// 先按路径级匹配（parentBase/childName、同父目录 ./childName、点分/双冒号模块路径）。
			for _, sib := range siblings {
				if wiredSiblings[sib] {
					continue
				}
				if isDirReferencedInWiringSources(parent, sib, wiringSources, fileStats, reach, true, false) {
					wiredSiblings[sib] = true
				}
			}
			// 再检查同一接线文件是否作为注册表以独立字面量/配置键列出 >=3 个兄弟目录名（如 enabledModules: ['a', 'b', 'c']）。
			for wPath, stripped := range wiringSources {
				if !isWiringSourcePath(wPath, fileStats, reach, parent) {
					continue
				}
				var matchedInFile []string
				for _, sib := range siblings {
					prefix := sib + "/"
					if filepath.ToSlash(filepath.Dir(wPath)) == sib || strings.HasPrefix(wPath, prefix) {
						continue
					}
					if strippedSourceHasBareRegistryToken(stripped, filepath.Base(sib)) {
						matchedInFile = append(matchedInFile, sib)
					}
				}
				if len(matchedInFile) >= registryReachabilityMinReferenced {
					for _, sib := range matchedInFile {
						wiredSiblings[sib] = true
					}
				}
			}
		}

		// 未达 >=3 个兄弟目录被入口/路由/配置引用的阈值时，绝不触发去死目录（保护纯公共库）。
		if len(wiredSiblings) < registryReachabilityMinReferenced {
			continue
		}

		for _, sib := range siblings {
			if wiredSiblings[sib] || isArchitecturalRoleDirName(strings.ToLower(filepath.Base(sib))) {
				continue
			}
			files := sibMap[sib]
			if len(files) == 0 || dirProtected(files) {
				continue
			}
			// 即使未直接在顶层注册表出现，只要存在来自仓内其他文件的真实入边也必须保留。
			if hasExternalInEdge(sib) {
				continue
			}
			for _, f := range files {
				if _, exists := deadFiles[f]; !exists {
					deadFiles[f] = "unreferenced dead sibling directory (0 in-degree, 0 uncommented registry refs)"
				}
			}
		}
	}

	if len(deadFiles) == 0 {
		return candidates
	}
	kept := make([]string, 0, len(candidates)-len(deadFiles))
	for _, f := range candidates {
		if reason, dead := deadFiles[f]; dead {
			if filteredReasons != nil {
				filteredReasons[f] = reason
			}
			continue
		}
		kept = append(kept, f)
	}
	return kept
}

// hasBackupOrCopyDirName 仅识别含空格目录名或带分隔符前缀的明显备份/副本后缀目录
// （如 `orders copy`、`orders_copy`、`billing_before`、`users-old`、`data_backup`），
// 绝不整词拦截合法业务目录 `backup`、`copy`、`bak`，也绝不误杀 `copyright`/`deepcopy` 等常规词。
func hasBackupOrCopyDirName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return false
	}
	// 目录名包含空格或制表符（如 `orders copy`, `billing backup`, `users 2`）。
	if strings.ContainsAny(name, " \t") {
		return true
	}
	lower := strings.ToLower(trimmed)
	// 去除尾随数字后检查带分隔符前缀的备份后缀（兼容 `orders_copy2`, `views-old1`, `module_bak3`）。
	baseNoDigits := strings.TrimRightFunc(lower, unicode.IsDigit)
	for _, suffix := range []string{
		"_copy", "-copy", ".copy",
		"_before", "-before", ".before",
		"_old", "-old", ".old",
		"_bak", "-bak", ".bak",
		"_backup", "-backup", ".backup",
		"_orig", "-orig", ".orig",
	} {
		if len(baseNoDigits) > len(suffix) && strings.HasSuffix(baseNoDigits, suffix) {
			return true
		}
	}
	return false
}

// repoHasApplicationEntryOrRoutingSignals 判断仓库是否具备应用级入口、路由或前端组件特征。
// 纯公共库（仅含 `src/index.ts`、`mylib/__init__.py`、`pkg/*` 等导出 barrel 与库包）返回 false，
// 防止纯公共库在子路径导出场景下被 barrel 接线误杀未集中 re-export 的合法子包。
func repoHasApplicationEntryOrRoutingSignals(index *codegraph.Index, fileStats map[string]fileSymbolStats, reach *repoGraphReachability) bool {
	if reach != nil && reach.entrySeedCount > 0 {
		return true
	}
	for _, st := range fileStats {
		if st.hasProcessEntrypoint || st.hasRoute || st.hasComponent {
			return true
		}
	}
	if index == nil {
		return false
	}
	checkPath := func(raw string) bool {
		p := normalizeModuleRelPath(raw)
		if p == "" || sourcecode.IsProcedureSource(p) || sourcecode.IsDocument(p) || sourcecode.DeterministicExcludeReason(p) != "" {
			return false
		}
		ext := strings.ToLower(filepath.Ext(p))
		switch ext {
		case ".vue", ".svelte", ".astro":
			return true
		}
		base := strings.ToLower(filepath.Base(p))
		stem := strings.TrimSuffix(base, ext)
		// 仅识别明确应用启动/路由文件名（排除纯公共库 barrel 如 index / lib / mod / __init__）。
		switch stem {
		case "main", "app", "server", "bootstrap", "startup", "entrypoint", "program",
			"router", "route", "routes", "routing", "menu", "menus", "navigation":
			return true
		}
		for _, tok := range strings.FieldsFunc(stem, func(r rune) bool {
			return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
		}) {
			switch tok {
			case "router", "routes", "routing", "bootstrap", "startup", "entrypoint", "server":
				return true
			}
		}
		dir := strings.ToLower(filepath.ToSlash(filepath.Dir(p)))
		if dir != "" && dir != "." {
			for _, seg := range strings.Split(dir, "/") {
				switch seg {
				case "cmd", "boot", "bootstrap", "startup", "entrypoint", "entrypoints",
					"router", "routers", "routes", "routing", "pages", "views", "screens", "menu", "menus", "navigation":
					return true
				}
			}
		}
		return false
	}
	for _, f := range index.Files {
		if checkPath(f.Path) {
			return true
		}
	}
	for _, raw := range index.Unindexed {
		if checkPath(raw) {
			return true
		}
	}
	return false
}

func loadStrippedWiringSources(
	root string,
	index *codegraph.Index,
	fileStats map[string]fileSymbolStats,
	reach *repoGraphReachability,
	largeParents []string,
) map[string]string {
	if strings.TrimSpace(root) == "" || index == nil {
		return nil
	}
	parentSet := make(map[string]bool, len(largeParents))
	for _, p := range largeParents {
		parentSet[p] = true
	}

	seen := make(map[string]bool)
	var wiringPaths []string
	consider := func(rawPath string) {
		p := normalizeModuleRelPath(rawPath)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		if sourcecode.IsProcedureSource(p) || sourcecode.IsDocument(p) || sourcecode.DeterministicExcludeReason(p) != "" {
			return
		}
		if !isScannableWiringExt(p) {
			return
		}
		if isWiringSourcePathAnyParent(p, fileStats, reach, parentSet) {
			wiringPaths = append(wiringPaths, p)
		}
	}

	for _, f := range index.Files {
		consider(f.Path)
	}
	for _, raw := range index.Unindexed {
		consider(raw)
	}
	sort.Strings(wiringPaths)
	if len(wiringPaths) == 0 {
		return nil
	}

	result := make(map[string]string, len(wiringPaths))
	for _, relPath := range wiringPaths {
		resolved, err := projectpath.CanonicalWithinRoot(root, filepath.Join(root, filepath.FromSlash(relPath)))
		if err != nil {
			continue
		}
		info, err := os.Stat(resolved)
		if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > registryWiringFileMaxReadBytes {
			continue
		}
		data, err := os.ReadFile(resolved)
		if err != nil || len(data) == 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(relPath))
		result[relPath] = stripSourceComments(string(data), ext)
	}
	return result
}

func isScannableWiringExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte", ".astro",
		".py", ".pyi", ".rs", ".java", ".kt", ".kts", ".cs", ".php", ".rb", ".scala", ".swift", ".dart",
		".json", ".jsonc", ".yaml", ".yml", ".toml":
		return true
	default:
		return false
	}
}

func isWiringSourcePathAnyParent(path string, fileStats map[string]fileSymbolStats, reach *repoGraphReachability, parents map[string]bool) bool {
	dir := filepath.ToSlash(filepath.Dir(path))
	if dir == "" {
		dir = "."
	}
	if parents[dir] {
		return true
	}
	return isWiringSourcePath(path, fileStats, reach, "")
}

func isWiringSourcePath(path string, fileStats map[string]fileSymbolStats, reach *repoGraphReachability, parentDir string) bool {
	if parentDir != "" {
		dir := filepath.ToSlash(filepath.Dir(path))
		if dir == "" {
			dir = "."
		}
		if dir == parentDir {
			return true
		}
	}
	if st, ok := fileStats[path]; ok {
		if st.hasProcessEntrypoint || st.hasRoute {
			return true
		}
	}
	base := strings.ToLower(filepath.Base(path))
	stem := strings.TrimSuffix(base, strings.ToLower(filepath.Ext(base)))
	if hasWiringNameToken(stem) {
		return true
	}
	slash := strings.ToLower(filepath.ToSlash(path))
	dir := filepath.Dir(slash)
	if dir != "." && dir != "" {
		for _, seg := range strings.Split(dir, "/") {
			if isWiringDirectorySegment(seg) {
				return true
			}
		}
	}
	_ = reach
	return false
}

func hasWiringNameToken(stem string) bool {
	if stem == "" {
		return false
	}
	switch stem {
	case "main", "index", "app", "server", "bootstrap", "startup", "entry", "entrypoint",
		"init", "__init__", "program", "mod", "router", "route", "routes", "routing",
		"menu", "menus", "nav", "navigation", "config", "configs", "settings", "manifest",
		"registry", "register", "plugin", "plugins", "module", "modules", "provider",
		"providers", "wire", "container", "catalog", "features", "extensions", "kernel", "loader":
		return true
	}
	tokens := strings.FieldsFunc(stem, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	for _, tok := range tokens {
		switch tok {
		case "main", "app", "server", "bootstrap", "startup", "entry", "entrypoint",
			"router", "route", "routes", "routing", "menu", "menus", "navigation",
			"config", "configs", "manifest", "registry", "register", "plugin", "plugins",
			"module", "modules", "provider", "providers", "wire", "container", "loader":
			return true
		}
	}
	return false
}

func isWiringDirectorySegment(seg string) bool {
	switch seg {
	case "cmd", "boot", "bootstrap", "startup", "entry", "entrypoint", "entrypoints",
		"router", "routers", "routes", "routing", "menu", "menus", "navigation",
		"config", "configs", "conf", "etc", "registry", "manifest":
		return true
	default:
		return false
	}
}

func isDirReferencedInWiringSources(
	parentDir, sibDir string,
	wiringSources map[string]string,
	fileStats map[string]fileSymbolStats,
	reach *repoGraphReachability,
	requireParentWiring bool,
	allowBare bool,
) bool {
	if len(wiringSources) == 0 {
		return false
	}
	childName := filepath.Base(sibDir)
	parentBase := ""
	if parentDir != "" && parentDir != "." {
		parentBase = filepath.Base(parentDir)
	}
	prefix := sibDir + "/"

	for wPath, stripped := range wiringSources {
		if filepath.ToSlash(filepath.Dir(wPath)) == sibDir || strings.HasPrefix(wPath, prefix) {
			continue
		}
		if requireParentWiring && !isWiringSourcePath(wPath, fileStats, reach, parentDir) {
			continue
		}
		if strippedSourceReferencesSiblingPath(stripped, wPath, parentDir, parentBase, sibDir, childName) {
			return true
		}
		if allowBare && strippedSourceHasBareRegistryToken(stripped, childName) {
			return true
		}
	}
	return false
}

func strippedSourceReferencesSiblingPath(stripped, wiringPath, parentDir, parentBase, sibDir, childName string) bool {
	if stripped == "" || childName == "" {
		return false
	}
	// 1. 完整相对路径或 `parentBase/childName` 路径匹配（覆盖静态 import、动态 import()、@/ 别名、字符串路径）。
	if containsPathBounded(stripped, sibDir) {
		return true
	}
	if parentBase != "" {
		if containsPathBounded(stripped, parentBase+"/"+childName) {
			return true
		}
		// 兼容 Python/Java 点分导入（`parentBase.childName`）与 Rust/C++（`parentBase::childName`）。
		if containsIdentifierBounded(stripped, parentBase+"."+childName) ||
			containsIdentifierBounded(stripped, parentBase+"::"+childName) {
			return true
		}
	}
	// 2. 若接线文件直接位于父目录 P 内（如 `P/index.ts`, `P/routes.ts`, `P/mod.rs`），匹配 `./childName`、`mod childName`、`from .childName`。
	wDir := filepath.ToSlash(filepath.Dir(wiringPath))
	if wDir == "" {
		wDir = "."
	}
	if wDir == parentDir {
		if containsPathBounded(stripped, "./"+childName) ||
			containsIdentifierBounded(stripped, "mod "+childName) ||
			containsIdentifierBounded(stripped, "from ."+childName) {
			return true
		}
	}
	return false
}

func containsPathBounded(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		beforeOK := pos == 0 || isPathBoundaryBefore(haystack[pos-1])
		afterPos := pos + len(needle)
		afterOK := afterPos >= len(haystack) || isPathBoundaryAfter(haystack[afterPos])
		if beforeOK && afterOK {
			return true
		}
		offset = pos + 1
	}
}

func isPathBoundaryBefore(b byte) bool {
	switch b {
	case '/', '\\', '@', '~', '.', '\'', '"', '`', '(', '[', '{', '=', ':', ',', ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func isPathBoundaryAfter(b byte) bool {
	switch b {
	case '/', '\\', '.', '\'', '"', '`', ')', ']', '}', ',', ';', '?', '#', ':', ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func containsIdentifierBounded(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(haystack[offset:], needle)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		beforeOK := pos == 0 || !isIdentChar(haystack[pos-1])
		afterPos := pos + len(needle)
		afterOK := afterPos >= len(haystack) || !isIdentChar(haystack[afterPos])
		if beforeOK && afterOK {
			return true
		}
		offset = pos + 1
	}
}

func isIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '-'
}

// strippedSourceHasBareRegistryToken 检查去注释源码中是否以独立引号字面量或配置键出现兄弟目录名（如 `'orders'`、`"orders"`、`orders:`）。
func strippedSourceHasBareRegistryToken(stripped, childName string) bool {
	if len(childName) < 2 {
		return false
	}
	for _, quoted := range []string{`"` + childName + `"`, `'` + childName + `'`, "`" + childName + "`"} {
		if strings.Contains(stripped, quoted) {
			return true
		}
	}
	// 匹配对象键 / YAML 键：`childName:`（前面不能是标识符字符）。
	target := childName + ":"
	offset := 0
	for {
		idx := strings.Index(stripped[offset:], target)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		if pos == 0 || !isIdentChar(stripped[pos-1]) {
			return true
		}
		offset = pos + 1
	}
}

// stripSourceComments 剥离多语言单行与块注释，同时完整保护字符串字面量、JS/TS 模板字符串转义与正则字面量（含 `[...]` 字符类与 `\.` 转义）。
func stripSourceComments(src, ext string) string {
	hashLang := ext == ".py" || ext == ".pyi" || ext == ".rb" || ext == ".yaml" || ext == ".yml" || ext == ".toml" || ext == ".sh"
	htmlCommentLang := ext == ".vue" || ext == ".svelte" || ext == ".astro" || ext == ".html" || ext == ".xml"
	jsRegexLang := ext == ".js" || ext == ".jsx" || ext == ".ts" || ext == ".tsx" || ext == ".mjs" || ext == ".cjs" || ext == ".vue" || ext == ".svelte" || ext == ".astro"
	goRawBacktick := ext == ".go"

	var out strings.Builder
	out.Grow(len(src))
	inStr := byte(0)
	escaped := false
	regexAllowed := true

	for i := 0; i < len(src); {
		ch := src[i]
		if inStr != 0 {
			out.WriteByte(ch)
			if escaped {
				escaped = false
				i++
				continue
			}
			// 仅 Go 原始反引号字符串禁用反斜杠转义；JS/TS 模板字符串及常规引号均支持 `\` 转义（如 `` \` ``）。
			if ch == '\\' && !(inStr == '`' && goRawBacktick) {
				escaped = true
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
				regexAllowed = false
			}
			i++
			continue
		}

		// HTML 块注释 `<!-- ... -->`。
		if htmlCommentLang && strings.HasPrefix(src[i:], "<!--") {
			end := strings.Index(src[i+4:], "-->")
			if end < 0 {
				break
			}
			out.WriteByte('\n')
			i += 4 + end + 3
			continue
		}

		// Python 三引号字符串保护（"""...""" / '''...'''），避免块文档字符串内的 `#` 或引号破坏状态机。
		if hashLang && (strings.HasPrefix(src[i:], `"""`) || strings.HasPrefix(src[i:], `'''`)) {
			delim := src[i : i+3]
			out.WriteString(delim)
			i += 3
			end := strings.Index(src[i:], delim)
			if end < 0 {
				out.WriteString(src[i:])
				break
			}
			out.WriteString(src[i : i+end+3])
			i += end + 3
			regexAllowed = false
			continue
		}

		// Hash 单行注释 `# ...`。
		if hashLang && ch == '#' {
			nl := strings.IndexByte(src[i:], '\n')
			if nl < 0 {
				break
			}
			out.WriteByte('\n')
			i += nl + 1
			continue
		}

		// C/JS/TS/Go/Java/Rust 单行与块注释及 JS/TS 正则字面量扫描。
		if !hashLang && ch == '/' {
			if i+1 < len(src) && src[i+1] == '/' {
				nl := strings.IndexByte(src[i:], '\n')
				if nl < 0 {
					break
				}
				out.WriteByte('\n')
				i += nl + 1
				continue
			}
			if i+1 < len(src) && src[i+1] == '*' {
				end := strings.Index(src[i+2:], "*/")
				if end < 0 {
					break
				}
				out.WriteByte(' ')
				i += 2 + end + 2
				continue
			}
			if jsRegexLang && regexAllowed {
				if endIdx, ok := scanJSRegexLiteral(src, i); ok {
					out.WriteString(src[i:endIdx])
					i = endIdx
					regexAllowed = false
					continue
				}
			}
			out.WriteByte(ch)
			i++
			regexAllowed = true
			continue
		}

		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			out.WriteByte(ch)
			i++
			continue
		}

		if jsRegexLang {
			if isASCIIWhitespace(ch) {
				out.WriteByte(ch)
				i++
				continue
			}
			if isJSIdentStart(ch) {
				j := i + 1
				for j < len(src) && isJSIdentPart(src[j]) {
					j++
				}
				word := src[i:j]
				out.WriteString(word)
				regexAllowed = isJSKeywordAllowingRegex(word)
				i = j
				continue
			}
			if ch >= '0' && ch <= '9' {
				j := i + 1
				for j < len(src) && (isJSIdentPart(src[j]) || src[j] == '.') {
					j++
				}
				out.WriteString(src[i:j])
				regexAllowed = false
				i = j
				continue
			}
			switch ch {
			case ')', ']':
				regexAllowed = false
			case '+', '-':
				// 区分自增/自减 `++`/`--` 与二元/一元 `+`/`-`。
				if i+1 < len(src) && src[i+1] == ch {
					out.WriteByte(ch)
					out.WriteByte(ch)
					i += 2
					continue
				}
				regexAllowed = true
			default:
				regexAllowed = true
			}
		}

		out.WriteByte(ch)
		i++
	}
	return out.String()
}

// scanJSRegexLiteral 从 `src[start] == '/'` 起扫描 JS/TS 正则字面量（支持 `[...]` 字符类与 `\` 转义及尾部标志位），
// 显式排除 JSX/HTML 结束标签 `</tag>` 与自闭合标签 `/>`；若同行无法合法闭合则返回 ok=false，避免误判除法运算符。
func scanJSRegexLiteral(src string, start int) (int, bool) {
	if start >= len(src) || src[start] != '/' {
		return start, false
	}
	// JSX/HTML 结束标签 `</tag>` 或自闭合标签 `/>` 绝不当作正则字面量起始。
	if start > 0 && src[start-1] == '<' {
		return start, false
	}
	if start+1 >= len(src) || src[start+1] == '/' || src[start+1] == '*' || src[start+1] == '>' {
		return start, false
	}
	inCharClass := false
	escaped := false
	for i := start + 1; i < len(src); i++ {
		ch := src[i]
		if ch == '\n' || ch == '\r' {
			return start, false
		}
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if inCharClass {
			if ch == ']' {
				inCharClass = false
			}
			continue
		}
		if ch == '[' {
			inCharClass = true
			continue
		}
		if ch == '/' {
			end := i + 1
			for end < len(src) && ((src[end] >= 'a' && src[end] <= 'z') || (src[end] >= 'A' && src[end] <= 'Z')) {
				end++
			}
			return end, true
		}
	}
	return start, false
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f' || b == '\v'
}

func isJSIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func isJSIdentPart(b byte) bool {
	return isJSIdentStart(b) || (b >= '0' && b <= '9')
}

func isJSKeywordAllowingRegex(word string) bool {
	switch word {
	case "return", "case", "throw", "in", "of", "instanceof", "typeof",
		"void", "delete", "new", "yield", "await", "else", "do", "export", "default":
		return true
	default:
		return false
	}
}
