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

// sourceExtensions 是可进入源码分析和结构化上下文的文件扩展名（与 implementationSourceExtensions、codegraph/visibility.go 及 CodeGraph EXTENSION_MAP 对齐）。
var sourceExtensions = map[string]bool{
	".go":         true,
	".js":         true,
	".jsx":        true,
	".mjs":        true,
	".cjs":        true,
	".xsjs":       true,
	".xsjslib":    true,
	".ts":         true,
	".tsx":        true,
	".mts":        true,
	".cts":        true,
	".ets":        true,
	".vue":        true,
	".svelte":     true,
	".astro":      true,
	".liquid":     true,
	".py":         true,
	".pyi":        true,
	".pyw":        true,
	".rs":         true,
	".java":       true,
	".kt":         true,
	".kts":        true,
	".scala":      true,
	".sc":         true,
	".c":          true,
	".h":          true,
	".cc":         true,
	".cpp":        true,
	".cxx":        true,
	".hpp":        true,
	".hh":         true,
	".hxx":        true,
	".metal":      true,
	".cu":         true,
	".cuh":        true,
	".cs":         true,
	".razor":      true,
	".cshtml":     true,
	".php":        true,
	".module":     true,
	".install":    true,
	".theme":      true,
	".inc":        true,
	".twig":       true,
	".rb":         true,
	".rake":       true,
	".swift":      true,
	".dart":       true,
	".lua":        true,
	".luau":       true,
	".m":          true,
	".mm":         true,
	".r":          true,
	".sol":        true,
	".erl":        true,
	".hrl":        true,
	".escript":    true,
	".ex":         true,
	".exs":        true,
	".nix":        true,
	".pas":        true,
	".pp":         true,
	".dpr":        true,
	".dpk":        true,
	".lpr":        true,
	".dfm":        true,
	".fmx":        true,
	".tf":         true,
	".tfvars":     true,
	".tofu":       true,
	".cfc":        true,
	".cfm":        true,
	".cfs":        true,
	".cbl":        true,
	".cob":        true,
	".cobol":      true,
	".cpy":        true,
	".vb":         true,
	".sql":        true,
	".proto":      true,
	".api":        true,
	".tpl":        true,
	".tmpl":       true,
	".graphql":    true,
	".gql":        true,
	".yaml":       true,
	".yml":        true,
	".toml":       true,
	".json":       true,
	".xml":        true,
	".properties": true,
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
	"mock":      true,
	"mocks":     true,
	"__mocks__": true,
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
	if operationRootSegments[parts[0]] && !isDeclarativeConfig(base) && !IsTemplateSource(base) {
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
		case "testdata", "fixtures", "fixture", "__tests__", "__mocks__", "mock", "mocks", "stubs":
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
	if strings.HasPrefix(base, "mock-server.") || strings.HasPrefix(base, "mock_server.") || base == "mock-server" || base == "mock_server" {
		return "mock server source file"
	}
	for _, suffix := range []string{
		"_mock.go", "_mock.ts", "_mock.tsx", "_mock.js", "_mock.jsx", "_mock.py",
		".mock.ts", ".mock.tsx", ".mock.js", ".mock.jsx", ".mock.mjs", ".mock.cjs", ".mock.py",
	} {
		if strings.HasSuffix(base, suffix) {
			return "test or mock source file"
		}
	}
	for _, ext := range []string{".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".py"} {
		if (strings.HasPrefix(base, "mock_") || strings.HasPrefix(base, "mock-")) && strings.HasSuffix(base, ext) {
			return "mock source file"
		}
	}
	return ""
}

const (
	// generatedHeaderMaxScanLines 控制文件头部生成标记快速嗅探的最大扫描行数。
	generatedHeaderMaxScanLines = 25
	// generatedHeaderMaxScanBytes 控制单文件头部生成标记嗅探的最大字节读取上限。
	generatedHeaderMaxScanBytes = 4096
)

// GeneratedFileExcludeReason 结合路径规则与文件头前导注释区通用生成代码声明，返回确定性排除原因。
// 显式豁免模板源文件（.tpl/.tmpl）、文档、权威指令（AGENTS.md/CLAUDE.md/RULE.md）与工程知识清单，防止规范说明被误判为生成代码。
func GeneratedFileExcludeReason(root, relPath string) string {
	if reason := DeterministicExcludeReason(relPath); reason != "" {
		return reason
	}
	if strings.TrimSpace(root) == "" ||
		IsTemplateSource(relPath) ||
		IsDocument(relPath) ||
		IsInstructionAuthority(relPath) ||
		IsEngineeringKnowledge(relPath) {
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

// HasGeneratedFileHeader 检测源码文件头部前导注释区（Prologue）中是否包含跨语言通用的生成代码声明。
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

// HasGeneratedHeaderLines 仅扫描文件头部前导注释区（遇到首个 import 或实质代码声明行立即停止，绝不渗入函数体注释），
// 并在剥离引号示例文本后匹配跨语言通用生成头标记（如 Code generated ... DO NOT EDIT / SWIG / 行首 @generated）。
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
	prevLineWasGeneratorBanner := false

	for i := 0; i < limit; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			prevLineWasGeneratorBanner = false
			continue
		}

		isComment := inBlockComment || hasPrologueLineCommentPrefix(trimmed)
		if !inBlockComment {
			if closeToken, opened := detectUnclosedBlockComment(trimmed); opened {
				inBlockComment = true
				blockClose = closeToken
				isComment = true
			} else if strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "<!--") {
				isComment = true
			}
		} else if strings.Contains(trimmed, blockClose) {
			inBlockComment = false
			blockClose = ""
		}

		if !isComment {
			if isAllowedFilePrologueDirective(trimmed) {
				prevLineWasGeneratorBanner = false
				continue
			}
			// 一旦进入 import 块或任何实质代码声明（func/type/var/const/class/def/export 等），立即终止头部嗅探。
			break
		}

		rawBody := stripCommentDelimiters(trimmed)
		lowerRawBody := strings.ToLower(rawBody)
		if strings.Contains(lowerRawBody, "<auto-generated") || strings.Contains(lowerRawBody, "<autogenerated") {
			return true
		}

		unquoted := strings.ToLower(stripInlineQuotedSpans(rawBody))
		unquotedTrimmed := strings.TrimSpace(unquoted)
		if unquotedTrimmed == "" {
			prevLineWasGeneratorBanner = false
			continue
		}

		if isLeadingGeneratedTag(unquotedTrimmed) || isStandaloneDoNotEditBanner(unquotedTrimmed) {
			return true
		}

		isPackageDoc := strings.HasPrefix(unquotedTrimmed, "package ")
		if !isPackageDoc && hasExplicitGeneratorAttribution(unquotedTrimmed) {
			return true
		}

		hasGenPhrase := hasGeneratorBannerPhrase(unquotedTrimmed, isPackageDoc)
		hasEditBan := hasFileLevelDoNotEditDirective(unquotedTrimmed)
		if hasGenPhrase && hasEditBan {
			return true
		}
		if prevLineWasGeneratorBanner && hasEditBan {
			return true
		}
		prevLineWasGeneratorBanner = hasGenPhrase && !isPackageDoc
	}
	return false
}

func hasPrologueLineCommentPrefix(trimmed string) bool {
	if strings.HasPrefix(trimmed, "#!") {
		return false
	}
	for _, prefix := range []string{"//", "#", "--", ";"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func isAllowedFilePrologueDirective(trimmed string) bool {
	if strings.HasPrefix(trimmed, "#!") || strings.HasPrefix(trimmed, "<?") {
		return true
	}
	switch trimmed {
	case `"use strict"`, `"use strict";`, `'use strict'`, `'use strict';`:
		return true
	}
	lower := strings.ToLower(trimmed)
	for _, kw := range []string{"package ", "module ", "namespace "} {
		if strings.HasPrefix(lower, kw) && !strings.Contains(lower, "{") {
			return true
		}
	}
	return false
}

func detectUnclosedBlockComment(trimmed string) (string, bool) {
	for _, pair := range [][2]string{{"/*", "*/"}, {"<!--", "-->"}} {
		if strings.HasPrefix(trimmed, pair[0]) {
			rest := trimmed[len(pair[0]):]
			if !strings.Contains(rest, pair[1]) {
				return pair[1], true
			}
		}
	}
	return "", false
}

func stripCommentDelimiters(trimmed string) string {
	body := strings.TrimSpace(trimmed)
	for _, prefix := range []string{"///", "//!", "//", "/**", "/*", "<!--", "--", "#", ";", "*"} {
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
	return strings.TrimSpace(body)
}

// stripInlineQuotedSpans 剥离注释中的双引号、反引号与成对单引号引用文本，避免把规范/注释中引用的生成头示例误判为真实生成头。
func stripInlineQuotedSpans(text string) string {
	if !strings.ContainsAny(text, "\"`'") {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); {
		ch := text[i]
		if ch == '"' || ch == '`' {
			end := findClosingQuote(text, i+1, ch)
			if end >= 0 {
				out.WriteByte(' ')
				i = end + 1
				continue
			}
		}
		if ch == '\'' && (i == 0 || !isASCIIAlphaNum(text[i-1])) {
			end := findClosingQuote(text, i+1, '\'')
			if end > i+2 {
				out.WriteByte(' ')
				i = end + 1
				continue
			}
		}
		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func findClosingQuote(text string, start int, quote byte) int {
	for i := start; i < len(text); i++ {
		if text[i] == '\\' && quote != '`' {
			i++
			continue
		}
		if text[i] == quote {
			return i
		}
	}
	return -1
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// isLeadingGeneratedTag 仅匹配作为行首独立注释标签的 @generated（如 "// @generated" 或 "* @generated by ..."），
// 排除普通英文句子中提及 @generated 的说明文本。
func isLeadingGeneratedTag(unquotedLower string) bool {
	body := strings.TrimLeft(unquotedLower, " \t-*")
	if !strings.HasPrefix(body, "@generated") {
		return false
	}
	after := len("@generated")
	if after >= len(body) {
		return true
	}
	r := rune(body[after])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
}

func hasExplicitGeneratorAttribution(unquotedLower string) bool {
	for _, marker := range []string{
		"code generated by ",
		"automatically generated by ",
		"auto-generated by ",
		"autogenerated by ",
		"this file is generated",
		"this file was generated",
		"this file is auto-generated",
		"this file was auto-generated",
		"this file is automatically generated",
		"this file was automatically generated",
	} {
		if strings.Contains(unquotedLower, marker) {
			return true
		}
	}
	return false
}

func hasGeneratorBannerPhrase(unquotedLower string, isPackageDoc bool) bool {
	if strings.Contains(unquotedLower, "code generated") {
		return true
	}
	if isPackageDoc {
		return false
	}
	for _, phrase := range []string{
		"automatically generated",
		"auto-generated",
		"autogenerated",
		"generated file",
		"generated code",
		"generated by ",
		"generated from ",
	} {
		if strings.Contains(unquotedLower, phrase) {
			return true
		}
	}
	return false
}

// hasFileLevelDoNotEditDirective 判断是否包含针对文件本身的 DO NOT EDIT / DO NOT MODIFY 横幅指令，
// 排除 "do not modify returned entries" 等带普通业务宾语的 API 调用约束注释。
func hasFileLevelDoNotEditDirective(unquotedLower string) bool {
	for _, phrase := range []string{"do not edit", "do not modify"} {
		idx := strings.Index(unquotedLower, phrase)
		if idx < 0 {
			continue
		}
		tail := strings.TrimSpace(unquotedLower[idx+len(phrase):])
		tail = strings.TrimLeft(tail, ".!,:;-)]}")
		tail = strings.TrimSpace(tail)
		if tail == "" {
			return true
		}
		for _, allowedObj := range []string{
			"this file", "this code", "this module", "this class",
			"manually", "directly", "by hand",
		} {
			if strings.HasPrefix(tail, allowedObj) {
				return true
			}
		}
	}
	return false
}

func isStandaloneDoNotEditBanner(unquotedLower string) bool {
	body := strings.Trim(unquotedLower, " \t.!-*_=")
	switch body {
	case "do not edit", "do not modify", "do not edit this file", "do not modify this file":
		return true
	default:
		return false
	}
}

// implementationSourceExtensions 是承载真实可执行业务/架构实现代码的跨语言源码扩展名。
var implementationSourceExtensions = map[string]bool{
	".go":      true,
	".js":      true,
	".jsx":     true,
	".mjs":     true,
	".cjs":     true,
	".xsjs":    true,
	".xsjslib": true,
	".ts":      true,
	".tsx":     true,
	".mts":     true,
	".cts":     true,
	".ets":     true,
	".vue":     true,
	".svelte":  true,
	".astro":   true,
	".liquid":  true,
	".py":      true,
	".pyi":     true,
	".pyw":     true,
	".rs":      true,
	".java":    true,
	".kt":      true,
	".kts":     true,
	".scala":   true,
	".sc":      true,
	".c":       true,
	".h":       true,
	".cc":      true,
	".cpp":     true,
	".cxx":     true,
	".hpp":     true,
	".hh":      true,
	".hxx":     true,
	".metal":   true,
	".cu":      true,
	".cuh":     true,
	".cs":      true,
	".razor":   true,
	".cshtml":  true,
	".php":     true,
	".module":  true,
	".install": true,
	".theme":   true,
	".inc":     true,
	".twig":    true,
	".rb":      true,
	".rake":    true,
	".swift":   true,
	".dart":    true,
	".lua":     true,
	".luau":    true,
	".m":       true,
	".mm":      true,
	".r":       true,
	".sol":     true,
	".erl":     true,
	".hrl":     true,
	".escript": true,
	".ex":      true,
	".exs":     true,
	".nix":     true,
	".pas":     true,
	".pp":      true,
	".dpr":     true,
	".dpk":     true,
	".lpr":     true,
	".dfm":     true,
	".fmx":     true,
	".tf":      true,
	".tofu":    true,
	".cfc":     true,
	".cfm":     true,
	".cfs":     true,
	".cbl":     true,
	".cob":     true,
	".cobol":   true,
	".cpy":     true,
	".vb":      true,
}

// demoOrPlaceholderDirSegments 是跨语言通用的示例、演示与占位脚手架目录段。
var demoOrPlaceholderDirSegments = map[string]bool{
	"examples":    true,
	"example":     true,
	"samples":     true,
	"sample":      true,
	"demo":        true,
	"demos":       true,
	"hello":       true,
	"hello-world": true,
	"helloworld":  true,
	"playground":  true,
	"playgrounds": true,
	"sandbox":     true,
	"tutorials":   true,
	"tutorial":    true,
	"quickstart":  true,
}

// IsOpenAPIOrSwaggerSpecPath 判断路径是否为 OpenAPI / Swagger 契约声明或生成文件。
func IsOpenAPIOrSwaggerSpecPath(path string) bool {
	base := strings.ToLower(strings.TrimSpace(filepath.Base(filepath.ToSlash(path))))
	if base == "" || base == "." {
		return false
	}
	switch base {
	case "swagger.json", "swagger.yaml", "swagger.yml",
		"openapi.json", "openapi.yaml", "openapi.yml",
		"api-docs.json":
		return true
	}
	for _, suffix := range []string{
		".swagger.json", ".swagger.yaml", ".swagger.yml",
		".openapi.json", ".openapi.yaml", ".openapi.yml",
	} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

// IsContractOrGeneratedEvidencePath 判断路径是否属于契约/IDL/生成产物或文档类文件，
// 这类文件不应在同模块存在真实源码实现时抢占业务模式的主证据锚点。
func IsContractOrGeneratedEvidencePath(path string) bool {
	slash := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./"))
	if slash == "" || slash == "." {
		return false
	}
	if IsOpenAPIOrSwaggerSpecPath(slash) || IsDocument(slash) {
		return true
	}
	if DeterministicExcludeReason(slash) == "generated source artifact" {
		return true
	}
	base := filepath.Base(slash)
	for _, suffix := range []string{
		"_pb2.py", "_pb2_grpc.py",
		".pb.ts", ".pb.js", ".pb.cc", ".pb.h",
		"_grpc.pb.go", ".designer.cs",
		".g.dart", ".freezed.dart",
	} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".proto", ".graphql", ".gql", ".api", ".avsc", ".thrift", ".fbs", ".wsdl", ".xsd":
		return true
	default:
		return false
	}
}

// IsDemoOrPlaceholderSegment 判断单个目录名是否属于通用示例/演示/占位目录段。
func IsDemoOrPlaceholderSegment(segment string) bool {
	return demoOrPlaceholderDirSegments[strings.ToLower(strings.TrimSpace(segment))]
}

// IsDemoOrPlaceholderPath 判断路径是否位于示例、演示或占位插件目录子树下。
func IsDemoOrPlaceholderPath(path string) bool {
	slash := strings.ToLower(strings.Trim(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./"), "/"))
	if slash == "" || slash == "." {
		return false
	}
	parts := strings.Split(slash, "/")
	limit := len(parts)
	if limit > 0 && filepath.Ext(parts[limit-1]) != "" {
		limit--
	}
	for i := 0; i < limit; i++ {
		if demoOrPlaceholderDirSegments[parts[i]] {
			return true
		}
	}
	return false
}

// IsImplementationSourcePath 判断路径是否为真实可执行业务/架构实现源码（非文档、非测试、非契约/生成产物、非纯数据/SQL）。
func IsImplementationSourcePath(path string) bool {
	slash := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(path)), "./"))
	if slash == "" || slash == "." {
		return false
	}
	if IsDocument(slash) || IsProcedureSource(slash) || IsContractOrGeneratedEvidencePath(slash) || IsTemplateSource(slash) {
		return false
	}
	if DeterministicExcludeReason(slash) != "" {
		return false
	}
	return implementationSourceExtensions[strings.ToLower(filepath.Ext(slash))]
}

// HasBackupOrCopyName 判断目录名或文件名主干是否带有明显的副本/备份/历史快照命名特征
// （如 `orders copy`、`app.config copy.ts`、`Manage-old.vue`、`page_before20250101.vue`、`views_bak2`），
// 绝不误杀合法业务词（如 `backup`、`copy`、`copyright`、`deepcopy`、`beforeEach`）。
func HasBackupOrCopyName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || trimmed == "." {
		return false
	}
	if strings.ContainsAny(name, " \t") {
		return true
	}
	lower := strings.ToLower(trimmed)
	if ext := filepath.Ext(lower); ext != "" && len(lower) > len(ext) {
		// 对文件剥离扩展名后再检查主干（保留如 `.copy` 目录后缀检查）。
		if ext != ".copy" && ext != ".before" && ext != ".old" && ext != ".bak" && ext != ".backup" && ext != ".orig" {
			lower = strings.TrimSuffix(lower, ext)
		}
	}
	baseNoVersion := strings.TrimRightFunc(lower, func(r rune) bool {
		return unicode.IsDigit(r) || r == '.'
	})
	for _, suffix := range []string{
		"_copy", "-copy", ".copy",
		"_before", "-before", ".before",
		"_old", "-old", ".old",
		"_bak", "-bak", ".bak",
		"_backup", "-backup", ".backup",
		"_orig", "-orig", ".orig",
	} {
		if len(baseNoVersion) > len(suffix) && strings.HasSuffix(baseNoVersion, suffix) {
			return true
		}
	}
	return false
}
