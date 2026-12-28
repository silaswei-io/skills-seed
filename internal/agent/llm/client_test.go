package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/stretchr/testify/require"
)

func TestOpenAIInvokeStructuredPassesDynamicJSONSchema(t *testing.T) {
	var capturedAuth string
	var capturedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/chat/completions", r.URL.Path)
		capturedAuth = r.Header.Get("Authorization")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &capturedBody))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-test",
			"object": "chat.completion",
			"created": 1700000000,
			"model": "gpt-4o-mini",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": "{\"content\":\"# Rule\\nAlways wrap errors.\",\"summary\":\"Error wrapping rule\",\"route_terms\":[\"errors\"]}"
				},
				"finish_reason": "stop"
			}],
			"usage": {"prompt_tokens": 120, "completion_tokens": 35, "total_tokens": 155}
		}`))
	}))
	defer srv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderOpenAI,
		APIKey:   "sk-openai-test-1234",
		BaseURL:  srv.URL + "/v1",
		Model:    "gpt-4o-mini",
		Timeout:  30,
	}, nil, srv.Client())

	require.True(t, a.IsAvailable())
	res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
		Operation:      "OptimizeRule",
		Prompt:         "Optimize this rule",
		OutputContract: aicontract.ContractOptimizeRule,
	})
	require.NoError(t, err)
	require.Equal(t, "Bearer sk-openai-test-1234", capturedAuth)
	require.Contains(t, res.Output, "Always wrap errors.")

	rf, ok := capturedBody["response_format"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "json_schema", rf["type"])
	js, ok := rf["json_schema"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, js["strict"])
	require.NotEmpty(t, js["schema"])
}

func TestOpenAICompatibleGatewayFallbackFromJSONSchemaToJSONObject(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		rf, _ := payload["response_format"].(map[string]any)

		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			require.Equal(t, "json_schema", rf["type"])
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"response_format type json_schema is not supported","type":"invalid_request_error"}}`))
			return
		}
		require.Equal(t, "json_object", rf["type"])
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-deepseek",
			"object": "chat.completion",
			"created": 1700000000,
			"model": "deepseek-chat",
			"choices": [{
				"index": 0,
				"message": {
					"role": "assistant",
					"content": "{\"content\":\"# Workflow\\n1. Run tests\",\"summary\":\"Test workflow\",\"route_terms\":[\"tests\"]}"
				},
				"finish_reason": "stop"
			}],
			"usage": {"prompt_tokens": 80, "completion_tokens": 25, "total_tokens": 105}
		}`))
	}))
	defer srv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderOpenAI,
		APIKey:   "sk-deepseek-key",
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
	require.Equal(t, int32(2), calls.Load())
	require.Contains(t, res.Output, "Run tests")
}

func TestAnthropicInvokeStructuredAndProxyFallback(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/messages", r.URL.Path)
		require.Equal(t, "sk-ant-test-key", r.Header.Get("x-api-key"))
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)

		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			require.NotNil(t, payload["output_config"])
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"output_config: Extra inputs are not permitted"}}`))
			return
		}
		require.Nil(t, payload["output_config"])
		_, _ = w.Write([]byte(`{
			"id": "msg_test_1",
			"type": "message",
			"role": "assistant",
			"model": "claude-sonnet-4-5",
			"content": [{"type": "text", "text": "{\"content\":\"# Rule\\nNo direct push.\",\"summary\":\"Git rule\",\"route_terms\":[\"git\"]}"}],
			"stop_reason": "end_turn",
			"usage": {"input_tokens": 90, "output_tokens": 30}
		}`))
	}))
	defer srv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderAnthropic,
		APIKey:   "sk-ant-test-key",
		BaseURL:  srv.URL,
		Model:    "claude-sonnet-4-5",
		Timeout:  30,
	}, nil, srv.Client())

	res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
		Operation:      "OptimizeRule",
		Prompt:         "Optimize rule",
		OutputContract: aicontract.ContractOptimizeRule,
	})
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load())
	require.Contains(t, res.Output, "No direct push.")
}

func TestGeminiInvokeStructuredPassesDynamicResponseJsonSchema(t *testing.T) {
	var capturedKey string
	var capturedBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Contains(t, r.URL.Path, "models/gemini-2.5-flash:generateContent")
		capturedKey = r.Header.Get("x-goog-api-key")
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &capturedBody))

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"candidates": [{
				"content": {
					"role": "model",
					"parts": [{"text": "{\"content\":\"# Rule\\nUse context.Context.\",\"summary\":\"Context rule\",\"route_terms\":[\"context\"]}"}]
				},
				"finishReason": "STOP"
			}],
			"usageMetadata": {"promptTokenCount": 75, "candidatesTokenCount": 20, "totalTokenCount": 95}
		}`))
	}))
	defer srv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderGemini,
		APIKey:   "AIzaGeminiTestKey1234",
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
	require.Equal(t, "AIzaGeminiTestKey1234", capturedKey)
	require.Contains(t, res.Output, "Use context.Context.")

	genCfg, ok := capturedBody["generationConfig"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "application/json", genCfg["responseMimeType"])
	require.NotNil(t, genCfg["responseJsonSchema"])
}

func TestRateLimitRetryAndAuthErrorRedaction(t *testing.T) {
	t.Run("retries HTTP 429 and recovers", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if calls.Add(1) == 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":{"message":"Rate limit exceeded","type":"rate_limit_error"}}`))
				return
			}
			_, _ = w.Write([]byte(`{
				"id": "chatcmpl-retry",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{
					"index": 0,
					"message": {"role": "assistant", "content": "{\"content\":\"ok\",\"summary\":\"s\",\"route_terms\":[]}"},
					"finish_reason": "stop"
				}]
			}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-retry-test",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  30,
			Retry:    config.RetryConfig{MaxRetries: 2, InitialInterval: 1, MaxInterval: 1},
		}, nil, srv.Client())

		var events []agent.RetryInfo
		ctx := agent.WithRetryReporter(context.Background(), func(info agent.RetryInfo) {
			events = append(events, info)
		})
		res, err := a.InvokeStructured(ctx, agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.NoError(t, err)
		require.Contains(t, res.Output, `"ok"`)
		require.Equal(t, int32(2), calls.Load())
		require.NotEmpty(t, events)
	})

	t.Run("does not retry HTTP 401 and redacts secret key", func(t *testing.T) {
		secret := "sk-super-secret-leak-987654321"
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + secret + `"}}`))
		}))
		defer srv.Close()

		a := NewWithHTTPClient(config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   secret,
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
			Timeout:  30,
			Retry:    config.RetryConfig{MaxRetries: 2, InitialInterval: 1, MaxInterval: 1},
		}, nil, srv.Client())

		_, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
			Operation:      "OptimizeRule",
			Prompt:         "test",
			OutputContract: aicontract.ContractOptimizeRule,
		})
		require.Error(t, err)
		require.Equal(t, int32(1), calls.Load())
		require.NotContains(t, err.Error(), secret)
	})
}

func TestResultRepairInlinesInvalidOutputForAPICalls(t *testing.T) {
	var calls atomic.Int32
	var secondPrompt string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &payload)

		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			// 缺少必填字段 content，触发结构化契约校验失败并进入单次修复。
			_, _ = w.Write([]byte(`{
				"id": "chatcmpl-bad",
				"object": "chat.completion",
				"created": 1700000000,
				"model": "gpt-4o-mini",
				"choices": [{
					"index": 0,
					"message": {"role": "assistant", "content": "{\"summary\":\"missing content field\"}"},
					"finish_reason": "stop"
				}]
			}`))
			return
		}
		if len(payload.Messages) > 0 {
			secondPrompt = payload.Messages[0].Content
		}
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-fixed",
			"object": "chat.completion",
			"created": 1700000000,
			"model": "gpt-4o-mini",
			"choices": [{
				"index": 0,
				"message": {"role": "assistant", "content": "{\"content\":\"# Fixed Rule\",\"summary\":\"fixed\",\"route_terms\":[]}"},
				"finish_reason": "stop"
			}]
		}`))
	}))
	defer srv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderOpenAI,
		APIKey:   "sk-repair-test",
		BaseURL:  srv.URL + "/v1",
		Model:    "gpt-4o-mini",
		Timeout:  30,
		Retry:    config.RetryConfig{MaxRetries: 2, InitialInterval: 1, MaxInterval: 1},
	}, nil, srv.Client())

	res, err := a.InvokeStructured(context.Background(), agent.StructuredInvoke{
		Operation:      "OptimizeRule",
		Prompt:         "Optimize rule",
		OutputContract: aicontract.ContractOptimizeRule,
	})
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load())
	require.Contains(t, secondPrompt, "Previous invalid output")
	require.Contains(t, secondPrompt, "missing content field")
	require.Contains(t, res.Output, "# Fixed Rule")
}

func TestOptimizeRuleAndWorkflowInlineSupportingFilesWithoutSubprocess(t *testing.T) {
	repoRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repoRoot, "internal", "auth"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, "internal", "auth", "token.go"), []byte("package auth\nfunc VerifyToken() error { return nil }\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(repoRoot, ".env"), []byte("DB_PASSWORD=top-secret-never-inline\n"), 0o644))

	outsideFile := filepath.Join(t.TempDir(), "outside.txt")
	require.NoError(t, os.WriteFile(outsideFile, []byte("outside-secret-data"), 0o644))
	_ = os.Symlink(outsideFile, filepath.Join(repoRoot, "internal", "auth", "leak.txt"))

	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &payload)
		if len(payload.Messages) > 0 {
			prompts = append(prompts, payload.Messages[0].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id": "chatcmpl-opt",
			"object": "chat.completion",
			"created": 1700000000,
			"model": "gpt-4o-mini",
			"choices": [{
				"index": 0,
				"message": {"role": "assistant", "content": "{\"content\":\"# Clean Markdown\",\"summary\":\"Clean summary\",\"route_terms\":[\"auth\"]}"},
				"finish_reason": "stop"
			}]
		}`))
	}))
	defer srv.Close()

	loader := promptloader.New(config.ProviderOpenAI, "en-US", "")
	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider: config.ProviderOpenAI,
		APIKey:   "sk-opt-test",
		BaseURL:  srv.URL + "/v1",
		Model:    "gpt-4o-mini",
		Timeout:  30,
	}, loader, srv.Client())

	ruleRes, err := a.OptimizeRule(context.Background(), &agent.OptimizeRuleRequest{
		Project: agent.ProjectContext{Name: "demo", RootPath: repoRoot, Language: "go", Mode: "project"},
		Name:    "auth-boundary",
		Paths:   []string{"internal/auth/token.go", ".env", "internal/auth/leak.txt", "../outside.txt"},
		Content: "Do not modify `internal/auth/token.go` without security review.",
	})
	require.NoError(t, err)
	require.Equal(t, "# Clean Markdown", ruleRes.Content)

	wfRes, err := a.OptimizeWorkflow(context.Background(), &agent.OptimizeWorkflowRequest{
		Project: agent.ProjectContext{Name: "demo", RootPath: repoRoot, Language: "go", Mode: "project"},
		Name:    "release-check",
		Content: "Verify `internal/auth/token.go` before tagging.",
	})
	require.NoError(t, err)
	require.Equal(t, "# Clean Markdown", wfRes.Content)

	require.Len(t, prompts, 2)
	for _, p := range prompts {
		require.Contains(t, p, "VerifyToken()")
		require.NotContains(t, p, "top-secret-never-inline")
		require.NotContains(t, p, "outside-secret-data")
		require.False(t, strings.Contains(p, "You may inspect the repository read-only"))
	}
}

func TestProbeAllProviders(t *testing.T) {
	t.Run("openai", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
		}))
		defer srv.Close()
		res, err := ProbeWithHTTPClient(context.Background(), config.ResolvedLLMConfig{
			Provider: config.ProviderOpenAI,
			APIKey:   "sk-probe",
			BaseURL:  srv.URL + "/v1",
			Model:    "gpt-4o-mini",
		}, srv.Client())
		require.NoError(t, err)
		require.Equal(t, config.ProviderOpenAI, res.Provider)
		require.Equal(t, int64(4), res.Usage.TotalTokens)
	})

	t.Run("anthropic", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"m1","type":"message","role":"assistant","content":[{"type":"text","text":"OK"}],"usage":{"input_tokens":3,"output_tokens":1}}`))
		}))
		defer srv.Close()
		res, err := ProbeWithHTTPClient(context.Background(), config.ResolvedLLMConfig{
			Provider: config.ProviderAnthropic,
			APIKey:   "sk-ant-probe",
			BaseURL:  srv.URL,
			Model:    "claude-sonnet-4-5",
		}, srv.Client())
		require.NoError(t, err)
		require.Equal(t, config.ProviderAnthropic, res.Provider)
	})

	t.Run("gemini", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]}}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1,"totalTokenCount":4}}`))
		}))
		defer srv.Close()
		res, err := ProbeWithHTTPClient(context.Background(), config.ResolvedLLMConfig{
			Provider: "google",
			APIKey:   "AIzaProbe",
			BaseURL:  srv.URL + "/",
			Model:    "gemini-2.5-flash",
		}, srv.Client())
		require.NoError(t, err)
		require.Equal(t, config.ProviderGemini, res.Provider)
	})
}
