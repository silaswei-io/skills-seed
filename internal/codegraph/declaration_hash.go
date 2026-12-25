package codegraph

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// PopulateStructuralSignatures 为空 Signature 的结构性类型节点（struct/interface/type_alias/class/enum 等）
// 按源码行范围计算去注释、空白归一化后的声明哈希，堵住字段或契约变更漏检。
func PopulateStructuralSignatures(root string, index *Index) {
	populateStructuralSignatures(root, index, false, nil)
}

// PopulateStructuralSignaturesForPaths 仅对 allowedPaths 命中的未变更磁盘源码文件回填结构性类型声明哈希（用于旧版基线平滑迁移）。
func PopulateStructuralSignaturesForPaths(root string, index *Index, allowedPaths map[string]bool) {
	if len(allowedPaths) == 0 {
		return
	}
	populateStructuralSignatures(root, index, false, allowedPaths)
}

// RefreshStructuralSignatures 从磁盘源码强制重新计算结构性类型节点的声明哈希（用于未重新 Scan 的只读预览）。
func RefreshStructuralSignatures(root string, index *Index) {
	populateStructuralSignatures(root, index, true, nil)
}

func populateStructuralSignatures(root string, index *Index, overwrite bool, allowedPaths map[string]bool) {
	if strings.TrimSpace(root) == "" || index == nil || len(index.Nodes) == 0 {
		return
	}

	// 按文件收集含函数体的子方法行区间，避免 class 内纯方法体改动误触发类型级结构变更。
	methodBodyRangesByFile := make(map[string][][2]int)
	for _, node := range index.Nodes {
		if node.Path == "" || node.DeclarationOnly {
			continue
		}
		if allowedPaths != nil && !allowedPaths[node.Path] {
			continue
		}
		if (node.Kind == "method" || node.Kind == "function") && node.Line >= 1 && node.EndLine >= node.Line {
			methodBodyRangesByFile[node.Path] = append(methodBodyRangesByFile[node.Path], [2]int{node.Line, node.EndLine})
		}
	}

	fileLinesCache := make(map[string][]string)
	fileMissing := make(map[string]bool)

	for i := range index.Nodes {
		node := &index.Nodes[i]
		if node.Path == "" || strings.TrimSpace(node.Signature) != "" {
			continue
		}
		if allowedPaths != nil && !allowedPaths[node.Path] {
			continue
		}
		if !isStructuralDeclarationHashKind(node.Kind) {
			continue
		}
		if !overwrite && strings.TrimSpace(node.DeclarationHash) != "" {
			continue
		}
		if fileMissing[node.Path] {
			continue
		}
		lines, cached := fileLinesCache[node.Path]
		if !cached {
			fullPath := filepath.Join(root, filepath.FromSlash(node.Path))
			data, err := os.ReadFile(fullPath)
			if err != nil {
				fileMissing[node.Path] = true
				continue
			}
			normalizedNewlines := strings.ReplaceAll(string(data), "\r\n", "\n")
			lines = strings.Split(normalizedNewlines, "\n")
			fileLinesCache[node.Path] = lines
		}
		var childMethodRanges [][2]int
		if node.Kind == "class" || node.Kind == "enum" {
			childMethodRanges = methodBodyRangesByFile[node.Path]
		}
		if hash := computeNormalizedDeclarationHash(lines, strings.ToLower(filepath.Ext(node.Path)), *node, childMethodRanges); hash != "" {
			node.DeclarationHash = hash
		}
	}
}

func isStructuralDeclarationHashKind(kind string) bool {
	switch kind {
	case "struct", "interface", "type_alias", "class", "enum", "trait", "protocol":
		return true
	default:
		return false
	}
}

func computeNormalizedDeclarationHash(lines []string, ext string, node Node, methodRanges [][2]int) string {
	if len(lines) == 0 || node.Line < 1 || node.Line > len(lines) {
		return ""
	}
	startLine := node.Line
	endLine := node.EndLine
	if endLine < startLine {
		endLine = startLine
	}
	if endLine > len(lines) {
		endLine = len(lines)
	}

	var excluded map[int]bool
	if len(methodRanges) > 0 && endLine > startLine {
		for _, mr := range methodRanges {
			// 剔除位于类型声明头之后的非声明型子方法区间（含 Python 等无独立闭合括号语言的末尾子方法 mr[1] == endLine）。
			if mr[0] > startLine && mr[1] <= endLine {
				if excluded == nil {
					excluded = make(map[int]bool)
				}
				for ln := mr[0]; ln <= mr[1]; ln++ {
					excluded[ln] = true
				}
			}
		}
	}

	var sb strings.Builder
	for ln := startLine; ln <= endLine; ln++ {
		if excluded[ln] {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(lines[ln-1])
	}

	stripped := stripDeclarationComments(sb.String(), ext)
	normalized := strings.Join(strings.Fields(stripped), " ")
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func supportsHashLineComment(ext string) bool {
	switch ext {
	case ".py", ".pyi", ".rb", ".sh", ".bash", ".zsh", ".ex", ".exs", ".yaml", ".yml", ".toml", ".graphql", ".gql":
		return true
	default:
		return false
	}
}

// stripDeclarationComments 在保留字符串/原始字符串（如 Go struct tag）字面量的前提下剥离行注释与块注释。
func stripDeclarationComments(src string, ext string) string {
	hashComment := supportsHashLineComment(ext)
	phpStyle := ext == ".php"
	isGraphQL := ext == ".graphql" || ext == ".gql"
	isPython := ext == ".py" || ext == ".pyi"
	var out strings.Builder
	out.Grow(len(src))

	n := len(src)
	for i := 0; i < n; {
		ch := src[i]

		// Python 三引号 docstring 与 GraphQL """...""" 块描述：仅承载文档说明，剥离以聚焦字段/类型契约变更。
		if (isPython && (i+2 < n && (src[i:i+3] == `"""` || src[i:i+3] == `'''`))) ||
			(isGraphQL && i+2 < n && src[i:i+3] == `"""`) {
			quote := src[i : i+3]
			i += 3
			for i+2 < n {
				if src[i] == '\\' && i+3 < n && src[i+1:i+4] == quote {
					i += 4
					continue
				}
				if src[i:i+3] == quote {
					break
				}
				i++
			}
			if i+2 < n {
				i += 3
			} else {
				i = n
			}
			out.WriteByte(' ')
			continue
		}

		// 反引号原始字符串（Go struct tag / TS 模板字面量）：完整保留内容。
		if ch == '`' {
			out.WriteByte(ch)
			i++
			for i < n {
				c := src[i]
				out.WriteByte(c)
				i++
				if c == '`' {
					break
				}
			}
			continue
		}

		// 双引号或单引号字面量：保留转义与字面量内容（GraphQL 无单引号字符串，避免注释外撇号误入字面量）。
		if ch == '"' || (ch == '\'' && !isGraphQL) {
			quote := ch
			out.WriteByte(ch)
			i++
			for i < n {
				c := src[i]
				out.WriteByte(c)
				i++
				if c == '\\' && i < n {
					out.WriteByte(src[i])
					i++
					continue
				}
				if c == quote {
					break
				}
			}
			continue
		}

		// C 系 // 行注释。
		if !hashComment && ch == '/' && i+1 < n && src[i+1] == '/' {
			i += 2
			for i < n && src[i] != '\n' {
				i++
			}
			out.WriteByte(' ')
			continue
		}

		// C 系 /* ... */ 块注释。
		if !hashComment && ch == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			} else {
				i = n
			}
			out.WriteByte(' ')
			continue
		}

		// 脚本语言 # 行注释（PHP 8 保留 #[Attribute] 属性注解）。
		if ch == '#' && (hashComment || (phpStyle && !(i+1 < n && src[i+1] == '['))) {
			i++
			for i < n && src[i] != '\n' {
				i++
			}
			out.WriteByte(' ')
			continue
		}

		out.WriteByte(ch)
		i++
	}
	return out.String()
}
