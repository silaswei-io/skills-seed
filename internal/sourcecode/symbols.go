// Package sourcecode 提供基于统一 CodeGraph 结构索引的只读源码事实提取与校验。
package sourcecode

import (
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
)

// Symbol 是源码结构核验使用的统一符号定义。
type Symbol struct {
	Name                     string
	Kind                     string
	Line                     int
	Signature                string
	Exported                 bool
	TopLevelSelfInvoked      bool
	CrossFileInDegree        int
	FileHasExternalImporters bool
}

// IsEligibleBusinessMethodSymbol 判断符号是否满足跨模块可复用能力入口（BusinessMethod）的可见性门控。
// 跨语言统一排除 OS/运行时进程入口（如 Go/C/C++/Rust/Java/Kotlin/C#/Dart/Swift/Scala/Zig 的 main/Main、
// Python 的 main/__main__/if __name__ == "__main__" 等不可被跨模块调用复用的进程启动函数），
// 以及非 Go 语言中“未导出 + 0 跨文件入度 + 顶层自调用（含同文件未导出调用链）”的独立脚本入口，
// 和 Python 无外部导入且 0 跨文件入度的顶层自调用独立脚本函数；
// Go 语言同时要求符号必须导出（Exported==true），显式 route 与前端/SFC component 节点不受导出性限制。
func IsEligibleBusinessMethodSymbol(path string, symbol Symbol) bool {
	kind := canonicalKind(symbol.Kind)
	if kind == "route" || kind == "component" {
		return true
	}
	if IsProcessEntrypointSymbol(path, symbol) {
		return false
	}
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))), ".go") {
		return symbol.Exported
	}
	if IsStandaloneScriptEntrypointSymbol(path, symbol) {
		return false
	}
	return true
}

// IsStandaloneScriptEntrypointSymbol 判断非 Go 语言的可调用符号是否为独立脚本入口：
// 1. 任意非 Go 语言：未导出 + 0 跨文件入度 + 顶层自调用（含同文件未导出间接调用链，如 main().catch(...) -> reloadRoutes）；
// 2. Python（无显式 export 关键字）：0 跨文件入度 + 文件无外部导入入边 + 顶层自调用（覆盖非下划线 `def run_job(); run_job()`）。
func IsStandaloneScriptEntrypointSymbol(path string, symbol Symbol) bool {
	kind := canonicalKind(symbol.Kind)
	if kind != "function" && kind != "method" {
		return false
	}
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))))
	if ext == ".go" {
		return false
	}
	if !symbol.TopLevelSelfInvoked || symbol.CrossFileInDegree > 0 {
		return false
	}
	if !symbol.Exported {
		return true
	}
	return (ext == ".py" || ext == ".pyi") && !symbol.FileHasExternalImporters
}

// IsProcessEntrypointSymbol 判断符号是否为跨语言通用的 OS/运行时进程入口点。
// 这类入口只能由运行时启动，不应作为可复用业务能力出现在 business-methods 索引中，但仍保留于模块结构描述。
// 严格限定具备语言级进程入口语义的语言与签名形态，避免误杀业务类方法（如 Java OrderDomain.main、
// C# BillingService.Main 或 TS/JS export function main）。
func IsProcessEntrypointSymbol(path string, symbol Symbol) bool {
	kind := canonicalKind(symbol.Kind)
	if kind != "function" && kind != "method" {
		return false
	}
	name := strings.TrimSpace(symbol.Name)
	sig := strings.TrimSpace(symbol.Signature)
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))))

	switch ext {
	case ".go":
		if kind != "function" || (name != "main" && name != "init") {
			return false
		}
		// 带 receiver 的方法（func (s *Svc) main()）不属于包级顶层进程入口。
		if strings.HasPrefix(sig, "func (") || strings.HasPrefix(sig, "func(") {
			return false
		}
		return true
	case ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp", ".hxx":
		if kind != "function" {
			return false
		}
		switch name {
		case "main", "wmain", "WinMain", "wWinMain":
			return true
		}
	case ".rs":
		return kind == "function" && name == "main"
	case ".java":
		return name == "main" && isJavaMainSignature(sig)
	case ".kt", ".kts":
		if name != "main" {
			return false
		}
		if kind == "function" {
			return true
		}
		return strings.Contains(sig, "@JvmStatic")
	case ".scala":
		if name != "main" {
			return false
		}
		return strings.Contains(sig, "@main") || strings.Contains(sig, "Array[String]")
	case ".cs":
		return name == "Main" && isCSharpMainSignature(sig)
	case ".py", ".pyi":
		if name == "__main__" {
			return true
		}
		if strings.Contains(sig, "__name__") && strings.Contains(sig, "__main__") {
			return true
		}
		return kind == "function" && name == "main" && isPythonCLIMainSignature(sig)
	case ".dart", ".swift", ".zig":
		return kind == "function" && name == "main"
	default:
		// TS/JS/Vue/PHP/Ruby 等无语言级 OS 进程 main() 入口的语言绝不误杀常规 main 导出函数。
		return false
	}
	return false
}

// isJavaMainSignature 仅识别标准 JVM 静态入口签名（如 `public static void main(String[] args)` / `static void main()`）。
func isJavaMainSignature(sig string) bool {
	if sig == "" {
		return false
	}
	prefix, params, ok := splitSignaturePrefixAndParams(sig)
	if !ok {
		return false
	}
	if !hasSignatureWord(prefix, "static") || !hasSignatureWord(prefix, "void") {
		return false
	}
	if params == "" {
		return true
	}
	if strings.Contains(params, ",") {
		return false
	}
	return strings.Contains(params, "String[]") || strings.Contains(params, "String...") ||
		strings.Contains(params, "String []") || strings.Contains(params, "String ...") ||
		(strings.Contains(params, "String") && strings.Contains(params, "[]"))
}

// isCSharpMainSignature 仅识别标准 .NET 静态 Main 入口签名（如 `static void Main(string[] args)` / `static async Task<int> Main()`）。
func isCSharpMainSignature(sig string) bool {
	if sig == "" {
		return false
	}
	prefix, params, ok := splitSignaturePrefixAndParams(sig)
	if !ok {
		return false
	}
	if !hasSignatureWord(prefix, "static") {
		return false
	}
	if !hasSignatureWord(prefix, "void") && !hasSignatureWord(prefix, "int") &&
		!hasSignatureWord(prefix, "Task") && !strings.Contains(prefix, "Task<") {
		return false
	}
	if params == "" {
		return true
	}
	if strings.Contains(params, ",") {
		return false
	}
	lowerParams := strings.ToLower(params)
	return strings.Contains(lowerParams, "string[]") || strings.Contains(lowerParams, "string []") ||
		(strings.Contains(lowerParams, "string") && strings.Contains(lowerParams, "[]"))
}

// isPythonCLIMainSignature 区分无参或 CLI 参数入口 `def main()` / `def main(argv=None)` 与带业务入参的库函数 `def main(order_id)`。
func isPythonCLIMainSignature(sig string) bool {
	if sig == "" {
		return true
	}
	_, params, ok := splitSignaturePrefixAndParams(sig)
	if !ok {
		return false
	}
	if params == "" {
		return true
	}
	if strings.Contains(params, ",") {
		return false
	}
	paramName := strings.TrimLeft(params, "*")
	for _, sep := range []string{":", "=", " "} {
		if idx := strings.Index(paramName, sep); idx >= 0 {
			paramName = paramName[:idx]
		}
	}
	switch strings.ToLower(strings.TrimSpace(paramName)) {
	case "argv", "args":
		return true
	default:
		return false
	}
}

func splitSignaturePrefixAndParams(sig string) (prefix, params string, ok bool) {
	openIdx := strings.IndexByte(sig, '(')
	if openIdx < 0 {
		return "", "", false
	}
	closeIdx := strings.IndexByte(sig[openIdx+1:], ')')
	if closeIdx < 0 {
		return "", "", false
	}
	return strings.TrimSpace(sig[:openIdx]), strings.TrimSpace(sig[openIdx+1 : openIdx+1+closeIdx]), true
}

func hasSignatureWord(text, word string) bool {
	for _, field := range strings.FieldsFunc(text, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_')
	}) {
		if field == word {
			return true
		}
	}
	return false
}

// FindSymbol 按名称、统一类型和期望行号匹配最接近的真实符号。
func FindSymbol(symbols []Symbol, name, kind string, line int) (Symbol, bool) {
	wanted := simpleSymbolName(name)
	if wanted == "" {
		return Symbol{}, false
	}
	var match Symbol
	found := false
	for _, symbol := range symbols {
		if symbol.Name != wanted || !compatibleKind(kind, symbol.Kind) {
			continue
		}
		if !found || line > 0 && lineDistance(symbol.Line, line) < lineDistance(match.Line, line) {
			match = symbol
			found = true
		}
	}
	return match, found
}

func nodesToSymbols(nodes []codegraph.Node, src []byte) []Symbol {
	if len(nodes) == 0 {
		return nil
	}
	var lines []string
	if len(src) > 0 {
		lines = strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	}
	symbols := make([]Symbol, 0, len(nodes))
	for _, node := range nodes {
		if node.Kind == "import" || node.Kind == "file" || strings.TrimSpace(node.Name) == "" {
			continue
		}
		kind := canonicalKind(node.Kind)
		symbols = append(symbols, Symbol{
			Name:                strings.TrimSpace(node.Name),
			Kind:                kind,
			Line:                node.Line,
			Signature:           extractNodeDeclaration(lines, node),
			Exported:            node.Exported || kind == "route" || kind == "component",
			TopLevelSelfInvoked: node.TopLevelSelfInvoked,
			CrossFileInDegree:   node.CrossFileInDegree,
		})
	}
	return symbols
}

// extractNodeDeclaration 从源码声明起始行提取不含函数体的真实声明头，回退到 CodeGraph 提取的签名。
func extractNodeDeclaration(lines []string, node codegraph.Node) string {
	kind := canonicalKind(node.Kind)
	if kind == "component" {
		if sig := strings.TrimSpace(node.Signature); sig != "" {
			return sig
		}
		return "component " + strings.TrimSpace(node.Name)
	}
	// IDL 契约节点（.proto/.graphql/OpenAPI）与显式 route 节点优先保留解析器生成的规范签名。
	if (strings.HasPrefix(node.ID, "idl:") || kind == "route") && strings.TrimSpace(node.Signature) != "" {
		return strings.TrimSpace(node.Signature)
	}
	if len(lines) > 0 && node.Line >= 1 && node.Line <= len(lines) {
		endLimit := node.Line + 11
		if node.EndLine >= node.Line && node.EndLine-1 < endLimit {
			endLimit = node.EndLine - 1
		}
		if endLimit >= len(lines) {
			endLimit = len(lines) - 1
		}
		var parts []string
		parenDepth := 0
		for idx := node.Line - 1; idx <= endLimit; idx++ {
			line := strings.TrimSpace(lines[idx])
			if line == "" {
				break
			}
			if brace := strings.IndexByte(line, '{'); brace >= 0 {
				head := strings.TrimSpace(line[:brace])
				if head != "" {
					parts = append(parts, head)
				}
				break
			}
			for i := 0; i < len(line); i++ {
				switch line[i] {
				case '(':
					parenDepth++
				case ')':
					if parenDepth > 0 {
						parenDepth--
					}
				}
			}
			if strings.HasSuffix(line, ";") {
				head := strings.TrimSpace(strings.TrimSuffix(line, ";"))
				if head != "" {
					parts = append(parts, head)
				}
				break
			}
			if parenDepth == 0 && strings.HasSuffix(line, ":") {
				head := strings.TrimSpace(strings.TrimSuffix(line, ":"))
				if head != "" {
					parts = append(parts, head)
				}
				break
			}
			parts = append(parts, line)
		}
		if joined := normalizeDeclarationSpacing(strings.Join(parts, " ")); joined != "" {
			return joined
		}
	}
	if sig := strings.TrimSpace(node.Signature); sig != "" {
		if strings.HasPrefix(sig, "(") {
			return node.Name + sig
		}
		return sig
	}
	return node.Name
}

func normalizeDeclarationSpacing(raw string) string {
	joined := strings.Join(strings.Fields(raw), " ")
	joined = strings.ReplaceAll(joined, "( ", "(")
	joined = strings.ReplaceAll(joined, ", )", ")")
	joined = strings.ReplaceAll(joined, " )", ")")
	joined = strings.ReplaceAll(joined, ",)", ")")
	return strings.TrimSpace(joined)
}

func simpleSymbolName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	dot := strings.LastIndex(value, ".")
	separator := strings.LastIndex(value, "::")
	if separator > dot {
		value = value[separator+2:]
	} else if dot >= 0 {
		value = value[dot+1:]
	}
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "() \t\r\n") {
		return ""
	}
	return value
}

func compatibleKind(requested, actual string) bool {
	requested = canonicalKind(requested)
	actual = canonicalKind(actual)
	if requested == "" || requested == actual {
		return true
	}
	if requested == "function" || requested == "method" {
		return actual == "function" || actual == "method" || actual == "component" || actual == "route"
	}
	if requested == "variable" || requested == "constant" {
		switch actual {
		case "variable", "constant", "field", "property", "enum_member":
			return true
		default:
			return false
		}
	}
	if requested != "type" {
		return false
	}
	switch actual {
	case "type", "type_alias", "class", "interface", "struct", "enum", "trait", "protocol", "module", "namespace", "object", "union", "component":
		return true
	default:
		return false
	}
}

func canonicalKind(kind string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	kind = strings.TrimPrefix(kind, "definition.")
	switch kind {
	case "func":
		return "function"
	case "rpc":
		return "method"
	case "service":
		return "interface"
	case "message", "input", "schema":
		return "struct"
	case "scalar":
		return "type_alias"
	case "package":
		return "namespace"
	case "const":
		return "constant"
	case "var":
		return "variable"
	default:
		return kind
	}
}

func lineDistance(left, right int) int {
	if left < right {
		return right - left
	}
	return left - right
}
