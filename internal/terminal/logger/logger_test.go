package logger

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/stretchr/testify/require"
)

func TestInitWithRetentionRemovesOldLogFiles(t *testing.T) {
	logDir := t.TempDir()

	for i := 0; i < 3; i++ {
		path := filepath.Join(logDir, fmt.Sprintf("old-%d.log", i))
		require.NoError(t, os.WriteFile(path, []byte("old"), 0644))
		require.NoError(t, os.Chtimes(path, time.Now().Add(time.Duration(-10+i)*time.Hour), time.Now().Add(time.Duration(-10+i)*time.Hour)))
	}

	require.NoError(t, InitWithRetention(logDir, "check", INFO, 2))
	defer Close()

	matches, err := filepath.Glob(filepath.Join(logDir, "*.log"))
	require.NoError(t, err)
	require.Len(t, matches, 2)
	require.FileExists(t, CurrentLogPath())
}

func TestWithScopedLogCapturesWorkerLogsAndFinalError(t *testing.T) {
	logDir := t.TempDir()
	wantErr := errors.New("duplicate dropped candidate")
	var logPath string

	err := WithScopedLog(context.Background(), logDir, "learn", INFO, 0, func(ctx context.Context, path string) error {
		logPath = path
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer BindScope(ctx)()
			Diagnostic("worker marker")
		}()
		<-done
		return wantErr
	})

	require.ErrorIs(t, err, wantErr)
	content, readErr := os.ReadFile(logPath)
	require.NoError(t, readErr)
	text := string(content)
	require.Contains(t, text, "worker marker")
	require.Contains(t, text, wantErr.Error())
	require.Contains(t, strings.ToLower(text), "error")
}

func TestRetryWarningsUseWarnLevelAndPreserveReason(t *testing.T) {
	logDir := t.TempDir()
	require.NoError(t, Init(logDir, "retry", INFO))
	logPath := CurrentLogPath()

	DiagnosticError("agent invocation failed", "reason", "structured output schema validation exhausted")
	DiagnosticWarn("agent retry is recoverable", "reason", "structured output schema validation exhausted")
	WarnAfterProgress("agent call will retry", "reason", "structured output schema validation exhausted")
	require.NoError(t, Close())

	content, err := os.ReadFile(logPath)
	require.NoError(t, err)
	text := string(content)
	require.Equal(t, 1, strings.Count(text, `"level":"ERROR"`))
	require.Equal(t, 2, strings.Count(text, `"level":"WARN"`))
	require.Contains(t, text, `"msg":"agent invocation failed"`)
	require.Contains(t, text, `"msg":"agent retry is recoverable"`)
	require.Contains(t, text, `"msg":"agent call will retry"`)
	require.Contains(t, text, `"reason":"structured output schema validation exhausted"`)
}

func TestLoggerConsoleOutputWritesToStderrWithoutANSIWhite(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("NO_COLOR", "")

	var outBuf, errBuf strings.Builder
	ui.SetWriters(&outBuf, &errBuf)
	defer ui.ResetWriters()

	Info("hello plain info")
	Warn("hello warn")
	Error("hello error")

	require.Empty(t, outBuf.String(), "logger must never pollute stdout")
	stderr := errBuf.String()
	require.Contains(t, stderr, "hello plain info")
	require.NotContains(t, stderr, "\033[37m", "logger must never emit ansiWhite")
	require.Contains(t, stderr, "hello warn")
	require.Contains(t, stderr, "hello error")
}
