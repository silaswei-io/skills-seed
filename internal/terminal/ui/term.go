package ui

import (
	"io"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/term"
)

const defaultTerminalWidth = 80

// Capabilities 描述目标输出流的终端能力。
type Capabilities struct {
	IsTTY          bool
	Interactive    bool
	ColorEnabled   bool
	UnicodeEnabled bool
	Width          int
}

type fdProvider interface {
	Fd() uintptr
}

var (
	noColorFlag atomic.Bool

	writerMu     sync.RWMutex
	customStdout io.Writer
	customStderr io.Writer
)

// SetNoColor 设置全局 --no-color 标志状态。
func SetNoColor(disabled bool) {
	noColorFlag.Store(disabled)
}

// NoColor 返回当前全局 --no-color 标志状态。
func NoColor() bool {
	return noColorFlag.Load()
}

// SetWriters 覆盖默认的 stdout/stderr 输出流（主要用于测试）。
func SetWriters(stdout, stderr io.Writer) {
	writerMu.Lock()
	customStdout = stdout
	customStderr = stderr
	writerMu.Unlock()
}

// ResetWriters 恢复默认的 os.Stdout/os.Stderr 输出流。
func ResetWriters() {
	SetWriters(nil, nil)
}

// Stdout 返回当前有效标准输出流。
func Stdout() io.Writer {
	writerMu.RLock()
	w := customStdout
	writerMu.RUnlock()
	if w != nil {
		return w
	}
	return os.Stdout
}

// Stderr 返回当前有效标准错误流。
func Stderr() io.Writer {
	writerMu.RLock()
	w := customStderr
	writerMu.RUnlock()
	if w != nil {
		return w
	}
	return os.Stderr
}

// IsTerminal 判断给定输出流是否为交互式终端。
func IsTerminal(w io.Writer) bool {
	f, ok := w.(fdProvider)
	if !ok {
		return false
	}
	return term.IsTerminal(int(f.Fd()))
}

// SupportsInteractiveANSI 判断目标输出流是否支持交互式 ANSI CSI 刷新（必须是 TTY 且 TERM != dumb）。
func SupportsInteractiveANSI(w io.Writer) bool {
	return SupportsInteractiveANSIWithEnv(w, os.LookupEnv)
}

// SupportsInteractiveANSIWithEnv 使用显式环境变量查询函数判断是否支持交互式 ANSI CSI 刷新。
func SupportsInteractiveANSIWithEnv(w io.Writer, lookupEnv func(string) (string, bool)) bool {
	return IsTerminal(w) && !isDumbTerm(lookupEnv)
}

// TerminalWidth 返回目标输出流的终端列宽，无法获取时回落到 COLUMNS 环境变量或 80。
func TerminalWidth(w io.Writer) int {
	return detectWidth(w, os.LookupEnv)
}

// Detect 检测目标输出流的终端能力（TTY、颜色、Unicode 与列宽）。
func Detect(w io.Writer) Capabilities {
	return DetectWithEnv(w, os.LookupEnv, NoColor())
}

// DetectWithEnv 使用显式环境变量查询函数与 --no-color 状态检测终端能力。
// 颜色门控严格遵守：NO_COLOR（非空即禁用）> --no-color > TERM=dumb > FORCE_COLOR > TTY。
func DetectWithEnv(w io.Writer, lookupEnv func(string) (string, bool), flagNoColor bool) Capabilities {
	if lookupEnv == nil {
		lookupEnv = func(string) (string, bool) { return "", false }
	}
	isTTY := IsTerminal(w)
	interactive := isTTY && !isDumbTerm(lookupEnv)
	colorEnabled := resolveColorEnabled(isTTY, flagNoColor, lookupEnv)
	unicodeEnabled := resolveUnicodeEnabled(lookupEnv)
	width := detectWidth(w, lookupEnv)
	return Capabilities{
		IsTTY:          isTTY,
		Interactive:    interactive,
		ColorEnabled:   colorEnabled,
		UnicodeEnabled: unicodeEnabled,
		Width:          width,
	}
}

func isDumbTerm(lookupEnv func(string) (string, bool)) bool {
	if lookupEnv == nil {
		return false
	}
	termVal, ok := lookupEnv("TERM")
	return ok && strings.EqualFold(strings.TrimSpace(termVal), "dumb")
}

func resolveColorEnabled(isTTY bool, flagNoColor bool, lookupEnv func(string) (string, bool)) bool {
	if val, ok := lookupEnv("NO_COLOR"); ok && val != "" {
		return false
	}
	if flagNoColor {
		return false
	}
	if isDumbTerm(lookupEnv) {
		return false
	}
	if forceVal, ok := lookupEnv("FORCE_COLOR"); ok {
		trimmed := strings.TrimSpace(forceVal)
		if trimmed != "" && trimmed != "0" && !strings.EqualFold(trimmed, "false") {
			return true
		}
	}
	return isTTY
}

func resolveUnicodeEnabled(lookupEnv func(string) (string, bool)) bool {
	if isDumbTerm(lookupEnv) {
		return false
	}
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		val, ok := lookupEnv(key)
		if !ok || strings.TrimSpace(val) == "" {
			continue
		}
		upper := strings.ToUpper(strings.TrimSpace(val))
		if strings.Contains(upper, "UTF-8") || strings.Contains(upper, "UTF8") {
			return true
		}
		if upper == "C" || upper == "POSIX" {
			return false
		}
		return true
	}
	return true
}

func detectWidth(w io.Writer, lookupEnv func(string) (string, bool)) int {
	if f, ok := w.(fdProvider); ok && term.IsTerminal(int(f.Fd())) {
		if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
			return width
		}
	}
	if lookupEnv != nil {
		if raw, ok := lookupEnv("COLUMNS"); ok {
			if parsed, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return defaultTerminalWidth
}
