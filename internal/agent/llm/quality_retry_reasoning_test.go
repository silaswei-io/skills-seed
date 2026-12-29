package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestEffectiveReasoningEffortEscalatesOffToLowAndPreservesHigherExplicitLevels(t *testing.T) {
	retryCtx := agent.WithMinimumReasoningEffort(context.Background(), config.ReasoningEffortLow)

	require.Equal(t, config.ReasoningEffortLow, agent.EffectiveReasoningEffort(retryCtx, config.ReasoningEffortOff))
	require.Equal(t, config.ReasoningEffortLow, agent.EffectiveReasoningEffort(retryCtx, ""))
	require.Equal(t, config.ReasoningEffortLow, agent.EffectiveReasoningEffort(retryCtx, config.ReasoningEffortLow))
	require.Equal(t, config.ReasoningEffortMedium, agent.EffectiveReasoningEffort(retryCtx, config.ReasoningEffortMedium))
	require.Equal(t, config.ReasoningEffortHigh, agent.EffectiveReasoningEffort(retryCtx, config.ReasoningEffortHigh))
	require.Equal(t, config.ReasoningEffortAuto, agent.EffectiveReasoningEffort(retryCtx, config.ReasoningEffortAuto))

	// 无定向重试上下文时保持默认 off。
	require.Equal(t, config.ReasoningEffortOff, agent.EffectiveReasoningEffort(context.Background(), config.ReasoningEffortOff))
}

func TestOpenAIAndAnthropicQualityRetryEscalationRespects400FallbackAndExplicitConfig(t *testing.T) {
	// 1. OpenAI: off + quality retry ctx -> 发送 reasoning_effort="low"，遇 400 不支持自动降级重试成功。
	var openAICalls int32
	var seenEfforts []string
	openAISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		eff, _ := body["reasoning_effort"].(string)
		seenEfforts = append(seenEfforts, eff)

		n := atomic.AddInt32(&openAICalls, 1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 && eff == "low" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported parameter: reasoning_effort is not supported by this model"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"chatcmpl-1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer openAISrv.Close()

	a := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider:        config.ProviderOpenAI,
		APIKey:          "sk-test",
		BaseURL:         openAISrv.URL,
		Model:           "gpt-4o-mini",
		ReasoningEffort: config.ReasoningEffortOff,
		Timeout:         10,
	}, nil, openAISrv.Client())

	retryCtx := agent.WithMinimumReasoningEffort(context.Background(), config.ReasoningEffortLow)
	res, err := a.InvokeStructured(retryCtx, agent.StructuredInvoke{Operation: "quality-retry-test", Prompt: "return json"})
	require.NoError(t, err)
	require.Contains(t, res.Output, `"ok":true`)
	require.Equal(t, []string{"low", ""}, seenEfforts, "off->low escalation must fire on retry and cleanly strip on 400")

	// 2. 用户显式配置 high 时，定向自愈重试必须保留 high 绝不降为 low。
	seenEfforts = nil
	atomic.StoreInt32(&openAICalls, 0)
	highAgent := NewWithHTTPClient(config.ResolvedLLMConfig{
		Provider:        config.ProviderOpenAI,
		APIKey:          "sk-test",
		BaseURL:         openAISrv.URL,
		Model:           "o3",
		ReasoningEffort: config.ReasoningEffortHigh,
		Timeout:         10,
	}, nil, openAISrv.Client())
	_, err = highAgent.InvokeStructured(retryCtx, agent.StructuredInvoke{Operation: "quality-retry-high", Prompt: "return json"})
	require.NoError(t, err)
	require.Equal(t, []string{"high"}, seenEfforts, "explicit higher reasoning_effort must be preserved")
}
