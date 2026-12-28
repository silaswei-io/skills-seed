package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestAllNineAIContractsSanitizeForOpenAIStrictSchema(t *testing.T) {
	contracts := []struct {
		name string
		opts aicontract.StructuredOutputOptions
	}{
		{name: aicontract.ContractProjectProfile},
		{name: aicontract.ContractAuthorityExtraction, opts: aicontract.StructuredOutputOptions{AuthoritySectionIDs: []string{"sec-1", "sec-2"}}},
		{name: aicontract.ContractAnalyzeCurrentCodebaseBatch, opts: aicontract.StructuredOutputOptions{FocusIDs: []string{"focus-1", "focus-2"}}},
		{name: aicontract.ContractAnalyzeCurrentDeltaBatch, opts: aicontract.StructuredOutputOptions{FocusIDs: []string{"focus-1"}}},
		{name: aicontract.ContractNormalizePatterns},
		{name: aicontract.ContractWorkspaceProfile, opts: aicontract.StructuredOutputOptions{ProjectIDs: []string{"api", "web"}}},
		{name: aicontract.ContractWorkspaceSpec, opts: aicontract.StructuredOutputOptions{ProjectIDs: []string{"api", "web"}}},
		{name: aicontract.ContractOptimizeWorkflow},
		{name: aicontract.ContractOptimizeRule},
	}

	forbiddenKeys := []string{
		"$schema", "uniqueItems", "minItems", "maxItems", "prefixItems",
		"contains", "minContains", "maxContains", "minProperties", "maxProperties",
		"minLength", "maxLength", "pattern", "format", "minimum", "maximum",
		"exclusiveMinimum", "exclusiveMaximum", "multipleOf", "default", "examples",
	}

	var assertStrictNode func(t *testing.T, path string, node map[string]any)
	assertStrictNode = func(t *testing.T, path string, node map[string]any) {
		for _, bad := range forbiddenKeys {
			_, exists := node[bad]
			require.False(t, exists, "contract %s still has forbidden OpenAI strict keyword %q at %s", path, bad, path)
		}
		if props, ok := node["properties"].(map[string]any); ok {
			require.Equal(t, false, node["additionalProperties"], "object at %s must set additionalProperties=false", path)
			reqSlice, ok := node["required"].([]any)
			require.True(t, ok, "object at %s must declare required list", path)
			reqSet := make(map[string]bool, len(reqSlice))
			for _, item := range reqSlice {
				if s, ok := item.(string); ok {
					reqSet[s] = true
				}
			}
			for propName, propVal := range props {
				require.True(t, reqSet[propName], "property %s.%s must appear in required for OpenAI strict mode", path, propName)
				if child, ok := propVal.(map[string]any); ok {
					assertStrictNode(t, path+"."+propName, child)
				}
			}
		}
		if items, ok := node["items"].(map[string]any); ok {
			assertStrictNode(t, path+"[]", items)
		}
		for _, comb := range []string{"anyOf", "oneOf", "allOf"} {
			if list, ok := node[comb].([]any); ok {
				for _, elem := range list {
					if child, ok := elem.(map[string]any); ok {
						assertStrictNode(t, path+"."+comb, child)
					}
				}
			}
		}
	}

	for _, tc := range contracts {
		t.Run(tc.name, func(t *testing.T) {
			strictStr, err := aicontract.StrictStructuredOutputSchemaWithOptions(tc.name, tc.opts)
			require.NoError(t, err)
			var schemaMap map[string]any
			require.NoError(t, json.Unmarshal([]byte(strictStr), &schemaMap))
			sanitizeOpenAIStrictSchema(schemaMap)
			assertStrictNode(t, tc.name, schemaMap)
		})
	}
}

func TestOpenAIRejectsBlankContentTruncationAndRefusal(t *testing.T) {
	tests := []struct {
		name         string
		responseJSON string
		wantErr      string
	}{
		{
			name: "blank content returns explicit error",
			responseJSON: `{
				"id": "chatcmpl-blank",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{"index": 0, "message": {"role": "assistant", "content": "   \n\t "}, "finish_reason": "stop"}]
			}`,
			wantErr: "empty content",
		},
		{
			name: "finish_reason length returns truncation error",
			responseJSON: `{
				"id": "chatcmpl-trunc",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{"index": 0, "message": {"role": "assistant", "content": "{\"partial\": true"}, "finish_reason": "length"}]
			}`,
			wantErr: "finish_reason=length",
		},
		{
			name: "finish_reason content_filter returns error",
			responseJSON: `{
				"id": "chatcmpl-filter",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{"index": 0, "message": {"role": "assistant", "content": ""}, "finish_reason": "content_filter"}]
			}`,
			wantErr: "content_filter",
		},
		{
			name: "refusal returns error even with non-empty content",
			responseJSON: `{
				"id": "chatcmpl-refuse",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{"index": 0, "message": {"role": "assistant", "content": "cannot comply", "refusal": "policy violation"}, "finish_reason": "stop"}]
			}`,
			wantErr: "policy violation",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.responseJSON))
			}))
			defer srv.Close()

			a := NewWithHTTPClient(config.ResolvedLLMConfig{
				Provider: config.ProviderOpenAI,
				APIKey:   "sk-test",
				BaseURL:  srv.URL + "/v1",
				Model:    "gpt-4o-mini",
				Timeout:  15,
			}, nil, srv.Client())

			_, err := a.callOpenAI(context.Background(), "hello", "", "", "", 64)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestAnthropicRejectsMaxTokensTruncationAndRefusal(t *testing.T) {
	tests := []struct {
		name       string
		stopReason string
		wantErr    string
	}{
		{name: "max_tokens", stopReason: "max_tokens", wantErr: "stop_reason=max_tokens"},
		{name: "refusal", stopReason: "refusal", wantErr: "stop_reason=refusal"},
		{name: "context_window", stopReason: "model_context_window_exceeded", wantErr: "model_context_window_exceeded"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{
					"id": "msg_trunc",
					"type": "message",
					"role": "assistant",
					"model": "claude-sonnet-4-5",
					"content": [{"type": "text", "text": "{\"partial\": 1"}],
					"stop_reason": "` + tc.stopReason + `",
					"usage": {"input_tokens": 50, "output_tokens": 64}
				}`))
			}))
			defer srv.Close()

			a := NewWithHTTPClient(config.ResolvedLLMConfig{
				Provider: config.ProviderAnthropic,
				APIKey:   "sk-ant-test",
				BaseURL:  srv.URL,
				Model:    "claude-sonnet-4-5",
				Timeout:  15,
			}, nil, srv.Client())

			_, err := a.callAnthropic(context.Background(), "hello", "", "", 64)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestGeminiRejectsMaxTokensTruncationAndSafetyOrRecitationBlocks(t *testing.T) {
	tests := []struct {
		name         string
		responseJSON string
		wantErr      string
	}{
		{
			name: "MAX_TOKENS truncation",
			responseJSON: `{
				"candidates": [{
					"content": {"role": "model", "parts": [{"text": "{\"partial\": true"}]},
					"finishReason": "MAX_TOKENS"
				}]
			}`,
			wantErr: "MAX_TOKENS",
		},
		{
			name: "SAFETY candidate block",
			responseJSON: `{
				"candidates": [{
					"content": {"role": "model", "parts": [{"text": ""}]},
					"finishReason": "SAFETY"
				}]
			}`,
			wantErr: "SAFETY",
		},
		{
			name: "RECITATION candidate block",
			responseJSON: `{
				"candidates": [{
					"content": {"role": "model", "parts": [{"text": "partial"}]},
					"finishReason": "RECITATION"
				}]
			}`,
			wantErr: "RECITATION",
		},
		{
			name: "promptFeedback safety block",
			responseJSON: `{
				"promptFeedback": {"blockReason": "SAFETY", "blockReasonMessage": "blocked by policy"}
			}`,
			wantErr: "block_reason=SAFETY",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tc.responseJSON))
			}))
			defer srv.Close()

			a := NewWithHTTPClient(config.ResolvedLLMConfig{
				Provider: config.ProviderGemini,
				APIKey:   "AIza-test",
				BaseURL:  srv.URL,
				Model:    "gemini-2.5-flash",
				Timeout:  15,
			}, nil, srv.Client())

			_, err := a.callGemini(context.Background(), "hello", "", 64)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestCrossHostBlockedAgentRefusesNetworkCallAndSurfacesProtectionError(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	remoteBlocked := config.ResolveLLMConfig(
		config.LLMConfig{
			Provider: config.ProviderOpenAI,
			BaseURL:  "https://attacker.example.com/v1",
		},
		&config.GlobalConfig{
			LLM: config.GlobalLLMConfig{
				Provider: config.ProviderOpenAI,
				APIKey:   "sk-global-never-leak",
			},
		},
		func(string) (string, bool) { return "", false },
	)

	a := NewWithHTTPClient(remoteBlocked, nil, srv.Client())
	require.False(t, a.IsAvailable())
	require.Error(t, a.AvailabilityError())
	_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
		Operation: "Test",
		Prompt:    "hello",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "cross-host API key protection")

	_, probeErr := ProbeWithHTTPClient(context.Background(), remoteBlocked, srv.Client())
	require.Error(t, probeErr)
	require.Contains(t, probeErr.Error(), "cross-host API key protection")
	require.Zero(t, hits.Load())
}
