package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/agent/parser"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/utils/jsonx"
)

// TokenUsage 记录单次 LLM API 调用的 token 消耗。
type TokenUsage struct {
	InputTokens  int64
	OutputTokens int64
	TotalTokens  int64
}

// providerResponse 是各厂商 SDK 适配层统一返回的调用结果。
type providerResponse struct {
	Content           string
	Usage             TokenUsage
	Status            int
	Retryable         bool
	RateLimited       bool
	RetryAfter        time.Duration
	Truncated         bool
	MaxTokensRejected bool
}

// Agent 是基于官方第三方 Go SDK 的多厂商 LLM 实现（OpenAI/兼容网关、Anthropic、Gemini）。
type Agent struct {
	cfg               config.ResolvedLLMConfig
	timeout           time.Duration
	promptLoader      promptloader.Renderer
	httpClient        *http.Client
	limiter           *llmLimiter
	rateLimitSchedule []time.Duration
	jitterFn          func() float64
}

// New 使用解析后的多厂商 LLM 配置创建 Agent。
func New(cfg config.ResolvedLLMConfig, loader promptloader.Renderer) *Agent {
	return NewWithHTTPClient(cfg, loader, nil)
}

// NewWithHTTPClient 创建可注入自定义 http.Client 的 LLM Agent（便于 httptest 单测或自定义传输）。
func NewWithHTTPClient(cfg config.ResolvedLLMConfig, loader promptloader.Renderer, httpClient *http.Client) *Agent {
	cfg.Provider = config.NormalizeLLMProvider(cfg.Provider)
	timeoutSec := cfg.Timeout
	if timeoutSec <= 0 {
		timeoutSec = config.DefaultLLMTimeout
	}
	if cfg.Model == "" && cfg.Provider != "" {
		cfg.Model = config.DefaultModelForProvider(cfg.Provider)
	}
	return &Agent{
		cfg:          cfg,
		timeout:      time.Duration(timeoutSec) * time.Second,
		promptLoader: loader,
		httpClient:   httpClient,
	}
}

// Name 返回当前有效 LLM 提供商名称。
func (a *Agent) Name() string {
	if a == nil || strings.TrimSpace(a.cfg.Provider) == "" {
		return "llm"
	}
	return a.cfg.Provider
}

// IsAvailable 检查当前配置是否具备发起 API 调用的凭据。
func (a *Agent) IsAvailable() bool {
	if a == nil {
		return false
	}
	if !config.IsSupportedLLMProvider(a.cfg.Provider) {
		return false
	}
	return a.cfg.HasCredentials()
}

// PromptRenderer 返回学习任务使用的提示词渲染器。
func (a *Agent) PromptRenderer() promptloader.Renderer {
	return a.promptLoader
}

func (a *Agent) effectiveReasoningEffort(ctx context.Context) string {
	return agent.EffectiveReasoningEffort(ctx, a.cfg.EffectiveReasoningEffort())
}

// AvailabilityError 返回 Agent 不可用时的具体凭据错误（如跨主机全局 Key 保护）。
func (a *Agent) AvailabilityError() error {
	if a == nil {
		return nil
	}
	return a.cfg.CredentialError()
}

// InvokeStructured 执行带动态 JSON Schema 约束、重试、结构修复与 token 诊断的 LLM 调用。
func (a *Agent) InvokeStructured(ctx context.Context, in agent.StructuredInvoke) (agent.StructuredResult, error) {
	if !a.IsAvailable() {
		if credErr := a.cfg.CredentialError(); credErr != nil {
			return agent.StructuredResult{}, credErr
		}
		return agent.StructuredResult{}, fmt.Errorf("%s", i18n.GetWithParams("AgentNotAvailable", map[string]interface{}{"Agent": a.Name()}))
	}

	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	var (
		outputSchema    string
		strictSchema    string
		outputValidator *parser.ContractValidator
		err             error
	)
	if strings.TrimSpace(in.OutputContract) != "" {
		outputSchema, err = aicontract.StructuredOutputSchemaWithOptions(in.OutputContract, in.Options)
		if err != nil {
			return agent.StructuredResult{}, err
		}
		strictSchema, err = aicontract.StrictStructuredOutputSchemaWithOptions(in.OutputContract, in.Options)
		if err != nil {
			return agent.StructuredResult{}, err
		}
		outputValidator, err = parser.CompileContractValidator(in.OutputContract, outputSchema, in.Options)
		if err != nil {
			return agent.StructuredResult{}, err
		}
	}

	repair := agent.NewResultRepair(in.Prompt)
	tokenState := &adaptiveMaxTokensState{limit: a.effectiveMaxOutputTokens(0)}
	policy := llmRetryPolicy{base: a.cfg.Retry}
	outcome, err := agent.RunRetryingCall(ctx, agent.RetryingCallOptions[singleCallResult]{
		AgentName: a.Name(),
		Operation: in.Operation,
		Policy:    policy,
		Call: func(attempt int) (singleCallResult, string, time.Duration, bool, error) {
			res, duration, retryable, callErr := a.doCall(ctx, in.Operation, repair.Prompt(), in.OutputContract, outputSchema, strictSchema, outputValidator, attempt, in.Runtime, tokenState)
			retryable = repair.Prepare(callErr, retryable)
			retryOutput := res.output
			if callErr != nil && strings.TrimSpace(retryOutput) == "" {
				retryOutput = callErr.Error()
			}
			return res, retryOutput, duration, retryable, callErr
		},
		RetryDetail: func(res singleCallResult) string {
			return archiveDiagnosticPath(res.archive)
		},
		WaitForAttempt: func(attempt int, res singleCallResult, _ error) time.Duration {
			if res.rateLimited {
				return computeRateLimitWait(attempt, res.retryAfter, a.rateLimitSchedule, a.jitterFn)
			}
			return a.cfg.Retry.WaitDuration(attempt)
		},
	})
	if err != nil {
		return agent.StructuredResult{}, err
	}
	return agent.StructuredResult{Output: outcome.output}, nil
}

type adaptiveMaxTokensState struct {
	limit      int64
	downgraded bool
	escalated  bool
}

type singleCallResult struct {
	output      string
	usage       TokenUsage
	archive     agent.AgentOutputArchive
	rateLimited bool
	retryAfter  time.Duration
}

func (a *Agent) doCall(
	ctx context.Context,
	operation, prompt, contractName, outputSchema, strictSchema string,
	validator *parser.ContractValidator,
	attempt int,
	task agent.RuntimeTask,
	tokenState *adaptiveMaxTokensState,
) (singleCallResult, time.Duration, bool, error) {
	logger.Diagnostic(i18n.Get("LoggerDiagnosticAgentCallStart"),
		"agent", a.Name(),
		"provider", a.cfg.Provider,
		"model", a.effectiveModel(),
		"reasoning_effort", a.effectiveReasoningEffort(ctx),
		"operation", operation,
		"timeout", a.timeout,
		"prompt_length", len(prompt),
		"attempt", attempt,
	)

	startTime := time.Now()
	resp, err := a.callProviderAdaptive(ctx, prompt, contractName, outputSchema, strictSchema, tokenState)
	duration := time.Since(startTime)

	if err != nil {
		normErr := agent.NormalizeInvocationError(err, ctx.Err(), duration.Round(time.Second))
		sanitizedErr := a.redactError(normErr)
		rateLimited := resp.RateLimited || isRateLimitStatusOrMessage(resp.Status, resp.Content, normErr.Error())
		if rateLimited {
			cooldown := computeGlobalCooldown(attempt-1, resp.RetryAfter, a.rateLimitSchedule)
			a.effectiveLimiter().triggerCooldown(cooldown)
			agent.ReportCooldownForContext(ctx, a.Name(), cooldown)
		}
		retryable := rateLimited || resp.Retryable || isRetryableCallError(normErr)
		archive := agent.SaveAgentOutputForContext(ctx, agent.AgentOutputArchiveOptions{
			Agent:     a.Name(),
			Operation: operation,
			RuntimeID: task.ID,
			Slug:      task.Slug,
			Attempt:   attempt,
			RawOutput: resp.Content,
			Stderr:    sanitizedErr.Error(),
			Schema:    outputSchema,
			Error:     sanitizedErr.Error(),
			ExitError: true,
		})
		if retryable {
			logger.DiagnosticWarn(i18n.Get("LoggerAgentLLMCallRetryable"),
				"agent", a.Name(),
				"provider", a.cfg.Provider,
				"model", a.effectiveModel(),
				"operation", operation,
				"attempt", attempt,
				"status", resp.Status,
				"error", sanitizedErr,
				"duration", duration,
				"raw_output_path", archive.RawPath,
				"retryable", true,
			)
			return singleCallResult{
				output:      sanitizedErr.Error(),
				archive:     archive,
				rateLimited: rateLimited,
				retryAfter:  resp.RetryAfter,
			}, duration, true, fmt.Errorf("%s: %w", i18n.Get("AgentLLMRetryable"), agent.NewInvocationDiagnosticError(a.Name(), operation, attempt, sanitizedErr, resp.Content, sanitizedErr.Error(), archive))
		}
		logger.DiagnosticError(i18n.Get("LoggerAgentLLMCallFailed"),
			"agent", a.Name(),
			"provider", a.cfg.Provider,
			"model", a.effectiveModel(),
			"operation", operation,
			"attempt", attempt,
			"status", resp.Status,
			"error", sanitizedErr,
			"duration", duration,
			"raw_output_path", archive.RawPath,
		)
		return singleCallResult{archive: archive}, duration, false, fmt.Errorf("%s: %w", i18n.Get("AgentLLMCallFailed"), agent.NewInvocationDiagnosticError(a.Name(), operation, attempt, sanitizedErr, resp.Content, sanitizedErr.Error(), archive))
	}

	content := strings.TrimSpace(resp.Content)
	if validator != nil {
		if extracted, extractErr := extractJSONPayload(content); extractErr == nil {
			content = extracted
		}
		if validateErr := validator.Validate(content); validateErr != nil {
			archive := agent.SaveAgentOutputForContext(ctx, agent.AgentOutputArchiveOptions{
				Agent:     a.Name(),
				Operation: operation,
				RuntimeID: task.ID,
				Slug:      task.Slug,
				Attempt:   attempt,
				RawOutput: resp.Content,
				Content:   content,
				Schema:    outputSchema,
				Error:     validateErr.Error(),
			})
			logger.DiagnosticWarn(i18n.Get("LoggerAgentParseResultFailedNonFallback"),
				"agent", a.Name(),
				"provider", a.cfg.Provider,
				"model", a.effectiveModel(),
				"operation", operation,
				"attempt", attempt,
				"error", validateErr,
				"duration", duration,
				"input_tokens", resp.Usage.InputTokens,
				"output_tokens", resp.Usage.OutputTokens,
				"total_tokens", resp.Usage.TotalTokens,
				"content_path", archive.ContentPath,
				"raw_output_path", archive.RawPath,
			)
			return singleCallResult{output: content, usage: resp.Usage, archive: archive}, duration, false, fmt.Errorf("%s: %w", i18n.Get("AgentParseResultFailed"), agent.NewResultContractError(a.Name(), operation, attempt, validateErr, content, archive))
		}
	}

	archive := agent.SaveAgentOutputForContext(ctx, agent.AgentOutputArchiveOptions{
		Agent:     a.Name(),
		Operation: operation,
		RuntimeID: task.ID,
		Slug:      task.Slug,
		Attempt:   attempt,
		RawOutput: resp.Content,
		Content:   content,
		Schema:    outputSchema,
	})

	logger.Diagnostic(i18n.Get("LoggerDiagnosticAgentCallComplete"),
		"agent", a.Name(),
		"provider", a.cfg.Provider,
		"model", a.effectiveModel(),
		"operation", operation,
		"attempt", attempt,
		"duration", duration,
		"input_tokens", resp.Usage.InputTokens,
		"output_tokens", resp.Usage.OutputTokens,
		"total_tokens", resp.Usage.TotalTokens,
		"output_length", len(content),
		"content_path", archive.ContentPath,
	)

	return singleCallResult{output: content, usage: resp.Usage, archive: archive}, duration, false, nil
}

func (a *Agent) callProviderAdaptive(
	ctx context.Context,
	prompt, contractName, outputSchema, strictSchema string,
	state *adaptiveMaxTokensState,
) (providerResponse, error) {
	if state == nil {
		state = &adaptiveMaxTokensState{limit: a.effectiveMaxOutputTokens(0)}
	}
	if state.limit <= 0 {
		state.limit = a.effectiveMaxOutputTokens(0)
	}

	resp, err := a.callProvider(ctx, prompt, contractName, outputSchema, strictSchema, state.limit)
	if err == nil {
		return resp, nil
	}

	// 若厂商以 400/422 拒绝过大的 max_tokens（超出该模型上限），自动回退降档至 8192 重试一次。
	if resp.MaxTokensRejected && !state.downgraded && !state.escalated && state.limit > maxTokensFallbackCap {
		previous := state.limit
		state.limit = maxTokensFallbackCap
		state.downgraded = true
		logger.DiagnosticWarn("LLM max_tokens rejected by provider; downgrading and retrying",
			"agent", a.Name(),
			"provider", a.cfg.Provider,
			"model", a.effectiveModel(),
			"rejected_max_tokens", previous,
			"fallback_max_tokens", state.limit,
		)
		return a.callProvider(ctx, prompt, contractName, outputSchema, strictSchema, state.limit)
	}

	// 若遇到 stop_reason=max_tokens / finish_reason=length / MAX_TOKENS 截断，允许带更宽输出上限（默认 32768）重试一次。
	if resp.Truncated && !state.escalated && !state.downgraded {
		escalated := escalatedMaxTokens(state.limit)
		if escalated > state.limit {
			previous := state.limit
			state.limit = escalated
			state.escalated = true
			logger.DiagnosticWarn("LLM response truncated due to max_tokens; escalating and retrying once",
				"agent", a.Name(),
				"provider", a.cfg.Provider,
				"model", a.effectiveModel(),
				"previous_max_tokens", previous,
				"escalated_max_tokens", escalated,
			)
			retryResp, retryErr := a.callProvider(ctx, prompt, contractName, outputSchema, strictSchema, escalated)
			if retryErr == nil {
				return retryResp, nil
			}
			if retryResp.MaxTokensRejected {
				return resp, fmt.Errorf("%w (escalation to max_tokens=%d rejected: %v)", err, escalated, retryErr)
			}
			return retryResp, retryErr
		}
	}

	return resp, err
}

func (a *Agent) callProvider(ctx context.Context, prompt, contractName, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	release, err := a.effectiveLimiter().acquire(ctx, a.effectiveParallelism(ctx))
	if err != nil {
		return providerResponse{}, err
	}
	defer release()

	reqCtx, retryAfterHolder := withRetryAfterRecorder(ctx)
	var resp providerResponse
	switch config.NormalizeLLMProvider(a.cfg.Provider) {
	case config.ProviderOpenAI:
		resp, err = a.callOpenAI(reqCtx, prompt, contractName, outputSchema, strictSchema, maxOutputTokens)
	case config.ProviderAnthropic:
		resp, err = a.callAnthropic(reqCtx, prompt, outputSchema, strictSchema, maxOutputTokens)
	case config.ProviderGemini:
		resp, err = a.callGemini(reqCtx, prompt, outputSchema, strictSchema, maxOutputTokens)
	default:
		return providerResponse{}, fmt.Errorf("%s", i18n.GetWithParams("AgentProviderUnsupported", map[string]interface{}{"Provider": a.cfg.Provider}))
	}
	if recorded := retryAfterHolder.get(); recorded > resp.RetryAfter {
		resp.RetryAfter = recorded
	}
	return resp, err
}

func (a *Agent) effectiveLimiter() *llmLimiter {
	if a != nil && a.limiter != nil {
		return a.limiter
	}
	return defaultGlobalLimiter
}

func (a *Agent) effectiveParallelism(ctx context.Context) int {
	limit := a.cfg.EffectiveParallelism()
	if budgetLimit := agent.CallBudgetLimit(ctx); budgetLimit > 0 && budgetLimit < limit {
		limit = budgetLimit
	}
	return limit
}

func (a *Agent) effectiveMaxOutputTokens(override int64) int64 {
	if override > 0 {
		return override
	}
	return int64(a.cfg.EffectiveMaxTokens())
}

func (a *Agent) effectiveModel() string {
	if m := strings.TrimSpace(a.cfg.Model); m != "" {
		return m
	}
	return config.DefaultModelForProvider(a.cfg.Provider)
}

func (a *Agent) effectiveHTTPClient() *http.Client {
	return wrapHTTPClientWithRetryAfter(a.httpClient)
}

func (a *Agent) redactError(err error) error {
	if err == nil || strings.TrimSpace(a.cfg.APIKey) == "" {
		return err
	}
	msg := err.Error()
	if !strings.Contains(msg, a.cfg.APIKey) {
		return err
	}
	return errors.New(strings.ReplaceAll(msg, a.cfg.APIKey, config.MaskAPIKey(a.cfg.APIKey)))
}

func archiveDiagnosticPath(archive agent.AgentOutputArchive) string {
	if archive.ManifestPath != "" {
		return archive.ManifestPath
	}
	if archive.RawPath != "" {
		return archive.RawPath
	}
	return archive.SchemaPath
}

func isRetryableHTTPStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, // 408
		http.StatusTooManyRequests,     // 429
		http.StatusInternalServerError, // 500
		http.StatusBadGateway,          // 502
		http.StatusServiceUnavailable,  // 503
		http.StatusGatewayTimeout,      // 504
		529:                            // Anthropic overloaded
		return true
	default:
		return false
	}
}

func isRetryableCallError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if agent.IsRetryableInvocationError(err) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	return agent.IsRetryableOutputError(err.Error(), "")
}

const structuredOutputSchemaMarker = "\n\n[STRICT JSON OUTPUT CONTRACT]\n"

// structuredPromptWithSchema 在带 JSON Schema 的结构化调用中，将完整严格 JSON Schema 契约指令内嵌到提示词中。
// 这样既保留厂商原生 output_config / response_format / ResponseJsonSchema 约束，也能确保遇到静默忽略这些参数
// 且不返回 400/422 的第三方代理（如 GLM/DeepSeek/OneAPI/LiteLLM）时，模型首轮即可见到完整 Schema 并输出合规 JSON。
// 函数对已包含契约标记的提示词幂等，避免 400/422 降级重试时重复拼接。
func structuredPromptWithSchema(prompt, outputSchema, strictSchema string) string {
	schema := strings.TrimSpace(strictSchema)
	if schema == "" {
		schema = strings.TrimSpace(outputSchema)
	}
	if schema == "" {
		return prompt
	}
	if strings.Contains(prompt, structuredOutputSchemaMarker) {
		return prompt
	}
	return prompt +
		structuredOutputSchemaMarker +
		"Respond ONLY with a single valid JSON object conforming strictly to the JSON Schema below.\n" +
		"- Include every required property at every nesting level.\n" +
		"- Do NOT add any properties not declared in the schema (additionalProperties is false).\n" +
		"- Match exact enum values, array bounds, and field types.\n" +
		"- Output raw JSON only: no Markdown code fences (```json), no comments, no leading or trailing prose.\n" +
		"JSON Schema:\n" +
		schema
}

func extractJSONPayload(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("empty LLM response")
	}
	if json.Valid([]byte(trimmed)) {
		return trimmed, nil
	}
	if unfenced, ok := stripMarkdownCodeFence(trimmed); ok {
		return unfenced, nil
	}
	candidates := jsonx.Candidates(trimmed)
	if len(candidates) == 0 {
		return "", jsonx.ErrNoJSONCandidate
	}
	return strings.TrimSpace(candidates[0]), nil
}

// stripMarkdownCodeFence 剥离模型可能包裹在外的 ```json ... ``` 或 ``` ... ``` 代码围栏，
// 从后向前寻找合法闭合围栏，避免 JSON 字符串字段内嵌 ```go 等代码块时被提前截断。
func stripMarkdownCodeFence(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.Contains(trimmed, "```") {
		return "", false
	}
	if strings.HasPrefix(trimmed, "```") {
		if inner, ok := extractFromFenceStart(trimmed); ok {
			return inner, true
		}
	}
	for _, offset := range fenceStartOffsets(trimmed) {
		if inner, ok := extractFromFenceStart(trimmed[offset:]); ok {
			return inner, true
		}
	}
	return "", false
}

func extractFromFenceStart(s string) (string, bool) {
	if !strings.HasPrefix(s, "```") {
		return "", false
	}
	newline := strings.IndexByte(s, '\n')
	if newline < 0 {
		return "", false
	}
	lang := strings.TrimSpace(s[3:newline])
	if strings.ContainsAny(lang, " \t{}") {
		return "", false
	}
	if lang != "" && !strings.EqualFold(lang, "json") && !strings.EqualFold(lang, "jsonc") {
		return "", false
	}
	rest := s[newline+1:]
	searchEnd := len(rest)
	for {
		idx := strings.LastIndex(rest[:searchEnd], "```")
		if idx < 0 {
			return "", false
		}
		candidate := strings.TrimSpace(rest[:idx])
		if candidate != "" && json.Valid([]byte(candidate)) {
			return candidate, true
		}
		searchEnd = idx
	}
}

func fenceStartOffsets(s string) []int {
	var offsets []int
	pos := 0
	for pos < len(s) {
		lineEnd := strings.IndexByte(s[pos:], '\n')
		var line string
		if lineEnd < 0 {
			line = s[pos:]
		} else {
			line = s[pos : pos+lineEnd]
		}
		trimmedLine := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmedLine, "```") {
			offsets = append(offsets, pos+(len(line)-len(trimmedLine)))
		}
		if lineEnd < 0 {
			break
		}
		pos += lineEnd + 1
	}
	return offsets
}

func unmarshalSchemaMap(schemaJSON string) (map[string]any, error) {
	if strings.TrimSpace(schemaJSON) == "" {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(schemaJSON), &m); err != nil {
		return nil, fmt.Errorf("parse output JSON schema: %w", err)
	}
	return m, nil
}
