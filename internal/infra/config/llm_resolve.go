package config

import (
	"net/url"
	"os"
	"strings"
)

const (
	EnvSkillsSeedAPIKey   = "SKILLS_SEED_API_KEY"
	EnvSkillsSeedProvider = "SKILLS_SEED_PROVIDER"
	EnvSkillsSeedBaseURL  = "SKILLS_SEED_BASE_URL"
	EnvSkillsSeedModel    = "SKILLS_SEED_MODEL"
)

// ResolvedLLMConfig 表示按「环境变量 > 项目配置 > 全局配置」三级合并后的最终有效 LLM 运行配置及来源。
type ResolvedLLMConfig struct {
	Provider       string
	ProviderSource string
	APIKey         string
	APIKeySource   string
	BaseURL        string
	BaseURLSource  string
	Model          string
	ModelSource    string
	Timeout        int
	Parallelism    int
	Retry          RetryConfig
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

// ResolveCurrentLLMConfig 使用当前进程环境变量和默认全局配置解析最终 LLM 配置。
func ResolveCurrentLLMConfig(project LLMConfig) (ResolvedLLMConfig, error) {
	global, err := LoadGlobalConfig()
	if err != nil {
		return ResolvedLLMConfig{}, err
	}
	return ResolveLLMConfig(project, global, os.LookupEnv), nil
}

// ResolveLLMConfig 按严格优先级解析 LLM 配置：
// 1. 环境变量 (SKILLS_SEED_* 或对应厂商 OPENAI_API_KEY / ANTHROPIC_API_KEY / GEMINI_API_KEY)
// 2. 项目 .skills-seed/config.yaml (仅 llm.provider/base_url/model/parallelism/timeout/api_key_env)
// 3. 全局 ~/.skills-seed/config.yaml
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

	// 2. API Key 解析：SKILLS_SEED_API_KEY > 厂商环境变量 > project.api_key_env > global.api_key
	if v := getEnv(EnvSkillsSeedAPIKey); v != "" {
		res.APIKey = v
		res.APIKeySource = "env:" + EnvSkillsSeedAPIKey
	} else if providerKey, envName := lookupProviderAPIKeyEnv(res.Provider, getEnv); providerKey != "" {
		res.APIKey = providerKey
		res.APIKeySource = "env:" + envName
	} else if envName := strings.TrimSpace(project.APIKeyEnv); envName != "" {
		if v := getEnv(envName); v != "" {
			res.APIKey = v
			res.APIKeySource = "env:" + envName
		}
	}
	if res.APIKey == "" && globalMatchesProvider && strings.TrimSpace(g.APIKey) != "" {
		res.APIKey = strings.TrimSpace(g.APIKey)
		res.APIKeySource = "global"
	}

	// 3. Base URL 解析：SKILLS_SEED_BASE_URL > 厂商 BASE_URL 环境变量 > project.base_url > global.base_url
	if v := getEnv(EnvSkillsSeedBaseURL); v != "" {
		res.BaseURL = v
		res.BaseURLSource = "env:" + EnvSkillsSeedBaseURL
	} else if envName := ProviderBaseURLEnvVar(res.Provider); envName != "" && getEnv(envName) != "" {
		res.BaseURL = getEnv(envName)
		res.BaseURLSource = "env:" + envName
	} else if v := strings.TrimSpace(project.BaseURL); v != "" {
		res.BaseURL = v
		res.BaseURLSource = "project"
	} else if globalMatchesProvider && strings.TrimSpace(g.BaseURL) != "" {
		res.BaseURL = strings.TrimSpace(g.BaseURL)
		res.BaseURLSource = "global"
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

	return res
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
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
