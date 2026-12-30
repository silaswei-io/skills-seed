package skilloutput

import (
	"strings"
)

// ReferenceDocDecision 描述单份按需参考文档经预渲染与微文件门禁判定后的发布决策：
// 体量达标时独立落盘至 references/<name>.md；落入微文件阈值时以同源无损内容内联回 SKILL.md。
type ReferenceDocDecision struct {
	Standalone bool   // true 表示独立落盘，false 表示落入微文件阈值需要内联
	Rendered   string // 独立页完整渲染内容
	InlineBody string // 同源去壳并降级标题后的无损内联 Markdown
}

// EvaluateReferenceDoc 对预渲染后的参考文档执行统一的微文件门禁判定，
// 并按需生成同源降级标题后的无损内联正文，供单仓与工作区生成器共同复用。
func EvaluateReferenceDoc(rendered string) ReferenceDocDecision {
	if !IsMicroReferenceMarkdown([]byte(rendered)) {
		return ReferenceDocDecision{
			Standalone: true,
			Rendered:   rendered,
		}
	}
	return ReferenceDocDecision{
		Standalone: false,
		Rendered:   rendered,
		InlineBody: InlineReferenceMarkdown(rendered),
	}
}

// InlineReferenceMarkdown 将独立参考页的渲染结果无损转换为可嵌入 SKILL.md 的同源二级章节：
// 1. 仅在围栏代码块外部将 ATX 标题统一降级一层（# -> ##，## -> ###，上限 ######）；
// 2. 剔除紧跟独立页一级标题的页级元信息行（**语言**: / **Language**:），避免与 SKILL.md 顶部元信息重复；
// 3. 完整保留全部正文、表格、列表与代码块，确保零信息丢失。
func InlineReferenceMarkdown(rendered string) string {
	lines := strings.Split(strings.ReplaceAll(rendered, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))

	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	sawTopHeading := false
	checkedMetaAfterHeading := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ch, n := DetectCodeFenceStart(line); n >= 3 {
				if sawTopHeading && !checkedMetaAfterHeading {
					checkedMetaAfterHeading = true
					out = append(out, "")
				}
				inFence = true
				fenceChar = ch
				fenceLen = n
				out = append(out, line)
				continue
			}
		} else {
			if IsCodeFenceClose(line, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
			out = append(out, line)
			continue
		}

		if len(out) == 0 && trimmed == "" {
			continue
		}
		if sawTopHeading && !checkedMetaAfterHeading {
			if trimmed == "" {
				continue
			}
			checkedMetaAfterHeading = true
			if isStandaloneMetaLine(trimmed) {
				continue
			}
			out = append(out, "")
		}

		if demoted, isHeading := demoteATXHeading(line); isHeading {
			if !sawTopHeading && strings.HasPrefix(trimmed, "# ") {
				sawTopHeading = true
			}
			out = append(out, demoted)
			continue
		}
		out = append(out, line)
	}

	return strings.TrimSpace(strings.Join(out, "\n"))
}

func isStandaloneMetaLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "**语言**:") || strings.HasPrefix(trimmed, "**Language**:")
}

func demoteATXHeading(line string) (string, bool) {
	trimmedLeft := strings.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmedLeft)
	if leadingSpaces > 3 || !strings.HasPrefix(trimmedLeft, "#") {
		return line, false
	}
	hashes := 0
	for hashes < len(trimmedLeft) && trimmedLeft[hashes] == '#' {
		hashes++
	}
	if hashes == 0 || hashes > 6 {
		return line, false
	}
	if hashes < len(trimmedLeft) && trimmedLeft[hashes] != ' ' && trimmedLeft[hashes] != '\t' {
		return line, false
	}
	if hashes < 6 {
		return line[:leadingSpaces] + "#" + trimmedLeft, true
	}
	return line, true
}

// DetectCodeFenceStart 按 CommonMark §4.5 规范检测围栏代码块起始行（仅允许 0-3 个前导空格，
// 至少 3 个连续 ` 或 ~；反引号围栏的 info string 不得包含反引号）。
func DetectCodeFenceStart(line string) (byte, int) {
	trimmedLeft := strings.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmedLeft)
	if leadingSpaces > 3 || len(trimmedLeft) < 3 {
		return 0, 0
	}
	ch := trimmedLeft[0]
	if ch != '`' && ch != '~' {
		return 0, 0
	}
	n := 0
	for n < len(trimmedLeft) && trimmedLeft[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0
	}
	// CommonMark 约定反引号围栏的 info string 不能包含反引号。
	if ch == '`' && strings.ContainsRune(trimmedLeft[n:], '`') {
		return 0, 0
	}
	return ch, n
}

// IsCodeFenceClose 按 CommonMark §4.5 规范检测围栏代码块闭合行（0-3 个前导空格、
// 同字符且长度不少于开启围栏，尾部仅允许空白字符）。
func IsCodeFenceClose(line string, fenceChar byte, minLen int) bool {
	trimmedLeft := strings.TrimLeft(line, " ")
	leadingSpaces := len(line) - len(trimmedLeft)
	if leadingSpaces > 3 || len(trimmedLeft) < minLen || trimmedLeft[0] != fenceChar {
		return false
	}
	n := 0
	for n < len(trimmedLeft) && trimmedLeft[n] == fenceChar {
		n++
	}
	return n >= minLen && strings.TrimSpace(trimmedLeft[n:]) == ""
}
