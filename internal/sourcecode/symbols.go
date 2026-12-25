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
	// ZeroSymbolAnchor 表示由无 AST 符号声明式/模板文件经 line±3 词元窗口确认的证据锚点（绝不作为可复用代码入口）。
	ZeroSymbolAnchor bool
}

// HasStructuredSymbols 报告符号切片中是否包含真实 AST/IDL 结构化符号（排除零符号窗口锚点）。
func HasStructuredSymbols(symbols []Symbol) bool {
	for _, s := range symbols {
		if !s.ZeroSymbolAnchor {
			return true
		}
	}
	return false
}

// IsGoProcessEntrypointSymbol 判断符号是否为 Go 包级顶层进程入口（func main() / func init()）。
// 仅命中 Go 源码中的无 receiver 顶层函数，绝不误杀 Go 结构体方法（func (s *Svc) main()）或 TS/JS export function main()。
func IsGoProcessEntrypointSymbol(path string, symbol Symbol) bool {
	if !strings.EqualFold(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))), ".go") {
		return false
	}
	kind := canonicalKind(symbol.Kind)
	if kind != "function" {
		return false
	}
	name := strings.TrimSpace(symbol.Name)
	if name != "main" && name != "init" {
		return false
	}
	sig := strings.TrimSpace(symbol.Signature)
	if strings.HasPrefix(sig, "func (") || strings.HasPrefix(sig, "func(") {
		return false
	}
	return true
}

// IsEligibleBusinessMethodSymbol 判断符号是否满足跨模块可复用能力入口（BusinessMethod）的可见性门控。
// 跨语言统一排除 OS/运行时进程入口（如 Go/C/C++/Rust/Java/Kotlin/C#/Dart/Swift/Scala/Zig 的 main/Main、
// Python 的 main/__main__/if __name__ == "__main__" 等不可被跨模块调用复用的进程启动函数），
// 以及非 Go 语言中“未导出 + 0 跨文件入度 + 顶层自调用（含同文件未导出调用链）”的独立脚本入口，
// 和 Python 无外部导入且 0 跨文件入度的顶层自调用独立脚本函数；
// Go 语言同时要求符号必须导出（Exported==true），显式 route 与前端/SFC component 节点不受导出性限制。
func IsEligibleBusinessMethodSymbol(path string, symbol Symbol) bool {
	if symbol.ZeroSymbolAnchor {
		return false
	}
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

// FindSymbol 按名称、统一类型和期望行号匹配最接近的真实结构化符号（跳过零符号窗口锚点）。
func FindSymbol(symbols []Symbol, name, kind string, line int) (Symbol, bool) {
	wanted := simpleSymbolName(name)
	if wanted == "" {
		return Symbol{}, false
	}
	var match Symbol
	found := false
	for _, symbol := range symbols {
		if symbol.ZeroSymbolAnchor {
			continue
		}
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

// ExtractNodeDeclaration 从源码声明起始行完整提取不含函数体的跨行声明签名，回退到 CodeGraph 提取的签名。
// 严格执行括号/方括号/泛型尖括号/内联解构与默认对象花括号配对，修复 TS/JS/Go/Python/Rust 等跨行签名截断
// （如 `const fn = (a, b = { ... }): Promise<{ ... }> => {` 不再在首个 `{` 处截断为 `const fn = (a, b =`）。
func ExtractNodeDeclaration(lines []string, node codegraph.Node) string {
	return extractNodeDeclaration(lines, node)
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
		if extracted := extractBalancedDeclarationHeader(lines, node, kind); extracted != "" {
			return extracted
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

const maxDeclarationHeaderScanLines = 24

func extractBalancedDeclarationHeader(lines []string, node codegraph.Node, kind string) string {
	startIdx := node.Line - 1
	endLimit := startIdx + maxDeclarationHeaderScanLines - 1
	if node.EndLine >= node.Line && node.EndLine-1 < endLimit {
		endLimit = node.EndLine - 1
	}
	if endLimit >= len(lines) {
		endLimit = len(lines) - 1
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filepath.ToSlash(node.Path))))
	hashCommentLang := ext == ".py" || ext == ".pyi" || ext == ".rb" || ext == ".sh"
	goRawBacktick := ext == ".go"
	isCallable := kind == "function" || kind == "method" || kind == "constructor"

	firstLineTrimmed := strings.TrimSpace(lines[startIdx])
	isExportDefaultArrow := isCallable &&
		strings.HasPrefix(firstLineTrimmed, "export default") &&
		!strings.Contains(firstLineTrimmed, "function") &&
		!strings.Contains(firstLineTrimmed, "class ")

	var parts []string
	parenDepth := 0
	bracketDepth := 0
	angleDepth := 0
	inlineBraceDepth := 0
	seenOpenParen := false
	closedParamParen := false
	seenAssignEq := false
	inReturnTypeAnnotation := false
	inBlockComment := false

	for idx := startIdx; idx <= endLimit; idx++ {
		rawLine := lines[idx]
		codeLine, nextInBlock := stripDeclarationLineComments(rawLine, hashCommentLang, goRawBacktick, inBlockComment)
		inBlockComment = nextInBlock
		line := strings.TrimSpace(codeLine)
		if line == "" {
			if len(parts) > 0 && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
				break
			}
			continue
		}

		var seg strings.Builder
		stopped := false
		inStr := byte(0)
		escaped := false

	charLoop:
		for i := 0; i < len(line); i++ {
			ch := line[i]
			if inStr != 0 {
				seg.WriteByte(ch)
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' && !(inStr == '`' && goRawBacktick) {
					escaped = true
					continue
				}
				if ch == inStr {
					inStr = 0
				}
				continue
			}

			switch ch {
			case '"', '\'', '`':
				inStr = ch
				seg.WriteByte(ch)
				continue
			case '(':
				parenDepth++
				seenOpenParen = true
				seg.WriteByte(ch)
				continue
			case ')':
				if parenDepth > 0 {
					parenDepth--
					if parenDepth == 0 && seenOpenParen {
						closedParamParen = true
					}
				}
				seg.WriteByte(ch)
				continue
			case '[':
				bracketDepth++
				seg.WriteByte(ch)
				continue
			case ']':
				if bracketDepth > 0 {
					bracketDepth--
				}
				seg.WriteByte(ch)
				continue
			case '<':
				if isLikelyGenericAngleOpen(line, i) {
					angleDepth++
				}
				seg.WriteByte(ch)
				continue
			case '>':
				// 跳过 `=>` 与 `->` 的 `>`。
				if i > 0 && (line[i-1] == '=' || line[i-1] == '-') {
					seg.WriteByte(ch)
					continue
				}
				if angleDepth > 0 {
					angleDepth--
				}
				seg.WriteByte(ch)
				continue
			case ':':
				if isCallable && closedParamParen && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
					inReturnTypeAnnotation = true
				}
				seg.WriteByte(ch)
				continue
			case '=':
				// 检查 TS/JS 箭头函数 `=>`：
				// 1) 仅当已越过顶层赋值 `=`（`const fn = (...) => ...`）或 `export default (...) => ...` 才作为函数体边界；
				// 2) 若当前处于返回函数类型标注中且后续仍有顶层 `=>`（如 `): (req: Req) => Resp => {`），跳过返回类型 `=>` 并继续到函数体 `=>`。
				if i+1 < len(line) && line[i+1] == '>' {
					if isCallable && (seenAssignEq || isExportDefaultArrow) && closedParamParen && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
						restAfterArrow := strings.TrimSpace(line[i+2:])
						if inReturnTypeAnnotation && hasTopLevelArrowAfter(restAfterArrow, lines, idx+1, endLimit) {
							inReturnTypeAnnotation = false
							seg.WriteString("=>")
							i++
							continue
						}
						if !hasTopLevelAssignAfter(restAfterArrow) {
							stopped = true
							break charLoop
						}
					}
					seg.WriteString("=>")
					i++
					continue
				}
				if parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
					prev := byte(0)
					if i > 0 {
						prev = line[i-1]
					}
					next := byte(0)
					if i+1 < len(line) {
						next = line[i+1]
					}
					if prev != '!' && prev != '=' && prev != '<' && prev != '>' && next != '=' {
						seenAssignEq = true
						// 越过变量类型标注与赋值 `=` 后重置参数闭合与返回类型标记，正确匹配右侧实际参数列表（如 `const f: (x: number) => void = (x) => {`）。
						closedParamParen = false
						seenOpenParen = false
						inReturnTypeAnnotation = false
					}
				}
				seg.WriteByte(ch)
				continue
			case '{':
				if parenDepth > 0 || bracketDepth > 0 || angleDepth > 0 || inlineBraceDepth > 0 {
					// 参数解构 `{ a, b }`、默认对象值 `b = { k: 1 }` 或泛型内联对象类型 `Promise<{ ok: boolean }>` 绝不截断。
					inlineBraceDepth++
					seg.WriteByte(ch)
					continue
				}
				if isCallable && closedParamParen && isInlineReturnObjectTypeBrace(line, i, lines, idx, endLimit) {
					inlineBraceDepth++
					seg.WriteByte(ch)
					continue
				}
				// 顶层函数体 / 类型体起始花括号：完整结束声明头提取。
				stopped = true
				break charLoop
			case '}':
				if inlineBraceDepth > 0 {
					inlineBraceDepth--
					seg.WriteByte(ch)
					continue
				}
				stopped = true
				break charLoop
			case ';':
				if parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
					stopped = true
					break charLoop
				}
				seg.WriteByte(ch)
				continue
			}

			seg.WriteByte(ch)
		}

		chunk := strings.TrimSpace(seg.String())
		if !stopped && parenDepth == 0 && bracketDepth == 0 && angleDepth == 0 && inlineBraceDepth == 0 {
			// Python/Ruby 等冒号结尾声明头（如 `def foo(...) -> Ret:`）：在闭合括号后遇到行尾冒号停止。
			if strings.HasSuffix(chunk, ":") && (!isCallable || closedParamParen || hashCommentLang) {
				// TS 返回类型单独换行写法（如 `):` 紧跟下一行类型）不能在冒号处截断！
				if hashCommentLang || !nextLineContinuesReturnType(lines, idx+1, endLimit) {
					chunk = strings.TrimSpace(strings.TrimSuffix(chunk, ":"))
					stopped = true
				}
			}
		}
		if chunk != "" {
			parts = append(parts, chunk)
		}
		if stopped {
			break
		}

		// 若尚未闭合括号/泛型/内联对象，继续扫描下一行。
		if parenDepth > 0 || bracketDepth > 0 || angleDepth > 0 || inlineBraceDepth > 0 {
			continue
		}
		if !isCallable {
			if idx > startIdx || !nextLineStartsBodyOrClause(lines, idx+1, endLimit) {
				break
			}
			continue
		}
		// 对可调用声明：尚未见到 `(`（如 `export const fn =\n  async (\n...`）时继续向下找参数列表。
		if !seenOpenParen {
			if seenAssignEq || strings.HasSuffix(chunk, "=") || strings.HasSuffix(chunk, "async") {
				continue
			}
			break
		}
		// 已闭合参数 `)`：若处于 where 子句、冒号换行返回类型或下一行承接返回类型 / where / throws / `=>` / `{` 则继续扫描，否则结束（如接口方法声明）。
		if closedParamParen {
			lowerChunk := strings.ToLower(chunk)
			inWhereContinuation := lowerChunk == "where" || strings.HasSuffix(lowerChunk, " where") ||
				(strings.HasSuffix(chunk, ",") && hasWhereClausePrefix(parts))
			inReturnTypeContinuation := !hashCommentLang && strings.HasSuffix(chunk, ":") && nextLineContinuesReturnType(lines, idx+1, endLimit)
			if !inWhereContinuation && !inReturnTypeContinuation && !nextLineContinuesCallableHeader(lines, idx+1, endLimit) {
				break
			}
		}
	}

	return normalizeDeclarationSpacing(strings.Join(parts, " "))
}

func hasWhereClausePrefix(parts []string) bool {
	for _, p := range parts {
		lower := strings.ToLower(p)
		if lower == "where" || strings.HasSuffix(lower, " where") || strings.Contains(lower, " where ") {
			return true
		}
	}
	return false
}

func stripDeclarationLineComments(line string, hashCommentLang, goRawBacktick, inBlock bool) (string, bool) {
	var out strings.Builder
	out.Grow(len(line))
	inStr := byte(0)
	escaped := false

	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inBlock {
			if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inStr != 0 {
			out.WriteByte(ch)
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' && !(inStr == '`' && goRawBacktick) {
				escaped = true
				continue
			}
			if ch == inStr {
				inStr = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' || ch == '`' {
			inStr = ch
			out.WriteByte(ch)
			continue
		}
		if hashCommentLang && ch == '#' {
			break
		}
		if ch == '/' && i+1 < len(line) {
			if line[i+1] == '/' {
				break
			}
			if line[i+1] == '*' {
				inBlock = true
				i++
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String(), inBlock
}

// isLikelyGenericAngleOpen 识别紧邻标识符或 `=`/`async`/`return`/`default`/`(`/`,` 后接空格的泛型起始 `<Identifier`（含行尾换行写法 `async <\n T extends ...>`），
// 既覆盖 `= <T extends {...}>`、`async <T extends ...>`、`export default <T>`，又避免误判比较运算 `a < b` 或 `x < 10`。
func isLikelyGenericAngleOpen(line string, idx int) bool {
	if idx+1 < len(line) {
		next := line[idx+1]
		if next == '=' || next == '<' || next == ' ' || next == '\t' {
			return false
		}
		if !((next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '_' || next == '$' || next == '{' || next == '[') {
			return false
		}
	}
	prevIdx := idx - 1
	for prevIdx >= 0 && (line[prevIdx] == ' ' || line[prevIdx] == '\t') {
		prevIdx--
	}
	if prevIdx < 0 {
		return true
	}
	prev := line[prevIdx]
	switch prev {
	case '=', '(', ',', ':', '[', '{', '&', '|', '?', ')':
		return true
	}
	if isDeclIdentChar(prev) {
		// 紧邻标识符（无空格），如 `Promise<T>`、`process_batch<T>`、`Array<string>`。
		if prevIdx == idx-1 {
			return true
		}
		// 存在空格时仅在允许引出泛型表达式/声明的关键字之后放行（如 `async <T>`、`return <T>`、`default <T>`）。
		wordStart := prevIdx
		for wordStart > 0 && isDeclIdentChar(line[wordStart-1]) {
			wordStart--
		}
		switch line[wordStart : prevIdx+1] {
		case "async", "return", "default", "export", "new", "typeof", "extends", "implements", "function", "class", "interface", "type":
			return true
		}
	}
	return false
}

func isDeclIdentChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || b == '$'
}

// hasTopLevelArrowAfter 检查当前 `=>` 之后（同行或紧邻后续声明行，遇顶层 `{`/`;` 前）是否还存在另一个顶层 `=>`，
// 用于区分高阶箭头函数的返回函数类型 `): (req: Req) => Resp => {` 与真正函数体分隔 `=>`。
func hasTopLevelArrowAfter(restOnLine string, lines []string, nextIdx, endLimit int) bool {
	scan := func(s string) (found bool, stop bool) {
		paren, bracket, brace := 0, 0, 0
		inStr := byte(0)
		escaped := false
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if inStr != 0 {
				if escaped {
					escaped = false
					continue
				}
				if ch == '\\' {
					escaped = true
					continue
				}
				if ch == inStr {
					inStr = 0
				}
				continue
			}
			switch ch {
			case '"', '\'', '`':
				inStr = ch
			case '(':
				paren++
			case ')':
				if paren > 0 {
					paren--
				}
			case '[':
				bracket++
			case ']':
				if bracket > 0 {
					bracket--
				}
			case '{':
				if paren == 0 && bracket == 0 && brace == 0 {
					return false, true
				}
				brace++
			case '}':
				if brace > 0 {
					brace--
				}
			case ';':
				if paren == 0 && bracket == 0 && brace == 0 {
					return false, true
				}
			case '=':
				if paren == 0 && bracket == 0 && brace == 0 && i+1 < len(s) && s[i+1] == '>' {
					return true, true
				}
			}
		}
		return false, false
	}

	if found, stop := scan(restOnLine); stop {
		return found
	}
	for idx := nextIdx; idx <= endLimit && idx <= nextIdx+4; idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		if found, stop := scan(trimmed); stop {
			return found
		}
	}
	return false
}

func hasTopLevelAssignAfter(rest string) bool {
	paren, bracket, brace := 0, 0, 0
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case '=':
			if paren == 0 && bracket == 0 && brace == 0 {
				if i+1 < len(rest) && (rest[i+1] == '=' || rest[i+1] == '>') {
					i++
					continue
				}
				return true
			}
		}
	}
	return false
}

// isInlineReturnObjectTypeBrace 判断参数闭合后的 `{` 是否为 TS 内联返回对象类型（如 `): { ok: boolean } {` 或 `): { ok: boolean } => {`）。
func isInlineReturnObjectTypeBrace(line string, braceIdx int, lines []string, lineIdx, endLimit int) bool {
	prefix := strings.TrimSpace(line[:braceIdx])
	if prefix == "" {
		return false
	}
	last := prefix[len(prefix)-1]
	if last != ':' && last != '&' && last != '|' {
		return false
	}
	// 向前预读匹配花括号并检查闭合 `}` 之后是否紧跟 `{`、`=>`、`|`、`&` 或 `;`。
	depth := 1
	for cur := lineIdx; cur <= endLimit && cur <= lineIdx+10; cur++ {
		text := strings.TrimSpace(lines[cur])
		start := 0
		if cur == lineIdx {
			start = braceIdx + 1
			text = line
		}
		for i := start; i < len(text); i++ {
			switch text[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth == 0 {
					after := strings.TrimSpace(text[i+1:])
					if after == "" && cur+1 <= endLimit {
						after = strings.TrimSpace(lines[cur+1])
					}
					return strings.HasPrefix(after, "{") ||
						strings.HasPrefix(after, "=>") ||
						strings.HasPrefix(after, "|") ||
						strings.HasPrefix(after, "&") ||
						strings.HasPrefix(after, ";") ||
						strings.HasPrefix(after, "[]")
				}
			}
		}
	}
	return false
}

func nextLineContinuesReturnType(lines []string, nextIdx, endLimit int) bool {
	for idx := nextIdx; idx <= endLimit; idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		first := trimmed[0]
		switch first {
		case '{', '|', '&', '(', '[', '\'', '"':
			return true
		}
		if (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z') || first == '_' || first == '$' {
			wordEnd := 1
			for wordEnd < len(trimmed) && isDeclIdentChar(trimmed[wordEnd]) {
				wordEnd++
			}
			switch trimmed[:wordEnd] {
			case "return", "if", "for", "while", "switch", "try", "const", "let", "var",
				"throw", "break", "continue", "pass", "raise", "def", "class", "import", "from", "with", "assert", "yield", "del":
				return false
			default:
				return true
			}
		}
		return false
	}
	return false
}

func nextLineStartsBodyOrClause(lines []string, nextIdx, endLimit int) bool {
	for idx := nextIdx; idx <= endLimit; idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		return strings.HasPrefix(trimmed, "{") ||
			strings.HasPrefix(lower, "extends ") ||
			strings.HasPrefix(lower, "implements ") ||
			strings.HasPrefix(lower, "where ")
	}
	return false
}

func nextLineContinuesCallableHeader(lines []string, nextIdx, endLimit int) bool {
	for idx := nextIdx; idx <= endLimit; idx++ {
		trimmed := strings.TrimSpace(lines[idx])
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		return strings.HasPrefix(trimmed, ":") ||
			strings.HasPrefix(trimmed, "->") ||
			strings.HasPrefix(trimmed, "=>") ||
			strings.HasPrefix(trimmed, "{") ||
			strings.HasPrefix(trimmed, "(") ||
			strings.HasPrefix(lower, "where ") ||
			lower == "where" ||
			strings.HasPrefix(lower, "throws ")
	}
	return false
}

func normalizeDeclarationSpacing(raw string) string {
	joined := strings.Join(strings.Fields(raw), " ")
	joined = strings.ReplaceAll(joined, "( ", "(")
	joined = strings.ReplaceAll(joined, ", )", ")")
	joined = strings.ReplaceAll(joined, " )", ")")
	joined = strings.ReplaceAll(joined, ",)", ")")
	joined = strings.ReplaceAll(joined, ", >", ">")
	joined = strings.ReplaceAll(joined, ",>", ">")
	joined = strings.ReplaceAll(joined, ", }", " }")
	joined = strings.ReplaceAll(joined, "; }", " }")
	joined = strings.ReplaceAll(joined, " ,", ",")
	joined = strings.ReplaceAll(joined, " :", ":")
	joined = strings.TrimRight(strings.TrimSpace(joined), ",")
	joined = strings.TrimSuffix(strings.TrimSpace(joined), "=>")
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
