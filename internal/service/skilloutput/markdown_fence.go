package skilloutput

import "strings"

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
