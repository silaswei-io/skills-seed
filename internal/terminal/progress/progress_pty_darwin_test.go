//go:build darwin

package progress

import (
	"bytes"
	"io"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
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

	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYGRANT, 0); errno != 0 {
		_ = ptmx.Close()
		t.Fatalf("TIOCPTYGRANT failed: %v", errno)
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYUNLK, 0); errno != 0 {
		_ = ptmx.Close()
		t.Fatalf("TIOCPTYUNLK failed: %v", errno)
	}
	var nameBuf [128]byte
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, ptmx.Fd(), darwinTIOCPTYGNAME, uintptr(unsafe.Pointer(&nameBuf[0]))); errno != 0 {
		_ = ptmx.Close()
		t.Fatalf("TIOCPTYGNAME failed: %v", errno)
	}
	n := bytes.IndexByte(nameBuf[:], 0)
	if n < 0 {
		n = len(nameBuf)
	}
	pts, err := os.OpenFile(string(nameBuf[:n]), os.O_RDWR, 0)
	if err != nil {
		_ = ptmx.Close()
		t.Fatalf("open slave pty failed: %v", err)
	}
	return ptmx, pts
}

func TestProgressUnderRealPTYWithDumbTermEmitsZeroANSISequences(t *testing.T) {
	master, slave := openDarwinPTY(t)
	defer master.Close()
	require.True(t, ui.IsTerminal(slave), "slave PTY must report as real TTY")

	t.Setenv("TERM", "dumb")
	t.Setenv("FORCE_COLOR", "1")
	ui.SetNoColor(false)

	var outBuf bytes.Buffer
	resetConsoleState()
	defer resetConsoleState()
	ui.SetWriters(&outBuf, slave)
	defer ui.ResetWriters()

	// 即使 stderr 指向真 PTY，TERM=dumb 下 New / NewMulti 也必须自动关闭交互式 ANSI 刷新。
	tracker := New(2)
	multi := NewMulti([]string{"api", "web"})
	require.False(t, tracker.enabled, "Tracker must disable interactive ANSI under TERM=dumb even on a real PTY")
	require.False(t, multi.enabled, "MultiTracker must disable interactive ANSI under TERM=dumb even on a real PTY")

	doneRead := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(master)
		doneRead <- string(data)
	}()

	tracker.StartStep("索引扫描")
	tracker.UpdateStep("扫描中")
	tracker.CompleteStepWithSummary("索引扫描", "10 文件")
	tracker.StartStep("写入产物")
	tracker.FailStep("写入产物")

	multi.SetLabel("子仓同步")
	multi.Start("api", "学习")
	multi.Update("api", "合成")
	multi.Complete("api", "完成")
	multi.Start("web", "学习")
	multi.Fail("web", "失败")
	multi.Stop()

	require.NoError(t, slave.Close())
	got := <-doneRead

	require.Empty(t, outBuf.String())
	require.Contains(t, got, "索引扫描")
	require.Contains(t, got, "api")
	require.Contains(t, got, "web")
	require.NotContains(t, got, "\x1b", "real PTY + TERM=dumb output must contain zero ANSI CSI/SGR sequences, got %q", got)
}
