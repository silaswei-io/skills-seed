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
// Go 语言要求符号必须导出（Exported==true），仅 main 入口函数、显式 route 节点与前端/SFC component 节点例外。
func IsEligibleBusinessMethodSymbol(path string, symbol Symbol) bool {
	kind := canonicalKind(symbol.Kind)
	if kind == "route" || kind == "component" {
		return true
	}
	if strings.EqualFold(filepath.Ext(strings.TrimSpace(filepath.ToSlash(path))), ".go") {
		if kind == "function" && strings.TrimSpace(symbol.Name) == "main" {
			return true
		}
		return symbol.Exported
	}
	return true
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
	if canonicalKind(node.Kind) == "component" {
		if sig := strings.TrimSpace(node.Signature); sig != "" {
			return sig
		}
		return "component " + strings.TrimSpace(node.Name)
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
