package sourcecode

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// documentExtensions 是仅作为文档处理的常见扩展名，learn 当前代码时默认不按源码分析。
var documentExtensions = map[string]bool{
	".md":   true,
	".mdx":  true,
	".rst":  true,
	".txt":  true,
	".adoc": true,
}

// documentNamePrefixes 是无固定扩展名或多语言后缀文档的常见文件名前缀。
var documentNamePrefixes = []string{
	"readme",
	"changelog",
	"license",
	"security",
	"contributing",
}

// sourceExtensions 是可进入源码分析和结构化上下文的文件扩展名。
var sourceExtensions = map[string]bool{
	".go":      true,
	".js":      true,
	".jsx":     true,
	".ts":      true,
	".tsx":     true,
	".vue":     true,
	".svelte":  true,
	".astro":   true,
	".py":      true,
	".rs":      true,
	".java":    true,
	".kt":      true,
	".kts":     true,
	".scala":   true,
	".c":       true,
	".h":       true,
	".cc":      true,
	".cpp":     true,
	".cxx":     true,
	".hpp":     true,
	".cs":      true,
	".php":     true,
	".rb":      true,
	".swift":   true,
	".sql":     true,
	".proto":   true,
	".api":     true,
	".tpl":     true,
	".tmpl":    true,
	".graphql": true,
	".gql":     true,
	".yaml":    true,
	".yml":     true,
	".toml":    true,
	".json":    true,
	".xml":     true,
}

// buildAndDependencyFiles 是无源码扩展名但会影响工程结构、依赖或构建方式的文件名。
var buildAndDependencyFiles = map[string]bool{
	"go.mod":              true,
	"go.sum":              true,
	"package.json":        true,
	"package-lock.json":   true,
	"pnpm-lock.yaml":      true,
	"yarn.lock":           true,
	"tsconfig.json":       true,
	"vite.config.ts":      true,
	"vite.config.js":      true,
	"webpack.config.js":   true,
	"pyproject.toml":      true,
	"requirements.txt":    true,
	"poetry.lock":         true,
	"cargo.toml":          true,
	"cargo.lock":          true,
	"pom.xml":             true,
	"build.gradle":        true,
	"build.gradle.kts":    true,
	"settings.gradle":     true,
	"settings.gradle.kts": true,
	"composer.json":       true,
	"composer.lock":       true,
	"gemfile":             true,
	"gemfile.lock":        true,
	"dockerfile":          true,
	"docker-compose.yml":  true,
	"docker-compose.yaml": true,
	"makefile":            true,
	"cmakelists.txt":      true,
}

// engineeringKnowledgeFiles 是工程约束、构建、验证和代码生成的权威入口文件。
var engineeringKnowledgeFiles = map[string]bool{
	"agents.md":       true,
	"claude.md":       true,
	"taskfile.yml":    true,
	"taskfile.yaml":   true,
	"makefile":        true,
	"justfile":        true,
	"jenkinsfile":     true,
	".gitlab-ci.yml":  true,
	".gitlab-ci.yaml": true,
	"build.sh":        true,
	"_build.sh":       true,
	"build.ps1":       true,
	"build.bat":       true,
	"buf.gen.yaml":    true,
	"buf.gen.yml":     true,
	"sqlc.yaml":       true,
	"sqlc.yml":        true,
}

// testPathSegments 是明确承载测试实现或测试资源的目录名。
var testPathSegments = map[string]bool{
	"test":      true,
	"tests":     true,
	"__tests__": true,
	"fixtures":  true,
	"mocks":     true,
	"e2e":       true,
}

// procedureRootSegments 是仓库根下明确只承载验收流程或用例的目录名。
var procedureRootSegments = map[string]bool{
	"acceptance": true,
	"uat":        true,
}

// operationRootSegments 可能同时包含操作脚本和声明式运行时配置，不能整目录排除。
var operationRootSegments = map[string]bool{
	"deploy":     true,
	"deployment": true,
	"release":    true,
}

// procedureFileNames 是明确承担测试、部署或持续交付流程的文件名。
var procedureFileNames = map[string]bool{
	"jenkinsfile":     true,
	".gitlab-ci.yml":  true,
	".gitlab-ci.yaml": true,
	"deploy.sh":       true,
	"deploy.ps1":      true,
	"release.sh":      true,
	"release.ps1":     true,
	"acceptance.sh":   true,
	"acceptance.ps1":  true,
}

func IsDocument(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(filepath.ToSlash(path))))
	if base == "" || base == "." {
		return false
	}
	if documentExtensions[strings.ToLower(filepath.Ext(base))] {
		return true
	}
	for _, prefix := range documentNamePrefixes {
		if base == prefix || strings.HasPrefix(base, prefix+".") || strings.HasPrefix(base, prefix+"-") || strings.HasPrefix(base, prefix+"_") {
			return true
		}
	}
	return false
}

func IsAnalyzable(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(filepath.ToSlash(path))))
	if base == "" || base == "." {
		return false
	}
	if buildAndDependencyFiles[base] {
		return true
	}
	if sourceExtensions[strings.ToLower(filepath.Ext(base))] {
		return true
	}
	if IsDocument(path) {
		return false
	}
	return false
}

// IsProcedureSource 判断路径是否只承担测试、部署或验收流程。
func IsProcedureSource(path string) bool {
	normalized := strings.ToLower(strings.TrimSpace(filepath.ToSlash(path)))
	normalized = strings.TrimPrefix(normalized, "./")
	if normalized == "" {
		return false
	}
	parts := strings.Split(normalized, "/")
	if len(parts) >= 2 && parts[0] == ".github" && parts[1] == "workflows" {
		return true
	}
	for _, part := range parts[:len(parts)-1] {
		if testPathSegments[part] {
			return true
		}
	}
	if procedureRootSegments[parts[0]] {
		return true
	}
	base := parts[len(parts)-1]
	if operationRootSegments[parts[0]] && !isDeclarativeConfig(base) {
		return true
	}
	if procedureFileNames[base] || isTestSourceFile(base) {
		return true
	}
	return false
}

func isDeclarativeConfig(base string) bool {
	switch strings.ToLower(filepath.Ext(base)) {
	case ".yaml", ".yml", ".json", ".toml", ".xml", ".ini", ".conf", ".properties", ".env":
		return true
	default:
		return false
	}
}

func isTestSourceFile(base string) bool {
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, ".test.js") || strings.HasSuffix(base, ".test.jsx") ||
		strings.HasSuffix(base, ".test.ts") || strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, ".test.vue") || strings.HasSuffix(base, ".spec.vue") ||
		strings.HasSuffix(base, ".spec.js") || strings.HasSuffix(base, ".spec.jsx") ||
		strings.HasSuffix(base, ".spec.ts") || strings.HasSuffix(base, ".spec.tsx") ||
		strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") ||
		strings.HasSuffix(base, "_test.py")
}

// IsTemplateSource 判断路径是否为代码或配置渲染模板源文件。
func IsTemplateSource(path string) bool {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))))
	return ext == ".tpl" || ext == ".tmpl"
}

// IsDeclarativeContractOrTemplate 判断路径是否为无通用 AST 符号但承载接口契约、数据模式或渲染模板的声明式源码。
func IsDeclarativeContractOrTemplate(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path)))) {
	case ".proto", ".api", ".graphql", ".gql", ".sql", ".tpl", ".tmpl":
		return true
	default:
		return false
	}
}

// IsEngineeringKnowledge 判断文件是否属于独立采集的权威工程知识源。
func IsEngineeringKnowledge(path string) bool {
	normalized := strings.ToLower(strings.TrimSpace(filepath.ToSlash(path)))
	normalized = strings.TrimPrefix(normalized, "./")
	if normalized == "" {
		return false
	}
	if engineeringKnowledgeFiles[filepath.Base(normalized)] {
		return true
	}
	isWorkflow := strings.HasPrefix(normalized, ".github/workflows/") &&
		(strings.HasSuffix(normalized, ".yml") || strings.HasSuffix(normalized, ".yaml"))
	return isWorkflow || IsUserRuleAuthority(normalized)
}

// IsInstructionAuthority 判断路径是否为用户维护的 Agent 指令原文。
// 自动化脚本和构建声明可描述当前实现，但不能单独授予 Agent 命令权限。
func IsInstructionAuthority(path string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(filepath.ToSlash(path))))
	return base == "agents.md" || base == "claude.md" || IsUserRuleAuthority(path)
}

// IsUserRuleAuthority 判断路径是否精确指向用户维护的 Rule 原文。
func IsUserRuleAuthority(path string) bool {
	parts := strings.Split(strings.ToLower(strings.Trim(filepath.ToSlash(path), "/")), "/")
	return len(parts) == 4 && parts[0] == ".skills-seed" && parts[1] == "rules" && parts[3] == "rule.md"
}

// DeterministicExcludeReason 对通用生成产物、测试文件、夹具目录与 mock/stub 源码执行确定性排除判定。
// 返回非空原因时，既不送入 CodeGraph 解析建库，也不参与模块级语义聚合。
func DeterministicExcludeReason(path string) string {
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

	if isTestSourceFile(base) {
		return "test or mock source file"
	}
	for _, suffix := range []string{"_mock.go", ".mock.ts", ".mock.js"} {
		if strings.HasSuffix(base, suffix) {
			return "test or mock source file"
		}
	}
	if strings.HasPrefix(base, "mock_") && strings.HasSuffix(base, ".go") {
		return "mock source file"
	}
	return ""
}

const (
	// generatedHeaderMaxScanLines 控制文件头部生成标记快速嗅探的最大扫描行数。
	generatedHeaderMaxScanLines = 25
	// generatedHeaderMaxScanBytes 控制单文件头部生成标记嗅探的最大字节读取上限。
	generatedHeaderMaxScanBytes = 4096
)

// GeneratedFileExcludeReason 结合路径规则与文件头前 25 行通用生成代码声明，返回确定性排除原因。
// 模板源文件（.tpl/.tmpl）自身可能包含待渲染的目标生成头文本，因此不按生成产物排除。
func GeneratedFileExcludeReason(root, relPath string) string {
	if reason := DeterministicExcludeReason(relPath); reason != "" {
		return reason
	}
	if strings.TrimSpace(root) == "" || IsTemplateSource(relPath) {
		return ""
	}
	cleaned := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(relPath)), "./")
	if cleaned == "" || !filepath.IsLocal(filepath.FromSlash(cleaned)) {
		return ""
	}
	fullPath := filepath.Join(root, filepath.FromSlash(cleaned))
	f, err := os.Open(fullPath)
	if err != nil {
		return ""
	}
	defer f.Close()

	var buf [generatedHeaderMaxScanBytes]byte
	n, err := io.ReadFull(f, buf[:])
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return ""
	}
	if HasGeneratedFileHeader(buf[:n]) {
		return "generated source header"
	}
	return ""
}

// HasGeneratedFileHeader 检测文件头部前 25 行注释中是否包含跨语言通用的生成代码声明。
func HasGeneratedFileHeader(content []byte) bool {
	if len(content) == 0 {
		return false
	}
	sample := content
	if len(sample) > generatedHeaderMaxScanBytes {
		sample = sample[:generatedHeaderMaxScanBytes]
	}
	normalized := strings.ReplaceAll(string(sample), "\r\n", "\n")
	lines := strings.SplitN(normalized, "\n", generatedHeaderMaxScanLines+1)
	if len(lines) > generatedHeaderMaxScanLines {
		lines = lines[:generatedHeaderMaxScanLines]
	}
	return HasGeneratedHeaderLines(lines)
}

// HasGeneratedHeaderLines 在文件前 25 行注释中检测通用工业标准生成标记（如 DO NOT EDIT / Code generated by / SWIG / @generated）。
func HasGeneratedHeaderLines(lines []string) bool {
	if len(lines) == 0 {
		return false
	}
	limit := len(lines)
	if limit > generatedHeaderMaxScanLines {
		limit = generatedHeaderMaxScanLines
	}

	inBlockComment := false
	blockClose := ""
	sawGeneratedHint := false
	sawDoNotEditHint := false

	for i := 0; i < limit; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			continue
		}

		isComment := inBlockComment || hasHeaderCommentPrefix(trimmed)
		if !inBlockComment {
			if closeToken, opened := detectUnclosedBlockComment(trimmed); opened {
				inBlockComment = true
				blockClose = closeToken
				isComment = true
			}
		} else if strings.Contains(trimmed, blockClose) {
			inBlockComment = false
			blockClose = ""
		}

		if !isComment {
			continue
		}

		lower := strings.ToLower(trimmed)
		if hasStandaloneGeneratedTag(lower) || strings.Contains(lower, "<auto-generated") || strings.Contains(lower, "<autogenerated") {
			return true
		}
		if strings.Contains(lower, "code generated by") ||
			strings.Contains(lower, "automatically generated by") ||
			strings.Contains(lower, "auto-generated by") ||
			strings.Contains(lower, "autogenerated by") ||
			strings.Contains(lower, "this file is generated") ||
			strings.Contains(lower, "this file was generated") ||
			strings.Contains(lower, "this file is auto-generated") ||
			strings.Contains(lower, "this file was auto-generated") ||
			strings.Contains(lower, "this file was automatically generated") {
			return true
		}
		if isStandaloneDoNotEditBanner(lower) {
			return true
		}

		if strings.Contains(lower, "code generated") ||
			strings.Contains(lower, "automatically generated") ||
			strings.Contains(lower, "auto-generated") ||
			strings.Contains(lower, "autogenerated") ||
			strings.Contains(lower, "generated by ") ||
			strings.Contains(lower, "generated from ") ||
			strings.Contains(lower, "generated with ") {
			sawGeneratedHint = true
		}
		if strings.Contains(lower, "do not edit") || strings.Contains(lower, "do not modify") {
			sawDoNotEditHint = true
		}
		if sawGeneratedHint && sawDoNotEditHint {
			return true
		}
	}
	return false
}

func hasHeaderCommentPrefix(trimmed string) bool {
	for _, prefix := range []string{"//", "/*", "*", "#", "--", "<!--", ";", `"""`, `'''`} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func detectUnclosedBlockComment(trimmed string) (string, bool) {
	for _, pair := range [][2]string{{"/*", "*/"}, {"<!--", "-->"}} {
		if idx := strings.Index(trimmed, pair[0]); idx >= 0 {
			rest := trimmed[idx+len(pair[0]):]
			if !strings.Contains(rest, pair[1]) {
				return pair[1], true
			}
		}
	}
	return "", false
}

func hasStandaloneGeneratedTag(lower string) bool {
	idx := strings.Index(lower, "@generated")
	if idx < 0 {
		return false
	}
	after := idx + len("@generated")
	if after >= len(lower) {
		return true
	}
	r := rune(lower[after])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
}

func isStandaloneDoNotEditBanner(lower string) bool {
	body := lower
	for _, prefix := range []string{"///", "//", "/**", "/*", "*", "<!--", "--", "#"} {
		if strings.HasPrefix(body, prefix) {
			body = strings.TrimSpace(body[len(prefix):])
			break
		}
	}
	for _, suffix := range []string{"*/", "-->"} {
		if strings.HasSuffix(body, suffix) {
			body = strings.TrimSpace(body[:len(body)-len(suffix)])
		}
	}
	body = strings.Trim(body, " \t.!-*_=")
	return body == "do not edit" || body == "do not modify" || body == "do not edit this file"
}
