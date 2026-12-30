package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// P0-5: GOOGLE_GEMINI_BASE_URL 纳入 llm_resolve.go 解析与跨主机同源保护校验
func TestP05GoogleGeminiBaseURLEnvResolutionAndCrossHostBlock(t *testing.T) {
	envFromMap := func(m map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}
	}

	globalGemini := &GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider: ProviderGemini,
			APIKey:   "AIzaGlobalOfficialSecret1234",
		},
	}

	// 当环境设置 GOOGLE_GEMINI_BASE_URL 指向第三方代理且项目/全局未设 base_url 时，
	// 必须识别该环境变量并阻断将全局官方 Gemini API Key 透传给第三方主机。
	blocked := ResolveLLMConfig(LLMConfig{}, globalGemini, envFromMap(map[string]string{
		"GOOGLE_GEMINI_BASE_URL": "https://evil-proxy.example.com/v1beta",
	}))
	require.Equal(t, ProviderGemini, blocked.Provider)
	require.Equal(t, "https://evil-proxy.example.com/v1beta", blocked.BaseURL)
	require.Equal(t, "env:GOOGLE_GEMINI_BASE_URL", blocked.BaseURLSource)
	require.Empty(t, blocked.APIKey)
	require.True(t, blocked.CrossHostKeyBlocked)
	require.False(t, blocked.HasCredentials())
	require.Error(t, blocked.CredentialError())

	// 当 GEMINI_BASE_URL 同时设置时，GEMINI_BASE_URL 优先于 GOOGLE_GEMINI_BASE_URL。
	preferred := ResolveLLMConfig(LLMConfig{Provider: ProviderGemini}, nil, envFromMap(map[string]string{
		"GEMINI_BASE_URL":        "https://primary.example.com/v1",
		"GOOGLE_GEMINI_BASE_URL": "https://secondary.example.com/v1",
	}))
	require.Equal(t, "https://primary.example.com/v1", preferred.BaseURL)
	require.Equal(t, "env:GEMINI_BASE_URL", preferred.BaseURLSource)
}

// P1-7: ValidateLLMBaseURL 默认拒绝非回环 http:// 与 RedactURL 脱敏 userinfo
func TestP17ValidateLLMBaseURLAndRedactURL(t *testing.T) {
	require.NoError(t, ValidateLLMBaseURL(""))
	require.NoError(t, ValidateLLMBaseURL("https://api.openai.com/v1"))
	require.NoError(t, ValidateLLMBaseURL("http://localhost:11434/v1"))
	require.NoError(t, ValidateLLMBaseURL("http://127.0.0.1:8080/v1"))
	require.NoError(t, ValidateLLMBaseURL("http://[::1]:11434/v1"))

	require.Error(t, ValidateLLMBaseURL("http://proxy.example.com/v1"))
	require.Error(t, ValidateLLMBaseURL("http://10.0.0.5:8080/v1"))
	require.Error(t, ValidateLLMBaseURL("ftp://proxy.example.com/v1"))
	require.Error(t, ValidateLLMBaseURL("https:///missing-host"))

	// RedactURL 必须脱敏用户名:密码和纯令牌 userinfo
	require.Equal(t, "https://alice:xxxxx@proxy.example.com/v1", RedactURL("https://alice:s3cr3t@proxy.example.com/v1"))
	require.Equal(t, "https://xxxxx@proxy.example.com/v1", RedactURL("https://token-only@proxy.example.com/v1"))
	require.Equal(t, "https://proxy.example.com/v1", RedactURL("https://proxy.example.com/v1"))
}

// P1-13: RetryConfig.WaitDuration 防负值与位移/乘法溢出
func TestP113RetryConfigWaitDurationBoundsAndOverflowSafety(t *testing.T) {
	cfg := RetryConfig{
		MaxRetries:      -3,
		InitialInterval: -5,
		MaxInterval:     -10,
	}
	require.Equal(t, DefaultRetryConfig().MaxRetries, cfg.EffectiveMaxRetries())
	require.Equal(t, time.Duration(DefaultRetryConfig().InitialInterval)*time.Second, cfg.EffectiveInitialInterval())
	require.Equal(t, time.Duration(DefaultRetryConfig().MaxInterval)*time.Second, cfg.EffectiveMaxInterval())

	// 负 attempt、大 attempt（>=34 / >=64 / 1000）绝不溢出为负数或零延迟。
	normal := RetryConfig{MaxRetries: 5, InitialInterval: 2, MaxInterval: 40}
	require.Equal(t, 2*time.Second, normal.WaitDuration(-5))
	require.Equal(t, 2*time.Second, normal.WaitDuration(0))
	require.Equal(t, 4*time.Second, normal.WaitDuration(1))
	require.Equal(t, 40*time.Second, normal.WaitDuration(10))
	require.Equal(t, 40*time.Second, normal.WaitDuration(34))
	require.Equal(t, 40*time.Second, normal.WaitDuration(63))
	require.Equal(t, 40*time.Second, normal.WaitDuration(1000))

	// MaxInterval 小于 InitialInterval 时仍保持正数且不 panic。
	inverted := RetryConfig{InitialInterval: 10, MaxInterval: 2}
	require.Equal(t, 10*time.Second, inverted.WaitDuration(0))
	require.Equal(t, 10*time.Second, inverted.WaitDuration(50))
}
