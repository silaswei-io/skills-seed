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

	params := openai.ChatCompletionNewParams{
		Model:    model,
		Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage(prompt)},
	}
	if maxOutputTokens > 0 {
		params.MaxCompletionTokens = openai.Int(maxOutputTokens)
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

	completion, err := client.Chat.Completions.New(ctx, params)
	if err != nil && hasSchema && isOpenAISchemaFormatUnsupported(err) {
		// 部分 OpenAI 兼容网关（如 DeepSeek、旧版代理或自托管网关）不支持 json_schema/strict，
		// 自动降级为 json_object 并辅以提示词内契约与客户端严格校验。
		fallbackPrompt := appendJSONSchemaHint(prompt, outputSchema)
		params.Messages = []openai.ChatCompletionMessageParamUnion{openai.UserMessage(fallbackPrompt)}
		jsonObj := shared.NewResponseFormatJSONObjectParam()
		params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONObject: &jsonObj,
		}
		completion, err = client.Chat.Completions.New(ctx, params)
		if err != nil && isOpenAISchemaFormatUnsupported(err) {
			params.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{}
			completion, err = client.Chat.Completions.New(ctx, params)
		}
	}
	if err != nil {
		return openAIErrorResponse(err)
	}
	if completion == nil || len(completion.Choices) == 0 {
		return providerResponse{}, errors.New("openai response contained no choices")
	}
	content := strings.TrimSpace(completion.Choices[0].Message.Content)
	if content == "" && strings.TrimSpace(completion.Choices[0].Message.Refusal) != "" {
		return providerResponse{}, fmt.Errorf("openai model refused request: %s", completion.Choices[0].Message.Refusal)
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

func openAIErrorResponse(err error) (providerResponse, error) {
	var apiErr *openai.Error
	if errors.As(err, &apiErr) {
		return providerResponse{
			Status:    apiErr.StatusCode,
			Retryable: isRetryableHTTPStatus(apiErr.StatusCode),
		}, fmt.Errorf("openai API error (HTTP %d): %s", apiErr.StatusCode, cleanAPIErrorMessage(apiErr.Message, err.Error()))
	}
	return providerResponse{Retryable: isRetryableCallError(err)}, err
}

func isOpenAISchemaFormatUnsupported(err error) bool {
	var apiErr *openai.Error
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	lower := strings.ToLower(apiErr.Message + " " + apiErr.RawJSON() + " " + apiErr.Error())
	for _, marker := range []string{
		"response_format",
		"json_schema",
		"structured output",
		"strict",
		"unsupported",
		"not supported",
		"invalid schema",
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

func appendJSONSchemaHint(prompt, schema string) string {
	if strings.TrimSpace(schema) == "" {
		return prompt
	}
	return prompt + "\n\nRespond ONLY with a single valid JSON object conforming strictly to this JSON Schema (no Markdown fences, no extra prose):\n" + schema
}

func cleanAPIErrorMessage(msg, fallback string) string {
	trimmed := strings.TrimSpace(msg)
	if trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(fallback)
}
