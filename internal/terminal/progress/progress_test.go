package progress

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	"github.com/stretchr/testify/require"
)

func TestCompleteStepCollapsesToSingleLineWithElapsedTime(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := New(2)
		tracker.enabled = true

		tracker.StartStep("load")
		tracker.mu.Lock()
		tracker.startedAt = time.Now().Add(-1500 * time.Millisecond)
		tracker.mu.Unlock()
		tracker.CompleteStepWithSummary("load", "124 files")
	})

	require.Empty(t, stdout, "progress must never write to stdout")
	require.Contains(t, stderr, "load")
	require.Contains(t, stderr, "124 files")
	require.Contains(t, stderr, "1.5s")
	require.NotContains(t, stderr, "[####", "completed step must collapse to single line without static ASCII bar")
}

func TestTrackerNonTTYEmitsMinimalSingleLinePerCompletedOrFailedStep(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := New(3)
		tracker.enabled = false

		tracker.StartStep("step-1")
		tracker.UpdateStep("step-1 intermediate")
		tracker.CompleteStepWithSummary("step-1", "ok-meta")

		tracker.StartStep("step-2")
		tracker.FailStep("step-2")
	})

	require.Empty(t, stdout)
	lines := nonEmptyLines(stderr)
	require.Len(t, lines, 2, "non-TTY tracker should emit exactly 1 line per completed/failed step, got %q", stderr)
	require.Contains(t, lines[0], "step-1")
	require.Contains(t, lines[0], "ok-meta")
	require.Contains(t, lines[1], "step-2")
}

func TestPrintConsoleLineDefersActiveProgressLineConsoleOutput(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := New(1)
		tracker.enabled = true

		tracker.StartStep("分析当前代码库")
		PrintConsoleLine("后台消息: 本次 575.5k")
		tracker.CompleteStep("分析当前代码库")
	})

	require.Empty(t, stdout)
	completedIndex := strings.LastIndex(stderr, "分析当前代码库")
	messageIndex := strings.Index(stderr, "后台消息: 本次 575.5k")
	require.GreaterOrEqual(t, completedIndex, 0)
	require.Greater(t, messageIndex, completedIndex)
}

func TestPrintConsoleLineNowClearsActiveProgressLine(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := New(1)
		tracker.enabled = true

		tracker.StartStep("写入技能文件")
		PrintConsoleLineNow("错误: 生成失败")
		tracker.FailStep("写入技能文件")
	})

	require.Empty(t, stdout)
	require.Contains(t, stderr, "\r\x1b[2K错误: 生成失败")
}

func TestTrackerRefreshesDetailPanelAsOneProgressBlock(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := New(2)
		tracker.enabled = true

		tracker.StartStep("逐批补充关键业务语义")
		tracker.UpdateStepWithDetails("逐批补充关键业务语义 · 已完成 1/3 批", []string{
			"    在途批次：batch#2, batch#3",
		})
		tracker.UpdateStepWithDetails("逐批补充关键业务语义 · 已完成 2/3 批", []string{
			"    在途批次：batch#3 (质量自愈)",
			"    质量自愈重试进行中：1 个批次",
		})
		tracker.ClearDetails()
		tracker.CompleteStepWithSummary("逐批补充关键业务语义", "完成 3/3 批")
	})

	require.Empty(t, stdout)
	require.Contains(t, stderr, "batch#2, batch#3")
	require.Contains(t, stderr, "质量自愈")
	require.Contains(t, stderr, "\x1b[")
	require.Contains(t, stderr, "完成 3/3 批")
}

func TestRenderClipsLongProgressLineToTerminalWidth(t *testing.T) {
	restore := setTerminalWidthForTest(42)
	defer restore()

	stderr, _ := captureStderrAndStdout(t, func() {
		tracker := New(1)
		tracker.enabled = true
		tracker.active = true
		tracker.label = strings.Repeat("很长的业务证据焦点", 10)
		tracker.startedAt = time.Now()

		tracker.renderLocked(false)
	})

	line := strings.TrimSuffix(strings.TrimPrefix(stderr, "\r"), "\x1b[K")
	require.LessOrEqual(t, ui.DisplayWidth(line), 41)
	require.Contains(t, line, "…")
}

func TestPrintConsoleLineAfterProgressPrintsImmediatelyWithoutActiveStep(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		PrintConsoleLineAfterProgress("后台消息: 本次 120.1k")
	})

	require.Empty(t, stdout)
	require.Equal(t, "后台消息: 本次 120.1k\n", stderr)
}

func TestPauseAfterFastStepUsesSharedFastStepPause(t *testing.T) {
	var slept []time.Duration
	PauseAfterFastStep(time.Now(), func(duration time.Duration) {
		slept = append(slept, duration)
	})
	require.Equal(t, []time.Duration{FastStepPause}, slept)
	require.Equal(t, 200*time.Millisecond, FastStepPause)

	slept = nil
	PauseAfterFastStep(time.Now().Add(-FastStepPause-time.Millisecond), func(duration time.Duration) {
		slept = append(slept, duration)
	})
	require.Empty(t, slept)
}

func TestMultiTrackerFailShowsDistinctErrorMarkerAndNotFullBar(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("NO_COLOR", "")
	ui.SetNoColor(false)

	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := NewMulti([]string{"api-gateway", "auth-svc"})
		tracker.enabled = true
		tracker.SetLabel("学习工作区子项目")
		tracker.SetTaskTotal(8)

		tracker.Start("api-gateway", "学习 · 索引")
		tracker.Start("auth-svc", "学习 · 语义合成")
		tracker.Complete("api-gateway", "变更 12")
		tracker.Fail("auth-svc", "失败 (HTTP 429)")
		require.Equal(t, 1, tracker.FailedCount())
	})

	require.Empty(t, stdout)
	require.Contains(t, stderr, "api-gateway")
	require.Contains(t, stderr, "auth-svc")
	require.Contains(t, stderr, "✗", "failed child repo must display distinct ✗ marker")
	require.Contains(t, stderr, "\033[31m", "failed child repo must be styled in red when color is enabled")
	require.NotContains(t, stderr, "[########", "failed child repo must never render as 100% ASCII full bar")
}

func TestMultiTrackerNonTTYEmitsOneLinePerRepoNoBlockFlood(t *testing.T) {
	stderr, stdout := captureStderrAndStdout(t, func() {
		tracker := NewMulti([]string{"repo-a", "repo-b", "repo-c"})
		tracker.enabled = false
		tracker.SetLabel("学习工作区子项目")
		tracker.SetTaskTotal(8)

		for _, name := range []string{"repo-a", "repo-b", "repo-c"} {
			tracker.Start(name, "step 1")
			tracker.Update(name, "step 1 detail")
			tracker.CompleteStep(name, "step 1")
			tracker.Start(name, "step 2")
			tracker.CompleteStep(name, "step 2")
		}
		tracker.Complete("repo-a", "done a")
		tracker.Fail("repo-b", "failed b")
		tracker.Complete("repo-c", "done c")
	})

	require.Empty(t, stdout)
	lines := nonEmptyLines(stderr)
	require.Len(t, lines, 3, "non-TTY MultiTracker must emit exactly 1 line per completed/failed repo, got:\n%s", stderr)
	require.Contains(t, lines[0], "repo-a")
	require.Contains(t, lines[1], "repo-b")
	require.Contains(t, lines[1], "failed b")
	require.Contains(t, lines[2], "repo-c")
}

func TestMultiTrackerAlignsCJKAndASCIIProjectNames(t *testing.T) {
	tracker := NewMulti([]string{"api", "核心服务", "cluster-manage"})
	defer tracker.Stop()
	tracker.enabled = true
	tracker.SetLabel("学习工作区子项目")
	tracker.SetTaskTotal(5)
	tracker.Start("api", "扫描")
	tracker.Start("核心服务", "扫描")
	tracker.Start("cluster-manage", "扫描")

	tracker.mu.Lock()
	lines := tracker.renderLinesLocked()
	tracker.mu.Unlock()

	require.Len(t, lines, 4)
	stepCol := func(line string) int {
		idx := strings.Index(line, "[1/5]")
		require.GreaterOrEqual(t, idx, 0, "missing [1/5] in %q", line)
		return ui.DisplayWidth(line[:idx])
	}
	c1 := stepCol(lines[1])
	c2 := stepCol(lines[2])
	c3 := stepCol(lines[3])
	require.Equal(t, c1, c2)
	require.Equal(t, c2, c3)
}

func TestMultiTrackerRenderClipsLongLinesBeforeTheyWrap(t *testing.T) {
	restore := setTerminalWidthForTest(80)
	defer restore()

	stderr, _ := captureStderrAndStdout(t, func() {
		tracker := NewMulti([]string{"backend", "front"})
		defer tracker.Stop()
		tracker.enabled = true
		tracker.SetLabel("学习工作区子项目")
		tracker.SetTaskTotal(5)

		tracker.Start("backend", "分析当前代码库")
		tracker.Start("front", "分析当前代码库")
		tracker.Update("front", "分析当前代码库（API Error: 529 {\"error\":{\"code\":\"1305\",\"message\":\"[1305][该模型当前访问量过大，请您稍后再试][2026060311061203164c3724b3416a]\",\"type\":\"overloaded_error\"},\"request_id\":\"2026060311061203164c3724b3416a\",\"type\":\"error\"}，本次调用 3m37s，15s 后重试）")
		tracker.Render()
	})

	for _, movement := range []string{"\x1b[3F", "\x1b[4F", "\x1b[5F", "\x1b[6F"} {
		require.NotContains(t, stderr, movement)
	}
	require.Contains(t, stderr, "…")
	require.NotContains(t, stderr, "request_id")
}

func TestProgressRenderSkipsUnchangedFramesAndClearsRemovedDetails(t *testing.T) {
	stderr, _ := captureStderrAndStdout(t, func() {
		renderProgressLines([]string{"| analyzing", "stable detail"}, false)
		renderProgressLines([]string{"| analyzing", "stable detail"}, false)
		renderProgressLines([]string{"/ analyzing", "stable detail"}, false)
	})
	require.Equal(t, 1, strings.Count(stderr, "| analyzing"))
	require.Equal(t, 1, strings.Count(stderr, "stable detail"))
	require.Contains(t, stderr, "\x1b[1F\r/ analyzing\x1b[K")
	require.NotContains(t, stderr, "\x1b[J")

	stderr2, _ := captureStderrAndStdout(t, func() {
		renderProgressLines([]string{"long label", "detail one", "detail two"}, false)
		renderProgressLines([]string{"short"}, false)
	})
	require.True(t, strings.HasSuffix(stderr2, "\x1b[2F\rshort\x1b[K\x1b[J"))
}

func TestMultiTrackerSummaryBarColorReflectsSuccessPartialAndAllFailed(t *testing.T) {
	p := ui.PaletteForCapabilities(ui.Capabilities{
		IsTTY:          true,
		Interactive:    true,
		ColorEnabled:   true,
		UnicodeEnabled: true,
		Width:          100,
	})

	// 1. 全成功：100% 绿色满格条，不含错误图标
	allOK := formatMultiSummaryLine(p, "子仓同步", "", 3, 0, 3, 10, 2*time.Second)
	require.Contains(t, allOK, "\033[32m", "all-success bar should be green")
	require.NotContains(t, allOK, "✗")

	// 2. 部分失败：黄色警告条 + 明确失败数，绝不画绿色满格条
	partialFail := formatMultiSummaryLine(p, "子仓同步", "", 3, 1, 3, 10, 2*time.Second)
	require.Contains(t, partialFail, "\033[33m", "partial-failure bar should be yellow")
	require.NotContains(t, partialFail, "\033[32m", "partial-failure bar must never be green")
	require.Contains(t, partialFail, "✗")
	require.Contains(t, partialFail, "1")

	// 3. 全部失败：红色错误条 + 明确失败数，绝不画绿色满格条
	allFail := formatMultiSummaryLine(p, "子仓同步", "", 2, 2, 2, 10, 2*time.Second)
	require.Contains(t, allFail, "\033[31m", "all-failed bar should be red")
	require.NotContains(t, allFail, "\033[32m", "all-failed bar must never be green")
	require.Contains(t, allFail, "✗")
	require.Contains(t, allFail, "2")
}

func TestMultiTrackerFinishTaskStopsTickerBeforeFinalRender(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("NO_COLOR", "")
	ui.SetNoColor(false)

	stderr, _ := captureStderrAndStdout(t, func() {
		tracker := NewMulti([]string{"repo-1", "repo-2"})
		tracker.enabled = true
		tracker.SetLabel("工作区")
		tracker.SetTaskTotal(4)

		tracker.Start("repo-1", "扫描")
		tracker.Start("repo-2", "扫描")
		time.Sleep(150 * time.Millisecond) // 让后台 tick 协程至少触发一次
		tracker.Complete("repo-1", "完成")
		tracker.Fail("repo-2", "失败")
		// 等待足够长时间，确认 tick 已在最终 Render 前彻底退出，无后续滞后覆写
		time.Sleep(150 * time.Millisecond)
		tracker.Stop()
	})

	require.True(t, strings.HasSuffix(stderr, "\n"), "final frame must close with newline and suffer no trailing tick overwrite, got %q", stderr)
	require.Contains(t, stderr, "✗")
	require.NotContains(t, stderr, "\033[32m━━━━━━━━━━", "partial-fail final bar must not be green")
}

func captureStderrAndStdout(t *testing.T, fn func()) (stderr string, stdout string) {
	t.Helper()
	resetConsoleState()
	defer resetConsoleState()

	var outBuf, errBuf bytes.Buffer
	ui.SetWriters(&outBuf, &errBuf)
	defer ui.ResetWriters()

	fn()
	return errBuf.String(), outBuf.String()
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}
	return out
}

func resetConsoleState() {
	consoleMu.Lock()
	defer consoleMu.Unlock()

	progressActive = false
	progressLineOpen = false
	progressPhysicalLines = 0
	progressLines = nil
	pendingConsoleLines = nil
}

func setTerminalWidthForTest(width int) func() {
	original := terminalWidth
	terminalWidth = func() int {
		return width
	}
	return func() {
		terminalWidth = original
	}
}

// P1-18: MultiTracker.Start 与并发 Stop()/Complete() 竞争时不得将 nil 通道传入 tick 导致死锁或数据竞争。
func TestP118MultiTrackerStartConcurrentWithStopDoesNotRaceOrDeadlock(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		captureStderrAndStdout(t, func() {
			for i := 0; i < 40; i++ {
				tracker := NewMulti([]string{"repo-a", "repo-b"})
				tracker.enabled = true
				var wg sync.WaitGroup
				wg.Add(3)
				go func() {
					defer wg.Done()
					tracker.Start("repo-a", "running")
				}()
				go func() {
					defer wg.Done()
					tracker.Complete("repo-a", "done")
					tracker.Complete("repo-b", "done")
				}()
				go func() {
					defer wg.Done()
					tracker.Stop()
				}()
				wg.Wait()
				tracker.Stop()
			}
		})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("MultiTracker.Start concurrent with Stop/Complete deadlocked")
	}
}
