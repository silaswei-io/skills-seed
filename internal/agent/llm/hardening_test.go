package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/i18n"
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

			_, err := a.callGemini(context.Background(), "hello", "", "", 64)
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

func TestCrossHostBlockedAgentRefusesNetworkCallAndSurfacesProtectionError(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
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

func TestStructuredCallsEmbedSchemaInPromptAndUnwrapFencedJSONForSilentProxies(t *testing.T) {
	t.Run("anthropic proxy silently ignores output_config and returns fenced JSON with inner code block", func(t *testing.T) {
		var calls atomic.Int32
		var capturedPrompt string
		var sawOutputConfig bool

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var payload struct {
				OutputConfig any `json:"output_config"`
				Messages     []struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			sawOutputConfig = payload.OutputConfig != nil
			if len(payload.Messages) > 0 && len(payload.Messages[0].Content) > 0 {
				capturedPrompt = payload.Messages[0].Content[0].Text
			}

			// 模拟代理静默忽略 output_config、直接返回 HTTP 200 且用 ```json 围栏包裹含内嵌 ```go 代码块的合规 JSON。
			fenced := "```json\n" +
				`{"content":"# Rule\n` + "```go\\nfunc Wrap(err error) error { return err }\\n```" + `","summary":"Wrap errors","route_terms":["errors"]}` +
				"\n```"
			respBytes, err := json.Marshal(map[string]any{
				"id":          "msg_proxy_silent",
				"type":        "message",
				"role":        "assistant",
				"model":       "glm-5.4",
				"content":     []map[string]any{{"type": "text", "text": fenced}},
				"stop_reason": "end_turn",
				"usage":       map[string]any{"input_tokens": 110, "output_tokens": 45},
			})
			require.NoError(t, err)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "PROXY_MANAGED",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-5[1m]",
			Timeout:  30,
		}, nil, srv.Client())

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "Optimize rule",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Equal(t, int32(1), calls.Load())
		require.True(t, sawOutputConfig, "native output_config must still be sent")
		require.Contains(t, capturedPrompt, "[STRICT JSON OUTPUT CONTRACT]")
		require.Contains(t, capturedPrompt, `"route_terms"`)
		require.True(t, json.Valid([]byte(res.Output)))
		require.Contains(t, res.Output, "func Wrap(err error)")
		require.False(t, strings.HasPrefix(res.Output, "```"))
	})

	t.Run("openai proxy silently ignores response_format and returns prose plus fenced JSON", func(t *testing.T) {
		var calls atomic.Int32
		var capturedPrompt string
		var sawResponseFormat bool

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var payload struct {
				ResponseFormat any `json:"response_format"`
				Messages       []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			sawResponseFormat = payload.ResponseFormat != nil
			if len(payload.Messages) > 0 {
				capturedPrompt = payload.Messages[0].Content
			}

			fenced := "Here is the JSON result:\n```json\n" +
				`{"content":"# Workflow\n` + "```sh\\ngo test ./...\\n```" + `","summary":"Run tests","route_terms":["test"]}` +
				"\n```\nDone."
			respBytes, err := json.Marshal(map[string]any{
				"id":      "chatcmpl-proxy-silent",
				"object":  "chat.completion",
				"created": 1700000000,
				"model":   "deepseek-chat",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": fenced},
					"finish_reason": "stop",
				}},
				"usage": map[string]any{"prompt_tokens": 100, "completion_tokens": 40, "total_tokens": 140},
			})
			require.NoError(t, err)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-proxy-silent",
			BaseURL:  srv.URL + "/v1",
			Model:    "deepseek-chat",
			Timeout:  30,
		}, nil, srv.Client())

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeWorkflow",
			Prompt:         "Organize workflow",
			OutputContract: aicontract.ContractOptimizeWorkflow,
		})
		require.NoError(t, err)
		require.Equal(t, int32(1), calls.Load())
		require.True(t, sawResponseFormat, "native response_format must still be sent")
		require.Contains(t, capturedPrompt, "[STRICT JSON OUTPUT CONTRACT]")
		require.Contains(t, capturedPrompt, `"route_terms"`)
		require.True(t, json.Valid([]byte(res.Output)))
		require.Contains(t, res.Output, "go test ./...")
	})

	t.Run("gemini structured call embeds schema in prompt alongside responseJsonSchema and unwraps fence", func(t *testing.T) {
		var capturedPrompt string
		var sawNativeSchema bool

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			if genCfg, ok := payload["generationConfig"].(map[string]any); ok {
				sawNativeSchema = genCfg["responseJsonSchema"] != nil
			}
			if contents, ok := payload["contents"].([]any); ok && len(contents) > 0 {
				if c0, ok := contents[0].(map[string]any); ok {
					if parts, ok := c0["parts"].([]any); ok && len(parts) > 0 {
						if p0, ok := parts[0].(map[string]any); ok {
							capturedPrompt, _ = p0["text"].(string)
						}
					}
				}
			}

			fenced := "```JSON\n{\"content\":\"# Rule\\nUse context.\",\"summary\":\"Context\",\"route_terms\":[\"ctx\"]}\n```"
			respBytes, err := json.Marshal(map[string]any{
				"candidates": []map[string]any{{
					"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": fenced}}},
					"finishReason": "STOP",
				}},
				"usageMetadata": map[string]any{"promptTokenCount": 80, "candidatesTokenCount": 25, "totalTokenCount": 105},
			})
			require.NoError(t, err)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   "AIzaProxyTest",
			BaseURL:  srv.URL + "/",
			Model:    "gemini-2.5-flash",
			Timeout:  30,
		}, nil, srv.Client())

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "Optimize rule",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.True(t, sawNativeSchema)
		require.Contains(t, capturedPrompt, "[STRICT JSON OUTPUT CONTRACT]")
		require.Contains(t, capturedPrompt, `"route_terms"`)
		require.True(t, json.Valid([]byte(res.Output)))
		require.Contains(t, res.Output, "Use context.")
	})

	t.Run("400 fallback does not duplicate schema block in prompt", func(t *testing.T) {
		var calls atomic.Int32
		var secondPrompt string

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			var payload struct {
				Messages []struct {
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"output_config unsupported"}}`))
				return
			}
			secondPrompt = payload.Messages[0].Content[0].Text
			_, _ = w.Write([]byte(`{"id":"m2","type":"message","role":"assistant","content":[{"type":"text","text":"{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[]}"}],"stop_reason":"end_turn"}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-fallback",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-4-5",
			Timeout:  30,
		}, nil, srv.Client())

		_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "Optimize rule",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Equal(t, int32(2), calls.Load())
		require.Equal(t, 1, strings.Count(secondPrompt, "[STRICT JSON OUTPUT CONTRACT]"))
	})
}

func TestExtractJSONPayloadMarkdownFences(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "plain json",
			raw:  `{"a":1}`,
			want: `{"a":1}`,
		},
		{
			name: "standard json fence",
			raw:  "```json\n{\"a\": 1}\n```",
			want: `{"a": 1}`,
		},
		{
			name: "unlabelled fence",
			raw:  "```\n{\"a\": 2}\n```",
			want: `{"a": 2}`,
		},
		{
			name: "fenced json with embedded markdown code block",
			raw:  "```json\n{\"code\": \"```go\\nfunc main() {}\\n```\"}\n```",
			want: "{\"code\": \"```go\\nfunc main() {}\\n```\"}",
		},
		{
			name: "prose around fenced json with trailing another code fence",
			raw:  "Result:\n```json\n{\"code\": \"```go\\nfmt.Println()\\n```\"}\n```\nNotes:\n```text\nignore\n```",
			want: "{\"code\": \"```go\\nfmt.Println()\\n```\"}",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := extractJSONPayload(tc.raw)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}
