package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestDefaultMaxTokens16384AndAdaptiveEscalationAndDowngrade(t *testing.T) {
	validRuleJSON := `{"content":"# Rule\nUse structured errors.","summary":"Structured errors","route_terms":["errors"]}`

	t.Run("anthropic defaults to 16384 and escalates to 32768 on max_tokens truncation", func(t *testing.T) {
		var observedLimits []int64
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				MaxTokens int64 `json:"max_tokens"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			mu.Lock()
			observedLimits = append(observedLimits, payload.MaxTokens)
			callNum := len(observedLimits)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if callNum == 1 {
				_, _ = w.Write([]byte(`{
					"id": "msg_trunc_1",
					"type": "message",
					"role": "assistant",
					"model": "claude-sonnet-4-5",
					"content": [{"type": "text", "text": "{\"content\":\"partial"}],
					"stop_reason": "max_tokens",
					"usage": {"input_tokens": 100, "output_tokens": 16384}
				}`))
				return
			}
			respBytes, err := json.Marshal(map[string]any{
				"id":          "msg_ok_2",
				"type":        "message",
				"role":        "assistant",
				"model":       "claude-sonnet-4-5",
				"content":     []map[string]any{{"type": "text", "text": validRuleJSON}},
				"stop_reason": "end_turn",
				"usage":       map[string]any{"input_tokens": 100, "output_tokens": 200},
			})
			require.NoError(t, err)
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-test",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-4-5",
			Timeout:  30,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, "Use structured errors.")
		require.Equal(t, []int64{16384, 32768}, observedLimits)
	})

	t.Run("openai defaults to 16384 and escalates to 32768 on finish_reason length", func(t *testing.T) {
		var observedLimits []int64
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				MaxCompletionTokens int64 `json:"max_completion_tokens"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			mu.Lock()
			observedLimits = append(observedLimits, payload.MaxCompletionTokens)
			callNum := len(observedLimits)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if callNum == 1 {
				_, _ = w.Write([]byte(`{
					"id": "chatcmpl-trunc",
					"object": "chat.completion",
					"created": 1700000000,
					"model": "gpt-4o-mini",
					"choices": [{"index": 0, "message": {"role": "assistant", "content": "{\"partial\":true"}, "finish_reason": "length"}]
				}`))
				return
			}
			respBytes, err := json.Marshal(map[string]any{
				"id":      "chatcmpl-ok",
				"object":  "chat.completion",
				"created": 1700000000,
				"model":   "gpt-4o-mini",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": validRuleJSON},
					"finish_reason": "stop",
				}},
			})
			require.NoError(t, err)
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-openai-test",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  30,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, "Use structured errors.")
		require.Equal(t, []int64{16384, 32768}, observedLimits)
	})

	t.Run("gemini defaults to 16384 and escalates to 32768 on MAX_TOKENS", func(t *testing.T) {
		var observedLimits []int64
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var payload struct {
				GenerationConfig struct {
					MaxOutputTokens int64 `json:"maxOutputTokens"`
				} `json:"generationConfig"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			mu.Lock()
			observedLimits = append(observedLimits, payload.GenerationConfig.MaxOutputTokens)
			callNum := len(observedLimits)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if callNum == 1 {
				_, _ = w.Write([]byte(`{
					"candidates": [{"content": {"role": "model", "parts": [{"text": "{\"partial\":true"}]}, "finishReason": "MAX_TOKENS"}]
				}`))
				return
			}
			respBytes, err := json.Marshal(map[string]any{
				"candidates": []map[string]any{{
					"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": validRuleJSON}}},
					"finishReason": "STOP",
				}},
			})
			require.NoError(t, err)
			_, _ = w.Write(respBytes)
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   "AIza-test",
			BaseURL:  srv.URL + "/",
			Model:    "gemini-2.5-flash",
			Timeout:  30,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, "Use structured errors.")
		require.Equal(t, []int64{16384, 32768}, observedLimits)
	})

	t.Run("HTTP 400 oversize max_tokens automatically downgrades to 8192 across providers", func(t *testing.T) {
		providers := []struct {
			name         string
			provider     string
			baseSuffix   string
			model        string
			apiKey       string
			extractLimit func(map[string]any) int64
			errBody      string
			okBody       []byte
		}{
			{
				name:     "anthropic",
				provider: config.ProviderAnthropic,
				model:    "claude-3-5-sonnet",
				apiKey:   "sk-ant-small",
				extractLimit: func(m map[string]any) int64 {
					v, _ := m["max_tokens"].(float64)
					return int64(v)
				},
				errBody: `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: 16384 > 8192, which is the maximum allowed for this model"}}`,
				okBody:  mustMarshalJSON(t, map[string]any{"id": "m1", "type": "message", "role": "assistant", "content": []map[string]any{{"type": "text", "text": validRuleJSON}}, "stop_reason": "end_turn"}),
			},
			{
				name:       "openai",
				provider:   config.ProviderOpenAI,
				baseSuffix: "/v1",
				model:      "small-chat-model",
				apiKey:     "sk-openai-small",
				extractLimit: func(m map[string]any) int64 {
					v, _ := m["max_completion_tokens"].(float64)
					return int64(v)
				},
				errBody: `{"error":{"message":"max_completion_tokens exceeds maximum allowed limit of 8192","type":"invalid_request_error"}}`,
				okBody:  mustMarshalJSON(t, map[string]any{"id": "c1", "object": "chat.completion", "choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": validRuleJSON}, "finish_reason": "stop"}}}),
			},
			{
				name:       "gemini",
				provider:   config.ProviderGemini,
				baseSuffix: "/",
				model:      "gemini-2.0-flash",
				apiKey:     "AIza-small",
				extractLimit: func(m map[string]any) int64 {
					gen, _ := m["generationConfig"].(map[string]any)
					v, _ := gen["maxOutputTokens"].(float64)
					return int64(v)
				},
				errBody: `{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"maxOutputTokens must be less than or equal to 8192"}}`,
				okBody:  mustMarshalJSON(t, map[string]any{"candidates": []map[string]any{{"content": map[string]any{"role": "model", "parts": []map[string]any{{"text": validRuleJSON}}}, "finishReason": "STOP"}}}),
			},
		}

		for _, tc := range providers {
			t.Run(tc.name, func(t *testing.T) {
				var observed []int64
				var mu sync.Mutex
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var body map[string]any
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					limit := tc.extractLimit(body)
					mu.Lock()
					observed = append(observed, limit)
					mu.Unlock()

					w.Header().Set("Content-Type", "application/json")
					if limit > 8192 {
						w.WriteHeader(http.StatusBadRequest)
						_, _ = w.Write([]byte(tc.errBody))
						return
					}
					_, _ = w.Write(tc.okBody)
				}))
				defer srv.Close()

				a := NewWithHTTPClient(config.ResolvedLLMConfig{
					Provider: tc.provider,
					APIKey:   tc.apiKey,
					BaseURL:  srv.URL + tc.baseSuffix,
					Model:    tc.model,
					Timeout:  30,
				}, nil, srv.Client())
				a.limiter = newLLMLimiter()

				res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
					Operation:      "OptimizeRule",
					Prompt:         "test",
					OutputContract: aicontract.ContractOptimizeRule,
				})
				require.NoError(t, err)
				require.Contains(t, res.Output, "Use structured errors.")
				require.Equal(t, []int64{16384, 8192}, observed)
			})
		}
	})
}

func TestProcessWideGlobalSemaphoreCapsAcross13Agents(t *testing.T) {
	defaultGlobalLimiter.reset()
	t.Cleanup(defaultGlobalLimiter.reset)

	var inFlight atomic.Int32
	var peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := peak.Load()
			if cur <= prev || peak.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
		inFlight.Add(-1)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "msg_conc",
			"type": "message",
			"role": "assistant",
			"model": "claude-sonnet-4-5",
			"content": [{"type": "text", "text": "{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[]}"}],
			"stop_reason": "end_turn"
		}`))
	}))
	defer srv.Close()

	// 模拟 13 个工作区子仓分别持有独立 Agent 实例且未显式配置 parallelism（默认回落至 2）。
	const subrepos = 13
	var wg sync.WaitGroup
	errs := make(chan error, subrepos)
	for i := 0; i < subrepos; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := NewWithHTTPClient(config.ResolvedLLMConfig{
				Provider: config.ProviderAnthropic,
				APIKey:   "sk-ant-global-sem",
				BaseURL:  srv.URL,
				Model:    "claude-sonnet-4-5",
				Timeout:  30,
			}, nil, srv.Client())
			_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
				Operation:      "OptimizeRule",
				Prompt:         "test",
				OutputContract: aicontract.ContractOptimizeRule,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.LessOrEqual(t, peak.Load(), int32(2), "in-flight LLM HTTP requests across 13 subrepos must never exceed default limit 2")
	require.Equal(t, int32(2), peak.Load(), "should utilize both available concurrency slots")
}

func TestRateLimit429RetriesAtLeast5TimesWithCode1302RetryAfterAndGlobalCooldown(t *testing.T) {
	t.Run("recovers after 5 consecutive 429 and code 1302 errors even under LearningSupplement", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n <= 5 {
				w.WriteHeader(http.StatusTooManyRequests)
				if n == 2 {
					_, _ = w.Write([]byte(`{"error":{"code":"1302","message":"concurrency limit exceeded"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"rate_limit_error","message":"Too many requests"}}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": "msg_recovered",
				"type": "message",
				"role": "assistant",
				"model": "claude-sonnet-4-5",
				"content": [{"type": "text", "text": "{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[]}"}],
				"stop_reason": "end_turn"
			}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-retry5",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-4-5",
			Timeout:  30,
			// 即使旧配置写有较小的 max_retries=3，429 仍保证至少 5 次退避重试。
			Retry: config.RetryConfig{MaxRetries: 3, InitialInterval: 1, MaxInterval: 1},
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		a.rateLimitSchedule = []time.Duration{5 * time.Millisecond, 10 * time.Millisecond, 15 * time.Millisecond, 20 * time.Millisecond, 25 * time.Millisecond}

		ctx := agent.WithLearningSupplement(context.Background(), &agent.LearningSupplement{Evidence: "{}"})
		res, err := a.InvokeStructured(ctx, agent.StructuredInvoke{
			Operation:      "AnalyzeCurrentCodebaseBatch",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, `"ok"`)
		require.Equal(t, int32(6), calls.Load())
	})

	t.Run("global cooldown delays sibling goroutine after 429 with Retry-After", func(t *testing.T) {
		sharedLimiter := newLLMLimiter()
		var firstHitAt atomic.Int64
		var siblingHitAt atomic.Int64
		firstTriggered := make(chan struct{})

		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n := calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				firstHitAt.Store(time.Now().UnixNano())
				w.Header().Set("Retry-After", "0.15")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"code":"1302","message":"rate limit"}}`))
				close(firstTriggered)
				return
			}
			siblingHitAt.CompareAndSwap(0, time.Now().UnixNano())
			_, _ = w.Write([]byte(`{
				"id": "msg_after_cooldown",
				"type": "message",
				"role": "assistant",
				"model": "claude-sonnet-4-5",
				"content": [{"type": "text", "text": "{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[]}"}],
				"stop_reason": "end_turn"
			}`))
		}))
		defer srv.Close()

		makeAgent := func() *Agent {
			a := NewWithHTTPClient(config.ResolvedLLMConfig{
				Provider:    config.ProviderAnthropic,
				APIKey:      "sk-ant-cooldown",
				BaseURL:     srv.URL,
				Model:       "claude-sonnet-4-5",
				Timeout:     30,
				Parallelism: 2,
			}, nil, srv.Client())
			a.limiter = sharedLimiter
			a.rateLimitSchedule = []time.Duration{20 * time.Millisecond, 40 * time.Millisecond}
			return a
		}

		var wg sync.WaitGroup
		wg.Add(2)
		errCh := make(chan error, 2)
		go func() {
			defer wg.Done()
			_, err := makeAgent().InvokeStructured(context.Background(), agent.StructuredInvoke{
				Operation:      "OptimizeRule",
				Prompt:         "first",
				OutputContract: aicontract.ContractOptimizeRule,
			})
			errCh <- err
		}()
		go func() {
			defer wg.Done()
			<-firstTriggered
			// 稍等 15ms 确保主协程已完成 triggerCooldown 写入。
			time.Sleep(15 * time.Millisecond)
			_, err := makeAgent().InvokeStructured(context.Background(), agent.StructuredInvoke{
				Operation:      "OptimizeRule",
				Prompt:         "sibling",
				OutputContract: aicontract.ContractOptimizeRule,
			})
			errCh <- err
		}()
		wg.Wait()
		close(errCh)
		for err := range errCh {
			require.NoError(t, err)
		}

		elapsed := time.Duration(siblingHitAt.Load() - firstHitAt.Load())
		require.GreaterOrEqual(t, elapsed, 120*time.Millisecond, "sibling request must wait for shared cooldown window")
	})

	t.Run("jittered backoff schedule and Retry-After parsing", func(t *testing.T) {
		now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
		require.Equal(t, 5*time.Second, parseRetryAfter("5", now))
		require.Equal(t, 2500*time.Millisecond, parseRetryAfter("2.5", now))
		require.Equal(t, 10*time.Second, parseRetryAfter(now.Add(10*time.Second).Format(http.TimeFormat), now))
		require.Equal(t, maxRetryAfterDuration, parseRetryAfter("999999", now))
		require.Zero(t, parseRetryAfter("invalid", now))

		// 无抖动中点（jitterFn=0.5 -> factor=1.0）应严格匹配 2s -> 5s -> 12s -> 25s -> 40s。
		mid := func() float64 { return 0.5 }
		require.Equal(t, 2*time.Second, computeRateLimitWait(0, 0, nil, mid))
		require.Equal(t, 5*time.Second, computeRateLimitWait(1, 0, nil, mid))
		require.Equal(t, 12*time.Second, computeRateLimitWait(2, 0, nil, mid))
		require.Equal(t, 25*time.Second, computeRateLimitWait(3, 0, nil, mid))
		require.Equal(t, 40*time.Second, computeRateLimitWait(4, 0, nil, mid))
		// Retry-After 高于阶梯退避时以 Retry-After 为下限。
		require.Equal(t, 9*time.Second, computeRateLimitWait(0, 9*time.Second, nil, mid))

		// 抖动边界校验（0.0 -> 0.85x, 1.0 -> 1.15x）。
		require.Equal(t, 1700*time.Millisecond, computeRateLimitWait(0, 0, nil, func() float64 { return 0.0 }))
		require.Equal(t, 2300*time.Millisecond, computeRateLimitWait(0, 0, nil, func() float64 { return 1.0 }))
	})
}

func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}
