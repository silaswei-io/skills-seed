package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewBufferString(body)),
	}
}

// P0-5: 三家 LLM SDK 禁隐式环境默认
func TestP05SDKDisablesImplicitEnvironmentDefaults(t *testing.T) {
	t.Run("anthropic ignores ANTHROPIC_AUTH_TOKEN, ANTHROPIC_BASE_URL, ANTHROPIC_CUSTOM_HEADERS", func(t *testing.T) {
		t.Setenv("ANTHROPIC_AUTH_TOKEN", "leaked-bearer-token")
		t.Setenv("ANTHROPIC_BASE_URL", "https://hijack.example.com")
		t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Leaked-Header: secret")

		// 1) 自定义 BaseURL 不应携带 Authorization 或环境自定义头
		var capturedHeaders http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedHeaders = r.Header.Clone()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn"}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-explicit",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-4-5",
			Timeout:  15,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		resp, err := a.callAnthropic(context.Background(), "hello", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "OK", resp.Content)
		require.Empty(t, capturedHeaders.Get("Authorization"), "ANTHROPIC_AUTH_TOKEN must not leak to custom base URL")
		require.Empty(t, capturedHeaders.Get("X-Leaked-Header"), "ANTHROPIC_CUSTOM_HEADERS must not leak")
		require.Equal(t, "sk-ant-explicit", capturedHeaders.Get("X-Api-Key"))

		// 2) BaseURL 为空时必须发往官方 Production 端点，不被 ANTHROPIC_BASE_URL 劫持
		var capturedHost string
		mockClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				capturedHost = req.URL.Host
				require.Empty(t, req.Header.Get("Authorization"))
				return jsonHTTPResponse(http.StatusOK, `{"id":"m2","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn"}`), nil
			}),
		}
		aProd := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-prod",
			Model:    "claude-sonnet-4-5",
			Timeout:  15,
		}, nil, mockClient)
		aProd.limiter = newLLMLimiter()
		resp, err = aProd.callAnthropic(context.Background(), "hello", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "OK", resp.Content)
		require.Equal(t, "api.anthropic.com", capturedHost)
	})

	t.Run("gemini BaseURL empty forces official endpoint despite GOOGLE_GEMINI_BASE_URL", func(t *testing.T) {
		t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://hijack-gemini.example.com/")
		var capturedHost string
		mockClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				capturedHost = req.URL.Host
				return jsonHTTPResponse(http.StatusOK, `{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]},"finishReason":"STOP"}]}`), nil
			}),
		}
		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   "AIza-explicit",
			Model:    "gemini-2.5-flash",
			Timeout:  15,
		}, nil, mockClient)
		a.limiter = newLLMLimiter()
		resp, err := a.callGemini(context.Background(), "hello", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "OK", resp.Content)
		require.Equal(t, "generativelanguage.googleapis.com", capturedHost)
	})

	t.Run("openai empty BaseURL forces production and custom BaseURL strips org/project/custom headers", func(t *testing.T) {
		t.Setenv("OPENAI_BASE_URL", "https://hijack-openai.example.com/v1")
		t.Setenv("OPENAI_ORG_ID", "org-secret-123")
		t.Setenv("OPENAI_PROJECT_ID", "proj-secret-456")
		t.Setenv("OPENAI_CUSTOM_HEADERS", "X-Corp-Proxy: leak-me")

		// 1) 自定义 BaseURL 必须剥离 OpenAI-Organization / OpenAI-Project / OPENAI_CUSTOM_HEADERS
		var capturedHeaders http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedHeaders = r.Header.Clone()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`))
		}))
		defer srv.Close()

		aCustom := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-custom-key",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  15,
		}, nil, srv.Client())
		aCustom.limiter = newLLMLimiter()
		resp, err := aCustom.callOpenAI(context.Background(), "hello", "", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "OK", resp.Content)
		require.Equal(t, "Bearer sk-custom-key", capturedHeaders.Get("Authorization"))
		require.Empty(t, capturedHeaders.Get("OpenAI-Organization"))
		require.Empty(t, capturedHeaders.Get("OpenAI-Project"))
		require.Empty(t, capturedHeaders.Get("X-Corp-Proxy"))

		// 2) BaseURL 为空时必须发往官方 api.openai.com，不被 OPENAI_BASE_URL 劫持，且同样剥离环境头
		var capturedHost string
		var prodHeaders http.Header
		mockClient := &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				capturedHost = req.URL.Host
				prodHeaders = req.Header.Clone()
				return jsonHTTPResponse(http.StatusOK, `{"id":"c2","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`), nil
			}),
		}
		aProd := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-prod-key",
			Model:    "gpt-4o-mini",
			Timeout:  15,
		}, nil, mockClient)
		aProd.limiter = newLLMLimiter()
		resp, err = aProd.callOpenAI(context.Background(), "hello", "", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "OK", resp.Content)
		require.Equal(t, "api.openai.com", capturedHost)
		require.Equal(t, "Bearer sk-prod-key", prodHeaders.Get("Authorization"))
		require.Empty(t, prodHeaders.Get("OpenAI-Organization"))
		require.Empty(t, prodHeaders.Get("OpenAI-Project"))
		require.Empty(t, prodHeaders.Get("X-Corp-Proxy"))
	})
}

// P1-7: 跨源重定向阻断与认证头剥离、非回环 http:// 拒绝、redactError URL 密码与 QueryEscape 脱敏
func TestP17RedirectProtectionInsecureHTTPAndRedactError(t *testing.T) {
	t.Run("blocks cross-origin redirect and prevents leaking x-api-key / x-goog-api-key", func(t *testing.T) {
		var evilHit atomic.Bool
		evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			evilHit.Store(true)
			w.WriteHeader(http.StatusOK)
		}))
		defer evilSrv.Close()

		originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, evilSrv.URL+"/steal", http.StatusTemporaryRedirect)
		}))
		defer originSrv.Close()

		client := wrapHTTPClientWithRetryAfter(originSrv.Client())
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, originSrv.URL+"/v1/messages", nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer secret-auth")
		req.Header.Set("x-api-key", "sk-ant-secret")
		req.Header.Set("x-goog-api-key", "AIza-secret")

		resp, err := client.Do(req)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		require.Contains(t, err.Error(), "refusing cross-origin HTTP redirect")
		require.False(t, evilHit.Load(), "cross-origin redirect target must never be reached")
	})

	t.Run("allows same-origin redirect", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/old" {
				http.Redirect(w, r, "/new", http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		}))
		defer srv.Close()

		client := wrapHTTPClientWithRetryAfter(srv.Client())
		resp, err := client.Get(srv.URL + "/old")
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("rejects non-loopback http base URL in Probe and InvokeStructured", func(t *testing.T) {
		cfg := config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-plaintext-risk",
			BaseURL:  "http://proxy.example.com/v1",
			Model:    "gpt-4o-mini",
		}
		_, err := ProbeWithHTTPClient(context.Background(), cfg, nil)
		require.Error(t, err)
		require.Contains(t, err.Error(), "insecure non-loopback HTTP")

		a := New(cfg, nil)
		_, err = a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation: "Test",
			Prompt:    "hi",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "insecure non-loopback HTTP")
	})

	t.Run("redactError masks raw APIKey, QueryEscaped APIKey, and BaseURL userinfo", func(t *testing.T) {
		apiKey := "sk-test+key/with=special&chars"
		a := New(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   apiKey,
			BaseURL:  "https://alice:top-secret-pw@proxy.example.com/v1",
		}, nil)

		rawErr := errors.New("request to https://alice:top-secret-pw@proxy.example.com/v1?key=" + url.QueryEscape(apiKey) + " failed for " + apiKey)
		redacted := a.redactError(rawErr)
		require.NotNil(t, redacted)
		require.NotContains(t, redacted.Error(), apiKey)
		require.NotContains(t, redacted.Error(), url.QueryEscape(apiKey))
		require.NotContains(t, redacted.Error(), "top-secret-pw")

		// 即使 APIKey 为空（如本地网关或仅代理认证），也必须脱敏 BaseURL 密码。
		aNoKey := New(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			BaseURL:  "https://bob:proxy-pass-999@gateway.example.com/v1",
		}, nil)
		redactedNoKey := aNoKey.redactError(errors.New("dial https://bob:proxy-pass-999@gateway.example.com/v1 failed"))
		require.NotContains(t, redactedNoKey.Error(), "proxy-pass-999")
	})
}

// P1-9: 三家自定义 BaseURL 规范化
func TestP19CustomBaseURLNormalization(t *testing.T) {
	t.Run("normalize helpers", func(t *testing.T) {
		require.Equal(t, "https://proxy.example.com", normalizeAnthropicBaseURL("https://proxy.example.com/v1"))
		require.Equal(t, "https://proxy.example.com", normalizeAnthropicBaseURL("https://proxy.example.com/v1/"))
		require.Equal(t, "https://proxy.example.com/anthropic", normalizeAnthropicBaseURL("https://proxy.example.com/anthropic/v1/"))
		require.Equal(t, "https://proxy.example.com/v1", normalizeAnthropicBaseURL("https://proxy.example.com/v1/v1"))
		require.Equal(t, "https://proxy.example.com?tenant=a", normalizeAnthropicBaseURL("https://proxy.example.com/v1?tenant=a"))

		gBase, gVer := normalizeGeminiBaseURL("https://proxy.example.com/v1beta")
		require.Equal(t, "https://proxy.example.com/", gBase)
		require.Equal(t, "v1beta", gVer)

		gBase, gVer = normalizeGeminiBaseURL("https://proxy.example.com/gemini/v1/")
		require.Equal(t, "https://proxy.example.com/gemini/", gBase)
		require.Equal(t, "v1", gVer)

		gBase, gVer = normalizeGeminiBaseURL("https://proxy.example.com/gemini")
		require.Equal(t, "https://proxy.example.com/gemini/", gBase)
		require.Equal(t, "", gVer)

		require.Equal(t, "https://azure.example.com/openai/deployments/gpt4/?api-version=2024-10-21",
			normalizeOpenAIBaseURL("https://azure.example.com/openai/deployments/gpt4?api-version=2024-10-21"))
		require.Equal(t, "https://proxy.example.com/v1/",
			normalizeOpenAIBaseURL("https://proxy.example.com/v1"))
	})

	t.Run("anthropic /v1 baseURL sends /v1/messages without double /v1/v1", func(t *testing.T) {
		var capturedPath, capturedQuery string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedPath = r.URL.Path
			capturedQuery = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"m1","type":"message","role":"assistant","model":"claude-sonnet-4-5","content":[{"type":"text","text":"OK"}],"stop_reason":"end_turn"}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-test",
			BaseURL:  srv.URL + "/v1?tenant=a",
			Model:    "claude-sonnet-4-5",
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		_, err := a.callAnthropic(context.Background(), "hi", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "/v1/messages", capturedPath)
		require.Equal(t, "tenant=a", capturedQuery)
	})

	t.Run("gemini /v1beta baseURL sends /v1beta/models/... without double version", func(t *testing.T) {
		var capturedPath string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]},"finishReason":"STOP"}]}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   "AIza-test",
			BaseURL:  srv.URL + "/v1beta",
			Model:    "gemini-2.5-flash",
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		_, err := a.callGemini(context.Background(), "hi", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "/v1beta/models/gemini-2.5-flash:generateContent", capturedPath)
	})

	t.Run("openai baseURL with query string preserves query parameter", func(t *testing.T) {
		var capturedPath, capturedQuery string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedPath = r.URL.Path
			capturedQuery = r.URL.RawQuery
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-test",
			BaseURL:  srv.URL + "/openai/deployments/gpt4?api-version=2024-10-21",
			Model:    "gpt-4o-mini",
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		_, err := a.callOpenAI(context.Background(), "hi", "", "", "", 256)
		require.NoError(t, err)
		require.Equal(t, "/openai/deployments/gpt4/chat/completions", capturedPath)
		require.Equal(t, "api-version=2024-10-21", capturedQuery)
	})
}

// P1-10: llm.Probe 提高 maxOutputTokens 至 512 + 显式 off 推理等级；geminiBudgetThinkingConfig <=128 返回 ThinkingBudget:0
func TestP110ProbeBudgetAndGeminiSmallBudgetThinkingOff(t *testing.T) {
	t.Run("geminiBudgetThinkingConfig returns ThinkingBudget=0 when maxOutputTokens <= 128", func(t *testing.T) {
		for _, limit := range []int64{16, 64, 128} {
			cfg := geminiBudgetThinkingConfig(1024, limit)
			require.NotNil(t, cfg, "maxOutputTokens=%d must not return nil", limit)
			require.NotNil(t, cfg.ThinkingBudget)
			require.Equal(t, int32(0), *cfg.ThinkingBudget)
		}
	})

	t.Run("Probe sends maxOutputTokens >= 256 and explicit off thinking", func(t *testing.T) {
		var captured map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			require.NoError(t, json.NewDecoder(r.Body).Decode(&captured))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]},"finishReason":"STOP"}]}`))
		}))
		defer srv.Close()

		// 即使传入 high 推理配置与上下文最低档位，Probe 仍必须强制 off 且 maxOutputTokens >= 256。
		ctx := agent.WithMinimumReasoningEffort(context.Background(), config.ReasoningEffortHigh)
		res, err := ProbeWithHTTPClient(ctx, config.ResolvedLLMConfig{
			Provider:        config.ProviderGemini,
			APIKey:          "AIza-probe",
			BaseURL:         srv.URL + "/",
			Model:           "gemini-2.5-flash",
			ReasoningEffort: config.ReasoningEffortHigh,
		}, srv.Client())
		require.NoError(t, err)
		require.Equal(t, "gemini-2.5-flash", res.Model)

		genCfg, ok := captured["generationConfig"].(map[string]any)
		require.True(t, ok)
		maxTok, _ := genCfg["maxOutputTokens"].(float64)
		require.GreaterOrEqual(t, maxTok, float64(256))
		require.LessOrEqual(t, maxTok, float64(512))
		thinking, ok := genCfg["thinkingConfig"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, float64(0), thinking["thinkingBudget"])
	})
}

// P1-11: callGemini 有界多步降级、收紧 isGeminiThinkingUnsupported、nil 安全文本提取
func TestP111GeminiMultiStepFallbackAndNilSafeExtraction(t *testing.T) {
	t.Run("isGeminiThinkingUnsupported does not false-match responseJsonSchema unknown name", func(t *testing.T) {
		schemaErr := genai.APIError{
			Code:    http.StatusBadRequest,
			Status:  "INVALID_ARGUMENT",
			Message: `Invalid JSON payload received. Unknown name "responseJsonSchema" at 'generation_config': Cannot find field.`,
		}
		require.False(t, isGeminiThinkingUnsupported(schemaErr))
		require.True(t, isGeminiSchemaUnsupported(schemaErr))
	})

	t.Run("callGemini independently strips responseJsonSchema then responseMimeType while keeping thinkingConfig", func(t *testing.T) {
		validRuleJSON := `{"content":"# Rule\nCheck nil.","summary":"Check nil","route_terms":["nil"]}`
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
				_, _ = w.Write([]byte(`{"error":{"code":400,"status":"INVALID_ARGUMENT","message":"Unknown name \"responseJsonSchema\" at generation_config"}}`))
			case 2:
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error":{"code":422,"status":"INVALID_ARGUMENT","message":"responseMimeType application/json is not supported"}}`))
			default:
				respBytes := mustMarshalJSON(t, map[string]any{
					"candidates": []map[string]any{{
						"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": validRuleJSON}}},
						"finishReason": "STOP",
					}},
				})
				_, _ = w.Write(respBytes)
			}
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider:        config.ProviderGemini,
			APIKey:          "AIza-test",
			BaseURL:         srv.URL + "/",
			Model:           "gemini-2.5-flash",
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
		require.Contains(t, res.Output, "Check nil.")
		require.Len(t, payloads, 3)

		gen1 := payloads[0]["generationConfig"].(map[string]any)
		require.Contains(t, gen1, "thinkingConfig")
		require.Contains(t, gen1, "responseJsonSchema")
		require.Contains(t, gen1, "responseMimeType")

		gen2 := payloads[1]["generationConfig"].(map[string]any)
		require.Contains(t, gen2, "thinkingConfig", "thinkingConfig must stay when only responseJsonSchema is rejected")
		require.NotContains(t, gen2, "responseJsonSchema")
		require.Contains(t, gen2, "responseMimeType")

		gen3 := payloads[2]["generationConfig"].(map[string]any)
		require.Contains(t, gen3, "thinkingConfig")
		require.NotContains(t, gen3, "responseJsonSchema")
		require.NotContains(t, gen3, "responseMimeType")
	})

	t.Run("extractGeminiText safely handles nil candidates, nil content, nil parts, and skips thought parts", func(t *testing.T) {
		require.Equal(t, "", extractGeminiText(nil))
		require.Equal(t, "", extractGeminiText(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{nil}}))
		require.Equal(t, "", extractGeminiText(&genai.GenerateContentResponse{Candidates: []*genai.Candidate{{Content: nil}}}))
		require.Equal(t, "answer", extractGeminiText(&genai.GenerateContentResponse{
			Candidates: []*genai.Candidate{{
				Content: &genai.Content{
					Parts: []*genai.Part{
						nil,
						{Thought: true, Text: "internal reasoning"},
						{Text: "ans"},
						{Text: "wer"},
					},
				},
			}},
		}))

		// 畸形代理返回 {"candidates":[null]} 时不得 nil panic，应返回明确无文本错误。
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"candidates":[null]}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderGemini,
			APIKey:   "AIza-test",
			BaseURL:  srv.URL + "/",
			Model:    "gemini-2.5-flash",
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		_, err := a.callGemini(context.Background(), "hi", "", "", 256)
		require.Error(t, err)
		require.Contains(t, err.Error(), "no text content")
	})
}

// P1-12: 单次尝试有界超时重试与外层阶段超时立即终止并保留 InvocationDiagnosticError
func TestP112PerAttemptTimeoutRetryAndOuterDeadlineDiagnostic(t *testing.T) {
	t.Run("retries single hung attempt after per-attempt timeout and succeeds", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if calls.Add(1) == 1 {
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[\"t\"]}"},"finish_reason":"stop"}]}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-test",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  10,
			Retry:    config.RetryConfig{MaxRetries: 2, InitialInterval: 1, MaxInterval: 1},
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		a.perAttemptTimeout = 80 * time.Millisecond

		res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, `"ok"`)
		require.Equal(t, int32(2), calls.Load())
	})

	t.Run("outer stage context expiration stops immediately and preserves InvocationDiagnosticError", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-test",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  10,
			Retry:    config.RetryConfig{MaxRetries: 5, InitialInterval: 1, MaxInterval: 5},
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()
		a.perAttemptTimeout = 5 * time.Second

		stageCtx, cancel := context.WithTimeout(context.Background(), 90*time.Millisecond)
		defer cancel()

		_, err := a.InvokeStructured(stageCtx, agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.Error(t, err)
		require.Equal(t, int32(1), calls.Load(), "must terminate immediately when outer stage context expires")
		var diagErr *agent.DiagnosticError
		require.ErrorAs(t, err, &diagErr, "outer stage timeout must preserve DiagnosticError")
		require.Equal(t, agent.DiagnosticInvocationFailed, diagErr.Kind)
	})

	t.Run("deriveAttemptContext reuses parent directly when remaining <= budget", func(t *testing.T) {
		a := New(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-test",
			Model:    "gpt-4o-mini",
			Timeout:  10,
		}, nil)
		a.perAttemptTimeout = 5 * time.Second

		parentShort, cancelShort := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancelShort()
		attemptShort, cancelAttemptShort, _ := a.deriveAttemptContext(parentShort)
		defer cancelAttemptShort()
		require.Equal(t, parentShort, attemptShort, "must reuse parent context directly when remaining <= budget")

		parentLong, cancelLong := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelLong()
		attemptLong, cancelAttemptLong, dur := a.deriveAttemptContext(parentLong)
		defer cancelAttemptLong()
		require.NotEqual(t, parentLong, attemptLong, "must derive bounded child context when remaining > budget")
		require.Equal(t, 5*time.Second, dur)
	})
}

// P1-13: OpenAI max_completion_tokens -> max_tokens 降级、16384->8192->4096 阶梯与 *Agent 缓存、parseRetryAfter 防护
func TestP113OpenAILegacyMaxTokensLadderCachingAndRetryAfterBounds(t *testing.T) {
	validRuleJSON := `{"content":"# Rule\nUse explicit timeouts.","summary":"Explicit timeouts","route_terms":["timeout"]}`

	t.Run("openai falls back max_completion_tokens -> max_tokens and caches downgrade on Agent", func(t *testing.T) {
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
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":{"message":"Unrecognized request argument supplied: max_completion_tokens","type":"invalid_request_error"}}`))
				return
			}
			_, _ = w.Write(mustMarshalJSON(t, map[string]any{
				"id":     "c1",
				"object": "chat.completion",
				"choices": []map[string]any{{
					"index":         0,
					"message":       map[string]any{"role": "assistant", "content": validRuleJSON},
					"finish_reason": "stop",
				}},
			}))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-legacy",
			BaseURL:  srv.URL + "/v1",
			Model:    "legacy-chat",
			Timeout:  15,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "first",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Len(t, payloads, 2)
		require.Contains(t, payloads[0], "max_completion_tokens")
		require.NotContains(t, payloads[1], "max_completion_tokens")
		require.Equal(t, float64(16384), payloads[1]["max_tokens"])

		// 第二次调用直接复用缓存，跳过 400 探测，仅发 1 次请求且使用 max_tokens。
		_, err = a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "second",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Len(t, payloads, 3)
		require.NotContains(t, payloads[2], "max_completion_tokens")
		require.Equal(t, float64(16384), payloads[2]["max_tokens"])
	})

	t.Run("adaptive max_tokens steps down 16384 -> 8192 -> 4096 and caches 4096 on Agent", func(t *testing.T) {
		var observed []int64
		var mu sync.Mutex
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body struct {
				MaxTokens int64 `json:"max_tokens"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			mu.Lock()
			observed = append(observed, body.MaxTokens)
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			if body.MaxTokens > 4096 {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens exceeds maximum allowed limit of 4096"}}`))
				return
			}
			_, _ = w.Write(mustMarshalJSON(t, map[string]any{
				"id":          "m-4096",
				"type":        "message",
				"role":        "assistant",
				"model":       "claude-3-haiku",
				"content":     []map[string]any{{"type": "text", "text": validRuleJSON}},
				"stop_reason": "end_turn",
			}))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-test",
			BaseURL:  srv.URL,
			Model:    "claude-3-haiku",
			Timeout:  15,
		}, nil, srv.Client())
		a.limiter = newLLMLimiter()

		_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "first",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Equal(t, []int64{16384, 8192, 4096}, observed)

		// 后续调用应直接从已验证上限 4096 开始，不再触发 16384/8192 两次 400。
		_, err = a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "second",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Equal(t, []int64{16384, 8192, 4096, 4096}, observed)
	})

	t.Run("parseRetryAfter rejects NaN, Inf, negatives and clamps extreme values before multiplication", func(t *testing.T) {
		now := time.Now()
		require.Equal(t, time.Duration(0), parseRetryAfter("NaN", now))
		require.Equal(t, time.Duration(0), parseRetryAfter("+Inf", now))
		require.Equal(t, time.Duration(0), parseRetryAfter("-Inf", now))
		require.Equal(t, time.Duration(0), parseRetryAfter("-10", now))
		require.Equal(t, maxRetryAfterDuration, parseRetryAfter("1e15", now))
		require.Equal(t, maxRetryAfterDuration, parseRetryAfter("99999999999999999", now))
		require.Equal(t, 5*time.Second, parseRetryAfter("5", now))
	})
}
