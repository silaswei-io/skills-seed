package config

import (
	"fmt"
	"strings"
)

const (
	// ProviderOpenAI 表示 OpenAI 及兼容协议（DeepSeek、Qwen、Ollama、OpenRouter、内网网关等）。
	ProviderOpenAI = "openai"
	// ProviderAnthropic 表示 Anthropic Claude Messages API。
	ProviderAnthropic = "anthropic"
	// ProviderGemini 表示 Google Gemini API（接受 google 别名并规范化为 gemini）。
	ProviderGemini = "gemini"

	// DefaultLLMTimeout 是单阶段 LLM 调用默认总预算（秒）。
	DefaultLLMTimeout = 1800
	// DefaultLLMParallelism 是未显式配置时的保守默认 LLM 并发数，保护低并发 API Key 不触发 429 限流。
	DefaultLLMParallelism = 2
	// DefaultLLMMaxTokens 是结构化 LLM 调用的默认输出 token 上限（兼容思考/推理模型与大模块批次）。
	DefaultLLMMaxTokens = 16384
	// DefaultWorkspaceParallelism 是工作区未显式配置时的默认子项目并发学习/扫描数。
	DefaultWorkspaceParallelism = 4

	// ReasoningEffortOff 默认关闭模型深度思考以大幅加速结构化学习（400/422 时自动剥离参数降级重试）。
	ReasoningEffortOff    = "off"
	ReasoningEffortLow    = "low"
	ReasoningEffortMedium = "medium"
	ReasoningEffortHigh   = "high"
	ReasoningEffortAuto   = "auto"

	// DefaultLLMReasoningEffort 是未显式配置时的默认推理/思考强度。
	DefaultLLMReasoningEffort = ReasoningEffortOff
)

// LLMConfig 控制项目级 LLM 提供商、模型、端点、超时、并发与重试策略。
// 出于安全边界要求，项目配置严禁持久化明文 api_key；凭据通过全局 ~/.skills-seed/config.yaml 或环境变量提供。
type LLMConfig struct {
	Provider        string      `yaml:"provider"`                   // openai / anthropic / gemini（google 别名）；留空继承环境变量或全局配置
	BaseURL         string      `yaml:"base_url,omitempty"`         // 可选自定义 API Base URL（兼容网关、自托管代理等）
	Model           string      `yaml:"model"`                      // 可选项目级模型覆盖；留空继承环境变量、全局配置或厂商默认模型
	APIKeyEnv       string      `yaml:"api_key_env,omitempty"`      // 可选自定义读取 API Key 的环境变量名，禁止填明文密钥
	Timeout         int         `yaml:"timeout"`                    // 单阶段总预算（秒），包含排队、执行、退避和结构修复
	Parallelism     int         `yaml:"parallelism"`                // 并发 LLM 调用数，0 表示继承全局配置或使用默认值 2
	MaxTokens       int         `yaml:"max_tokens,omitempty"`       // 单次 LLM 调用默认输出 token 上限，0 表示继承全局配置或使用默认值 16384
	ReasoningEffort string      `yaml:"reasoning_effort,omitempty"` // 推理/思考强度：off / low / medium / high / auto；留空继承全局配置或默认 off
	Retry           RetryConfig `yaml:"retry"`                      // 重试配置
}

// LegacyAgentConfig 仅用于向后兼容反序列化旧仓库 .skills-seed/config.yaml 中的 agent: 历史字段。
// 新配置保存时不再写出该字段。
type LegacyAgentConfig struct {
	Engine           string            `yaml:"engine,omitempty"`
	Commands         map[string]string `yaml:"commands,omitempty"`
	Timeout          int               `yaml:"timeout,omitempty"`
	MaxTurns         int               `yaml:"max_turns,omitempty"`
	AllowUserPlugins bool              `yaml:"allow_user_plugins,omitempty"`
	Parallelism      int               `yaml:"parallelism,omitempty"`
	Model            string            `yaml:"model,omitempty"`
	Retry            RetryConfig       `yaml:"retry,omitempty"`
}

// NormalizeLLMProvider 将 provider 名称归一化为规范值（支持 google -> gemini 别名）。
func NormalizeLLMProvider(provider string) string {
	normalized := strings.ToLower(strings.TrimSpace(provider))
	if normalized == "google" {
		return ProviderGemini
	}
	return normalized
}

// IsSupportedLLMProvider 判断给定名称是否为受支持的内置 LLM 厂商。
func IsSupportedLLMProvider(provider string) bool {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI, ProviderAnthropic, ProviderGemini:
		return true
	default:
		return false
	}
}

// ValidateLLMProvider 校验显式指定的 provider（允许空值，表示继承全局或环境变量）。
func ValidateLLMProvider(provider string) error {
	trimmed := strings.TrimSpace(provider)
	if trimmed == "" {
		return nil
	}
	if !IsSupportedLLMProvider(trimmed) {
		return fmt.Errorf("unsupported LLM provider %q (supported: openai, anthropic, gemini)", trimmed)
	}
	return nil
}

// NormalizeLLMReasoningEffort 将 reasoning_effort 归一化为小写去空白字符串。
func NormalizeLLMReasoningEffort(effort string) string {
	return strings.ToLower(strings.TrimSpace(effort))
}

// IsSupportedLLMReasoningEffort 判断给定推理/思考强度是否为受支持取值（off/low/medium/high/auto）。
func IsSupportedLLMReasoningEffort(effort string) bool {
	switch NormalizeLLMReasoningEffort(effort) {
	case ReasoningEffortOff, ReasoningEffortLow, ReasoningEffortMedium, ReasoningEffortHigh, ReasoningEffortAuto:
		return true
	default:
		return false
	}
}

// ValidateLLMReasoningEffort 校验显式指定的 reasoning_effort（允许空值，表示继承全局或默认值 off）。
func ValidateLLMReasoningEffort(effort string) error {
	trimmed := strings.TrimSpace(effort)
	if trimmed == "" {
		return nil
	}
	if !IsSupportedLLMReasoningEffort(trimmed) {
		return fmt.Errorf("unsupported LLM reasoning_effort %q (supported: off, low, medium, high, auto)", trimmed)
	}
	return nil
}

// DefaultBaseURLForProvider 返回指定内置厂商的官方默认 API Origin（用于跨主机全局 Key 保护校验）。
func DefaultBaseURLForProvider(provider string) string {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI:
		return "https://api.openai.com"
	case ProviderAnthropic:
		return "https://api.anthropic.com"
	case ProviderGemini:
		return "https://generativelanguage.googleapis.com"
	default:
		return ""
	}
}

// DefaultModelForProvider 返回指定内置厂商的默认模型名称。
func DefaultModelForProvider(provider string) string {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI:
		return "gpt-4o-mini"
	case ProviderAnthropic:
		return "claude-sonnet-4-5"
	case ProviderGemini:
		return "gemini-2.5-flash"
	default:
		return ""
	}
}

// ProviderAPIKeyEnvVar 返回厂商默认读取 API Key 的环境变量名。
func ProviderAPIKeyEnvVar(provider string) string {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI:
		return "OPENAI_API_KEY"
	case ProviderAnthropic:
		return "ANTHROPIC_API_KEY"
	case ProviderGemini:
		return "GEMINI_API_KEY"
	default:
		return ""
	}
}

// ProviderBaseURLEnvVar 返回厂商可选的 Base URL 环境变量名。
func ProviderBaseURLEnvVar(provider string) string {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI:
		return "OPENAI_BASE_URL"
	case ProviderAnthropic:
		return "ANTHROPIC_BASE_URL"
	case ProviderGemini:
		return "GEMINI_BASE_URL"
	default:
		return ""
	}
}

// isLegacyCLIEngine 判断旧配置 agent.engine 是否为已移除的本机 CLI 引擎名。
func isLegacyCLIEngine(engine string) bool {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "claude", "codex", "agent":
		return true
	default:
		return false
	}
}
