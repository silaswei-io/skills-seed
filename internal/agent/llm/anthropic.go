package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

const defaultAnthropicMaxTokens int64 = 8192

func (a *Agent) newAnthropicClient() anthropic.Client {
	opts := []option.RequestOption{
		option.WithAPIKey(strings.TrimSpace(a.cfg.APIKey)),
		option.WithHTTPClient(a.effectiveHTTPClient()),
		option.WithMaxRetries(0),
	}
	if baseURL := strings.TrimSpace(a.cfg.BaseURL); baseURL != "" {
		opts = append(opts, option.WithBaseURL(baseURL))
	}
	return anthropic.NewClient(opts...)
}

func (a *Agent) callAnthropic(ctx context.Context, prompt, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	client := a.newAnthropicClient()
	maxTokens := maxOutputTokens
	if maxTokens <= 0 {
		maxTokens = defaultAnthropicMaxTokens
	}

	params := anthropic.MessageNewParams{
		Model:     anthropic.Model(a.effectiveModel()),
		MaxTokens: maxTokens,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(prompt)),
		},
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
		sanitizeAnthropicSchema(schemaMap)
		params.OutputConfig = anthropic.OutputConfigParam{
			Format: anthropic.JSONOutputFormatParam{
				Schema: schemaMap,
			},
		}
	}

	msg, err := client.Messages.New(ctx, params)
	if err != nil && hasSchema && isAnthropicOutputConfigUnsupported(err) {
		// 兼容旧版 Anthropic 代理或未开放 output_config 的模型：退回纯文本 JSON 约束 + 客户端严格 Schema 校验。
		params.OutputConfig = anthropic.OutputConfigParam{}
		params.Messages = []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(appendJSONSchemaHint(prompt, outputSchema))),
		}
		msg, err = client.Messages.New(ctx, params)
	}
	if err != nil {
		return anthropicErrorResponse(err)
	}
	if msg == nil {
		return providerResponse{}, errors.New("anthropic response was empty")
	}
	if err := checkAnthropicStopReason(msg.StopReason); err != nil {
		return providerResponse{}, err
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
		return providerResponse{
			Status:    apiErr.StatusCode,
			Retryable: isRetryableHTTPStatus(apiErr.StatusCode),
		}, fmt.Errorf("anthropic API error (HTTP %d): %s", apiErr.StatusCode, cleanAPIErrorMessage(apiErr.RawJSON(), err.Error()))
	}
	return providerResponse{Retryable: isRetryableCallError(err)}, err
}

func isAnthropicOutputConfigUnsupported(err error) bool {
	var apiErr *anthropic.Error
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(apiErr.RawJSON() + " " + apiErr.Error())
	for _, marker := range []string{"output_config", "json_schema", "format", "extra inputs are not permitted", "unsupported"} {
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
