package sourcecode

import (
	"strings"
	"unicode"
)

const zeroSymbolTokenWindowRadius = 3

// MatchZeroSymbolLineWindow 对无 AST 符号文件（如模板、SQL、IDL、声明式配置）降级做 line±3 词元校验，
// 既保留真实行号与符号锚点，又拒绝无词元支撑的幻觉证据。
func MatchZeroSymbolLineWindow(lines []string, line int, rawSymbol string) (int, bool) {
	if line < 1 || line > len(lines) {
		return 0, false
	}
	rawSymbol = strings.TrimSpace(rawSymbol)
	tokens := extractEvidenceIdentifierTokens(rawSymbol)
	if len(tokens) == 0 {
		return 0, false
	}

	startLine := max(1, line-zeroSymbolTokenWindowRadius)
	endLine := min(len(lines), line+zeroSymbolTokenWindowRadius)

	// 构建窗口内所有行的词元集合（保留精确大小写与小写两种索引）。
	lineTokens := make(map[int]map[string]bool, endLine-startLine+1)
	lineTokensLower := make(map[int]map[string]bool, endLine-startLine+1)
	windowTokensLower := make(map[string]bool)
	for ln := startLine; ln <= endLine; ln++ {
		exact := make(map[string]bool)
		lower := make(map[string]bool)
		for _, tok := range extractEvidenceIdentifierTokens(lines[ln-1]) {
			exact[tok] = true
			low := strings.ToLower(tok)
			lower[low] = true
			windowTokensLower[low] = true
		}
		lineTokens[ln] = exact
		lineTokensLower[ln] = lower
	}

	// 按与声明行号的距离由近到远遍历候选行（0, -1, +1, -2, +2, -3, +3）。
	orderedLines := make([]int, 0, endLine-startLine+1)
	orderedLines = append(orderedLines, line)
	for d := 1; d <= zeroSymbolTokenWindowRadius; d++ {
		if line-d >= startLine {
			orderedLines = append(orderedLines, line-d)
		}
		if line+d <= endLine {
			orderedLines = append(orderedLines, line+d)
		}
	}

	hasSpace := strings.ContainsAny(rawSymbol, " \t")
	if !hasSpace {
		// 作用域限定符（如 Service.Method / pkg::Type / .FieldName）：
		// 1. 优先全词元在单行精确命中；
		// 2. 其次全部词元在 line±3 窗口内共同出现且叶子词元在候选行命中；
		// 3. 若限定前缀声明在窗口外，仅当叶子词元具备足够区分度（>=4 字符且非高频泛词）时允许精确大小写叶子降级，
		//    避免 `GhostTable.id` / `Fake.name` 等高频短词误匹配。
		leaf := tokens[len(tokens)-1]
		leafLower := strings.ToLower(leaf)
		for _, ln := range orderedLines {
			allExact := true
			for _, tok := range tokens {
				if !lineTokens[ln][tok] {
					allExact = false
					break
				}
			}
			if allExact {
				return ln, true
			}
		}
		if len(tokens) == 1 {
			if len(leaf) >= 4 {
				for _, ln := range orderedLines {
					if lineTokensLower[ln][leafLower] {
						return ln, true
					}
				}
			}
			return 0, false
		}
		allInWindow := true
		for _, tok := range tokens {
			if !windowTokensLower[strings.ToLower(tok)] {
				allInWindow = false
				break
			}
		}
		if allInWindow {
			for _, ln := range orderedLines {
				if lineTokens[ln][leaf] || lineTokensLower[ln][leafLower] {
					return ln, true
				}
			}
		}
		if isDistinctiveLeafEvidenceToken(leaf) {
			for _, ln := range orderedLines {
				if lineTokens[ln][leaf] {
					return ln, true
				}
			}
		}
		return 0, false
	}

	// 多词声明（如 `CREATE TABLE orders`、`service OrderGateway`）：要求所有词元均出现在 line±3 窗口内。
	for _, tok := range tokens {
		if !windowTokensLower[strings.ToLower(tok)] {
			return 0, false
		}
	}
	bestLine := 0
	bestHits := -1
	leafLower := strings.ToLower(tokens[len(tokens)-1])
	for _, ln := range orderedLines {
		hits := 0
		for _, tok := range tokens {
			if lineTokensLower[ln][strings.ToLower(tok)] {
				hits++
			}
		}
		if lineTokensLower[ln][leafLower] {
			hits += 2
		}
		if hits > bestHits {
			bestHits = hits
			bestLine = ln
		}
	}
	if bestLine == 0 {
		return 0, false
	}
	return bestLine, true
}

// isDistinctiveLeafEvidenceToken 限制无限定前缀时的叶子降级校验仅接受具备区分度的词元，
// 避免 id/name/type/key 等短高频词导致幻觉作用域符号（如 GhostTable.id）误通过。
func isDistinctiveLeafEvidenceToken(token string) bool {
	if len(token) < 4 {
		return false
	}
	switch strings.ToLower(token) {
	case "type", "name", "data", "item", "list", "info", "code", "text", "body",
		"args", "opts", "conf", "init", "main", "func", "true", "false", "null",
		"none", "void", "else", "case", "from", "with", "into", "char", "bool",
		"self", "this", "value", "error", "field", "index", "count", "state", "status":
		return false
	default:
		return true
	}
}

func extractEvidenceIdentifierTokens(text string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}
