package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
)

// retryReasonMaxLength 限制终端进度行中的重试原因长度，避免长错误撑开界面。
const retryReasonMaxLength = 220

// whitespacePattern 用于把多行或多空白的错误原因压缩成单行。
var whitespacePattern = regexp.MustCompile(`\s+`)

type retryReporterKey struct{}

type RetryProgressStatus string

const (
	RetryProgressStatusWaiting   RetryProgressStatus = "waiting"
	RetryProgressStatusAttempt   RetryProgressStatus = "attempt"
	RetryProgressStatusRecovered RetryProgressStatus = "recovered"
	RetryProgressStatusCooldown  RetryProgressStatus = "cooldown"
)

// RetryInfo 描述一次可重试的 Agent CLI 失败及下一次尝试前的状态。
type RetryInfo struct {
	AgentName    string
	Operation    string
	Status       RetryProgressStatus
	Attempt      int
	MaxRetries   int
	WaitDuration time.Duration
	CallDuration time.Duration
	Reason       string
	// DiagnosticsPath 指向本次失败的完整归档清单。
	DiagnosticsPath string
}

// RetryReporter 接收重试事件，让命令进度 UI 可以实时更新。
type RetryReporter func(RetryInfo)

// RetryPolicy 提供 Agent CLI 重试次数和等待间隔。
type RetryPolicy interface {
	EffectiveMaxRetries() int
	WaitDuration(attempt int) time.Duration
}

// RetryingCallOptions 描述一次可重试 Agent CLI 调用。
type RetryingCallOptions[T any] struct {
	AgentName string
	Operation string
	Policy    RetryPolicy
	Call      func(attempt int) (result T, retryOutput string, duration time.Duration, retryable bool, err error)
	// RetryDetail 从失败结果提取可供终端定位完整诊断的路径。
	RetryDetail func(result T) string
	// WaitForAttempt 可选自定义等待时长计算（如结合 Retry-After 与带抖动的指数退避）。
	WaitForAttempt func(attempt int, result T, err error) time.Duration
}

type RetryProgressBinder struct {
	mu           sync.Mutex
	currentLabel string
	retryShown   bool
	update       func(string)
}

func NewRetryProgressBinder(update func(string)) *RetryProgressBinder {
	return &RetryProgressBinder{update: update}
}

func (b *RetryProgressBinder) WithContext(ctx context.Context) context.Context {
	if b == nil {
		return ctx
	}
	existing := retryReporterFromContext(ctx)
	return WithRetryReporter(ctx, func(info RetryInfo) {
		if existing != nil {
			existing(info)
		}
		b.Report(info)
	})
}

func (b *RetryProgressBinder) StartStep(label string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	b.currentLabel = label
	b.retryShown = false
	b.mu.Unlock()
}

func (b *RetryProgressBinder) FinishStep(label string, succeeded bool) {
	if b == nil {
		return
	}
	var restore bool
	b.mu.Lock()
	if succeeded && b.retryShown {
		restore = true
		b.retryShown = false
	}
	b.currentLabel = ""
	b.mu.Unlock()
	if restore && b.update != nil {
		b.update(label)
	}
}

func (b *RetryProgressBinder) Report(info RetryInfo) {
	if b == nil {
		return
	}
	b.mu.Lock()
	baseLabel := b.currentLabel
	if baseLabel == "" {
		b.mu.Unlock()
		return
	}
	if info.Status == RetryProgressStatusRecovered {
		if !b.retryShown {
			b.mu.Unlock()
			return
		}
		b.retryShown = false
		b.mu.Unlock()
		if b.update != nil {
			b.update(baseLabel)
		}
		return
	}
	b.retryShown = true
	b.mu.Unlock()
	updatedLabel := RetryProgressLabel(baseLabel, info)
	if b.update != nil {
		b.update(updatedLabel)
	}
}

// WithRetryReporter 将重试事件报告器绑定到 ctx。
func WithRetryReporter(ctx context.Context, reporter RetryReporter) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if reporter == nil {
		return ctx
	}
	return context.WithValue(ctx, retryReporterKey{}, reporter)
}

// WithAdditionalRetryReporter 在保留现有重试报告器的基础上追加一个报告器。
// 用于将同一次重试同时投影到通用进度与任务级明细面板。
func WithAdditionalRetryReporter(ctx context.Context, reporter RetryReporter) context.Context {
	if reporter == nil {
		return ctx
	}
	existing := retryReporterFromContext(ctx)
	if existing == nil {
		return WithRetryReporter(ctx, reporter)
	}
	return WithRetryReporter(ctx, func(info RetryInfo) {
		existing(info)
		reporter(info)
	})
}

// RetryReasonFromOutput 从 CLI 输出中提取适合终端展示的简短重试原因。
func RetryReasonFromOutput(stdout, stderr string) string {
	reason := retryReasonFromJSON(stdout)
	if reason == "" {
		reason = retryReasonFromJSON(stderr)
	}
	if reason == "" {
		reason = firstNonEmptyLine(stdout)
	}
	if reason == "" {
		reason = firstNonEmptyLine(stderr)
	}
	return truncateRetryReason(normalizeRetryReason(reason))
}

// RunRetryingCall 执行带重试的 Agent CLI 调用，并统一上报重试进度。
func RunRetryingCall[T any](ctx context.Context, opts RetryingCallOptions[T]) (T, error) {
	var zero T
	if opts.Call == nil {
		return zero, fmt.Errorf("agent retry call is nil")
	}
	maxRetries := 0
	if opts.Policy != nil {
		maxRetries = opts.Policy.EffectiveMaxRetries()
	}
	retried := false
	for attempt := 0; attempt <= maxRetries; attempt++ {
		attemptNumber := attempt + 1
		if attempt > 0 {
			ReportRetryAttemptForContext(ctx, RetryInfo{
				AgentName:  opts.AgentName,
				Operation:  opts.Operation,
				Attempt:    attemptNumber,
				MaxRetries: maxRetries,
			})
		}
		release, err := acquireCall(ctx)
		if err != nil {
			return zero, err
		}
		result, retryOutput, callDuration, retryable, err := func() (T, string, time.Duration, bool, error) {
			defer release()
			return opts.Call(attemptNumber)
		}()
		if err == nil {
			if retried {
				ReportRetryRecoveredForContext(ctx, RetryInfo{
					AgentName:    opts.AgentName,
					Operation:    opts.Operation,
					Attempt:      attemptNumber,
					MaxRetries:   maxRetries,
					CallDuration: callDuration,
				})
			}
			return result, nil
		}
		if !retryable || attempt == maxRetries {
			return result, err
		}

		retried = true
		waitDuration := time.Duration(0)
		if resultContractDiagnostic(err) == nil {
			if opts.WaitForAttempt != nil {
				waitDuration = opts.WaitForAttempt(attempt, result, err)
			} else if opts.Policy != nil {
				waitDuration = opts.Policy.WaitDuration(attempt)
			}
		}
		ReportRetryForContext(ctx, RetryInfo{
			AgentName:       opts.AgentName,
			Operation:       opts.Operation,
			Attempt:         attemptNumber,
			MaxRetries:      maxRetries,
			WaitDuration:    waitDuration,
			CallDuration:    callDuration,
			Reason:          RetryReasonFromOutput(retryOutput, ""),
			DiagnosticsPath: retryDiagnosticsPath(opts.RetryDetail, result),
		})

		select {
		case <-ctx.Done():
			if err != nil {
				if errors.Is(err, ctx.Err()) {
					return zero, err
				}
				return zero, fmt.Errorf("%w: %w", err, ctx.Err())
			}
			return zero, ctx.Err()
		case <-time.After(waitDuration):
		}
	}

	return zero, fmt.Errorf("%s: %d", i18n.Get("AgentRetryExhausted"), maxRetries)
}

// IsRetryableOutputError 检测 CLI 输出是否表示瞬时错误。
func IsRetryableOutputError(stdout, stderr string, extraMarkers ...string) bool {
	combined := stdout + stderr
	if HTTPStatusRetryableRegex.MatchString(combined) {
		return true
	}
	markers := append([]string{
		"overloaded_error",
		"rate limit",
		"速率限制",
		"请求频率",
		"访问量过大",
	}, extraMarkers...)
	for _, marker := range markers {
		if strings.Contains(combined, marker) {
			return true
		}
	}
	return false
}

// ReportRetryForContext 上报一次重试事件，并写入结构化诊断日志。
// 当上下文绑定了实时进度报告器时，重试状态直接反映在活动进度行中，避免步骤结束后延迟刷屏冗长原始错误；
// 完整原因与诊断归档路径始终写入结构化日志文件。
func ReportRetryForContext(ctx context.Context, info RetryInfo) {
	info.Status = RetryProgressStatusWaiting
	info.Reason = truncateRetryReason(normalizeRetryReason(info.Reason))
	if info.Reason == "" {
		info.Reason = i18n.Get("AgentRetryReasonUnknown")
	}

	reporter := retryReporterFromContext(ctx)
	if reporter != nil {
		reporter(info)
	}
	fields := []any{
		"agent", info.AgentName,
		"operation", info.Operation,
		"attempt", info.Attempt,
		"max_retries", info.MaxRetries,
		"wait_seconds", info.WaitDuration.Seconds(),
		"reason", info.Reason,
	}
	if info.CallDuration > 0 {
		fields = append(fields, "call_duration_seconds", info.CallDuration.Seconds())
	}
	if info.DiagnosticsPath != "" {
		fields = append(fields, "diagnostics_path", info.DiagnosticsPath)
	}
	if reporter != nil {
		logger.DiagnosticWarn(RetryConsoleMessage(info), fields...)
		return
	}
	logger.WarnAfterProgress(RetryConsoleMessage(info), fields...)
}

// ReportCooldownForContext 上报 HTTP 429 全局冷却状态，使进度行和工作区面板可实时感知冷却倒计时。
func ReportCooldownForContext(ctx context.Context, agentName string, wait time.Duration) {
	if wait <= 0 {
		return
	}
	info := RetryInfo{
		AgentName:    agentName,
		Status:       RetryProgressStatusCooldown,
		WaitDuration: wait,
	}
	if reporter := retryReporterFromContext(ctx); reporter != nil {
		reporter(info)
	}
	logger.DiagnosticWarn("llm global rate-limit cooldown triggered",
		"agent", agentName,
		"cooldown_seconds", wait.Seconds(),
	)
}

func ReportRetryAttemptForContext(ctx context.Context, info RetryInfo) {
	info.Status = RetryProgressStatusAttempt
	if reporter := retryReporterFromContext(ctx); reporter != nil {
		reporter(info)
	}
}

func ReportRetryRecoveredForContext(ctx context.Context, info RetryInfo) {
	info.Status = RetryProgressStatusRecovered
	if reporter := retryReporterFromContext(ctx); reporter != nil {
		reporter(info)
	}
}

func RetryProgressLabel(label string, info RetryInfo) string {
	switch info.Status {
	case RetryProgressStatusAttempt:
		return RetryAttemptProgressLabel(label, info)
	case RetryProgressStatusRecovered:
		return label
	case RetryProgressStatusCooldown:
		waitText := info.WaitDuration.Round(time.Second).String()
		if info.WaitDuration < time.Second {
			waitText = info.WaitDuration.Round(100 * time.Millisecond).String()
		}
		return i18n.GetWithParams("AgentRetryCooldownProgressNote", map[string]interface{}{
			"Label": label,
			"Wait":  waitText,
		})
	}

	reason := truncateRetryReason(normalizeRetryReason(info.Reason))
	if reason == "" {
		reason = i18n.Get("AgentRetryReasonUnknown")
	}
	params := map[string]interface{}{
		"Label":           label,
		"Reason":          reason,
		"Attempt":         info.Attempt,
		"MaxRetries":      info.MaxRetries,
		"Wait":            info.WaitDuration.Truncate(time.Second).String(),
		"DiagnosticsPath": info.DiagnosticsPath,
	}
	if info.CallDuration > 0 {
		params["CallDuration"] = info.CallDuration.Truncate(time.Second).String()
		if info.DiagnosticsPath != "" {
			return i18n.GetWithParams("AgentRetryProgressNoteWithDurationDiagnostics", params)
		}
		return i18n.GetWithParams("AgentRetryProgressNoteWithDuration", params)
	}
	if info.DiagnosticsPath != "" {
		return i18n.GetWithParams("AgentRetryProgressNoteDiagnostics", params)
	}
	return i18n.GetWithParams("AgentRetryProgressNote", params)
}

func RetryAttemptProgressLabel(label string, info RetryInfo) string {
	if info.Attempt <= 1 {
		return label
	}
	return i18n.GetWithParams("AgentRetryAttemptProgressNote", map[string]interface{}{
		"Label":   label,
		"Attempt": info.Attempt,
	})
}

// RetryConsoleMessage 返回重试事件的稳定终端提示，用于补足会被动态进度行覆盖的细节。
func RetryConsoleMessage(info RetryInfo) string {
	reason := truncateRetryReason(normalizeRetryReason(info.Reason))
	if reason == "" {
		reason = i18n.Get("AgentRetryReasonUnknown")
	}
	agentName := strings.TrimSpace(info.AgentName)
	if agentName == "" {
		agentName = i18n.Get("AgentRetryConsoleAgentFallback")
	}
	params := map[string]interface{}{
		"Agent":           agentName,
		"Reason":          reason,
		"Attempt":         info.Attempt,
		"MaxRetries":      info.MaxRetries,
		"Wait":            info.WaitDuration.Truncate(time.Second).String(),
		"CallDuration":    info.CallDuration.Truncate(time.Second).String(),
		"DiagnosticsPath": info.DiagnosticsPath,
	}
	if info.CallDuration > 0 {
		if info.DiagnosticsPath != "" {
			return i18n.GetWithParams("AgentRetryConsoleNoteWithDurationDiagnostics", params)
		}
		return i18n.GetWithParams("AgentRetryConsoleNoteWithDuration", params)
	}
	if info.DiagnosticsPath != "" {
		return i18n.GetWithParams("AgentRetryConsoleNoteDiagnostics", params)
	}
	return i18n.GetWithParams("AgentRetryConsoleNote", params)
}

func retryDiagnosticsPath[T any](detail func(T) string, result T) string {
	if detail == nil {
		return ""
	}
	return strings.TrimSpace(detail(result))
}

func retryReporterFromContext(ctx context.Context) RetryReporter {
	if ctx == nil {
		return nil
	}
	reporter, _ := ctx.Value(retryReporterKey{}).(RetryReporter)
	return reporter
}

func retryReasonFromJSON(output string) string {
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var value interface{}
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			continue
		}
		if reason := retryReasonFromValue(value); reason != "" {
			return reason
		}
	}
	return ""
}

func retryReasonFromValue(value interface{}) string {
	switch typed := value.(type) {
	case map[string]interface{}:
		// provider 若返回 errors/result 中的具体校验路径，优先保留它；
		// 只有缺少细节时才回退到通用 error_* subtype。
		for _, key := range []string{"errors", "result", "message", "error", "stderr", "detail"} {
			if reason := retryReasonFromValue(typed[key]); reason != "" {
				return reason
			}
		}
		if subtype, _ := typed["subtype"].(string); strings.HasPrefix(subtype, "error_") {
			if subtype == "error_max_structured_output_retries" {
				return i18n.GetWithParams("AgentRetryReasonStructuredOutputRetriesExhausted", map[string]interface{}{"Subtype": subtype})
			}
			return subtype
		}
		return retryReasonFromErrorMap(typed)
	case []interface{}:
		for _, item := range typed {
			if reason := retryReasonFromValue(item); reason != "" {
				return reason
			}
		}
	case string:
		return typed
	}
	return ""
}

func retryReasonFromErrorMap(value map[string]interface{}) string {
	errorValue, hasError := value["error"].(map[string]interface{})
	if !hasError {
		return ""
	}
	message, _ := errorValue["message"].(string)
	errorType, _ := errorValue["type"].(string)
	code := fmt.Sprint(errorValue["code"])
	parts := make([]string, 0, 3)
	if code != "" && code != "<nil>" {
		parts = append(parts, code)
	}
	if errorType != "" {
		parts = append(parts, errorType)
	}
	if message != "" {
		parts = append(parts, message)
	}
	return strings.Join(parts, ": ")
}

func firstNonEmptyLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func normalizeRetryReason(reason string) string {
	reason = strings.TrimSpace(reason)
	reason = strings.Trim(reason, "\"")
	return whitespacePattern.ReplaceAllString(reason, " ")
}

func truncateRetryReason(reason string) string {
	runes := []rune(reason)
	if len(runes) <= retryReasonMaxLength {
		return reason
	}
	return string(runes[:retryReasonMaxLength]) + "..."
}
