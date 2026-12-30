package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

func (a *Agent) newAnthropicClient(ctx context.Context) anthropic.Client {
	opts := []option.RequestOption{
		// 禁止 SDK 自动读取 ANTHROPIC_AUTH_TOKEN / ANTHROPIC_BASE_URL / ANTHROPIC_CUSTOM_HEADERS，
		// 避免向第三方网关泄漏宿主环境凭据或劫持 auth set 探针。
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(strings.TrimSpace(a.cfg.APIKey)),
		option.WithHTTPClient(a.effectiveHTTPClient()),
		option.WithMaxRetries(0),
	}
	if reqTimeout := a.effectiveAnthropicRequestTimeout(ctx); reqTimeout > 0 {
		// 显式设置单次尝试超时：既避免 30 分钟整阶段预算绑定到单条连接，
		// 也满足 anthropic-sdk-go 在 max_tokens>=32768 时对显式 RequestTimeout 的要求。
		opts = append(opts, option.WithRequestTimeout(reqTimeout))
	}
	if baseURL := normalizeAnthropicBaseURL(a.cfg.BaseURL); baseURL != "" {
		if parsed, err := url.Parse(baseURL); err == nil && parsed != nil && parsed.RawQuery != "" {
			// anthropic-sdk-go 内部通过 base.Parse("v1/messages") 拼接路径时会丢弃 BaseURL 上的查询串，
			// 提取为显式 WithQueryAdd 保持原查询参数（如 ?tenant=a）完整传递。
			for key, vals := range parsed.Query() {
				for _, val := range vals {
					opts = append(opts, option.WithQueryAdd(key, val))
				}
			}
			parsed.RawQuery = ""
			opts = append(opts, option.WithBaseURL(parsed.String()))
		} else {
			opts = append(opts, option.WithBaseURL(baseURL))
		}
	} else {
		opts = append(opts, option.WithEnvironmentProduction())
	}
	return anthropic.NewClient(opts...)
}

func (a *Agent) effectiveAnthropicRequestTimeout(ctx context.Context) time.Duration {
	reqTimeout := a.perAttemptTimeoutCap()
	if a != nil && a.timeout > 0 && a.timeout < reqTimeout {
		reqTimeout = a.timeout
	}
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok {
			if remaining := time.Until(deadline); remaining > 0 && remaining < reqTimeout {
				reqTimeout = remaining
			}
		}
	}
	return reqTimeout
}

// normalizeAnthropicBaseURL 使用 url.Parse 规范化 Anthropic 自定义端点，
// 剥离单个末尾 /v1 段（因为 Anthropic SDK 内部固定拼接 v1/messages），同时保留查询参数与前置路径。
func normalizeAnthropicBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return trimmed
	}
	p := strings.TrimRight(u.Path, "/")
	switch {
	case p == "/v1":
		u.Path = ""
	case strings.HasSuffix(p, "/v1"):
		u.Path = strings.TrimSuffix(p, "/v1")
	default:
		u.Path = p
	}
	return u.String()
}

func (a *Agent) callAnthropic(ctx context.Context, prompt, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	client := a.newAnthropicClient(ctx)
	maxTokens := a.effectiveMaxOutputTokens(maxOutputTokens)

	effectivePrompt := structuredPromptWithSchema(prompt, outputSchema, strictSchema)

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(a.effectiveModel()),
		MaxTokens: maxTokens,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(effectivePrompt)),
		},
	}

	schemaStr := strictSchema
	if strings.TrimSpace(schemaStr) == "" {
		schemaStr = outputSchema
	}
	hasSchema := strings.TrimSpace(schemaStr) != "" && !a.caps.isAnthropicOutputConfigDisabled()
	if hasSchema {
		schemaMap, err := unmarshalSchemaMap(schemaStr)
		if err != nil {
			return providerResponse{}, err
		}
		sanitizeAnthropicSchema(schemaMap)
		params.OutputConfig = anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{
				Schema: schemaMap,
			},
		}
	}

	hasThinking := false
	if !a.caps.isAnthropicThinkingDisabled() {
		if thinkingParam, ok := anthropicThinkingParam(a.effectiveReasoningEffort(ctx), maxTokens); ok {
			params.Thinking = thinkingParam
			hasThinking = true
		}
	}

	msg, err := client.Messages.New(ctx, params)
	for err != nil {
		if hasThinking && isAnthropicThinkingUnsupported(err) {
			// 兼容不支持 thinking 参数的 Anthropic 模型或代理：仅剥离 thinking 重试，保留 output_config。
			params.Thinking = anthropic.ThinkingConfigParamUnion{}
			hasThinking = false
			a.caps.disableAnthropicThinking()
			msg, err = client.Messages.New(ctx, params)
			continue
		}
		if hasSchema && isAnthropicOutputConfigUnsupported(err) {
			// 兼容旧版 Anthropic 代理或未开放 output_config 的模型：去掉 output_config，
			// 保留已内嵌完整严格 Schema 的提示词与客户端严格校验重新请求。
			params.OutputConfig = anthropic.OutputConfigParam{}
			hasSchema = false
			a.caps.disableAnthropicOutputConfig()
			msg, err = client.Messages.New(ctx, params)
			continue
		}
		if isAnthropicGenericParamUnsupported(err) {
			if hasThinking {
				params.Thinking = anthropic.ThinkingConfigParamUnion{}
				hasThinking = false
				a.caps.disableAnthropicThinking()
				msg, err = client.Messages.New(ctx, params)
				continue
			}
			if hasSchema {
				params.OutputConfig = anthropic.OutputConfigParam{}
				hasSchema = false
				a.caps.disableAnthropicOutputConfig()
				msg, err = client.Messages.New(ctx, params)
				continue
			}
		}
		break
	}
	if err != nil {
		return anthropicErrorResponse(err)
	}
	if msg == nil {
		return providerResponse{}, errors.New("anthropic response was empty")
	}
	if err := checkAnthropicStopReason(msg.StopReason); err != nil {
		return providerResponse{
			Status:    http.StatusOK,
			Truncated: msg.StopReason == anthropic.StopReasonMaxTokens,
		}, err
	}

	var textParts []string
	for _, block := range msg.Content {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			textParts = append(textParts, block.Text)
		}
	}
	content := strings.TrimSpace(strings.Join(textParts, "\n"))
	if content == "" {
		return providerResponse{}, errors.New("anthropic response contained no text blocks")
	}

	return providerResponse{
		Content: content,
		Usage: TokenUsage{
			InputTokens:  msg.Usage.InputTokens,
			OutputTokens: msg.Usage.OutputTokens,
			TotalTokens:  msg.Usage.InputTokens + msg.Usage.OutputTokens,
		},
		Status: http.StatusOK,
	}, nil
}

func checkAnthropicStopReason(reason anthropic.StopReason) error {
	switch reason {
	case anthropic.StopReasonMaxTokens:
		return errors.New("anthropic response truncated due to max tokens (stop_reason=max_tokens)")
	case anthropic.StopReasonModelContextWindowExceeded:
		return errors.New("anthropic response truncated due to context window limit (stop_reason=model_context_window_exceeded)")
	case anthropic.StopReasonRefusal:
		return errors.New("anthropic model refused request (stop_reason=refusal)")
	default:
		return nil
	}
}

func anthropicErrorResponse(err error) (providerResponse, error) {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		raw := apiErr.RawJSON()
		msg := cleanAPIErrorMessage(raw, err.Error())
		rateLimited := isRateLimitStatusOrMessage(apiErr.StatusCode, raw, msg)
		return providerResponse{
			Status:            apiErr.StatusCode,
			Retryable:         rateLimited || isRetryableHTTPStatus(apiErr.StatusCode),
			RateLimited:       rateLimited,
			RetryAfter:        retryAfterFromResponse(apiErr.Response, 0),
			MaxTokensRejected: isMaxTokensRejectedError(apiErr.StatusCode, raw, msg),
		}, fmt.Errorf("anthropic API error (HTTP %d): %s", apiErr.StatusCode, msg)
	}
	rateLimited := isRateLimitStatusOrMessage(0, "", err.Error())
	return providerResponse{
		Retryable:   rateLimited || isRetryableCallError(err),
		RateLimited: rateLimited,
	}, err
}

func anthropicThinkingParam(effort string, maxTokens int64) (anthropic.ThinkingConfigParamUnion, bool) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "auto":
		return anthropic.ThinkingConfigParamUnion{}, false
	case "", "off":
		disabled := anthropic.NewThinkingConfigDisabledParam()
		return anthropic.ThinkingConfigParamUnion{OfDisabled: &disabled}, true
	case "low":
		return anthropicEnabledThinkingParam(2048, maxTokens)
	case "medium":
		return anthropicEnabledThinkingParam(4096, maxTokens)
	case "high":
		return anthropicEnabledThinkingParam(8192, maxTokens)
	default:
		disabled := anthropic.NewThinkingConfigDisabledParam()
		return anthropic.ThinkingConfigParamUnion{OfDisabled: &disabled}, true
	}
}

func anthropicEnabledThinkingParam(desiredBudget, maxTokens int64) (anthropic.ThinkingConfigParamUnion, bool) {
	// Anthropic extended thinking 要求 1024 <= budget_tokens < max_tokens；
	// 当 max_tokens <= 1024（例如轻量探针）时不启用 thinking。
	if maxTokens <= 1024 {
		return anthropic.ThinkingConfigParamUnion{}, false
	}
	budget := desiredBudget
	maxAllowed := maxTokens / 2
	if maxAllowed < 1024 {
		maxAllowed = 1024
	}
	if budget > maxAllowed {
		budget = maxAllowed
	}
	if budget < 1024 {
		budget = 1024
	}
	return anthropic.ThinkingConfigParamOfEnabled(budget), true
}

func anthropic4xxErrorLower(err error) (string, bool) {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return "", false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return "", false
	}
	if isMaxTokensRejectedError(apiErr.StatusCode, apiErr.RawJSON(), apiErr.Error()) {
		return "", false
	}
	return strings.ToLower(apiErr.RawJSON() + " " + apiErr.Error()), true
}

func isAnthropicThinkingUnsupported(err error) bool {
	lower, ok := anthropic4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{"thinking", "budget_tokens", "reasoning"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isAnthropicOutputConfigUnsupported(err error) bool {
	lower, ok := anthropic4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{"output_config", "json_schema", "format", "structured output"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isAnthropicGenericParamUnsupported(err error) bool {
	lower, ok := anthropic4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"extra inputs are not permitted",
		"unsupported",
		"not supported",
		"unknown field",
		"unrecognized",
		"unexpected field",
		"invalid parameter",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// sanitizeAnthropicSchema 移除 Anthropic 服务端 structured outputs 不接受的数组计数/去重关键字，
// 这些动态约束仍由客户端 CompileContractValidator 在响应校验阶段严格执行。
func sanitizeAnthropicSchema(node map[string]any) {
	if node == nil {
		return
	}
	delete(node, "uniqueItems")
	delete(node, "minItems")
	delete(node, "maxItems")
	delete(node, "$schema")

	if props, ok := node["properties"].(map[string]any); ok {
		for _, v := range props {
			if child, ok := v.(map[string]any); ok {
				sanitizeAnthropicSchema(child)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		sanitizeAnthropicSchema(items)
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if list, ok := node[key].([]any); ok {
			for _, elem := range list {
				if child, ok := elem.(map[string]any); ok {
					sanitizeAnthropicSchema(child)
				}
			}
		}
	}
}
