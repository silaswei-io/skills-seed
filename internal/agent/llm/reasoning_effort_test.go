package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestAnthropicReasoningEffortAnd400422Fallback(t *testing.T) {
	validRuleJSON := `{"content":"# Rule\nValidate inputs.","summary":"Validate inputs","route_terms":["validation"]}`
	okAnthropicResp := mustMarshalJSON(t, map[string]any{
		"id":          "msg_ok",
		"type":        "message",
		"role":        "assistant",
		"model":       "claude-sonnet-4-5",
		"content":     []map[string]any{{"type": "text", "text": validRuleJSON}},
		"stop_reason": "end_turn",
		"usage":       map[string]any{"input_tokens": 20, "output_tokens": 30},
	})

	t.Run("maps off/low/medium/high/auto to expected thinking payload", func(t *testing.T) {
		cases := []struct {
			name        string
			effort      string
			maxTokens   int
			wantPresent bool
			wantType    string
			wantBudget  float64
		}{
			{name: "default empty -> off disabled", effort: "", wantPresent: true, wantType: "disabled"},
			{name: "explicit off -> disabled", effort: config.ReasoningEffortOff, wantPresent: true, wantType: "disabled"},
			{name: "low -> enabled 2048", effort: config.ReasoningEffortLow, wantPresent: true, wantType: "enabled", wantBudget: 2048},
			{name: "medium -> enabled 4096", effort: config.ReasoningEffortMedium, wantPresent: true, wantType: "enabled", wantBudget: 4096},
			{name: "high -> enabled 8192", effort: config.ReasoningEffortHigh, wantPresent: true, wantType: "enabled", wantBudget: 8192},
			{name: "high clamped when max_tokens=8192", effort: config.ReasoningEffortHigh, maxTokens: 8192, wantPresent: true, wantType: "enabled", wantBudget: 4096},
			{name: "auto -> omitted", effort: config.ReasoningEffortAuto, wantPresent: false},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var captured map[string]any
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&captured))
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(okAnthropicResp)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderAnthropic,
					APIKey:          "sk-ant-test",
					BaseURL:         srv.URL,
					Model:           "claude-sonnet-4-5",
					MaxTokens:       tc.maxTokens,
					ReasoningEffort: tc.effort,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Validate inputs.")

				rawThinking, exists := captured["thinking"]
				require.Equal(t, tc.wantPresent, exists)
				if tc.wantPresent {
					thinkingMap, ok := rawThinking.(map[string]any)
					require.True(t, ok)
					require.Equal(t, tc.wantType, thinkingMap["type"])
					if tc.wantBudget > 0 {
						require.Equal(t, tc.wantBudget, thinkingMap["budget_tokens"])
					} else {
						_, hasBudget := thinkingMap["budget_tokens"]
						require.False(t, hasBudget)
					}
				}
			})
		}
	})

	t.Run("strips thinking on 400 and 422 while preserving output_config", func(t *testing.T) {
		for _, statusCode := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
			t.Run(http.StatusText(statusCode), func(t *testing.T) {
				var payloads []map[string]any
				var mu sync.Mutex
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					mu.Lock()
					payloads = append(payloads, body)
					callNum := len(payloads)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/json")
					if callNum == 1 {
						w.WriteHeader(statusCode)
						_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"thinking: Extra inputs are not permitted"}}`))
						return
					}
					_, _ = w.Write(okAnthropicResp)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderAnthropic,
					APIKey:          "sk-ant-test",
					BaseURL:         srv.URL,
					Model:           "claude-sonnet-4-5",
					ReasoningEffort: config.ReasoningEffortOff,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Validate inputs.")
				require.Len(t, payloads, 2)

				_, hasThinking1 := payloads[0]["thinking"]
				_, hasOutputCfg1 := payloads[0]["output_config"]
				require.True(t, hasThinking1)
				require.True(t, hasOutputCfg1)

				_, hasThinking2 := payloads[1]["thinking"]
				_, hasOutputCfg2 := payloads[1]["output_config"]
				require.False(t, hasThinking2, "thinking must be stripped on retry")
				require.True(t, hasOutputCfg2, "output_config must be preserved when only thinking is rejected")
			})
		}
	})

	t.Run("independent dual fallback for thinking and output_config in either order", func(t *testing.T) {
		orders := []struct {
			name        string
			firstErr    string
			secondErr   string
			firstStatus int
			secStatus   int
		}{
			{
				name:        "thinking rejected first then output_config rejected",
				firstErr:    `{"type":"error","error":{"type":"invalid_request_error","message":"thinking parameter is not supported"}}`,
				secondErr:   `{"type":"error","error":{"type":"invalid_request_error","message":"output_config: Extra inputs are not permitted"}}`,
				firstStatus: http.StatusBadRequest,
				secStatus:   http.StatusUnprocessableEntity,
			},
			{
				name:        "output_config rejected first then thinking rejected",
				firstErr:    `{"type":"error","error":{"type":"invalid_request_error","message":"output_config unsupported"}}`,
				secondErr:   `{"type":"error","error":{"type":"invalid_request_error","message":"thinking: Extra inputs are not permitted"}}`,
				firstStatus: http.StatusBadRequest,
				secStatus:   http.StatusUnprocessableEntity,
			},
		}

		for _, tc := range orders {
			t.Run(tc.name, func(t *testing.T) {
				var payloads []map[string]any
				var mu sync.Mutex
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					mu.Lock()
					payloads = append(payloads, body)
					callNum := len(payloads)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/json")
					switch callNum {
					case 1:
						w.WriteHeader(tc.firstStatus)
						_, _ = w.Write([]byte(tc.firstErr))
					case 2:
						w.WriteHeader(tc.secStatus)
						_, _ = w.Write([]byte(tc.secondErr))
					default:
						_, _ = w.Write(okAnthropicResp)
					}
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderAnthropic,
					APIKey:          "sk-ant-test",
					BaseURL:         srv.URL,
					Model:           "claude-sonnet-4-5",
					ReasoningEffort: config.ReasoningEffortOff,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Validate inputs.")
				require.Len(t, payloads, 3)

				_, hasThinking3 := payloads[2]["thinking"]
				_, hasOutputCfg3 := payloads[2]["output_config"]
				require.False(t, hasThinking3)
				require.False(t, hasOutputCfg3)
			})
		}
	})
}

func TestOpenAIReasoningEffortAnd400422Fallback(t *testing.T) {
	validRuleJSON := `{"content":"# Rule\nHandle context cancellation.","summary":"Context cancellation","route_terms":["context"]}`
	okOpenAIResp := mustMarshalJSON(t, map[string]any{
		"id":      "chatcmpl-ok",
		"object":  "chat.completion",
		"created": 1700000000,
		"model":   "test-model",
		"choices": []map[string]any{{
			"index":         0,
			"message":       map[string]any{"role": "assistant", "content": validRuleJSON},
			"finish_reason": "stop",
		}},
	})

	t.Run("maps models and efforts without breaking non-reasoning chat models", func(t *testing.T) {
		cases := []struct {
			name        string
			model       string
			effort      string
			wantPresent bool
			wantValue   string
		}{
			{name: "gpt-4o-mini with default off omits reasoning_effort", model: "gpt-4o-mini", effort: "", wantPresent: false},
			{name: "deepseek-chat with off omits reasoning_effort", model: "deepseek-chat", effort: config.ReasoningEffortOff, wantPresent: false},
			{name: "o3-mini with off sends low", model: "o3-mini", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "low"},
			{name: "namespaced openai/o4-mini with off sends low", model: "openai/o4-mini", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "low"},
			{name: "gpt-5 with off sends minimal", model: "gpt-5", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "minimal"},
			{name: "gpt-5.2 with off sends none", model: "gpt-5.2", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "none"},
			{name: "deepseek-reasoner with off sends none", model: "deepseek-reasoner", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "none"},
			{name: "qwen3-32b with off sends none", model: "qwen3-32b", effort: config.ReasoningEffortOff, wantPresent: true, wantValue: "none"},
			{name: "explicit low sends low on any model", model: "gpt-4o-mini", effort: config.ReasoningEffortLow, wantPresent: true, wantValue: "low"},
			{name: "explicit medium sends medium", model: "o3", effort: config.ReasoningEffortMedium, wantPresent: true, wantValue: "medium"},
			{name: "explicit high sends high", model: "o3", effort: config.ReasoningEffortHigh, wantPresent: true, wantValue: "high"},
			{name: "auto omits reasoning_effort even on reasoning models", model: "o3-mini", effort: config.ReasoningEffortAuto, wantPresent: false},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var captured map[string]any
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&captured))
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(okOpenAIResp)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderOpenAI,
					APIKey:          "sk-openai-test",
					BaseURL:         srv.URL + "/v1",
					Model:           tc.model,
					ReasoningEffort: tc.effort,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Handle context cancellation.")

				val, exists := captured["reasoning_effort"]
				require.Equal(t, tc.wantPresent, exists)
				if tc.wantPresent {
					require.Equal(t, tc.wantValue, val)
				}
			})
		}
	})

	t.Run("400/422 downgrades none -> minimal -> stripped and never conflicts with response_format", func(t *testing.T) {
		var payloads []map[string]any
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			payloads = append(payloads, body)
			callNum := len(payloads)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			switch callNum {
			case 1:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"Unsupported value: 'none' is not supported for reasoning_effort. Supported values are: 'minimal', 'low', 'medium', 'high'.","type":"invalid_request_error"}}`))
			case 2:
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error":{"message":"Unrecognized request argument supplied: reasoning_effort","type":"invalid_request_error"}}`))
			case 3:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"response_format type json_schema is not supported","type":"invalid_request_error"}}`))
			default:
				_, _ = w.Write(okOpenAIResp)
			}
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider:        config.ProviderOpenAI,
			APIKey:          "sk-openai-test",
			BaseURL:         srv.URL + "/v1",
			Model:           "deepseek-reasoner",
			ReasoningEffort: config.ReasoningEffortOff,
			Timeout:         30,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, "Handle context cancellation.")
		require.Len(t, payloads, 4)

		require.Equal(t, "none", payloads[0]["reasoning_effort"])
		require.Equal(t, "minimal", payloads[1]["reasoning_effort"])
		_, hasReasoning3 := payloads[2]["reasoning_effort"]
		require.False(t, hasReasoning3)
		rf3, _ := payloads[2]["response_format"].(map[string]any)
		require.Equal(t, "json_schema", rf3["type"])
		rf4, _ := payloads[3]["response_format"].(map[string]any)
		require.Equal(t, "json_object", rf4["type"])
	})
}

func TestGeminiReasoningEffortAnd400422Fallback(t *testing.T) {
	validRuleJSON := `{"content":"# Rule\nUse bounded retries.","summary":"Bounded retries","route_terms":["retry"]}`
	okGeminiResp := mustMarshalJSON(t, map[string]any{
		"candidates": []map[string]any{{
			"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": validRuleJSON}}},
			"finishReason": "STOP",
		}},
		"usageMetadata": map[string]any{
			"promptTokenCount":     15,
			"candidatesTokenCount": 25,
			"totalTokenCount":      40,
		},
	})

	t.Run("maps off/low/medium/high/auto to expected thinkingConfig", func(t *testing.T) {
		cases := []struct {
			name        string
			effort      string
			wantPresent bool
			wantBudget  float64
		}{
			{name: "default empty -> budget 0", effort: "", wantPresent: true, wantBudget: 0},
			{name: "explicit off -> budget 0", effort: config.ReasoningEffortOff, wantPresent: true, wantBudget: 0},
			{name: "low -> budget 1024", effort: config.ReasoningEffortLow, wantPresent: true, wantBudget: 1024},
			{name: "medium -> budget 4096", effort: config.ReasoningEffortMedium, wantPresent: true, wantBudget: 4096},
			{name: "high -> budget 8192", effort: config.ReasoningEffortHigh, wantPresent: true, wantBudget: 8192},
			{name: "auto -> omitted", effort: config.ReasoningEffortAuto, wantPresent: false},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var captured map[string]any
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					require.NoError(t, json.NewDecoder(r.Body).Decode(&captured))
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(okGeminiResp)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderGemini,
					APIKey:          "AIza-test",
					BaseURL:         srv.URL + "/",
					Model:           "gemini-2.5-flash",
					ReasoningEffort: tc.effort,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Use bounded retries.")

				genCfg, ok := captured["generationConfig"].(map[string]any)
				require.True(t, ok)
				rawThinking, exists := genCfg["thinkingConfig"]
				require.Equal(t, tc.wantPresent, exists)
				if tc.wantPresent {
					thinkingMap, ok := rawThinking.(map[string]any)
					require.True(t, ok)
					require.Equal(t, tc.wantBudget, thinkingMap["thinkingBudget"])
				}
			})
		}
	})

	t.Run("strips thinkingConfig on HTTP 400 and 422 and retries once", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status int
			body   string
		}{
			{
				name:   "400 budget 0 invalid on thinking-only model",
				status: http.StatusBadRequest,
				body:   `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"Budget 0 is invalid. This model only works in thinking mode."}}`,
			},
			{
				name:   "422 thinkingConfig unsupported",
				status: http.StatusUnprocessableEntity,
				body:   `{"error":{"code":422,"status":"INVALID_ARGUMENT","message":"Unknown name \"thinkingConfig\" at generationConfig"}}`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var payloads []map[string]any
				var mu sync.Mutex
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					mu.Lock()
					payloads = append(payloads, body)
					callNum := len(payloads)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/json")
					if callNum == 1 {
						w.WriteHeader(tc.status)
						_, _ = w.Write([]byte(tc.body))
						return
					}
					_, _ = w.Write(okGeminiResp)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider:        config.ProviderGemini,
					APIKey:          "AIza-test",
					BaseURL:         srv.URL + "/",
					Model:           "gemini-2.5-pro",
					ReasoningEffort: config.ReasoningEffortOff,
					Timeout:         30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Use bounded retries.")
				require.Len(t, payloads, 2)

				gen1, _ := payloads[0]["generationConfig"].(map[string]any)
				_, hasThinking1 := gen1["thinkingConfig"]
				require.True(t, hasThinking1)

				gen2, _ := payloads[1]["generationConfig"].(map[string]any)
				_, hasThinking2 := gen2["thinkingConfig"]
				require.False(t, hasThinking2, "thinkingConfig must be stripped on retry")
			})
		}
	})
}
