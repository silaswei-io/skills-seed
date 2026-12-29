package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/shared"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

func (a *Agent) newOpenAIClient() openai.Client {
	apiKey := strings.TrimSpace(a.cfg.APIKey)
	if apiKey == "" && config.IsLoopbackBaseURL(a.cfg.BaseURL) {
		// 本地回环兼容网关（如 Ollama）不需要真实密钥，提供占位值满足 SDK 非空请求头要求。
		apiKey = "local"
	}
	opts := []option.RequestOption{
		option.WithAPIKey(apiKey),
		option.WithHTTPClient(a.effectiveHTTPClient()),
		option.WithMaxRetries(0),
	}
	if baseURL := normalizeOpenAIBaseURL(a.cfg.BaseURL); baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	return openai.NewClient(opts...)
}

func normalizeOpenAIBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if !strings.HasSuffix(trimmed, "/") {
		return trimmed + "/"
	}
	return trimmed
}

func (a *Agent) callOpenAI(ctx context.Context, prompt, contractName, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	client := a.newOpenAIClient()
	model := shared.ChatModel(a.effectiveModel())

	effectivePrompt := structuredPromptWithSchema(prompt, outputSchema, strictSchema)

	params := openai.ChatCompletionNewParams{
		Model:               model,
		Messages:            []openai.ChatCompletionMessageParamUnion{openai.UserMessage(effectivePrompt)},
		MaxCompletionTokens: openai.Int(a.effectiveMaxOutputTokens(maxOutputTokens)),
	}
	if effort, ok := openAIReasoningEffort(a.cfg.EffectiveReasoningEffort(), a.effectiveModel()); ok {
		params.ReasoningEffort = effort
	}

	schemaStr := strictSchema
	if strings.TrimSpace(schemaStr) == "" {
		schemaStr = outputSchema
	}
	hasSchema := strings.TrimSpace(schemaStr) != ""
	if hasSchema {
		schemaMap, err := unmarshalSchemaMap(schemaStr)
		if err != nil {
			return providerResponse{}, err
		}
		sanitizeOpenAIStrictSchema(schemaMap)
		schemaName := sanitizeSchemaName(contractName)
		params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &shared.ResponseFormatJSONSchemaParam{
				JSONSchema: shared.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   schemaName,
					Strict: openai.Bool(true),
					Schema: schemaMap,
				},
			},
		}
	}

	schemaStage := 0
	if hasSchema {
		schemaStage = 2 // 2=json_schema, 1=json_object, 0=none
	}
	hasReasoning := params.ReasoningEffort != ""
	triedMinimalFallback := false

	completion, err := client.Chat.Completions.New(ctx, params)
	for err != nil {
		if hasReasoning && isOpenAIReasoningEffortUnsupported(err) {
			if params.ReasoningEffort == shared.ReasoningEffortNone && !triedMinimalFallback && isOpenAIReasoningValueUnsupported(err) {
				params.ReasoningEffort = shared.ReasoningEffortMinimal
				triedMinimalFallback = true
			} else {
				params.ReasoningEffort = ""
				hasReasoning = false
			}
			completion, err = client.Chat.Completions.New(ctx, params)
			continue
		}
		if schemaStage > 0 && isOpenAISchemaFormatUnsupported(err) {
			// 部分 OpenAI 兼容网关（如 DeepSeek、旧版代理或自托管网关）不支持 json_schema/strict，
			// 自动降级为 json_object 并继续复用已内嵌完整严格 Schema 的提示词与客户端严格校验。
			if schemaStage == 2 {
				jsonObj := shared.NewResponseFormatJSONObjectParam()
				params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
					OfJSONObject: &jsonObj,
				}
				schemaStage = 1
			} else {
				params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{}
				schemaStage = 0
			}
			completion, err = client.Chat.Completions.New(ctx, params)
			continue
		}
		if isOpenAIGenericParamUnsupported(err) {
			if hasReasoning {
				params.ReasoningEffort = ""
				hasReasoning = false
				completion, err = client.Chat.Completions.New(ctx, params)
				continue
			}
			if schemaStage > 0 {
				if schemaStage == 2 {
					jsonObj := shared.NewResponseFormatJSONObjectParam()
					params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
						OfJSONObject: &jsonObj,
					}
					schemaStage = 1
				} else {
					params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{}
					schemaStage = 0
				}
				completion, err = client.Chat.Completions.New(ctx, params)
				continue
			}
		}
		break
	}
	if err != nil {
		return openAIErrorResponse(err)
	}
	if completion == nil || len(completion.Choices) == 0 {
		return providerResponse{}, errors.New("openai response contained no choices")
	}
	choice := completion.Choices[0]
	if refusal := strings.TrimSpace(choice.Message.Refusal); refusal != "" {
		return providerResponse{}, fmt.Errorf("openai model refused request: %s", refusal)
	}
	if err := checkOpenAIFinishReason(choice.FinishReason); err != nil {
		return providerResponse{
			Status:    http.StatusOK,
			Truncated: strings.EqualFold(strings.TrimSpace(choice.FinishReason), "length"),
		}, err
	}
	content := strings.TrimSpace(choice.Message.Content)
	if content == "" {
		return providerResponse{}, errors.New("openai response contained empty content")
	}
	return providerResponse{
		Content: content,
		Usage: TokenUsage{
			InputTokens:  completion.Usage.PromptTokens,
			OutputTokens: completion.Usage.CompletionTokens,
			TotalTokens:  completion.Usage.TotalTokens,
		},
		Status: http.StatusOK,
	}, nil
}

func checkOpenAIFinishReason(finishReason string) error {
	switch strings.ToLower(strings.TrimSpace(finishReason)) {
	case "length":
		return errors.New("openai response truncated due to max tokens (finish_reason=length)")
	case "content_filter":
		return errors.New("openai response blocked by content filter (finish_reason=content_filter)")
	default:
		return nil
	}
}

// sanitizeOpenAIStrictSchema 移除 OpenAI strict JSON Schema 不支持的数组/元数据约束关键字，
// 这些动态约束仍由客户端 CompileContractValidator 在响应校验阶段严格执行。
func sanitizeOpenAIStrictSchema(node map[string]any) {
	if node == nil {
		return
	}
	for _, unsupported := range []string{
		"$schema",
		"uniqueItems",
		"minItems",
		"maxItems",
		"prefixItems",
		"contains",
		"minContains",
		"maxContains",
		"minProperties",
		"maxProperties",
		"minLength",
		"maxLength",
		"pattern",
		"format",
		"minimum",
		"maximum",
		"exclusiveMinimum",
		"exclusiveMaximum",
		"multipleOf",
		"default",
		"examples",
	} {
		delete(node, unsupported)
	}

	if props, ok := node["properties"].(map[string]any); ok {
		for _, v := range props {
			if child, ok := v.(map[string]any); ok {
				sanitizeOpenAIStrictSchema(child)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		sanitizeOpenAIStrictSchema(items)
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if list, ok := node[key].([]any); ok {
			for _, elem := range list {
				if child, ok := elem.(map[string]any); ok {
					sanitizeOpenAIStrictSchema(child)
				}
			}
		}
	}
	if defs, ok := node["$defs"].(map[string]any); ok {
		for _, v := range defs {
			if child, ok := v.(map[string]any); ok {
				sanitizeOpenAIStrictSchema(child)
			}
		}
	}
}

func openAIErrorResponse(err error) (providerResponse, error) {
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		raw := apiErr.RawJSON()
		msg := cleanAPIErrorMessage(apiErr.Message, err.Error())
		rateLimited := isRateLimitStatusOrMessage(apiErr.StatusCode, raw, msg)
		return providerResponse{
			Status:            apiErr.StatusCode,
			Retryable:         rateLimited || isRetryableHTTPStatus(apiErr.StatusCode),
			RateLimited:       rateLimited,
			RetryAfter:        retryAfterFromResponse(apiErr.Response, 0),
			MaxTokensRejected: isMaxTokensRejectedError(apiErr.StatusCode, raw, msg),
		}, fmt.Errorf("openai API error (HTTP %d): %s", apiErr.StatusCode, msg)
	}
	rateLimited := isRateLimitStatusOrMessage(0, "", err.Error())
	return providerResponse{
		Retryable:   rateLimited || isRetryableCallError(err),
		RateLimited: rateLimited,
	}, err
}

func openAIReasoningEffort(effort, model string) (shared.ReasoningEffort, bool) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "auto":
		return "", false
	case "low":
		return shared.ReasoningEffortLow, true
	case "medium":
		return shared.ReasoningEffortMedium, true
	case "high":
		return shared.ReasoningEffortHigh, true
	case "", "off":
		return openAIOffReasoningEffortForModel(model)
	default:
		return openAIOffReasoningEffortForModel(model)
	}
}

// openAIOffReasoningEffortForModel 在 reasoning_effort="off" 时仅为已知推理模型发送最低推理档位，
// 避免对 gpt-4o-mini / deepseek-chat 等标准非推理模型产生无意义的 400 往返。
func openAIOffReasoningEffortForModel(model string) (shared.ReasoningEffort, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if idx := strings.LastIndex(m, "/"); idx >= 0 && idx+1 < len(m) {
		m = m[idx+1:]
	}
	switch {
	case m == "o1" || strings.HasPrefix(m, "o1-") ||
		m == "o3" || strings.HasPrefix(m, "o3-") ||
		m == "o4" || strings.HasPrefix(m, "o4-"):
		return shared.ReasoningEffortLow, true
	case strings.HasPrefix(m, "gpt-5."):
		return shared.ReasoningEffortNone, true
	case m == "gpt-5" || strings.HasPrefix(m, "gpt-5-"):
		return shared.ReasoningEffortMinimal, true
	case strings.Contains(m, "reasoner") ||
		strings.Contains(m, "thinking") ||
		strings.HasPrefix(m, "qwq") ||
		strings.HasPrefix(m, "qwen3") ||
		strings.Contains(m, "-r1") ||
		m == "r1":
		return shared.ReasoningEffortNone, true
	default:
		return "", false
	}
}

func openAI4xxErrorLower(err error) (string, bool) {
	var apiErr *openai.Error
	if !errors.As(err, &apiErr) {
		return "", false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return "", false
	}
	if isMaxTokensRejectedError(apiErr.StatusCode, apiErr.RawJSON(), apiErr.Message+" "+apiErr.Error()) {
		return "", false
	}
	return strings.ToLower(apiErr.Message + " " + apiErr.RawJSON() + " " + apiErr.Error()), true
}

func isOpenAIReasoningEffortUnsupported(err error) bool {
	lower, ok := openAI4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{"reasoning_effort", "reasoning effort", "reasoning"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isOpenAIReasoningValueUnsupported(err error) bool {
	lower, ok := openAI4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{"unsupported value", "supported values", "invalid value", "must be one of", "expected one of"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isOpenAISchemaFormatUnsupported(err error) bool {
	lower, ok := openAI4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"response_format",
		"json_schema",
		"structured output",
		"strict",
		"invalid schema",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isOpenAIGenericParamUnsupported(err error) bool {
	lower, ok := openAI4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"unsupported",
		"not supported",
		"unrecognized",
		"unknown field",
		"extra inputs are not permitted",
		"unexpected field",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func sanitizeSchemaName(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "structured_output"
	}
	var b strings.Builder
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
		if b.Len() >= 64 {
			break
		}
	}
	if b.Len() == 0 {
		return "structured_output"
	}
	return b.String()
}

func cleanAPIErrorMessage(msg, fallback string) string {
	trimmed := strings.TrimSpace(msg)
	if trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(fallback)
}
