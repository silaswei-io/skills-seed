//go:build darwin

package ui

import (
	"bytes"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/require"
)

const (
	darwinTIOCPTYGRANT = 0x20007454
	darwinTIOCPTYUNLK  = 0x20007452
	darwinTIOCPTYGNAME = 0x40807453
)

func openDarwinPTY(t *testing.T) (master *os.File, slave *os.File) {
	t.Helper()
	ptmx, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ptmx.Close() })

	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYGRANT, 0); errno != 0 {
		t.Fatalf("TIOCPTYGRANT failed: %v", errno)
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYUNLK, 0); errno != 0 {
		t.Fatalf("TIOCPTYUNLK failed: %v", errno)
	}
	var nameBuf [128]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYGNAME, uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		t.Fatalf("TIOCPTYGNAME failed: %v", errno)
	}
	n := bytes.IndexByte(nameBuf[:], 0)
	if n < 0 {
		n = len(nameBuf)
	}
	pts, err := os.OpenFile(string(nameBuf[:n]), os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = pts.Close() })
	return ptmx, pts
}

func TestSupportsInteractiveANSIWithRealPTYUnderDumbTerm(t *testing.T) {
	_, slave := openDarwinPTY(t)
	require.True(t, IsTerminal(slave), "slave PTY must report as real TTY")

	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			v, ok := m[k]
			return v, ok
		}
	}

	// 真 PTY + xterm-256color：允许交互式 ANSI 与彩色输出
	xtermCaps := DetectWithEnv(slave, env(map[string]string{"TERM": "xterm-256color", "LANG": "en_US.UTF-8"}), false)
	require.True(t, xtermCaps.IsTTY)
	require.True(t, xtermCaps.Interactive)
	require.True(t, xtermCaps.ColorEnabled)
	require.True(t, SupportsInteractiveANSIWithEnv(slave, env(map[string]string{"TERM": "xterm-256color"})))

	// 真 PTY + TERM=dumb：必须禁用交互式 ANSI、颜色与 Unicode，优雅降级为纯文本单行事件流
	dumbCaps := DetectWithEnv(slave, env(map[string]string{"TERM": "dumb", "FORCE_COLOR": "1"}), false)
	require.True(t, dumbCaps.IsTTY)
	require.False(t, dumbCaps.Interactive)
	require.False(t, dumbCaps.ColorEnabled)
	require.False(t, dumbCaps.UnicodeEnabled)
	require.False(t, SupportsInteractiveANSIWithEnv(slave, env(map[string]string{"TERM": "dumb"})))
}
