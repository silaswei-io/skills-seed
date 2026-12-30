package codegraph

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

func normalizeIndex(root string, index *Index) {
	if index == nil || len(index.Nodes) == 0 {
		return
	}

	langByFile := make(map[string]string, len(index.Files))
	for _, f := range index.Files {
		if f.Path != "" && f.Language != "" {
			langByFile[f.Path] = canonicalLanguage(f.Language)
		}
	}

	linesCache := make(map[string][]string)
	missingFiles := make(map[string]bool)
	getFileLines := func(relPath string) []string {
		if strings.TrimSpace(root) == "" || relPath == "" || missingFiles[relPath] {
			return nil
		}
		if lines, ok := linesCache[relPath]; ok {
			return lines
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relPath)))
		if err != nil {
			missingFiles[relPath] = true
			return nil
		}
		normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines := strings.Split(normalized, "\n")
		linesCache[relPath] = lines
		return lines
	}

	resolveLang := func(path string) string {
		if lang := langByFile[path]; lang != "" {
			return lang
		}
		return inferLanguageFromPath(path)
	}

	// Pass 0: Go 方法导出性归一化、SFC 组件节点默认导出，以及剥离所有语言函数/方法体内部局部嵌套函数的伪导出标记。
	normalizeGoExports(index)
	for i := range index.Nodes {
		node := &index.Nodes[i]
		if node.Kind == "route" {
			continue
		}
		if node.Kind == "component" {
			node.Exported = true
			continue
		}
		if node.ParentKind == "function" || node.ParentKind == "method" {
			node.Exported = false
		}
	}

	// 先回填跨文件符号入度并统计文件级外部入边，供 Python 等无显式 export 关键字语言识别独立脚本。
	fileExtIn := populateCrossFileInDegree(index)

	// Pass 1: 为 CodeGraph 未实现 isExported 提取器的语言补齐顶层符号导出性。
	for i := range index.Nodes {
		node := &index.Nodes[i]
		if node.Path == "" || node.Kind == "route" {
			continue
		}
		if !isTopLevelNode(*node) {
			continue
		}
		lang := resolveLang(node.Path)
		if lang == "go" || hasNativeTopLevelExportExtractor(lang) {
			continue
		}
		// Python 无显式 export 关键字：若文件无任何外部导入/跨文件入边，且函数为 0 跨文件入度的顶层自调用入口/同文件链，
		// 判定为独立执行脚本而非对外导出库 API，避免把非下划线脚本函数误标为 Exported=true。
		normPath := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(strings.TrimSpace(node.Path)), "./"))
		if lang == "python" && node.TopLevelSelfInvoked && node.CrossFileInDegree == 0 && fileExtIn[normPath] == 0 {
			node.Exported = false
			continue
		}
		header := extractDeclarationHeader(getFileLines(node.Path), *node)
		if node.Exported {
			if isExplicitlyPrivateSymbol(lang, *node, header) {
				node.Exported = false
			}
			continue
		}
		node.Exported = inferTopLevelExported(lang, *node, header)
	}

	// Pass 2: 将已导出容器（class/interface/trait/protocol/enum/struct 等）的可见性向非私有子成员传播。
	// 采用有限轮不动点迭代，兼容多层嵌套导出类型（如 namespace/module -> class -> method）。
	for pass := 0; pass < 3; pass++ {
		containerFound := make(map[string]bool)
		containerExported := make(map[string]bool)
		for _, node := range index.Nodes {
			if node.Path == "" || node.Name == "" || !isExportContainerKind(node.Kind) {
				continue
			}
			key := node.Path + "\x00" + node.Name
			containerFound[key] = true
			if node.Exported {
				containerExported[key] = true
			}
		}

		changed := false
		for i := range index.Nodes {
			node := &index.Nodes[i]
			if node.Path == "" || node.Kind == "route" || isTopLevelNode(*node) {
				continue
			}
			if node.ParentKind == "function" || node.ParentKind == "method" {
				continue
			}
			lang := resolveLang(node.Path)
			if lang == "go" {
				continue
			}
			if !isPropagatedMemberKind(node.Kind, node.ParentKind) {
				continue
			}

			parentKey := node.Path + "\x00" + strings.TrimSpace(node.Parent)
			header := extractDeclarationHeader(getFileLines(node.Path), *node)
			prev := node.Exported

			if containerFound[parentKey] {
				if !containerExported[parentKey] {
					node.Exported = false
				} else {
					node.Exported = inferMemberExported(lang, *node, header)
				}
			} else {
				// 父容器不在同一文件时（如 C++ .cpp 类外方法实现，或仅含方法节点的精简基线/单测快照）。
				if node.Exported {
					if isExplicitlyPrivateSymbol(lang, *node, header) {
						node.Exported = false
					}
				} else if (lang == "cpp" || lang == "c") && node.Kind == "method" {
					node.Exported = !isExplicitlyPrivateSymbol(lang, *node, header) && !hasModifierToken(header, "static")
				}
			}

			if node.Exported != prev {
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

func populateCrossFileInDegree(index *Index) map[string]int {
	fileExtIn := make(map[string]int)
	if index == nil || len(index.Nodes) == 0 {
		return fileExtIn
	}
	nodePathByID := make(map[string]string, len(index.Nodes))
	for _, n := range index.Nodes {
		if n.ID != "" && n.Path != "" {
			norm := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(strings.TrimSpace(n.Path)), "./"))
			nodePathByID[n.ID] = norm
			if n.CrossFileInDegree > 0 {
				fileExtIn[norm] += n.CrossFileInDegree
			}
		}
	}
	enforceDepFilter := index.Dependencies != nil
	fileDeps := make(map[string]map[string]bool)
	directDirDeps := make(map[string]map[string]bool)
	dirDeps := make(map[string]map[string]bool)
	for _, dep := range index.Dependencies {
		src := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(strings.TrimSpace(dep.Source)), "./"))
		dst := filepath.ToSlash(strings.TrimPrefix(filepath.Clean(strings.TrimSpace(dep.Target)), "./"))
		if src == "" || dst == "" || src == dst {
			continue
		}
		fileExtIn[dst]++
		if fileDeps[src] == nil {
			fileDeps[src] = make(map[string]bool)
		}
		fileDeps[src][dst] = true
		srcDir := filepath.ToSlash(filepath.Dir(src))
		dstDir := filepath.ToSlash(filepath.Dir(dst))
		if srcDir != dstDir {
			if directDirDeps[srcDir] == nil {
				directDirDeps[srcDir] = make(map[string]bool)
			}
			directDirDeps[srcDir][dstDir] = true
			if dirDeps[srcDir] == nil {
				dirDeps[srcDir] = make(map[string]bool)
			}
			dirDeps[srcDir][dstDir] = true
		}
	}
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

	inDegree := make(map[string]int)
	seen := make(map[string]struct{}, len(index.Calls))
	for _, call := range index.Calls {
		key := call.Source + "\x00" + call.Target
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		srcPath := nodePathByID[call.Source]
		dstPath := nodePathByID[call.Target]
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
		inDegree[call.Target]++
		fileExtIn[dstPath]++
	}
	for i := range index.Nodes {
		if index.Nodes[i].CrossFileInDegree == 0 {
			if deg := inDegree[index.Nodes[i].ID]; deg > 0 {
				index.Nodes[i].CrossFileInDegree = deg
			}
		}
	}
	return fileExtIn
}

func isTopLevelNode(node Node) bool {
	return strings.TrimSpace(node.Parent) == "" || node.ParentKind == "file"
}

func isExportContainerKind(kind string) bool {
	switch kind {
	case "class", "interface", "trait", "protocol", "enum", "struct", "type_alias", "module", "namespace", "component":
		return true
	default:
		return false
	}
}

func isPropagatedMemberKind(kind, parentKind string) bool {
	if parentKind == "component" && kind == "function" {
		return true
	}
	switch kind {
	case "method", "class", "interface", "trait", "protocol", "enum", "struct", "type_alias":
		return true
	default:
		return false
	}
}

// hasNativeTopLevelExportExtractor 标识 CodeGraph 1.6.7 已原生提供顶层 isExported 语义的语言。
func hasNativeTopLevelExportExtractor(lang string) bool {
	switch lang {
	case "go", "typescript", "tsx", "javascript", "jsx", "vue", "svelte", "astro", "erlang", "luau", "nix", "pascal", "terraform", "razor", "protobuf", "graphql", "openapi":
		return true
	default:
		return false
	}
}

func canonicalLanguage(raw string) string {
	lang := strings.ToLower(strings.TrimSpace(raw))
	switch lang {
	case "c++", "cxx", "hpp":
		return "cpp"
	case "c#":
		return "csharp"
	case "ts":
		return "typescript"
	case "js":
		return "javascript"
	case "py":
		return "python"
	case "rs":
		return "rust"
	case "kt":
		return "kotlin"
	case "rb":
		return "ruby"
	default:
		return lang
	}
}

func inferLanguageFromPath(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts", ".mts", ".cts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".ets":
		return "arkts"
	case ".js", ".mjs", ".cjs", ".xsjs", ".xsjslib":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".py", ".pyi", ".pyw":
		return "python"
	case ".java":
		return "java"
	case ".rs":
		return "rust"
	case ".cs":
		return "csharp"
	case ".kt", ".kts":
		return "kotlin"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".cxx", ".hpp", ".hh", ".hxx", ".metal", ".cu", ".cuh":
		return "cpp"
	case ".php", ".module", ".install", ".theme", ".inc":
		return "php"
	case ".twig":
		return "twig"
	case ".rb", ".rake":
		return "ruby"
	case ".swift":
		return "swift"
	case ".dart":
		return "dart"
	case ".scala", ".sc":
		return "scala"
	case ".lua":
		return "lua"
	case ".luau":
		return "luau"
	case ".m", ".mm":
		return "objc"
	case ".r":
		return "r"
	case ".sol":
		return "solidity"
	case ".erl", ".hrl", ".escript":
		return "erlang"
	case ".ex", ".exs":
		return "elixir"
	case ".nix":
		return "nix"
	case ".pas", ".pp", ".dpr", ".dpk", ".lpr", ".dfm", ".fmx":
		return "pascal"
	case ".tf", ".tfvars", ".tofu":
		return "terraform"
	case ".cfc", ".cfm":
		return "cfml"
	case ".cfs":
		return "cfscript"
	case ".cbl", ".cob", ".cobol", ".cpy":
		return "cobol"
	case ".vb":
		return "vbnet"
	case ".vue":
		return "vue"
	case ".svelte":
		return "svelte"
	case ".astro":
		return "astro"
	case ".liquid":
		return "liquid"
	case ".razor", ".cshtml":
		return "razor"
	case ".proto":
		return "protobuf"
	case ".graphql", ".gql":
		return "graphql"
	case ".yml", ".yaml":
		return "yaml"
	case ".xml":
		return "xml"
	case ".properties":
		return "properties"
	default:
		return ""
	}
}

func inferTopLevelExported(lang string, node Node, header string) bool {
	name := strings.TrimSpace(node.Name)
	if name == "" || strings.HasPrefix(name, "#") {
		return false
	}
	vis := strings.ToLower(strings.TrimSpace(node.Visibility))
	if isPrivateOrProtectedVisibility(vis) || hasPrivateOrProtectedHeader(header) {
		return false
	}

	switch lang {
	case "python", "dart":
		return !strings.HasPrefix(name, "_")
	case "rust":
		if vis == "public" {
			return !isRustPubSelf(header)
		}
		if vis != "" {
			return false
		}
		return hasRustPubModifier(header)
	case "c", "cpp":
		if node.Kind == "function" && hasModifierToken(header, "static") {
			return false
		}
		return true
	case "solidity":
		if node.Kind == "function" {
			return vis == "public" || vis == "external" || hasModifierToken(header, "public") || hasModifierToken(header, "external")
		}
		return true
	default:
		// Java / C# / Kotlin / PHP / Ruby / Swift / Scala 等：非 private/protected 顶层声明视为模块公开契约。
		return true
	}
}

func inferMemberExported(lang string, node Node, header string) bool {
	name := strings.TrimSpace(node.Name)
	if name == "" || strings.HasPrefix(name, "#") {
		return false
	}
	vis := strings.ToLower(strings.TrimSpace(node.Visibility))
	if isPrivateOrProtectedVisibility(vis) || hasPrivateOrProtectedHeader(header) {
		return false
	}

	switch lang {
	case "vue", "svelte", "astro":
		return !strings.HasPrefix(name, "_")
	case "python":
		if node.Kind == "method" && isPythonDunderMethod(name) {
			return true
		}
		return !strings.HasPrefix(name, "_")
	case "dart":
		return !strings.HasPrefix(name, "_")
	case "rust":
		if node.ParentKind == "trait" || node.ParentKind == "interface" || node.DeclarationOnly {
			return true
		}
		if vis == "public" {
			return !isRustPubSelf(header)
		}
		if vis != "" {
			return false
		}
		return node.Exported || hasRustPubModifier(header)
	case "csharp":
		if node.ParentKind == "interface" || node.DeclarationOnly {
			return true
		}
		if vis == "public" {
			return true
		}
		if header != "" {
			return hasModifierToken(header, "public") || hasModifierToken(header, "internal")
		}
		// 无源码头且 visibility="internal" 时保留已标记导出状态（避免把无修饰符的 C# 默认私有成员误判为 public）。
		return node.Exported
	case "c", "cpp":
		if node.ParentKind == "class" {
			return vis == "public" || (vis == "" && node.Exported)
		}
		return true
	case "solidity":
		if node.Kind == "method" {
			if node.ParentKind == "interface" || node.DeclarationOnly {
				return true
			}
			return vis == "public" || vis == "external" || hasModifierToken(header, "public") || hasModifierToken(header, "external") || (vis == "" && node.Exported)
		}
		return true
	default:
		// TypeScript / JavaScript / Java / Kotlin / PHP / Ruby / Swift / Scala 等：
		// 已排除 private/protected/fileprivate 与 # 私有前缀后，导出容器的成员即公开契约。
		return true
	}
}

func isExplicitlyPrivateSymbol(lang string, node Node, header string) bool {
	name := strings.TrimSpace(node.Name)
	if strings.HasPrefix(name, "#") {
		return true
	}
	vis := strings.ToLower(strings.TrimSpace(node.Visibility))
	if isPrivateOrProtectedVisibility(vis) || hasPrivateOrProtectedHeader(header) {
		return true
	}
	switch lang {
	case "vue", "svelte", "astro":
		return strings.HasPrefix(name, "_")
	case "python":
		if node.Kind == "method" && !isTopLevelNode(node) && isPythonDunderMethod(name) {
			return false
		}
		return strings.HasPrefix(name, "_")
	case "dart":
		return strings.HasPrefix(name, "_")
	default:
		return false
	}
}

func isPythonDunderMethod(name string) bool {
	return len(name) > 4 && strings.HasPrefix(name, "__") && strings.HasSuffix(name, "__")
}

func isPrivateOrProtectedVisibility(vis string) bool {
	switch vis {
	case "private", "protected", "fileprivate":
		return true
	default:
		return false
	}
}

// extractDeclarationHeader 提取节点起始处（跳过前置注解/属性行）在符号名或首个代码块之前的声明头前缀，用于修饰符判定。
func extractDeclarationHeader(lines []string, node Node) string {
	if len(lines) == 0 || node.Line < 1 || node.Line > len(lines) {
		return ""
	}
	maxLine := node.EndLine
	if maxLine < node.Line {
		maxLine = node.Line
	}
	if limit := node.Line + 5; maxLine > limit {
		maxLine = limit
	}
	if maxLine > len(lines) {
		maxLine = len(lines)
	}

	var raw strings.Builder
	for ln := node.Line; ln <= maxLine; ln++ {
		trimmed := strings.TrimSpace(lines[ln-1])
		if trimmed == "" {
			continue
		}
		// 跳过独立成行的装饰器/注解/Rust 属性（如 @Override、#[inline]、[HttpGet]）。
		if isStandaloneAnnotationLine(trimmed) && ln < maxLine {
			continue
		}
		if raw.Len() > 0 {
			raw.WriteByte(' ')
		}
		raw.WriteString(trimmed)
		if strings.ContainsAny(trimmed, "{(;=") {
			break
		}
	}

	header := stripHeaderComments(raw.String())
	if name := strings.TrimSpace(node.Name); name != "" {
		if idx := indexIdentifierToken(header, name); idx >= 0 {
			return header[:idx]
		}
	}
	for i, ch := range header {
		if ch == '(' || ch == '{' || ch == ';' || ch == '=' {
			return header[:i]
		}
	}
	return header
}

func isStandaloneAnnotationLine(trimmed string) bool {
	if strings.HasPrefix(trimmed, "@") {
		return true
	}
	if strings.HasPrefix(trimmed, "#[") && strings.HasSuffix(trimmed, "]") {
		return true
	}
	if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
		return true
	}
	return false
}

func stripHeaderComments(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '/' {
			for i < len(s) && s[i] != '\n' {
				i++
			}
			out.WriteByte(' ')
			continue
		}
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i += 2
			} else {
				i = len(s)
			}
			out.WriteByte(' ')
			continue
		}
		out.WriteByte(s[i])
		i++
	}
	return out.String()
}

func indexIdentifierToken(s, ident string) int {
	if ident == "" {
		return -1
	}
	offset := 0
	for offset <= len(s)-len(ident) {
		idx := strings.Index(s[offset:], ident)
		if idx < 0 {
			return -1
		}
		pos := offset + idx
		beforeOK := pos == 0 || !isIdentChar(rune(s[pos-1]))
		end := pos + len(ident)
		afterOK := end == len(s) || !isIdentChar(rune(s[end]))
		if beforeOK && afterOK {
			return pos
		}
		offset = pos + 1
	}
	return -1
}

func isIdentChar(r rune) bool {
	return r == '_' || r == '$' || r == '#' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func hasPrivateOrProtectedHeader(header string) bool {
	if header == "" {
		return false
	}
	return hasModifierToken(header, "private") ||
		hasModifierToken(header, "protected") ||
		hasModifierToken(header, "fileprivate")
}

func hasRustPubModifier(header string) bool {
	if header == "" || isRustPubSelf(header) {
		return false
	}
	return hasModifierToken(header, "pub")
}

func isRustPubSelf(header string) bool {
	compact := strings.ReplaceAll(header, " ", "")
	return strings.Contains(compact, "pub(self)")
}

func hasModifierToken(header, keyword string) bool {
	if header == "" || keyword == "" {
		return false
	}
	return indexIdentifierToken(header, keyword) >= 0
}
