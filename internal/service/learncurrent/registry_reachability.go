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
	//    必须具备真实仓库根以剥离注释并读取入口/路由/配置源码，避免无磁盘源码时误杀动态导入或声明式接线模块。
	if strings.TrimSpace(root) == "" {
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

// hasBackupOrCopyDirName 识别含空格或明显备份/副本后缀的目录名（绝不误杀常规业务词如 copyright/deepcopy）。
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
	// 去除尾随数字后检查分隔符+备份后缀（兼容 `orders_copy2`, `views-old1`, `module_bak3`）。
	baseNoDigits := strings.TrimRightFunc(lower, unicode.IsDigit)
	if baseNoDigits == "copy" || baseNoDigits == "backup" || baseNoDigits == "bak" {
		return true
	}
	for _, suffix := range []string{
		"_copy", "-copy", ".copy",
		"_before", "-before", ".before",
		"_old", "-old", ".old",
		"_bak", "-bak", ".bak",
		"_backup", "-backup", ".backup",
		"_orig", "-orig", ".orig",
	} {
		if strings.HasSuffix(baseNoDigits, suffix) {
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

// stripSourceComments 剥离多语言单行与块注释，同时完整保护引号字符串字面量内容不被误伤。
func stripSourceComments(src, ext string) string {
	hashLang := ext == ".py" || ext == ".pyi" || ext == ".rb" || ext == ".yaml" || ext == ".yml" || ext == ".toml" || ext == ".sh"
	htmlCommentLang := ext == ".vue" || ext == ".svelte" || ext == ".astro" || ext == ".html" || ext == ".xml"

	var out strings.Builder
	out.Grow(len(src))
	inStr := byte(0)
	escaped := false

	for i := 0; i < len(src); {
		ch := src[i]
		if inStr != 0 {
			out.WriteByte(ch)
			if escaped {
				escaped = false
				i++
				continue
			}
			if ch == '\\' && inStr != '`' {
				escaped = true
				i++
				continue
			}
			if ch == inStr {
				inStr = 0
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

		// C/JS/TS/Go/Java/Rust 单行与块注释。
		if !hashLang && ch == '/' && i+1 < len(src) {
			if src[i+1] == '/' {
				nl := strings.IndexByte(src[i:], '\n')
				if nl < 0 {
					break
				}
				out.WriteByte('\n')
				i += nl + 1
				continue
			}
			if src[i+1] == '*' {
				end := strings.Index(src[i+2:], "*/")
				if end < 0 {
					break
				}
				out.WriteByte(' ')
				i += 2 + end + 2
				continue
			}
		}

		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}
