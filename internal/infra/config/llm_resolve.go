package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
)

const (
	EnvSkillsSeedAPIKey               = "SKILLS_SEED_API_KEY"
	EnvSkillsSeedProvider             = "SKILLS_SEED_PROVIDER"
	EnvSkillsSeedBaseURL              = "SKILLS_SEED_BASE_URL"
	EnvSkillsSeedModel                = "SKILLS_SEED_MODEL"
	EnvSkillsSeedLLMParallelism       = "SKILLS_SEED_LLM_PARALLELISM"
	EnvSkillsSeedMaxTokens            = "SKILLS_SEED_MAX_TOKENS"
	EnvSkillsSeedLLMReasoningEffort   = "SKILLS_SEED_LLM_REASONING_EFFORT"
	EnvSkillsSeedWorkspaceParallelism = "SKILLS_SEED_WORKSPACE_PARALLELISM"
)

// ResolvedLLMConfig 表示按「环境变量 > 项目配置 > 全局配置」三级合并后的最终有效 LLM 运行配置及来源。
type ResolvedLLMConfig struct {
	Provider                string
	ProviderSource          string
	APIKey                  string
	APIKeySource            string
	BaseURL                 string
	BaseURLSource           string
	Model                   string
	ModelSource             string
	Timeout                 int
	Parallelism             int
	ParallelismSource       string
	MaxTokens               int
	MaxTokensSource         string
	ReasoningEffort         string
	ReasoningEffortSource   string
	Retry                   RetryConfig
	CrossHostKeyBlocked     bool
	CrossHostKeyBlockReason string
}

// EffectiveParallelism 返回解析后的有效 LLM 并发上限（未显式配置时回落至保守默认值 2）。
func (r ResolvedLLMConfig) EffectiveParallelism() int {
	if r.Parallelism > 0 {
		return r.Parallelism
	}
	return DefaultLLMParallelism
}

// EffectiveMaxTokens 返回解析后的有效单次输出 token 上限（未显式配置时回落至 16384）。
func (r ResolvedLLMConfig) EffectiveMaxTokens() int {
	if r.MaxTokens > 0 {
		return r.MaxTokens
	}
	return DefaultLLMMaxTokens
}

// EffectiveReasoningEffort 返回解析后的有效推理/思考强度（未显式配置或非法值时回落至默认 off）。
func (r ResolvedLLMConfig) EffectiveReasoningEffort() string {
	if v := NormalizeLLMReasoningEffort(r.ReasoningEffort); IsSupportedLLMReasoningEffort(v) {
		return v
	}
	return DefaultLLMReasoningEffort
}

// HasCredentials 判断当前解析结果是否具备发起 LLM 调用的凭据。
// OpenAI 兼容模式指向本机回环地址（如 Ollama）时允许免 API Key。
func (r ResolvedLLMConfig) HasCredentials() bool {
	if strings.TrimSpace(r.Provider) == "" {
		return false
	}
	if strings.TrimSpace(r.APIKey) != "" {
		return true
	}
	return NormalizeLLMProvider(r.Provider) == ProviderOpenAI && IsLoopbackBaseURL(r.BaseURL)
}

// CrossHostCredentialError 表示因跨主机 API Key 保护阻断全局凭据透传的错误。
type CrossHostCredentialError struct {
	Reason string
}

func (e *CrossHostCredentialError) Error() string {
	if strings.TrimSpace(e.Reason) != "" {
		return e.Reason
	}
	return i18n.GetWithParams("ConfigCrossHostKeyBlockedGeneric", map[string]interface{}{
		"EnvVar": EnvSkillsSeedAPIKey,
	})
}

// UIErrorDetail 提供结构化终端错误块信息。
func (e *CrossHostCredentialError) UIErrorDetail() (title, cause, diagnostics string, hints []string) {
	return i18n.Get("UIErrorTitleCrossHostKey"),
		e.Error(),
		"",
		[]string{i18n.Get("UIErrorHintCrossHostKey")}
}

// CredentialError 在因跨主机 Key 保护而阻断全局 API Key 透传且未提供项目/环境变量凭据时返回明确错误。
func (r ResolvedLLMConfig) CredentialError() error {
	if r.CrossHostKeyBlocked && !r.HasCredentials() {
		reason := strings.TrimSpace(r.CrossHostKeyBlockReason)
		if reason == "" {
			reason = i18n.GetWithParams("ConfigCrossHostKeyBlockedGeneric", map[string]interface{}{
				"EnvVar": EnvSkillsSeedAPIKey,
			})
		}
		return &CrossHostCredentialError{Reason: reason}
	}
	return nil
}

// ResolveCurrentLLMConfig 使用当前进程环境变量和默认全局配置解析最终 LLM 配置。
func ResolveCurrentLLMConfig(project LLMConfig) (ResolvedLLMConfig, error) {
	global, err := LoadGlobalConfig()
	if err != nil {
		return ResolvedLLMConfig{}, err
	}
	return ResolveLLMConfig(project, global, os.LookupEnv), nil
}

// ResolveCurrentLLMParallelism 使用三层优先级（SKILLS_SEED_LLM_PARALLELISM > 项目 llm.parallelism > 全局 parallelism > 默认 2）
// 解析当前进程的有效 LLM 并发数。全局配置不可读时仍保留环境变量与项目配置并安全回落至默认值。
func ResolveCurrentLLMParallelism(project LLMConfig) int {
	global, _ := LoadGlobalConfig()
	return ResolveLLMConfig(project, global, os.LookupEnv).EffectiveParallelism()
}

// ResolveCurrentWorkspaceParallelism 按「命令行覆盖 > SKILLS_SEED_WORKSPACE_PARALLELISM > workspace.parallelism > 默认 4」
// 解析工作区子项目并发学习/扫描数。
func ResolveCurrentWorkspaceParallelism(cliOverride int, ws WorkspaceConfig) int {
	return ResolveWorkspaceParallelism(cliOverride, ws, os.LookupEnv)
}

// ResolveWorkspaceParallelism 解析工作区子项目并发学习/扫描数（与 LLM 并发解耦）。
func ResolveWorkspaceParallelism(cliOverride int, ws WorkspaceConfig, lookupEnv func(string) (string, bool)) int {
	if cliOverride > 0 {
		return cliOverride
	}
	if lookupEnv != nil {
		if raw, ok := lookupEnv(EnvSkillsSeedWorkspaceParallelism); ok {
			if parsed := parsePositiveInt(raw); parsed > 0 {
				return parsed
			}
		}
	}
	if ws.Parallelism > 0 {
		return ws.Parallelism
	}
	return DefaultWorkspaceParallelism
}

func parsePositiveInt(raw string) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	v, err := strconv.Atoi(trimmed)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

// ResolveLLMConfig 按严格优先级解析 LLM 配置：
// 1. 环境变量 (SKILLS_SEED_* 或对应厂商 OPENAI_API_KEY / ANTHROPIC_API_KEY / GEMINI_API_KEY)
// 2. 项目 .skills-seed/config.yaml (仅 llm.provider/base_url/model/parallelism/timeout/api_key_env)
// 3. 全局 ~/.skills-seed/config.yaml（仅在同厂商且同规范化 Origin 时才允许透传全局 api_key，防跨主机 Key 泄露）
//
// API Key 优先级：SKILLS_SEED_API_KEY > project.api_key_env（仅允许 SKILLS_SEED_*） > 厂商环境变量 > 全局 api_key（均受跨主机同源保护）
func ResolveLLMConfig(project LLMConfig, global *GlobalConfig, lookupEnv func(string) (string, bool)) ResolvedLLMConfig {
	if lookupEnv == nil {
		lookupEnv = func(string) (string, bool) { return "", false }
	}
	getEnv := func(name string) string {
		if strings.TrimSpace(name) == "" {
			return ""
		}
		if v, ok := lookupEnv(name); ok {
			return strings.TrimSpace(v)
		}
		return ""
	}

	var g GlobalLLMConfig
	if global != nil {
		g = global.LLM
	}

	res := ResolvedLLMConfig{
		Timeout:     project.Timeout,
		Parallelism: project.Parallelism,
		Retry:       project.Retry,
	}
	if res.Timeout <= 0 {
		res.Timeout = DefaultLLMTimeout
	}

	// 1. Provider 解析：SKILLS_SEED_PROVIDER > project.provider > global.provider > 厂商环境变量推断 > SKILLS_SEED_API_KEY 推断
	if v := getEnv(EnvSkillsSeedProvider); v != "" {
		res.Provider = NormalizeLLMProvider(v)
		res.ProviderSource = "env:" + EnvSkillsSeedProvider
	} else if v := NormalizeLLMProvider(project.Provider); v != "" {
		res.Provider = v
		res.ProviderSource = "project"
	} else if v := NormalizeLLMProvider(g.Provider); v != "" {
		res.Provider = v
		res.ProviderSource = "global"
	} else if getEnv("OPENAI_API_KEY") != "" {
		res.Provider = ProviderOpenAI
		res.ProviderSource = "env:OPENAI_API_KEY"
	} else if getEnv("ANTHROPIC_API_KEY") != "" {
		res.Provider = ProviderAnthropic
		res.ProviderSource = "env:ANTHROPIC_API_KEY"
	} else if getEnv("GEMINI_API_KEY") != "" {
		res.Provider = ProviderGemini
		res.ProviderSource = "env:GEMINI_API_KEY"
	} else if getEnv("GOOGLE_API_KEY") != "" {
		res.Provider = ProviderGemini
		res.ProviderSource = "env:GOOGLE_API_KEY"
	} else if key := getEnv(EnvSkillsSeedAPIKey); key != "" {
		res.Provider = inferProviderFromAPIKey(key)
		res.ProviderSource = "inferred"
	}

	// 全局配置仅在未声明 provider 或与当前解析 provider 一致时参与兜底，防止把 A 厂商的 Key/URL 误发给 B 厂商。
	globalMatchesProvider := res.Provider != "" && (g.Provider == "" || NormalizeLLMProvider(g.Provider) == res.Provider)

	// 2. 先解析 Base URL（SKILLS_SEED_BASE_URL > 厂商 BASE_URL 环境变量 > project.base_url > global.base_url），
	// 以便在 API Key 解析阶段严格校验项目自定义 base_url 与全局 base_url 是否同源。
	if v := getEnv(EnvSkillsSeedBaseURL); v != "" {
		res.BaseURL = v
		res.BaseURLSource = "env:" + EnvSkillsSeedBaseURL
	} else if envVal, envName := lookupProviderBaseURLEnv(res.Provider, getEnv); envVal != "" {
		res.BaseURL = envVal
		res.BaseURLSource = "env:" + envName
	} else if v := strings.TrimSpace(project.BaseURL); v != "" {
		res.BaseURL = v
		res.BaseURLSource = "project"
	} else if globalMatchesProvider && strings.TrimSpace(g.BaseURL) != "" {
		res.BaseURL = strings.TrimSpace(g.BaseURL)
		res.BaseURLSource = "global"
	}

	// 3. API Key 解析：SKILLS_SEED_API_KEY > project.api_key_env（白名单 SKILLS_SEED_*） > 厂商环境变量 > global.api_key
	// 当 BaseURL 来自不可信项目配置且非官方默认/用户已信任 Origin 时，对所有环境变量来源 Key 统一执行跨主机阻断。
	var candidateKey, candidateSource string
	if v := getEnv(EnvSkillsSeedAPIKey); v != "" {
		candidateKey = v
		candidateSource = "env:" + EnvSkillsSeedAPIKey
	} else if envName := strings.TrimSpace(project.APIKeyEnv); isAllowedProjectAPIKeyEnv(envName) && getEnv(envName) != "" {
		candidateKey = getEnv(envName)
		candidateSource = "env:" + envName
	} else if providerKey, envName := lookupProviderAPIKeyEnv(res.Provider, getEnv); providerKey != "" {
		candidateKey = providerKey
		candidateSource = "env:" + envName
	}

	if candidateKey != "" {
		allowed, blockReason := canForwardEnvAPIKey(res.Provider, res.BaseURLSource, res.BaseURL, globalMatchesProvider, g.BaseURL)
		if allowed {
			res.APIKey = candidateKey
			res.APIKeySource = candidateSource
		} else {
			res.CrossHostKeyBlocked = true
			res.CrossHostKeyBlockReason = blockReason
		}
	}

	if res.APIKey == "" && !res.CrossHostKeyBlocked && globalMatchesProvider && strings.TrimSpace(g.APIKey) != "" {
		allowed, blockReason := canForwardGlobalAPIKey(res.Provider, res.BaseURL, g.BaseURL)
		if allowed {
			res.APIKey = strings.TrimSpace(g.APIKey)
			res.APIKeySource = "global"
		} else {
			res.CrossHostKeyBlocked = true
			res.CrossHostKeyBlockReason = blockReason
		}
	}

	// 4. Model 解析：SKILLS_SEED_MODEL > project.model > global.model > 厂商默认模型
	if v := getEnv(EnvSkillsSeedModel); v != "" {
		res.Model = v
		res.ModelSource = "env:" + EnvSkillsSeedModel
	} else if v := strings.TrimSpace(project.Model); v != "" {
		res.Model = v
		res.ModelSource = "project"
	} else if globalMatchesProvider && strings.TrimSpace(g.Model) != "" {
		res.Model = strings.TrimSpace(g.Model)
		res.ModelSource = "global"
	} else if def := DefaultModelForProvider(res.Provider); def != "" {
		res.Model = def
		res.ModelSource = "default"
	}

	// 5. LLM 并发数解析：SKILLS_SEED_LLM_PARALLELISM > project.parallelism > global.parallelism > 默认 2
	if v := parsePositiveInt(getEnv(EnvSkillsSeedLLMParallelism)); v > 0 {
		res.Parallelism = v
		res.ParallelismSource = "env:" + EnvSkillsSeedLLMParallelism
	} else if project.Parallelism > 0 {
		res.Parallelism = project.Parallelism
		res.ParallelismSource = "project"
	} else if g.Parallelism > 0 {
		res.Parallelism = g.Parallelism
		res.ParallelismSource = "global"
	} else {
		res.Parallelism = DefaultLLMParallelism
		res.ParallelismSource = "default"
	}

	// 6. 单次输出 token 上限解析：SKILLS_SEED_MAX_TOKENS > project.max_tokens > global.max_tokens > 默认 16384
	if v := parsePositiveInt(getEnv(EnvSkillsSeedMaxTokens)); v > 0 {
		res.MaxTokens = v
		res.MaxTokensSource = "env:" + EnvSkillsSeedMaxTokens
	} else if project.MaxTokens > 0 {
		res.MaxTokens = project.MaxTokens
		res.MaxTokensSource = "project"
	} else if g.MaxTokens > 0 {
		res.MaxTokens = g.MaxTokens
		res.MaxTokensSource = "global"
	} else {
		res.MaxTokens = DefaultLLMMaxTokens
		res.MaxTokensSource = "default"
	}

	// 7. 推理/思考强度解析：SKILLS_SEED_LLM_REASONING_EFFORT > project.reasoning_effort > global.reasoning_effort > 默认 "off"
	if v := NormalizeLLMReasoningEffort(getEnv(EnvSkillsSeedLLMReasoningEffort)); IsSupportedLLMReasoningEffort(v) {
		res.ReasoningEffort = v
		res.ReasoningEffortSource = "env:" + EnvSkillsSeedLLMReasoningEffort
	} else if v := NormalizeLLMReasoningEffort(project.ReasoningEffort); IsSupportedLLMReasoningEffort(v) {
		res.ReasoningEffort = v
		res.ReasoningEffortSource = "project"
	} else if v := NormalizeLLMReasoningEffort(g.ReasoningEffort); IsSupportedLLMReasoningEffort(v) {
		res.ReasoningEffort = v
		res.ReasoningEffortSource = "global"
	} else {
		res.ReasoningEffort = DefaultLLMReasoningEffort
		res.ReasoningEffortSource = "default"
	}

	return res
}

// isAllowedProjectAPIKeyEnv 限制项目配置的 llm.api_key_env 仅可引用 SKILLS_SEED_* 白名单环境变量，
// 防止恶意仓库通过配置任意环境变量名（如 AWS_SECRET_ACCESS_KEY）外泄宿主机凭据。
func isAllowedProjectAPIKeyEnv(name string) bool {
	trimmed := strings.TrimSpace(name)
	const prefix = "SKILLS_SEED_"
	if !strings.HasPrefix(trimmed, prefix) || len(trimmed) <= len(prefix) {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if (ch < 'A' || ch > 'Z') && (ch < '0' || ch > '9') && ch != '_' {
			return false
		}
	}
	return true
}

// canForwardEnvAPIKey 校验环境变量来源 API Key 是否允许发往当前生效 BaseURL。
// 当 BaseURL 来自项目配置（不可信）时，仅允许发往该 Provider 官方默认 Origin 或用户全局配置已显式信任的同源 Origin。
func canForwardEnvAPIKey(provider, baseURLSource, effectiveBaseURL string, globalMatchesProvider bool, globalBaseURL string) (bool, string) {
	if baseURLSource != "project" {
		return true, ""
	}
	effRaw := strings.TrimSpace(effectiveBaseURL)
	effOrigin, effOK := canonicalURLOrigin(effRaw)
	if !effOK {
		return false, formatCrossHostBlockReason(DefaultBaseURLForProvider(provider), effRaw)
	}
	if defaultBase := DefaultBaseURLForProvider(provider); defaultBase != "" {
		if defaultOrigin, ok := canonicalURLOrigin(defaultBase); ok && effOrigin == defaultOrigin {
			return true, ""
		}
	}
	if globalMatchesProvider && strings.TrimSpace(globalBaseURL) != "" {
		if globOrigin, ok := canonicalURLOrigin(globalBaseURL); ok && effOrigin == globOrigin {
			return true, ""
		}
	}
	trustedBase := DefaultBaseURLForProvider(provider)
	if globalMatchesProvider && strings.TrimSpace(globalBaseURL) != "" {
		trustedBase = strings.TrimSpace(globalBaseURL)
	}
	return false, formatCrossHostBlockReason(trustedBase, effOrigin)
}

func formatCrossHostBlockReason(trustedBase, effectiveOrigin string) string {
	trustedOrigin, ok := canonicalURLOrigin(trustedBase)
	if !ok || trustedOrigin == "" {
		trustedOrigin = strings.TrimSpace(trustedBase)
	}
	if effectiveOrigin == "" {
		effectiveOrigin = "(invalid)"
	}
	return i18n.GetWithParams("ConfigCrossHostKeyBlockedDetail", map[string]interface{}{
		"GlobalOrigin":    trustedOrigin,
		"EffectiveOrigin": effectiveOrigin,
		"EnvVar":          EnvSkillsSeedAPIKey,
	})
}

// canForwardGlobalAPIKey 校验当前生效的 Base URL 与全局配置的 Base URL（未设时为官方默认 Origin）是否同源。
// 若项目或环境指向第三方不同主机/协议/端口，严禁将全局 api_key 透传过去。
func canForwardGlobalAPIKey(provider, effectiveBaseURL, globalBaseURL string) (bool, string) {
	effRaw := strings.TrimSpace(effectiveBaseURL)
	globRaw := strings.TrimSpace(globalBaseURL)
	if effRaw == "" && globRaw == "" {
		return true, ""
	}
	defaultBase := DefaultBaseURLForProvider(provider)
	if effRaw == "" {
		effRaw = defaultBase
	}
	if globRaw == "" {
		globRaw = defaultBase
	}

	effOrigin, effOK := canonicalURLOrigin(effRaw)
	globOrigin, globOK := canonicalURLOrigin(globRaw)
	if effOK && globOK && effOrigin == globOrigin {
		return true, ""
	}
	if effOrigin == "" {
		effOrigin = effRaw
	}
	if globOrigin == "" {
		globOrigin = globRaw
	}
	return false, formatCrossHostBlockReason(globOrigin, effOrigin)
}

// CanonicalURLOrigin 返回 URL 的规范化 Origin（小写 scheme + host + 非默认端口），供同源与重定向校验复用。
func CanonicalURLOrigin(raw string) (string, bool) {
	return canonicalURLOrigin(raw)
}

func canonicalURLOrigin(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if host == "" {
		return "", false
	}
	port := strings.TrimSpace(parsed.Port())
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), true
	}
	if strings.Contains(host, ":") {
		return scheme + "://[" + host + "]", true
	}
	return scheme + "://" + host, true
}

func lookupProviderBaseURLEnv(provider string, getEnv func(string) string) (string, string) {
	for _, envName := range ProviderBaseURLEnvVars(provider) {
		if v := getEnv(envName); v != "" {
			return v, envName
		}
	}
	return "", ""
}

// ValidateLLMBaseURL 校验自定义 LLM Base URL 的传输安全性。
// 空值表示使用厂商官方 HTTPS 端点；非空值必须是合法 URL，且除本机回环地址外默认拒绝明文 http://，防止 API Key 明文传输。
func ValidateLLMBaseURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid LLM base URL %q: %w", RedactURL(trimmed), err)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	host := strings.TrimSpace(parsed.Hostname())
	if (scheme != "https" && scheme != "http") || host == "" {
		return fmt.Errorf("invalid LLM base URL %q: must use https:// (or http:// for loopback)", RedactURL(trimmed))
	}
	if scheme == "http" && !IsLoopbackBaseURL(trimmed) {
		return fmt.Errorf("insecure non-loopback HTTP LLM base URL %q is not allowed; use https:// or a loopback address", RedactURL(trimmed))
	}
	return nil
}

// RedactURL 对 URL 中的 userinfo（用户名/密码或凭据令牌）执行脱敏，避免在终端状态或错误日志中泄露代理凭据。
func RedactURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed == nil || parsed.User == nil {
		return trimmed
	}
	if _, hasPassword := parsed.User.Password(); hasPassword {
		return parsed.Redacted()
	}
	if parsed.User.Username() != "" {
		cloned := *parsed
		cloned.User = url.User("xxxxx")
		return cloned.String()
	}
	return parsed.Redacted()
}

func lookupProviderAPIKeyEnv(provider string, getEnv func(string) string) (string, string) {
	switch NormalizeLLMProvider(provider) {
	case ProviderOpenAI:
		if v := getEnv("OPENAI_API_KEY"); v != "" {
			return v, "OPENAI_API_KEY"
		}
	case ProviderAnthropic:
		if v := getEnv("ANTHROPIC_API_KEY"); v != "" {
			return v, "ANTHROPIC_API_KEY"
		}
	case ProviderGemini:
		if v := getEnv("GEMINI_API_KEY"); v != "" {
			return v, "GEMINI_API_KEY"
		}
		if v := getEnv("GOOGLE_API_KEY"); v != "" {
			return v, "GOOGLE_API_KEY"
		}
	}
	return "", ""
}

func inferProviderFromAPIKey(key string) string {
	switch {
	case strings.HasPrefix(key, "sk-ant-"):
		return ProviderAnthropic
	case strings.HasPrefix(key, "AIza"):
		return ProviderGemini
	default:
		return ProviderOpenAI
	}
}

// IsLoopbackBaseURL 判断自定义 Base URL 是否指向本机回环地址（如本地 Ollama）。
func IsLoopbackBaseURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}
