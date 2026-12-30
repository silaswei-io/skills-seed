// Package progress 提供轻量、现代化的终端进度显示（统一输出至 stderr）。
//
// 约定：本包只负责渲染进度条与折叠步骤行，不内置业务文案。调用方必须传入已经翻译的标签，避免终端输出绕过国际化。
package progress

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
)

var (
	consoleMu             sync.Mutex
	progressActive        bool
	progressLineOpen      bool
	progressPhysicalLines int
	// progressLines 保存上次已显示的内容，避免动画重画不变的明细。
	progressLines       []string
	pendingConsoleLines []string
	terminalWidth       = currentTerminalWidth
)

func currentTerminalWidth() int {
	return ui.TerminalWidth(ui.Stderr())
}

// FastStepPause 是极短步骤完成后的最小停顿，避免进度行闪烁。
const FastStepPause = 200 * time.Millisecond

// Tracker 以步骤为单位显示折叠式进度。
// TTY 环境下原地刷新当前活动步骤，完成后折叠为单行 `✓ 步骤名  摘要  耗时`；
// 非 TTY / CI 环境下自动降级为极简事件行（每步完成或失败仅输出 1 行）。
type Tracker struct {
	total   int
	done    int
	width   int
	enabled bool

	mu        sync.Mutex
	active    bool
	label     string
	frame     int
	startedAt time.Time
	elapsed   time.Duration
	details   []string
	stop      chan struct{}
	stopped   chan struct{}
}

// MultiTracker 渲染工作区多子仓并发进度面板。
// TTY 下原地刷新总进度条 + 每子仓状态行（失败子仓明确以红色 ✗ 区分）；
// 非 TTY / CI 下仅在子仓完成或失败时各输出 1 行极简事件。
type MultiTracker struct {
	mu            sync.Mutex
	label         string
	meta          string
	tasks         map[string]*multiTask
	order         []string
	width         int
	nameWidth     int
	taskTotal     int
	enabled       bool
	startedAt     time.Time
	lines         int
	physicalLines int
	stop          chan struct{}
	stopped       chan struct{}
}

type multiTask struct {
	name          string
	label         string
	frame         int
	doneSteps     int
	startedAt     time.Time
	elapsed       time.Duration
	done          bool
	failed        bool
	active        bool
	animatePaused bool
}

// New 创建指定总步骤数的折叠式进度跟踪器。
func New(total int) *Tracker {
	if total <= 0 {
		total = 1
	}
	return &Tracker{
		total:   total,
		width:   20,
		enabled: ui.SupportsInteractiveANSI(ui.Stderr()),
	}
}

// NewMulti 创建工作区多任务进度跟踪器。
func NewMulti(names []string) *MultiTracker {
	tracker := &MultiTracker{
		tasks:     make(map[string]*multiTask, len(names)),
		order:     append([]string(nil), names...),
		width:     20,
		nameWidth: multiTaskNameWidth(names),
		enabled:   ui.SupportsInteractiveANSI(ui.Stderr()),
		startedAt: time.Now(),
	}
	for _, name := range names {
		tracker.tasks[name] = &multiTask{name: name}
	}
	return tracker
}

func PauseAfterFastStep(startedAt time.Time, sleep func(time.Duration)) {
	if sleep == nil {
		sleep = time.Sleep
	}
	if time.Since(startedAt) < FastStepPause {
		sleep(FastStepPause)
	}
}

func (t *MultiTracker) SetLabel(label string) {
	t.mu.Lock()
	t.label = label
	t.mu.Unlock()
}

// SetMeta 更新总进度行尾部的附加运行态提示（如并发在途数或 429 全局冷却状态）。
func (t *MultiTracker) SetMeta(meta string) {
	t.mu.Lock()
	changed := t.meta != meta
	t.meta = meta
	enabled := t.enabled
	active := t.stop != nil
	t.mu.Unlock()

	if changed && enabled && active {
		t.Render()
	}
}

func (t *MultiTracker) SetTaskTotal(total int) {
	if total < 0 {
		total = 0
	}
	t.mu.Lock()
	t.taskTotal = total
	t.mu.Unlock()
}

func (t *MultiTracker) Start(name, label string) {
	t.mu.Lock()
	task := t.ensureTaskLocked(name)
	task.label = label
	task.frame = 0
	if task.startedAt.IsZero() || task.done {
		task.startedAt = time.Now()
		task.elapsed = 0
	}
	task.done = false
	task.failed = false
	task.active = true
	task.animatePaused = false
	var stop, stopped chan struct{}
	shouldStartTicker := t.enabled && t.stop == nil
	if shouldStartTicker {
		stop = make(chan struct{})
		stopped = make(chan struct{})
		t.stop = stop
		t.stopped = stopped
	}
	enabled := t.enabled
	t.mu.Unlock()

	if !enabled {
		return
	}
	if shouldStartTicker {
		go t.tick(stop, stopped)
	}
	t.Render()
}

func (t *MultiTracker) CompleteStep(name, label string) {
	t.mu.Lock()
	task := t.ensureTaskLocked(name)
	task.label = label
	if task.doneSteps < t.taskTotal || t.taskTotal <= 0 {
		task.doneSteps++
	}
	if task.startedAt.IsZero() {
		task.startedAt = time.Now()
	}
	task.elapsed = time.Since(task.startedAt)
	task.active = false
	task.animatePaused = true
	t.mu.Unlock()

	if !t.enabled {
		return
	}
	t.Render()
}

func (t *MultiTracker) Update(name, label string) {
	t.mu.Lock()
	task := t.ensureTaskLocked(name)
	task.label = label
	if !task.active && !task.done {
		task.startedAt = time.Now()
		task.active = true
		task.animatePaused = false
	}
	t.mu.Unlock()

	if !t.enabled {
		return
	}
	t.Render()
}

func (t *MultiTracker) Complete(name, label string) {
	t.finishTask(name, label, false)
}

// Fail 将子任务标记为失败态（明确展示红色 ✗，绝不渲染成 100% 满格成功进度）。
func (t *MultiTracker) Fail(name, label string) {
	t.finishTask(name, label, true)
}

func (t *MultiTracker) finishTask(name, label string, failed bool) {
	t.mu.Lock()
	task := t.ensureTaskLocked(name)
	task.label = label
	if task.startedAt.IsZero() {
		task.startedAt = time.Now()
	}
	if !failed && t.taskTotal > 0 {
		task.doneSteps = t.taskTotal
	}
	task.elapsed = time.Since(task.startedAt)
	task.done = true
	task.failed = failed
	task.active = false
	task.animatePaused = false
	allDone := t.allDoneLocked()
	stop := t.stop
	stopped := t.stopped
	if allDone {
		t.stop = nil
		t.stopped = nil
	}
	p := ui.NewPalette(ui.Stderr())
	eventLine := formatMultiEventLine(p, task, t.nameWidth)
	t.mu.Unlock()

	if !t.enabled {
		PrintConsoleLine(eventLine)
		return
	}
	// 先停干净后台 tick 协程，再执行最终渲染与收尾，彻底消除尾帧被滞后 tick 覆写的竞态窗口。
	if allDone && stop != nil {
		close(stop)
		<-stopped
	}
	t.Render()
	if allDone {
		t.finish()
	}
}

// FailedCount 返回已标记失败的子任务数。
func (t *MultiTracker) FailedCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	count := 0
	for _, task := range t.tasks {
		if task.failed {
			count++
		}
	}
	return count
}

// Stop 停止后台刷新并收起当前进度块；可重复调用。
func (t *MultiTracker) Stop() {
	stoppedTicker := t.stopTicker()
	if stoppedTicker || t.enabled {
		t.finish()
	}
}

func (t *MultiTracker) stopTicker() bool {
	t.mu.Lock()
	stop := t.stop
	stopped := t.stopped
	if stop != nil {
		t.stop = nil
		t.stopped = nil
	}
	t.mu.Unlock()
	if stop == nil {
		return false
	}
	close(stop)
	<-stopped
	return true
}

func (t *MultiTracker) Render() {
	if !t.enabled {
		return
	}

	t.mu.Lock()
	width := terminalWidth()
	lines := clipLinesToTerminal(t.renderLinesLocked(), width)
	t.lines = len(lines)
	t.physicalLines = renderedPhysicalLineCount(lines, width)
	t.mu.Unlock()

	renderProgressLines(lines, false)
}

func (t *MultiTracker) tick(stop <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)

	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			t.mu.Lock()
			for _, task := range t.tasks {
				if task.active || task.animatePaused {
					task.frame++
				}
			}
			t.mu.Unlock()
			t.Render()
		}
	}
}

func (t *MultiTracker) finish() {
	consoleMu.Lock()
	defer consoleMu.Unlock()

	if progressLineOpen {
		fmt.Fprintln(ui.Stderr())
	}
	progressActive = false
	progressLineOpen = false
	progressPhysicalLines = 0
	progressLines = nil
	flushPendingConsoleLinesLocked()
}

func (t *MultiTracker) ensureTaskLocked(name string) *multiTask {
	if task := t.tasks[name]; task != nil {
		return task
	}
	task := &multiTask{name: name}
	t.tasks[name] = task
	t.order = append(t.order, name)
	if width := ui.DisplayWidth(name); width > t.nameWidth {
		t.nameWidth = width
	}
	return task
}

func (t *MultiTracker) renderLinesLocked() []string {
	p := ui.NewPalette(ui.Stderr())
	lines := make([]string, 0, len(t.order)+1)
	done := t.doneCountLocked()
	failed := t.failedCountLocked()
	total := len(t.order)
	elapsed := time.Since(t.startedAt)
	lines = append(lines, formatMultiSummaryLine(p, t.label, t.meta, done, failed, total, t.width, elapsed))
	for _, name := range t.order {
		task := t.tasks[name]
		if task == nil {
			continue
		}
		lines = append(lines, formatMultiTaskLineWithTotal(p, task, t.taskTotal, t.nameWidth))
	}
	return lines
}

func (t *MultiTracker) doneCountLocked() int {
	done := 0
	for _, task := range t.tasks {
		if task.done {
			done++
		}
	}
	return done
}

func (t *MultiTracker) failedCountLocked() int {
	failed := 0
	for _, task := range t.tasks {
		if task.failed {
			failed++
		}
	}
	return failed
}

func (t *MultiTracker) allDoneLocked() bool {
	if len(t.tasks) == 0 {
		return true
	}
	for _, task := range t.tasks {
		if !task.done {
			return false
		}
	}
	return true
}

func formatMultiSummaryLine(p ui.Palette, label, meta string, done, failed, total, width int, elapsed time.Duration) string {
	if total <= 0 {
		total = 1
	}
	if width <= 0 {
		width = 20
	}
	bar := renderBar(p, done, failed, total, width)
	parts := []string{p.Dim(fmt.Sprintf("%d/%d", done, total))}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%s %s", p.IconErr(), p.Error(fmt.Sprintf("%d", failed))))
	}
	if strings.TrimSpace(label) != "" {
		parts = append(parts, p.Dim(strings.TrimSpace(label)))
	}
	if elapsed >= 100*time.Millisecond {
		parts = append(parts, p.Dim(ui.FormatDuration(elapsed)))
	}
	if strings.TrimSpace(meta) != "" {
		parts = append(parts, p.Dim(strings.TrimSpace(meta)))
	}
	return fmt.Sprintf("  %s  %s", bar, strings.Join(parts, p.Dim(" · ")))
}

func formatMultiTaskLineWithTotal(p ui.Palette, task *multiTask, taskTotal int, nameWidth int) string {
	frames := p.SpinnerFrames()
	nameCell := ui.PadRight(task.name, nameWidth)

	var icon string
	var label string
	var elapsed time.Duration
	switch {
	case task.failed:
		icon = p.IconErr()
		label = p.Error(task.label)
		elapsed = task.elapsed
	case task.done:
		icon = p.IconOK()
		label = p.Dim(task.label)
		elapsed = task.elapsed
	case task.active || task.animatePaused:
		icon = p.Accent(frames[task.frame%len(frames)])
		label = task.label
		if taskTotal > 0 {
			currentStep := task.doneSteps
			if task.active && currentStep < taskTotal {
				currentStep++
			}
			label = fmt.Sprintf("[%d/%d] %s", currentStep, taskTotal, task.label)
		}
		if !task.startedAt.IsZero() {
			elapsed = time.Since(task.startedAt)
		}
	default:
		icon = p.IconDot()
		label = p.Dim(task.label)
	}

	line := fmt.Sprintf("  %s %s", icon, nameCell)
	if strings.TrimSpace(task.label) != "" {
		line += "  " + label
	}
	if elapsed >= 100*time.Millisecond {
		line += "  " + p.Dim(ui.FormatDuration(elapsed))
	}
	return line
}

func formatMultiEventLine(p ui.Palette, task *multiTask, nameWidth int) string {
	nameCell := ui.PadRight(task.name, nameWidth)
	icon := p.IconOK()
	label := task.label
	if task.failed {
		icon = p.IconErr()
		label = p.Error(task.label)
	}
	line := fmt.Sprintf("  %s %s", icon, nameCell)
	if strings.TrimSpace(task.label) != "" {
		line += "  " + label
	}
	if task.elapsed >= 100*time.Millisecond {
		line += "  " + p.Dim(ui.FormatDuration(task.elapsed))
	}
	return line
}

func renderBar(p ui.Palette, done, failed, total, width int) string {
	if total <= 0 {
		total = 1
	}
	if done < 0 {
		done = 0
	}
	if done > total {
		done = total
	}
	if failed < 0 {
		failed = 0
	}
	if failed > done {
		failed = done
	}
	filledCount := int(float64(done) / float64(total) * float64(width))
	if filledCount > width {
		filledCount = width
	}
	filledCh, tipCh, emptyCh := p.BarChars()
	if filledCount >= width {
		full := strings.Repeat(filledCh, width)
		switch {
		case failed >= total:
			return p.Error(full)
		case failed > 0:
			return p.Warn(full)
		default:
			return p.Success(full)
		}
	}
	if filledCount == 0 {
		return p.Dim(strings.Repeat(emptyCh, width))
	}
	activeSeg := strings.Repeat(filledCh, filledCount-1) + tipCh
	emptySeg := p.Dim(strings.Repeat(emptyCh, width-filledCount))
	switch {
	case failed > 0 && failed == done:
		return p.Error(activeSeg) + emptySeg
	case failed > 0:
		return p.Warn(activeSeg) + emptySeg
	default:
		return p.Accent(activeSeg) + emptySeg
	}
}

func multiTaskNameWidth(names []string) int {
	width := 12
	for _, name := range names {
		if candidate := ui.DisplayWidth(name); candidate > width {
			width = candidate
		}
	}
	return width
}

func renderedPhysicalLineCount(lines []string, width int) int {
	if width <= 0 {
		width = 80
	}
	count := 0
	for _, line := range lines {
		lineWidth := ui.DisplayWidth(line)
		physical := lineWidth / width
		if lineWidth%width != 0 || physical == 0 {
			physical++
		}
		count += physical
	}
	return count
}

// RunStep 在执行回调期间显示该步骤的动态进度。
func (t *Tracker) RunStep(label string, fn func() error) error {
	t.StartStep(label)
	if err := fn(); err != nil {
		t.FailStep(label)
		return err
	}
	t.CompleteStep(label)
	return nil
}

// StartStep 开始一个步骤。
func (t *Tracker) StartStep(label string) {
	t.mu.Lock()
	defer t.mu.Unlock()

	t.label = label
	t.details = nil
	t.frame = 0
	t.startedAt = time.Now()
	t.elapsed = 0

	if !t.enabled {
		return
	}

	t.active = true
	t.stop = make(chan struct{})
	t.stopped = make(chan struct{})
	t.renderLocked(false)

	go t.tick(t.stop, t.stopped)
}

// CompleteStep 标记当前步骤完成，并折叠为单行 `✓ 步骤名  耗时`。
func (t *Tracker) CompleteStep(label string) {
	t.CompleteStepWithSummary(label, "")
}

// CompleteStepWithSummary 标记当前步骤完成，并折叠为单行 `✓ 步骤名  摘要  耗时`。
func (t *Tracker) CompleteStepWithSummary(label, summary string) {
	t.stopActiveTicker()

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.done < t.total {
		t.done++
	}
	if t.elapsed == 0 && !t.startedAt.IsZero() {
		t.elapsed = time.Since(t.startedAt)
	}
	t.label = label
	t.details = nil
	line := formatCompletedStepLine(ui.NewPalette(ui.Stderr()), label, summary, t.elapsed)
	if !t.enabled {
		PrintConsoleLine(line)
		return
	}
	renderProgressLines([]string{line}, true)
}

func (t *Tracker) UpdateStep(label string) {
	t.UpdateStepWithDetails(label, nil)
}

// UpdateStepWithDetails 刷新当前步骤及其可替换的明细面板。
// 明细行始终与主进度行作为一个终端块刷新，避免并发状态互相覆盖。
func (t *Tracker) UpdateStepWithDetails(label string, details []string) {
	t.mu.Lock()
	t.label = label
	if details != nil {
		t.details = append([]string(nil), details...)
	}
	if !t.enabled {
		t.mu.Unlock()
		return
	}
	if !t.active {
		t.mu.Unlock()
		return
	}
	t.renderLocked(false)
	t.mu.Unlock()
}

// ClearDetails 收起当前步骤的明细面板。
func (t *Tracker) ClearDetails() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.details) == 0 {
		return
	}
	t.details = nil
	if t.enabled && t.active {
		t.renderLocked(false)
	}
}

// FailStep 结束当前步骤并以红色 ✗ 折叠展示失败状态；错误明细由上层错误渲染器统一输出。
func (t *Tracker) FailStep(label string) {
	t.stopActiveTicker()

	t.mu.Lock()
	defer t.mu.Unlock()

	if t.elapsed == 0 && !t.startedAt.IsZero() {
		t.elapsed = time.Since(t.startedAt)
	}
	t.label = label
	t.details = nil
	line := formatFailedStepLine(ui.NewPalette(ui.Stderr()), label, t.elapsed)
	if !t.enabled {
		PrintConsoleLine(line)
		return
	}
	renderProgressLines([]string{line}, true)
}

func (t *Tracker) tick(stop <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)

	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			t.mu.Lock()
			if t.active {
				t.frame++
				t.renderLocked(false)
			}
			t.mu.Unlock()
		}
	}
}

func (t *Tracker) stopActiveTicker() {
	t.mu.Lock()
	if !t.active {
		t.mu.Unlock()
		return
	}
	stop := t.stop
	stopped := t.stopped
	t.elapsed = time.Since(t.startedAt)
	t.active = false
	t.mu.Unlock()

	close(stop)
	<-stopped
}

func (t *Tracker) renderLocked(newline bool) {
	step := t.done
	if t.active && step < t.total {
		step++
	}

	p := ui.NewPalette(ui.Stderr())
	frames := p.SpinnerFrames()
	frame := frames[t.frame%len(frames)]
	elapsed := time.Duration(0)
	if t.active && !t.startedAt.IsZero() {
		elapsed = time.Since(t.startedAt)
	} else {
		elapsed = t.elapsed
	}

	line := formatActiveStepLine(p, step, t.total, frame, t.label, elapsed)
	lines := append([]string{line}, t.details...)
	renderProgressLines(lines, newline)
}

func formatActiveStepLine(p ui.Palette, step, total int, frame, label string, elapsed time.Duration) string {
	var b strings.Builder
	b.WriteString("  ")
	b.WriteString(p.Accent(frame))
	b.WriteByte(' ')
	if total > 1 {
		b.WriteString(p.Dim(fmt.Sprintf("[%d/%d]", step, total)))
		b.WriteByte(' ')
	}
	b.WriteString(label)
	if elapsed >= 100*time.Millisecond {
		b.WriteString("  ")
		b.WriteString(p.Dim(ui.FormatDuration(elapsed)))
	}
	return b.String()
}

func formatCompletedStepLine(p ui.Palette, label, summary string, elapsed time.Duration) string {
	var b strings.Builder
	b.WriteString("  ")
	b.WriteString(p.IconOK())
	b.WriteByte(' ')
	b.WriteString(label)
	if strings.TrimSpace(summary) != "" {
		b.WriteString("  ")
		b.WriteString(p.Dim(strings.TrimSpace(summary)))
	}
	if elapsed >= time.Millisecond {
		b.WriteString("  ")
		b.WriteString(p.Dim(ui.FormatDuration(elapsed)))
	}
	return b.String()
}

func formatFailedStepLine(p ui.Palette, label string, elapsed time.Duration) string {
	var b strings.Builder
	b.WriteString("  ")
	b.WriteString(p.IconErr())
	b.WriteByte(' ')
	b.WriteString(p.Error(label))
	if elapsed >= time.Millisecond {
		b.WriteString("  ")
		b.WriteString(p.Dim(ui.FormatDuration(elapsed)))
	}
	return b.String()
}

// renderProgressLines 刷新一个完整的终端进度块到 stderr。
// Tracker 与 MultiTracker 共用这条路径，确保多行面板、折叠步骤和即时输出共享同一套光标边界。
func renderProgressLines(lines []string, newline bool) {
	width := terminalWidth()
	lines = clipLinesToTerminal(lines, width)
	physicalLines := renderedPhysicalLineCount(lines, width)
	stderr := ui.Stderr()

	consoleMu.Lock()
	defer consoleMu.Unlock()

	if !newline && slices.Equal(lines, progressLines) {
		return
	}
	var frame strings.Builder
	if progressPhysicalLines > 1 {
		fmt.Fprintf(&frame, "\033[%dF", progressPhysicalLines-1)
	}
	for index, line := range lines {
		if index > 0 {
			frame.WriteByte('\n')
		}
		frame.WriteByte('\r')
		if len(lines) != len(progressLines) || line != progressLines[index] {
			frame.WriteString(line)
			frame.WriteString("\033[K")
		}
	}
	if len(lines) < len(progressLines) {
		frame.WriteString("\033[J")
	}
	if newline {
		frame.WriteByte('\n')
	}
	_, _ = fmt.Fprint(stderr, frame.String())
	if newline {
		progressActive = false
		progressLineOpen = false
		progressPhysicalLines = 0
		progressLines = nil
		flushPendingConsoleLinesLocked()
		return
	}
	progressActive = true
	progressLineOpen = true
	progressPhysicalLines = physicalLines
	progressLines = lines
}

func clipLinesToTerminal(lines []string, width int) []string {
	clipped := make([]string, 0, len(lines))
	for _, line := range lines {
		clipped = append(clipped, clipToDisplayWidth(line, width))
	}
	return clipped
}

func clipToDisplayWidth(value string, width int) string {
	if width <= 0 {
		width = 80
	}
	if width > 1 {
		width--
	}
	return ui.Truncate(value, width)
}

// PrintConsoleLine 输出普通控制台消息至 stderr；如果当前有正在刷新的进度块，会延迟到步骤结束后输出。
func PrintConsoleLine(message string) {
	consoleMu.Lock()
	defer consoleMu.Unlock()

	if progressActive {
		pendingConsoleLines = append(pendingConsoleLines, message)
		return
	}
	_, _ = fmt.Fprintln(ui.Stderr(), message)
}

// PrintConsoleLineNow 立即输出控制台消息至 stderr；如果当前有正在刷新的进度块，会先清除当前进度块。
func PrintConsoleLineNow(message string) {
	consoleMu.Lock()
	defer consoleMu.Unlock()

	clearActiveProgressLocked()
	_, _ = fmt.Fprintln(ui.Stderr(), message)
}

// PrintConsoleLineAfterProgress 输出控制台消息至 stderr；如果当前步骤仍在刷新，则延迟到步骤结束后输出。
func PrintConsoleLineAfterProgress(message string) {
	consoleMu.Lock()
	defer consoleMu.Unlock()

	if progressActive {
		pendingConsoleLines = append(pendingConsoleLines, message)
		return
	}
	_, _ = fmt.Fprintln(ui.Stderr(), message)
}

// ClearActiveProgress 清除可能残留的动态进度块（例如主程序打印最终错误前）。
func ClearActiveProgress() {
	consoleMu.Lock()
	defer consoleMu.Unlock()
	clearActiveProgressLocked()
}

func clearActiveProgressLocked() {
	if progressLineOpen {
		stderr := ui.Stderr()
		if progressPhysicalLines > 1 {
			_, _ = fmt.Fprintf(stderr, "\033[%dF\r\033[J", progressPhysicalLines-1)
		} else {
			_, _ = fmt.Fprint(stderr, "\r\033[2K")
		}
		progressActive = false
		progressLineOpen = false
		progressPhysicalLines = 0
		progressLines = nil
	}
}

func flushPendingConsoleLinesLocked() {
	stderr := ui.Stderr()
	for _, message := range pendingConsoleLines {
		_, _ = fmt.Fprintln(stderr, message)
	}
	pendingConsoleLines = nil
}
