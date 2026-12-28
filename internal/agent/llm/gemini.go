package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/genai"
)

func (a *Agent) newGeminiClient(ctx context.Context) (*genai.Client, error) {
	httpOpts := genai.HTTPOptions{
		RetryOptions: &genai.HTTPRetryOptions{
			Attempts: genai.Ptr(int32(1)),
		},
	}
	if baseURL := strings.TrimSpace(a.cfg.BaseURL); baseURL != "" {
		httpOpts.BaseURL = baseURL
	}
	return genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:      strings.TrimSpace(a.cfg.APIKey),
		Backend:     genai.BackendGeminiAPI,
		HTTPClient:  a.effectiveHTTPClient(),
		HTTPOptions: httpOpts,
	})
}

func (a *Agent) callGemini(ctx context.Context, prompt, outputSchema, strictSchema string, maxOutputTokens int64) (providerResponse, error) {
	client, err := a.newGeminiClient(ctx)
	if err != nil {
		return providerResponse{}, fmt.Errorf("create gemini client: %w", err)
	}

	effectivePrompt := structuredPromptWithSchema(prompt, outputSchema, strictSchema)

	cfg := &genai.GenerateContentConfig{
		MaxOutputTokens: int32(a.effectiveMaxOutputTokens(maxOutputTokens)),
	}
	nativeSchema := strings.TrimSpace(outputSchema)
	if nativeSchema == "" {
		nativeSchema = strings.TrimSpace(strictSchema)
	}
	if nativeSchema != "" {
		schemaMap, err := unmarshalSchemaMap(nativeSchema)
		if err != nil {
			return providerResponse{}, err
		}
		sanitizeGeminiSchema(schemaMap)
		cfg.ResponseMIMEType = "application/json"
		cfg.ResponseJsonSchema = schemaMap
	}

	resp, err := client.Models.GenerateContent(ctx, a.effectiveModel(), genai.Text(effectivePrompt), cfg)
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

	content := strings.TrimSpace(resp.Text())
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
