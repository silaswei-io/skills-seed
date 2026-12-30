package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"google.golang.org/genai"
)

const defaultGeminiProductionBaseURL = "https://generativelanguage.googleapis.com/"

func (a *Agent) newGeminiClient(ctx context.Context) (*genai.Client, error) {
	httpOpts := genai.HTTPOptions{
		RetryOptions: &genai.HTTPRetryOptions{
			Attempts: genai.Ptr(int32(1)),
		},
	}
	if baseURL, apiVersion := normalizeGeminiBaseURL(a.cfg.BaseURL); baseURL != "" {
		httpOpts.BaseURL = baseURL
		if apiVersion != "" {
			httpOpts.APIVersion = apiVersion
		}
	} else {
		// BaseURL 为空时显式指定官方生产端点，防止 genai SDK 隐式读取 GOOGLE_GEMINI_BASE_URL 绕过跨主机保护。
		httpOpts.BaseURL = defaultGeminiProductionBaseURL
	}
	return genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:      strings.TrimSpace(a.cfg.APIKey),
		Backend:     genai.BackendGeminiAPI,
		HTTPClient:  a.effectiveHTTPClient(),
		HTTPOptions: httpOpts,
	})
}

// normalizeGeminiBaseURL 使用 url.Parse 规范化 Gemini 自定义端点，
// 提取末尾的 /v1 或 /v1beta 写入 APIVersion 并从 BaseURL 路径剥离，避免出现 /v1beta/v1/models 404。
func normalizeGeminiBaseURL(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return trimmed, ""
	}
	p := strings.TrimRight(u.Path, "/")
	var apiVersion string
	switch {
	case p == "/v1beta":
		apiVersion = "v1beta"
		p = ""
	case strings.HasSuffix(p, "/v1beta"):
		apiVersion = "v1beta"
		p = strings.TrimSuffix(p, "/v1beta")
	case p == "/v1":
		apiVersion = "v1"
		p = ""
	case strings.HasSuffix(p, "/v1"):
		apiVersion = "v1"
		p = strings.TrimSuffix(p, "/v1")
	}
	if p == "" {
		u.Path = "/"
	} else {
		u.Path = p + "/"
	}
	return u.String(), apiVersion
}

func (a *Agent) callGemini(ctx context.Context, prompt, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	client, err := a.newGeminiClient(ctx)
	if err != nil {
		return providerResponse{}, fmt.Errorf("create gemini client: %w", err)
	}

	effectivePrompt := structuredPromptWithSchema(prompt, outputSchema, strictSchema)

	effectiveMaxTokens := a.effectiveMaxOutputTokens(maxOutputTokens)
	cfg := &genai.GenerateContentConfig{
		MaxOutputTokens: int32(effectiveMaxTokens),
	}
	if !a.caps.isGeminiThinkingDisabled() {
		cfg.ThinkingConfig = geminiThinkingConfig(a.effectiveReasoningEffort(ctx), effectiveMaxTokens)
	}
	nativeSchema := strings.TrimSpace(outputSchema)
	if nativeSchema == "" {
		nativeSchema = strings.TrimSpace(strictSchema)
	}
	if nativeSchema != "" && !a.caps.isGeminiMIMETypeDisabled() {
		cfg.ResponseMIMEType = "application/json"
		if !a.caps.isGeminiSchemaDisabled() {
			schemaMap, err := unmarshalSchemaMap(nativeSchema)
			if err != nil {
				return providerResponse{}, err
			}
			sanitizeGeminiSchema(schemaMap)
			cfg.ResponseJsonSchema = schemaMap
		}
	}

	hasThinking := cfg.ThinkingConfig != nil
	hasSchema := cfg.ResponseJsonSchema != nil
	hasMIMEType := cfg.ResponseMIMEType != ""

	resp, err := client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
	// 有界多步降级：按具体报错独立剥离 ThinkingConfig / ResponseJsonSchema / ResponseMIMEType，
	// 防止代理拒绝 responseJsonSchema 时被误判为 thinkingConfig 错误而陷入死循环。
	for step := 0; err != nil && step < 4; step++ {
		if hasThinking && isGeminiThinkingUnsupported(err) {
			cfg.ThinkingConfig = nil
			hasThinking = false
			a.caps.disableGeminiThinking()
			resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
			continue
		}
		if hasSchema && isGeminiSchemaUnsupported(err) {
			cfg.ResponseJsonSchema = nil
			hasSchema = false
			a.caps.disableGeminiSchema()
			resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
			continue
		}
		if hasMIMEType && isGeminiMIMETypeUnsupported(err) {
			cfg.ResponseMIMEType = ""
			hasMIMEType = false
			a.caps.disableGeminiMIMEType()
			if hasSchema {
				cfg.ResponseJsonSchema = nil
				hasSchema = false
				a.caps.disableGeminiSchema()
			}
			resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
			continue
		}
		if isGeminiGenericParamUnsupported(err) {
			if hasThinking {
				cfg.ThinkingConfig = nil
				hasThinking = false
				a.caps.disableGeminiThinking()
				resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
				continue
			}
			if hasSchema {
				cfg.ResponseJsonSchema = nil
				hasSchema = false
				a.caps.disableGeminiSchema()
				resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
				continue
			}
			if hasMIMEType {
				cfg.ResponseMIMEType = ""
				hasMIMEType = false
				a.caps.disableGeminiMIMEType()
				resp, err = client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
				continue
			}
		}
		break
	}
	if err != nil {
		return geminiErrorResponse(err)
	}
	if resp == nil {
		return providerResponse{}, errors.New("gemini response was empty")
	}
	if err := checkGeminiResponseStatus(resp); err != nil {
		return providerResponse{
			Status:    http.StatusOK,
			Truncated: isGeminiResponseTruncated(resp),
		}, err
	}

	content := extractGeminiText(resp)
	if content == "" {
		return providerResponse{}, errors.New("gemini response contained no text content")
	}

	var usage TokenUsage
	if resp.UsageMetadata != nil {
		usage.InputTokens = int64(resp.UsageMetadata.PromptTokenCount)
		usage.OutputTokens = int64(resp.UsageMetadata.CandidatesTokenCount)
		usage.TotalTokens = int64(resp.UsageMetadata.TotalTokenCount)
		if usage.TotalTokens == 0 {
			usage.TotalTokens = usage.InputTokens + usage.OutputTokens
		}
	}

	return providerResponse{
		Content: content,
		Usage:   usage,
		Status:  http.StatusOK,
	}, nil
}

func checkGeminiResponseStatus(resp *genai.GenerateContentResponse) error {
	if resp == nil {
		return nil
	}
	if resp.PromptFeedback != nil && resp.PromptFeedback.BlockReason != "" && resp.PromptFeedback.BlockReason != genai.BlockedReasonUnspecified {
		msg := strings.TrimSpace(resp.PromptFeedback.BlockReasonMessage)
		if msg != "" {
			return fmt.Errorf("gemini prompt blocked (block_reason=%s): %s", resp.PromptFeedback.BlockReason, msg)
		}
		return fmt.Errorf("gemini prompt blocked (block_reason=%s)", resp.PromptFeedback.BlockReason)
	}
	if len(resp.Candidates) == 0 || resp.Candidates[0] == nil {
		return nil
	}
	switch reason := resp.Candidates[0].FinishReason; reason {
	case genai.FinishReasonMaxTokens, genai.FinishReasonContinuation:
		return fmt.Errorf("gemini response truncated due to max tokens (finish_reason=%s)", reason)
	case genai.FinishReasonSafety,
		genai.FinishReasonRecitation,
		genai.FinishReasonBlocklist,
		genai.FinishReasonProhibitedContent,
		genai.FinishReasonSPII,
		genai.FinishReasonModelArmor,
		genai.FinishReasonImageSafety,
		genai.FinishReasonImageProhibitedContent,
		genai.FinishReasonImageRecitation:
		return fmt.Errorf("gemini response blocked (finish_reason=%s)", reason)
	default:
		return nil
	}
}

func isGeminiResponseTruncated(resp *genai.GenerateContentResponse) bool {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0] == nil {
		return false
	}
	switch resp.Candidates[0].FinishReason {
	case genai.FinishReasonMaxTokens, genai.FinishReasonContinuation:
		return true
	default:
		return false
	}
}

func geminiThinkingConfig(effort string, maxOutputTokens int64) *genai.ThinkingConfig {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "auto":
		return nil
	case "", "off":
		return &genai.ThinkingConfig{
			ThinkingBudget: genai.Ptr(int32(0)),
		}
	case "low":
		return geminiBudgetThinkingConfig(1024, maxOutputTokens)
	case "medium":
		return geminiBudgetThinkingConfig(4096, maxOutputTokens)
	case "high":
		return geminiBudgetThinkingConfig(8192, maxOutputTokens)
	default:
		return &genai.ThinkingConfig{
			ThinkingBudget: genai.Ptr(int32(0)),
		}
	}
}

// extractGeminiText 安全提取 Gemini 首个候选响应中的非 Thought 文本片段，
// 显式判空 Candidates[0] / Content / part，规避 genai SDK resp.Text() 在畸形代理响应下的 nil 指针 panic。
func extractGeminiText(resp *genai.GenerateContentResponse) string {
	if resp == nil || len(resp.Candidates) == 0 || resp.Candidates[0] == nil || resp.Candidates[0].Content == nil {
		return ""
	}
	var b strings.Builder
	for _, part := range resp.Candidates[0].Content.Parts {
		if part == nil || part.Thought || part.Text == "" {
			continue
		}
		b.WriteString(part.Text)
	}
	return strings.TrimSpace(b.String())
}

func geminiBudgetThinkingConfig(desiredBudget, maxOutputTokens int64) *genai.ThinkingConfig {
	// 当输出上限极小（<=128）时显式关闭 thinking（ThinkingBudget=0），
	// 不能返回 nil，否则 Gemini 会回落为默认动态思考并耗尽全部输出预算。
	if maxOutputTokens > 0 && maxOutputTokens <= 128 {
		return &genai.ThinkingConfig{
			ThinkingBudget: genai.Ptr(int32(0)),
		}
	}
	budget := desiredBudget
	if maxOutputTokens > 128 {
		maxAllowed := maxOutputTokens / 2
		if maxAllowed < 128 {
			maxAllowed = 128
		}
		if budget > maxAllowed {
			budget = maxAllowed
		}
	}
	return &genai.ThinkingConfig{
		ThinkingBudget: genai.Ptr(int32(budget)),
	}
}

func gemini4xxErrorLower(err error) (string, bool) {
	var (
		code   int
		status string
		msg    string
	)
	var apiErr genai.APIError
	var apiErrPtr *genai.APIError
	switch {
	case errors.As(err, &apiErr):
		code = apiErr.Code
		status = apiErr.Status
		msg = apiErr.Message
	case errors.As(err, &apiErrPtr) && apiErrPtr != nil:
		code = apiErrPtr.Code
		status = apiErrPtr.Status
		msg = apiErrPtr.Message
	default:
		return "", false
	}
	if code != http.StatusBadRequest && code != http.StatusUnprocessableEntity {
		return "", false
	}
	raw := status + " " + msg
	if isMaxTokensRejectedError(code, raw, err.Error()) {
		return "", false
	}
	return strings.ToLower(raw + " " + err.Error()), true
}

func isGeminiThinkingUnsupported(err error) bool {
	lower, ok := gemini4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"thinking",
		"thinkingbudget",
		"thinking_budget",
		"thinkingconfig",
		"thinking_config",
		"budget 0",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isGeminiSchemaUnsupported(err error) bool {
	lower, ok := gemini4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"responsejsonschema",
		"response_json_schema",
		"responseschema",
		"response_schema",
		"json_schema",
		"jsonschema",
		"structured output",
		"schema",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isGeminiMIMETypeUnsupported(err error) bool {
	lower, ok := gemini4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"responsemimetype",
		"response_mime_type",
		"mime_type",
		"mimetype",
		"application/json",
		"json mode",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func isGeminiGenericParamUnsupported(err error) bool {
	lower, ok := gemini4xxErrorLower(err)
	if !ok {
		return false
	}
	for _, marker := range []string{
		"unknown name",
		"not supported",
		"unsupported",
		"unknown field",
		"unrecognized",
		"unexpected field",
	} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func geminiErrorResponse(err error) (providerResponse, error) {
	var apiErr genai.APIError
	if errors.As(err, &apiErr) {
		msg := cleanAPIErrorMessage(apiErr.Message, err.Error())
		raw := apiErr.Status + " " + msg
		rateLimited := isRateLimitStatusOrMessage(apiErr.Code, raw, err.Error())
		return providerResponse{
			Status:            apiErr.Code,
			Retryable:         rateLimited || isRetryableHTTPStatus(apiErr.Code),
			RateLimited:       rateLimited,
			MaxTokensRejected: isMaxTokensRejectedError(apiErr.Code, raw, err.Error()),
		}, fmt.Errorf("gemini API error (HTTP %d %s): %s", apiErr.Code, apiErr.Status, msg)
	}
	var apiErrPtr *genai.APIError
	if errors.As(err, &apiErrPtr) && apiErrPtr != nil {
		msg := cleanAPIErrorMessage(apiErrPtr.Message, err.Error())
		raw := apiErrPtr.Status + " " + msg
		rateLimited := isRateLimitStatusOrMessage(apiErrPtr.Code, raw, err.Error())
		return providerResponse{
			Status:            apiErrPtr.Code,
			Retryable:         rateLimited || isRetryableHTTPStatus(apiErrPtr.Code),
			RateLimited:       rateLimited,
			MaxTokensRejected: isMaxTokensRejectedError(apiErrPtr.Code, raw, err.Error()),
		}, fmt.Errorf("gemini API error (HTTP %d %s): %s", apiErrPtr.Code, apiErrPtr.Status, msg)
	}
	rateLimited := isRateLimitStatusOrMessage(0, "", err.Error())
	return providerResponse{
		Retryable:   rateLimited || isRetryableCallError(err),
		RateLimited: rateLimited,
	}, err
}

func sanitizeGeminiSchema(node map[string]any) {
	if node == nil {
		return
	}
	delete(node, "$schema")
	delete(node, "uniqueItems")

	if props, ok := node["properties"].(map[string]any); ok {
		for _, v := range props {
			if child, ok := v.(map[string]any); ok {
				sanitizeGeminiSchema(child)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		sanitizeGeminiSchema(items)
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		if list, ok := node[key].([]any); ok {
			for _, elem := range list {
				if child, ok := elem.(map[string]any); ok {
					sanitizeGeminiSchema(child)
				}
			}
		}
	}
}
