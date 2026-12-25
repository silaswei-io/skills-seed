// Package sourcecode 提供基于统一 CodeGraph 结构索引的只读源码事实提取与校验。
package sourcecode

import (
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
)

// Symbol 是源码结构核验使用的统一符号定义。
type Symbol struct {
	Name      string
	Kind      string
	Line      int
	Signature string
	Exported  bool
}

// IsEligibleBusinessMethodSymbol 判断符号是否满足跨模块可复用能力入口（BusinessMethod）的可见性门控。
// 跨语言统一排除 OS/运行时进程入口（如 Go/C/C++/Rust/Java/Kotlin/C#/Dart/Swift/Scala/Zig 的 main/Main、
// Python 的 main/__main__/if __name__ == "__main__" 等不可被跨模块调用复用的进程启动函数）；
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
	return true
}

// IsProcessEntrypointSymbol 判断符号是否为跨语言通用的 OS/运行时进程入口点。
// 这类入口只能由运行时启动，不应作为可复用业务能力出现在 business-methods 索引中，但仍保留于模块结构描述。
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
		return kind == "function" && (name == "main" || name == "init")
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
	case ".java", ".kt", ".kts", ".scala":
		return name == "main"
	case ".cs":
		return name == "Main" || name == "main"
	case ".py", ".pyi":
		if name == "__main__" || (kind == "function" && name == "main") {
			return true
		}
		if strings.Contains(sig, "__name__") && strings.Contains(sig, "__main__") {
			return true
		}
	case ".dart", ".swift", ".zig":
		return kind == "function" && name == "main"
	default:
		// 未知扩展名或空路径兜底：顶层 main 函数同样视为进程入口。
		return kind == "function" && name == "main"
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
			Name:      strings.TrimSpace(node.Name),
			Kind:      kind,
			Line:      node.Line,
			Signature: extractNodeDeclaration(lines, node),
			Exported:  node.Exported || kind == "route" || kind == "component",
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
