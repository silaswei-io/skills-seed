package llm

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

const (
	// minRateLimitRetries 保证 429/速率限制至少具备 5 次指数退避重试，即使旧仓库配置中写有较小的 max_retries。
	minRateLimitRetries = 5

	maxRateLimitWait         = 120 * time.Second
	maxRetryAfterDuration    = 120 * time.Second
	maxGlobalCooldown        = 30 * time.Second
	defaultGlobalCooldownCap = 8 * time.Second

	maxTokensEscalationTarget int64 = 32768
	maxTokensEscalationCap    int64 = 65536
)

// maxTokensFallbackSteps 定义 400/422 拒绝过大 max_tokens 时的自适应降档阶梯（16384 -> 8192 -> 4096）。
var maxTokensFallbackSteps = []int64{8192, 4096}

// defaultRateLimitBackoffSchedule 为 429 速率限制提供默认指数退避梯度（2s -> 5s -> 12s -> 25s -> 40s），
// 运行时再叠加 ±15% 随机抖动并与 Retry-After 取较大值。
var defaultRateLimitBackoffSchedule = []time.Duration{
	2 * time.Second,
	5 * time.Second,
	12 * time.Second,
	25 * time.Second,
	40 * time.Second,
}

// defaultGlobalLimiter 是进程级全局 LLM 并发信号量与冷却协调器。
// 无论工作区同时调度多少个子仓或创建多少个 Agent 实例，全进程在途 LLM HTTP 请求数均受其严格约束。
var defaultGlobalLimiter = newLLMLimiter()

type llmLimiter struct {
	mu            sync.Mutex
	inFlight      int
	cooldownUntil time.Time
	waiters       []chan struct{}
	now           func() time.Time
}

func newLLMLimiter() *llmLimiter {
	return &llmLimiter{
		now: time.Now,
	}
}

func (l *llmLimiter) nowFn() time.Time {
	if l != nil && l.now != nil {
		return l.now()
	}
	return time.Now()
}

// acquire 等待全局冷却期结束并占用一个并发槽位，确保在途 LLM HTTP 请求严格 <= limit。
func (l *llmLimiter) acquire(ctx context.Context, limit int) (func(), error) {
	if limit <= 0 {
		limit = config.DefaultLLMParallelism
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		l.mu.Lock()
		now := l.nowFn()
		if now.Before(l.cooldownUntil) {
			wait := l.cooldownUntil.Sub(now)
			l.mu.Unlock()
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
				continue
			case <-ctx.Done():
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				return nil, ctx.Err()
			}
		}

		if l.inFlight < limit {
			l.inFlight++
			l.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(l.release)
			}, nil
		}

		ch := make(chan struct{})
		l.waiters = append(l.waiters, ch)
		l.mu.Unlock()

		select {
		case <-ch:
		case <-ctx.Done():
			l.removeWaiter(ch)
			return nil, ctx.Err()
		}
	}
}

func (l *llmLimiter) release() {
	l.mu.Lock()
	if l.inFlight > 0 {
		l.inFlight--
	}
	waiters := l.waiters
	l.waiters = nil
	l.mu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
}

func (l *llmLimiter) removeWaiter(target chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, ch := range l.waiters {
		if ch == target {
			l.waiters = append(l.waiters[:i], l.waiters[i+1:]...)
			return
		}
	}
}

// triggerCooldown 触发全局短暂冷却窗口，使同进程其他等待发送的协程顺延至冷却结束后再发起请求，避免 429 惊群。
func (l *llmLimiter) triggerCooldown(d time.Duration) {
	if l == nil || d <= 0 {
		return
	}
	if d > maxGlobalCooldown {
		d = maxGlobalCooldown
	}
	l.mu.Lock()
	until := l.nowFn().Add(d)
	if until.After(l.cooldownUntil) {
		l.cooldownUntil = until
	}
	l.mu.Unlock()
}

func (l *llmLimiter) reset() {
	l.mu.Lock()
	l.inFlight = 0
	l.cooldownUntil = time.Time{}
	waiters := l.waiters
	l.waiters = nil
	l.mu.Unlock()
	for _, ch := range waiters {
		close(ch)
	}
}

// snapshot 返回当前在途 LLM 请求数与剩余全局 429 冷却时长。
func (l *llmLimiter) snapshot() (inFlight int, cooldownRemaining time.Duration) {
	if l == nil {
		return 0, 0
	}
	l.mu.Lock()
	inFlight = l.inFlight
	now := l.nowFn()
	if now.Before(l.cooldownUntil) {
		cooldownRemaining = l.cooldownUntil.Sub(now)
	}
	l.mu.Unlock()
	return inFlight, cooldownRemaining
}

// GlobalLimiterStatus 返回进程级全局 LLM 信号量的当前在途数与剩余 429 冷却时长，供进度 UI 实时展示。
func GlobalLimiterStatus() (inFlight int, cooldownRemaining time.Duration) {
	return defaultGlobalLimiter.snapshot()
}

type retryAfterKey struct{}

type retryAfterHolder struct {
	mu       sync.Mutex
	duration time.Duration
}

func (h *retryAfterHolder) set(d time.Duration) {
	if h == nil || d <= 0 {
		return
	}
	h.mu.Lock()
	if d > h.duration {
		h.duration = d
	}
	h.mu.Unlock()
}

func (h *retryAfterHolder) get() time.Duration {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.duration
}

func withRetryAfterRecorder(ctx context.Context) (context.Context, *retryAfterHolder) {
	holder := &retryAfterHolder{}
	return context.WithValue(ctx, retryAfterKey{}, holder), holder
}

type retryAfterTransport struct {
	base http.RoundTripper
}

func (t *retryAfterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	if resp != nil {
		if holder, ok := req.Context().Value(retryAfterKey{}).(*retryAfterHolder); ok && holder != nil {
			if d := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()); d > 0 {
				holder.set(d)
			}
		}
	}
	return resp, err
}

func wrapHTTPClientWithRetryAfter(base *http.Client) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	cloned := *base
	cloned.Transport = &retryAfterTransport{base: base.Transport}
	baseCheckRedirect := base.CheckRedirect
	cloned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if len(via) > 0 && !isSameHTTPOrigin(via[0].URL, req.URL) {
			stripSensitiveRedirectHeaders(req)
			return fmt.Errorf("refusing cross-origin HTTP redirect from %s to %s",
				config.RedactURL(via[0].URL.String()),
				config.RedactURL(req.URL.String()),
			)
		}
		if baseCheckRedirect != nil {
			return baseCheckRedirect(req, via)
		}
		return nil
	}
	return &cloned
}

func isSameHTTPOrigin(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	originA, okA := config.CanonicalURLOrigin(a.String())
	originB, okB := config.CanonicalURLOrigin(b.String())
	return okA && okB && originA == originB
}

func stripSensitiveRedirectHeaders(req *http.Request) {
	if req == nil || req.Header == nil {
		return
	}
	for _, h := range []string{
		"Authorization",
		"Proxy-Authorization",
		"X-Api-Key",
		"X-Goog-Api-Key",
		"Api-Key",
	} {
		req.Header.Del(h)
	}
}

// parseRetryAfter 解析标准 HTTP Retry-After 响应头（支持秒数或 HTTP-date 格式）。
// 在 float64 -> time.Duration 乘法前拦截 NaN / Inf / 非正数与超限值，防止溢出为负数丢失退避。
func parseRetryAfter(raw string, now time.Time) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	if secs, err := strconv.ParseFloat(trimmed, 64); err == nil {
		if math.IsNaN(secs) || math.IsInf(secs, 0) || secs <= 0 {
			return 0
		}
		if secs >= maxRetryAfterDuration.Seconds() {
			return maxRetryAfterDuration
		}
		d := time.Duration(secs * float64(time.Second))
		if d <= 0 {
			return 0
		}
		if d > maxRetryAfterDuration {
			return maxRetryAfterDuration
		}
		return d
	}
	if ts, err := http.ParseTime(trimmed); err == nil {
		d := ts.Sub(now)
		if d <= 0 {
			return 0
		}
		if d > maxRetryAfterDuration {
			return maxRetryAfterDuration
		}
		return d
	}
	return 0
}

func retryAfterFromResponse(resp *http.Response, recorded time.Duration) time.Duration {
	var headerDelay time.Duration
	if resp != nil {
		headerDelay = parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
	}
	if recorded > headerDelay {
		return recorded
	}
	return headerDelay
}

var rateLimitErrorCodePattern = regexp.MustCompile(`(?i)(?:"code"\s*:\s*"?|\bcode[\s:=]+|\[)(?:1302|1305)(?:"|\b|\])`)

// isRateLimitStatusOrMessage 通用识别 HTTP 429/529 及常见速率限制、并发限制与过载错误码/消息（不绑定任何特定厂商名）。
func isRateLimitStatusOrMessage(status int, rawBody, errMsg string) bool {
	if status == http.StatusTooManyRequests || status == 529 {
		return true
	}
	combined := rawBody + " " + errMsg
	if rateLimitErrorCodePattern.MatchString(combined) {
		return true
	}
	lower := strings.ToLower(combined)
	for _, marker := range []string{
		"rate_limit",
		"rate limit",
		"ratelimit",
		"too many requests",
		"resource_exhausted",
		"overloaded_error",
		"overloaded",
		"concurrency limit",
		"concurrent request",
		"too many concurrent",
		"throttl",
		"速率限制",
		"请求频率",
		"并发",
		"访问量过大",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// isMaxTokensRejectedError 通用识别厂商以 HTTP 400/422 拒绝过大 max_tokens / max_completion_tokens / max_output_tokens 参数的场景。
func isMaxTokensRejectedError(status int, rawBody, errMsg string) bool {
	if status != http.StatusBadRequest && status != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(rawBody + " " + errMsg)
	mentionsParam := false
	for _, param := range []string{
		"max_tokens",
		"max_completion_tokens",
		"max_output_tokens",
		"maxoutputtokens",
		"maximum output tokens",
		"output token",
	} {
		if strings.Contains(lower, param) {
			mentionsParam = true
			break
		}
	}
	if !mentionsParam {
		return false
	}
	for _, reason := range []string{
		"exceed",
		"maximum",
		"range",
		"limit",
		"too large",
		"too high",
		"greater than",
		"must be",
		"invalid",
		"at most",
		"less than",
		"<=",
		"not valid",
		"above",
		"between",
		"超出",
		"上限",
		"范围",
		"过大",
		"不能超过",
		"不合法",
	} {
		if strings.Contains(lower, reason) {
			return true
		}
	}
	return false
}

func computeRateLimitWait(attempt int, retryAfter time.Duration, schedule []time.Duration, jitterFn func() float64) time.Duration {
	if len(schedule) == 0 {
		schedule = defaultRateLimitBackoffSchedule
	}
	if attempt < 0 {
		attempt = 0
	}
	idx := attempt
	if idx >= len(schedule) {
		idx = len(schedule) - 1
	}
	base := schedule[idx]
	if jitterFn == nil {
		jitterFn = rand.Float64
	}
	factor := 0.85 + jitterFn()*0.30
	wait := time.Duration(float64(base) * factor)
	if wait <= 0 && base > 0 {
		wait = base
	}
	if retryAfter > wait {
		wait = retryAfter
	}
	if wait > maxRateLimitWait {
		wait = maxRateLimitWait
	}
	return wait
}

func computeGlobalCooldown(attempt int, retryAfter time.Duration, schedule []time.Duration) time.Duration {
	if retryAfter > 0 {
		if retryAfter > maxGlobalCooldown {
			return maxGlobalCooldown
		}
		return retryAfter
	}
	if len(schedule) == 0 {
		schedule = defaultRateLimitBackoffSchedule
	}
	if attempt < 0 {
		attempt = 0
	}
	idx := attempt
	if idx >= len(schedule) {
		idx = len(schedule) - 1
	}
	d := schedule[idx]
	if d > defaultGlobalCooldownCap {
		return defaultGlobalCooldownCap
	}
	return d
}

func nextDowngradedMaxTokens(current int64) (int64, bool) {
	for _, step := range maxTokensFallbackSteps {
		if current > step {
			return step, true
		}
	}
	return 0, false
}

func escalatedMaxTokens(current int64) int64 {
	if current < maxTokensEscalationTarget {
		return maxTokensEscalationTarget
	}
	if current < maxTokensEscalationCap {
		doubled := current * 2
		if doubled > maxTokensEscalationCap {
			return maxTokensEscalationCap
		}
		return doubled
	}
	return current
}

type llmRetryPolicy struct {
	base config.RetryConfig
}

func (p llmRetryPolicy) EffectiveMaxRetries() int {
	n := p.base.EffectiveMaxRetries()
	if n < minRateLimitRetries {
		return minRateLimitRetries
	}
	return n
}

func (p llmRetryPolicy) WaitDuration(attempt int) time.Duration {
	return p.base.WaitDuration(attempt)
}
