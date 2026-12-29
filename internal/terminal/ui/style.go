package ui

import (
	"io"
	"strings"

	"github.com/mattn/go-runewidth"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
)

// Palette 根据终端能力提供克制的语义样式与状态图标。
// 正文绝不使用 ansiWhite，始终保持终端默认前景色以兼容深色和浅色主题。
type Palette struct {
	Caps Capabilities
}

// NewPalette 为指定输出流创建语义调色板。
func NewPalette(w io.Writer) Palette {
	return Palette{Caps: Detect(w)}
}

// PaletteForCapabilities 使用给定终端能力创建调色板。
func PaletteForCapabilities(caps Capabilities) Palette {
	return Palette{Caps: caps}
}

func (p Palette) wrap(code, text string) string {
	if !p.Caps.ColorEnabled || text == "" {
		return text
	}
	return code + text + ansiReset
}

func (p Palette) Bold(text string) string    { return p.wrap(ansiBold, text) }
func (p Palette) Dim(text string) string     { return p.wrap(ansiDim, text) }
func (p Palette) Success(text string) string { return p.wrap(ansiGreen, text) }
func (p Palette) Warn(text string) string    { return p.wrap(ansiYellow, text) }
func (p Palette) Error(text string) string   { return p.wrap(ansiRed, text) }
func (p Palette) Accent(text string) string  { return p.wrap(ansiCyan, text) }
func (p Palette) Plain(text string) string   { return text }

func (p Palette) IconOK() string {
	if p.Caps.UnicodeEnabled {
		return p.Success("✓")
	}
	return p.Success("OK")
}

func (p Palette) IconWarn() string {
	if p.Caps.UnicodeEnabled {
		return p.Warn("⚠")
	}
	return p.Warn("WARN")
}

func (p Palette) IconErr() string {
	if p.Caps.UnicodeEnabled {
		return p.Error("✗")
	}
	return p.Error("ERR")
}

func (p Palette) IconDot() string {
	if p.Caps.UnicodeEnabled {
		return p.Dim("·")
	}
	return p.Dim("-")
}

func (p Palette) IconArrow() string {
	if p.Caps.UnicodeEnabled {
		return "→"
	}
	return "->"
}

func (p Palette) IconPointer() string {
	if p.Caps.UnicodeEnabled {
		return p.Accent("▸")
	}
	return p.Accent(">")
}

func (p Palette) SpinnerFrames() []string {
	if p.Caps.UnicodeEnabled {
		return []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	}
	return []string{"|", "/", "-", "\\"}
}

func (p Palette) BarChars() (filled, tip, empty string) {
	if p.Caps.UnicodeEnabled {
		return "━", "╸", "─"
	}
	return "#", ">", "-"
}

// StripANSI 剥离字符串中的所有 ANSI CSI 转义序列。
func StripANSI(s string) string {
	if !strings.ContainsRune(s, '\x1b') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			end := scanCSIEnd(s, i+2)
			i = end
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// DisplayWidth 计算字符串在终端上的实际显示列宽（自动忽略 ANSI 转义序列并正确处理 CJK 宽字符）。
func DisplayWidth(s string) int {
	return runewidth.StringWidth(StripANSI(s))
}

// PadRight 使用 ANSI-aware 终端显示宽度在右侧补齐空格。
func PadRight(s string, width int) string {
	padding := width - DisplayWidth(s)
	if padding <= 0 {
		return s
	}
	return s + strings.Repeat(" ", padding)
}

// PadLeft 使用 ANSI-aware 终端显示宽度在左侧补齐空格。
func PadLeft(s string, width int) string {
	padding := width - DisplayWidth(s)
	if padding <= 0 {
		return s
	}
	return strings.Repeat(" ", padding) + s
}

// Truncate 按终端显示列宽与 Unicode UAX #29 字素簇（grapheme cluster）边界安全截断文本：
// 计算宽度时跳过 ANSI CSI 转义序列，确保 CJK 宽字符、ZWJ 组合 Emoji（如 👨‍👩‍👧‍👦）与肤色修饰符不被劈裂，
// 且若截断前存在未关闭颜色则自动补 \033[0m 防止颜色泄漏。
func Truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if DisplayWidth(s) <= maxWidth {
		return s
	}
	ellipsis := "…"
	ellipsisWidth := runewidth.StringWidth(ellipsis)
	if maxWidth <= ellipsisWidth {
		return ""
	}
	target := maxWidth - ellipsisWidth

	var b strings.Builder
	b.Grow(len(s))
	used := 0
	ansiOpen := false
	truncated := false

	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			end := scanCSIEnd(s, i+2)
			seq := s[i:end]
			b.WriteString(seq)
			if seq == ansiReset || seq == "\033[m" {
				ansiOpen = false
			} else if len(seq) > 0 && seq[len(seq)-1] == 'm' {
				ansiOpen = true
			}
			i = end
			continue
		}

		// 找到下一段连续纯文本（直到下一个 CSI 序列或字符串结尾）
		segStart := i
		for i < len(s) {
			if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
				break
			}
			i++
		}
		seg := s[segStart:i]
		segWidth := runewidth.StringWidth(seg)
		if used+segWidth <= target {
			b.WriteString(seg)
			used += segWidth
			continue
		}

		rem := target - used
		if rem > 0 {
			// go-runewidth v0.0.19 内部基于 Unicode UAX #29 grapheme cluster 切分，绝不劈裂 ZWJ Emoji / 组合字符。
			b.WriteString(runewidth.Truncate(seg, rem, ""))
		}
		truncated = true
		break
	}

	if truncated {
		b.WriteString(ellipsis)
		if ansiOpen {
			b.WriteString(ansiReset)
		}
	}
	return b.String()
}

func scanCSIEnd(s string, start int) int {
	i := start
	for i < len(s) {
		c := s[i]
		i++
		if c >= 0x40 && c <= 0x7e {
			return i
		}
	}
	return len(s)
}
