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
	Content   string
	Usage     TokenUsage
	Status    int
	Retryable bool
}

// Agent 是基于官方第三方 Go SDK 的多厂商 LLM 实现（OpenAI/兼容网关、Anthropic、Gemini）。
type Agent struct {
	cfg          config.ResolvedLLMConfig
	timeout      time.Duration
	promptLoader promptloader.Renderer
	httpClient   *http.Client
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
	outcome, err := agent.RunRetryingCall(ctx, agent.RetryingCallOptions[singleCallResult]{
		AgentName: a.Name(),
		Operation: in.Operation,
		Policy:    a.cfg.Retry,
		Call: func(attempt int) (singleCallResult, string, time.Duration, bool, error) {
			res, duration, retryable, callErr := a.doCall(ctx, in.Operation, repair.Prompt(), in.OutputContract, outputSchema, strictSchema, outputValidator, attempt, in.Runtime)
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
	})
	if err != nil {
		return agent.StructuredResult{}, err
	}
	return agent.StructuredResult{Output: outcome.output}, nil
}

type singleCallResult struct {
	output  string
	usage   TokenUsage
	archive agent.AgentOutputArchive
}

func (a *Agent) doCall(
	ctx context.Context,
	operation, prompt, contractName, outputSchema, strictSchema string,
	validator *parser.ContractValidator,
	attempt int,
	task agent.RuntimeTask,
) (singleCallResult, time.Duration, bool, error) {
	logger.Diagnostic(i18n.Get("LoggerDiagnosticAgentCallStart"),
		"agent", a.Name(),
		"provider", a.cfg.Provider,
		"model", a.effectiveModel(),
		"operation", operation,
		"timeout", a.timeout,
		"prompt_length", len(prompt),
		"attempt", attempt,
	)

	startTime := time.Now()
	resp, err := a.callProvider(ctx, prompt, contractName, outputSchema, strictSchema, 0)
	duration := time.Since(startTime)

	if err != nil {
		normErr := agent.NormalizeInvocationError(err, ctx.Err(), duration.Round(time.Second))
		sanitizedErr := a.redactError(normErr)
		retryable := resp.Retryable || isRetryableCallError(normErr)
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
			return singleCallResult{output: sanitizedErr.Error(), archive: archive}, duration, true, fmt.Errorf("%s: %w", i18n.Get("AgentLLMRetryable"), agent.NewInvocationDiagnosticError(a.Name(), operation, attempt, sanitizedErr, resp.Content, sanitizedErr.Error(), archive))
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

func (a *Agent) callProvider(ctx context.Context, prompt, contractName, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	switch config.NormalizeLLMProvider(a.cfg.Provider) {
	case config.ProviderOpenAI:
		return a.callOpenAI(ctx, prompt, contractName, outputSchema, strictSchema, maxOutputTokens)
	case config.ProviderAnthropic:
		return a.callAnthropic(ctx, prompt, outputSchema, strictSchema, maxOutputTokens)
	case config.ProviderGemini:
		return a.callGemini(ctx, prompt, outputSchema, maxOutputTokens)
	default:
		return providerResponse{}, fmt.Errorf("%s", i18n.GetWithParams("AgentProviderUnsupported", map[string]interface{}{"Provider": a.cfg.Provider}))
	}
}

func (a *Agent) effectiveModel() string {
	if m := strings.TrimSpace(a.cfg.Model); m != "" {
		return m
	}
	return config.DefaultModelForProvider(a.cfg.Provider)
}

func (a *Agent) effectiveHTTPClient() *http.Client {
	if a.httpClient != nil {
		return a.httpClient
	}
	return http.DefaultClient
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

func extractJSONPayload(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("empty LLM response")
	}
	if json.Valid([]byte(trimmed)) {
		return trimmed, nil
	}
	candidates := jsonx.Candidates(trimmed)
	if len(candidates) == 0 {
		return "", jsonx.ErrNoJSONCandidate
	}
	return strings.TrimSpace(candidates[0]), nil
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
