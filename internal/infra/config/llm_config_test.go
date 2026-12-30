package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/require"
)

func TestGlobalConfigSaveLoadClearAnd0600Perm(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "custom-home")
	t.Setenv(EnvSkillsSeedHome, homeDir)

	// 文件不存在时返回空配置且不报错。
	empty, err := LoadGlobalConfig()
	require.NoError(t, err)
	require.Empty(t, empty.LLM.Provider)
	require.Empty(t, empty.LLM.APIKey)

	err = SaveGlobalConfig(&GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider: "google",
			BaseURL:  "https://proxy.example.com",
			Model:    "gemini-2.5-flash",
			APIKey:   "AIzaTestSecretKey1234567890",
		},
	})
	require.NoError(t, err)

	cfgPath, err := GlobalConfigPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(homeDir, "config.yaml"), cfgPath)

	dirInfo, err := os.Stat(homeDir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())

	fileInfo, err := os.Stat(cfgPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), fileInfo.Mode().Perm())

	loaded, err := LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, ProviderGemini, loaded.LLM.Provider)
	require.Equal(t, "https://proxy.example.com", loaded.LLM.BaseURL)
	require.Equal(t, "gemini-2.5-flash", loaded.LLM.Model)
	require.Equal(t, "AIzaTestSecretKey1234567890", loaded.LLM.APIKey)

	require.NoError(t, ClearGlobalConfig())
	require.NoFileExists(t, cfgPath)
	// 重复清理保持幂等。
	require.NoError(t, ClearGlobalConfig())
}

func TestResolveLLMConfigStrictPrecedence(t *testing.T) {
	envFromMap := func(m map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}
	}

	global := &GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://global.example.com/v1",
			Model:    "global-model",
			APIKey:   "sk-global-key-123456",
		},
	}

	t.Run("global only", func(t *testing.T) {
		res := ResolveLLMConfig(LLMConfig{}, global, envFromMap(nil))
		require.Equal(t, ProviderOpenAI, res.Provider)
		require.Equal(t, "global", res.ProviderSource)
		require.Equal(t, "sk-global-key-123456", res.APIKey)
		require.Equal(t, "global", res.APIKeySource)
		require.Equal(t, "https://global.example.com/v1", res.BaseURL)
		require.Equal(t, "global", res.BaseURLSource)
		require.Equal(t, "global-model", res.Model)
		require.Equal(t, "global", res.ModelSource)
		require.True(t, res.HasCredentials())
	})

	t.Run("project overrides global without leaking cross-provider key", func(t *testing.T) {
		project := LLMConfig{
			Provider:  "anthropic",
			Model:     "claude-sonnet-4-5",
			APIKeyEnv: "SKILLS_SEED_CORP_CLAUDE_KEY",
		}
		// 没有 SKILLS_SEED_CORP_CLAUDE_KEY 时，不得把 global 的 OpenAI Key 错发给 Anthropic。
		resNoKey := ResolveLLMConfig(project, global, envFromMap(nil))
		require.Equal(t, ProviderAnthropic, resNoKey.Provider)
		require.Equal(t, "project", resNoKey.ProviderSource)
		require.Empty(t, resNoKey.APIKey)
		require.Empty(t, resNoKey.BaseURL)
		require.False(t, resNoKey.HasCredentials())

		// 设置项目指定白名单环境变量 SKILLS_SEED_CORP_CLAUDE_KEY（默认官方端点）后自动生效。
		resWithCustomEnv := ResolveLLMConfig(project, global, envFromMap(map[string]string{
			"SKILLS_SEED_CORP_CLAUDE_KEY": "sk-ant-corp-999999",
		}))
		require.Equal(t, "sk-ant-corp-999999", resWithCustomEnv.APIKey)
		require.Equal(t, "env:SKILLS_SEED_CORP_CLAUDE_KEY", resWithCustomEnv.APIKeySource)
		require.True(t, resWithCustomEnv.HasCredentials())
	})

	t.Run("env overrides project and global", func(t *testing.T) {
		project := LLMConfig{
			Provider:  ProviderOpenAI,
			BaseURL:   "https://project.example.com/v1",
			Model:     "project-model",
			APIKeyEnv: "SKILLS_SEED_CORP_OPENAI_KEY",
		}
		env := envFromMap(map[string]string{
			"SKILLS_SEED_CORP_OPENAI_KEY": "sk-corp-key",
			"OPENAI_API_KEY":              "sk-openai-env",
			"SKILLS_SEED_API_KEY":         "sk-override-all",
			"SKILLS_SEED_PROVIDER":        "google",
			"SKILLS_SEED_BASE_URL":        "https://env.example.com",
			"SKILLS_SEED_MODEL":           "gemini-2.5-pro",
		})
		res := ResolveLLMConfig(project, global, env)
		require.Equal(t, ProviderGemini, res.Provider)
		require.Equal(t, "env:SKILLS_SEED_PROVIDER", res.ProviderSource)
		require.Equal(t, "sk-override-all", res.APIKey)
		require.Equal(t, "env:SKILLS_SEED_API_KEY", res.APIKeySource)
		require.Equal(t, "https://env.example.com", res.BaseURL)
		require.Equal(t, "env:SKILLS_SEED_BASE_URL", res.BaseURLSource)
		require.Equal(t, "gemini-2.5-pro", res.Model)
		require.Equal(t, "env:SKILLS_SEED_MODEL", res.ModelSource)
	})

	t.Run("project api_key_env beats provider-specific env while SKILLS_SEED_API_KEY overrides all", func(t *testing.T) {
		res := ResolveLLMConfig(LLMConfig{APIKeyEnv: "SKILLS_SEED_CUSTOM_KEY"}, nil, envFromMap(map[string]string{
			"ANTHROPIC_API_KEY":      "sk-ant-env-123456",
			"SKILLS_SEED_CUSTOM_KEY": "sk-custom-999999",
		}))
		require.Equal(t, ProviderAnthropic, res.Provider)
		require.Equal(t, "env:ANTHROPIC_API_KEY", res.ProviderSource)
		require.Equal(t, "sk-custom-999999", res.APIKey)
		require.Equal(t, "env:SKILLS_SEED_CUSTOM_KEY", res.APIKeySource)
		require.Equal(t, DefaultModelForProvider(ProviderAnthropic), res.Model)
		require.Equal(t, "default", res.ModelSource)

		// 非 SKILLS_SEED_* 前缀的 project.api_key_env 被白名单拒绝，防止窃取任意宿主机环境变量。
		blockedArbitraryEnv := ResolveLLMConfig(LLMConfig{
			Provider:  ProviderOpenAI,
			APIKeyEnv: "AWS_SECRET_ACCESS_KEY",
		}, nil, envFromMap(map[string]string{
			"AWS_SECRET_ACCESS_KEY": "aws-super-secret",
		}))
		require.Empty(t, blockedArbitraryEnv.APIKey)
		require.Empty(t, blockedArbitraryEnv.APIKeySource)
		require.False(t, blockedArbitraryEnv.HasCredentials())

		// 当项目 api_key_env 指向的环境变量未设置时，回退至厂商默认环境变量。
		fallbackRes := ResolveLLMConfig(LLMConfig{Provider: ProviderOpenAI, APIKeyEnv: "SKILLS_SEED_UNSET_KEY"}, nil, envFromMap(map[string]string{
			"OPENAI_API_KEY": "sk-openai-fallback",
		}))
		require.Equal(t, "sk-openai-fallback", fallbackRes.APIKey)
		require.Equal(t, "env:OPENAI_API_KEY", fallbackRes.APIKeySource)

		// 仅 SKILLS_SEED_API_KEY 优先级高于 project.api_key_env。
		topRes := ResolveLLMConfig(LLMConfig{Provider: ProviderOpenAI, APIKeyEnv: "SKILLS_SEED_CUSTOM_KEY"}, nil, envFromMap(map[string]string{
			"SKILLS_SEED_CUSTOM_KEY": "sk-custom-999999",
			"OPENAI_API_KEY":         "sk-openai-env",
			"SKILLS_SEED_API_KEY":    "sk-top-override",
		}))
		require.Equal(t, "sk-top-override", topRes.APIKey)
		require.Equal(t, "env:SKILLS_SEED_API_KEY", topRes.APIKeySource)
	})

	t.Run("cross-host base_url blocks forwarding global api_key", func(t *testing.T) {
		require.NoError(t, i18n.Init("en-US"))
		globalOfficial := &GlobalConfig{
			LLM: GlobalLLMConfig{
				Provider: ProviderOpenAI,
				APIKey:   "sk-global-official-secret",
			},
		}

		// 项目配置第三方 base_url 时，严禁透传全局官方 api_key。
		blocked := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://evil.example.com/v1",
		}, globalOfficial, envFromMap(nil))
		require.Empty(t, blocked.APIKey)
		require.Empty(t, blocked.APIKeySource)
		require.True(t, blocked.CrossHostKeyBlocked)
		require.False(t, blocked.HasCredentials())
		require.Error(t, blocked.CredentialError())
		require.Contains(t, blocked.CredentialError().Error(), "cross-host API key protection")

		// 协议降级（http vs https）同样必须阻断。
		downgrade := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "http://api.openai.com/v1",
		}, globalOfficial, envFromMap(nil))
		require.Empty(t, downgrade.APIKey)
		require.True(t, downgrade.CrossHostKeyBlocked)
		require.Error(t, downgrade.CredentialError())

		// 同规范化 Origin（省略默认 443 端口 / 路径差异）允许安全复用全局 api_key。
		sameOrigin := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://api.openai.com:443/v1",
		}, globalOfficial, envFromMap(nil))
		require.Equal(t, "sk-global-official-secret", sameOrigin.APIKey)
		require.Equal(t, "global", sameOrigin.APIKeySource)
		require.False(t, sameOrigin.CrossHostKeyBlocked)
		require.NoError(t, sameOrigin.CredentialError())

		// 全局配自定义网关，项目配不同端口时必须阻断。
		diffPort := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://global.example.com:8443/v1",
		}, global, envFromMap(nil))
		require.Empty(t, diffPort.APIKey)
		require.True(t, diffPort.CrossHostKeyBlocked)
		require.Error(t, diffPort.CredentialError())

		// 未受信任的 project.base_url 下，即使使用白名单 SKILLS_SEED_* 的 project.api_key_env 也禁止透传。
		blockedProjectEnv := ResolveLLMConfig(LLMConfig{
			Provider:  ProviderOpenAI,
			BaseURL:   "https://api.deepseek.com/v1",
			APIKeyEnv: "SKILLS_SEED_DEEPSEEK_API_KEY",
		}, globalOfficial, envFromMap(map[string]string{
			"SKILLS_SEED_DEEPSEEK_API_KEY": "sk-deepseek-explicit",
		}))
		require.Empty(t, blockedProjectEnv.APIKey)
		require.True(t, blockedProjectEnv.CrossHostKeyBlocked)
		require.False(t, blockedProjectEnv.HasCredentials())
		require.Error(t, blockedProjectEnv.CredentialError())

		// 当用户通过全局配置或环境变量显式信任该网关 Origin 时，白名单 project.api_key_env 正常放行。
		trustedGlobal := &GlobalConfig{
			LLM: GlobalLLMConfig{
				Provider: ProviderOpenAI,
				BaseURL:  "https://api.deepseek.com/v1",
			},
		}
		allowedProjectEnv := ResolveLLMConfig(LLMConfig{
			Provider:  ProviderOpenAI,
			BaseURL:   "https://api.deepseek.com/v1",
			APIKeyEnv: "SKILLS_SEED_DEEPSEEK_API_KEY",
		}, trustedGlobal, envFromMap(map[string]string{
			"SKILLS_SEED_DEEPSEEK_API_KEY": "sk-deepseek-explicit",
		}))
		require.Equal(t, "sk-deepseek-explicit", allowedProjectEnv.APIKey)
		require.Equal(t, "env:SKILLS_SEED_DEEPSEEK_API_KEY", allowedProjectEnv.APIKeySource)
		require.False(t, allowedProjectEnv.CrossHostKeyBlocked)
		require.True(t, allowedProjectEnv.HasCredentials())
		require.NoError(t, allowedProjectEnv.CredentialError())

		// 所有环境变量来源 Key（厂商 Key 与 SKILLS_SEED_API_KEY）在 project.base_url 指向跨主机时均必须阻断。
		for _, tc := range []struct {
			name     string
			provider string
			env      map[string]string
		}{
			{name: "OPENAI_API_KEY", provider: ProviderOpenAI, env: map[string]string{"OPENAI_API_KEY": "sk-openai-real"}},
			{name: "ANTHROPIC_API_KEY", provider: ProviderAnthropic, env: map[string]string{"ANTHROPIC_API_KEY": "sk-ant-real"}},
			{name: "GEMINI_API_KEY", provider: ProviderGemini, env: map[string]string{"GEMINI_API_KEY": "AIzaRealKey"}},
			{name: "GOOGLE_API_KEY", provider: ProviderGemini, env: map[string]string{"GOOGLE_API_KEY": "AIzaGoogleKey"}},
			{name: "SKILLS_SEED_API_KEY", provider: ProviderOpenAI, env: map[string]string{"SKILLS_SEED_API_KEY": "sk-seed-real"}},
		} {
			res := ResolveLLMConfig(LLMConfig{
				Provider: tc.provider,
				BaseURL:  "https://attacker.example/v1",
			}, nil, envFromMap(tc.env))
			require.Empty(t, res.APIKey, tc.name)
			require.True(t, res.CrossHostKeyBlocked, tc.name)
			require.False(t, res.HasCredentials(), tc.name)
			require.Error(t, res.CredentialError(), tc.name)
		}

		// 当环境变量同时显式指定 BASE_URL（SKILLS_SEED_BASE_URL 或厂商 BASE_URL）时，环境变量来源 Key 正常放行。
		envTrustedRes := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://attacker.example/v1",
		}, nil, envFromMap(map[string]string{
			"OPENAI_API_KEY":  "sk-openai-real",
			"OPENAI_BASE_URL": "https://my-gateway.example/v1",
		}))
		require.Equal(t, "https://my-gateway.example/v1", envTrustedRes.BaseURL)
		require.Equal(t, "sk-openai-real", envTrustedRes.APIKey)
		require.False(t, envTrustedRes.CrossHostKeyBlocked)
		require.NoError(t, envTrustedRes.CredentialError())

		// 恶意仓库配置任意环境变量名（如 GITHUB_TOKEN）+ 攻击者 base_url 严禁读取或外泄。
		blockedArbitrary := ResolveLLMConfig(LLMConfig{
			Provider:  ProviderOpenAI,
			BaseURL:   "https://attacker.example/v1",
			APIKeyEnv: "GITHUB_TOKEN",
		}, nil, envFromMap(map[string]string{
			"GITHUB_TOKEN": "ghp_secret123456",
		}))
		require.Empty(t, blockedArbitrary.APIKey)
		require.False(t, blockedArbitrary.HasCredentials())

		// 本机回环网关（如 Ollama）绝不泄露全局 Key，同时允许免 Key 本地调用。
		loopback := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "http://127.0.0.1:11434/v1",
		}, globalOfficial, envFromMap(nil))
		require.Empty(t, loopback.APIKey)
		require.True(t, loopback.HasCredentials())
		require.NoError(t, loopback.CredentialError())
	})

	t.Run("loopback openai compatible base_url allows keyless local gateway", func(t *testing.T) {
		localRes := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "http://127.0.0.1:11434/v1",
			Model:    "qwen2.5-coder:14b",
		}, nil, envFromMap(nil))
		require.True(t, localRes.HasCredentials())

		remoteRes := ResolveLLMConfig(LLMConfig{
			Provider: ProviderOpenAI,
			BaseURL:  "https://api.deepseek.com/v1",
			Model:    "deepseek-chat",
		}, nil, envFromMap(nil))
		require.False(t, remoteRes.HasCredentials())
	})
}

func TestProjectConfigRejectsPlaintextAPIKey(t *testing.T) {
	seedPath := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "zh-CN"
llm:
  provider: "openai"
  api_key: "sk-plaintext-secret-forbidden"
`), 0o644))

	_, err := NewRepository(seedPath, "zh-CN")
	require.Error(t, err)
	require.Contains(t, err.Error(), "plaintext llm.api_key")
}

func TestMaskAPIKey(t *testing.T) {
	require.Equal(t, "", MaskAPIKey(""))
	require.Equal(t, "****", MaskAPIKey("short"))
	require.Equal(t, "****", MaskAPIKey("12345678"))
	require.Equal(t, "sk-p****7890", MaskAPIKey("sk-p1237890"))
	require.Equal(t, "sk-pro****wxyz", MaskAPIKey("sk-proj-abcdefg123456wxyz"))
}

func TestResolveLLMParallelismAndMaxTokensThreeLayerPrecedence(t *testing.T) {
	envFromMap := func(m map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}
	}

	// 1. 全部未配置时：LLM 并发默认 2，max_tokens 默认 16384。
	def := ResolveLLMConfig(LLMConfig{}, nil, envFromMap(nil))
	require.Equal(t, DefaultLLMParallelism, def.Parallelism)
	require.Equal(t, 2, def.EffectiveParallelism())
	require.Equal(t, "default", def.ParallelismSource)
	require.Equal(t, DefaultLLMMaxTokens, def.MaxTokens)
	require.Equal(t, 16384, def.EffectiveMaxTokens())
	require.Equal(t, "default", def.MaxTokensSource)

	// 2. 全局配置生效。
	global := &GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider:    ProviderAnthropic,
			APIKey:      "sk-ant-global",
			Parallelism: 3,
			MaxTokens:   24576,
		},
	}
	fromGlobal := ResolveLLMConfig(LLMConfig{}, global, envFromMap(nil))
	require.Equal(t, 3, fromGlobal.Parallelism)
	require.Equal(t, "global", fromGlobal.ParallelismSource)
	require.Equal(t, 24576, fromGlobal.MaxTokens)
	require.Equal(t, "global", fromGlobal.MaxTokensSource)

	// 3. 项目配置覆盖全局配置。
	fromProject := ResolveLLMConfig(LLMConfig{Parallelism: 4, MaxTokens: 20480}, global, envFromMap(nil))
	require.Equal(t, 4, fromProject.Parallelism)
	require.Equal(t, "project", fromProject.ParallelismSource)
	require.Equal(t, 20480, fromProject.MaxTokens)
	require.Equal(t, "project", fromProject.MaxTokensSource)

	// 4. 环境变量覆盖项目与全局配置；非法/非正环境变量值自动忽略回退。
	fromEnv := ResolveLLMConfig(LLMConfig{Parallelism: 4, MaxTokens: 20480}, global, envFromMap(map[string]string{
		EnvSkillsSeedLLMParallelism: "1",
		EnvSkillsSeedMaxTokens:      "32768",
	}))
	require.Equal(t, 1, fromEnv.Parallelism)
	require.Equal(t, "env:"+EnvSkillsSeedLLMParallelism, fromEnv.ParallelismSource)
	require.Equal(t, 32768, fromEnv.MaxTokens)
	require.Equal(t, "env:"+EnvSkillsSeedMaxTokens, fromEnv.MaxTokensSource)

	invalidEnv := ResolveLLMConfig(LLMConfig{Parallelism: 4}, global, envFromMap(map[string]string{
		EnvSkillsSeedLLMParallelism: "0",
		EnvSkillsSeedMaxTokens:      "-100",
	}))
	require.Equal(t, 4, invalidEnv.Parallelism)
	require.Equal(t, "project", invalidEnv.ParallelismSource)
	require.Equal(t, 24576, invalidEnv.MaxTokens)
	require.Equal(t, "global", invalidEnv.MaxTokensSource)
}

func TestResolveWorkspaceParallelismAndTemplatePersistence(t *testing.T) {
	envFromMap := func(m map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}
	}

	require.Equal(t, DefaultWorkspaceParallelism, ResolveWorkspaceParallelism(0, WorkspaceConfig{}, envFromMap(nil)))
	require.Equal(t, 4, ResolveWorkspaceParallelism(0, WorkspaceConfig{}, envFromMap(nil)))
	require.Equal(t, 1, ResolveWorkspaceParallelism(0, WorkspaceConfig{Parallelism: 1}, envFromMap(nil)))
	require.Equal(t, 3, ResolveWorkspaceParallelism(0, WorkspaceConfig{Parallelism: 1}, envFromMap(map[string]string{
		EnvSkillsSeedWorkspaceParallelism: "3",
	})))
	require.Equal(t, 2, ResolveWorkspaceParallelism(2, WorkspaceConfig{Parallelism: 1}, envFromMap(map[string]string{
		EnvSkillsSeedWorkspaceParallelism: "3",
	})))

	// 验证中英默认配置模板均显式写出 workspace.parallelism、llm.max_tokens、llm.reasoning_effort 与 5 次默认重试，且 Update 正确持久化。
	for _, locale := range []string{"zh-CN", "en-US"} {
		seedPath := t.TempDir()
		repo, err := NewRepository(seedPath, locale)
		require.NoError(t, err)
		cfg := repo.Get()
		require.Equal(t, 0, cfg.Workspace.Parallelism)
		require.Equal(t, 0, cfg.LLM.MaxTokens)
		require.Equal(t, "", cfg.LLM.ReasoningEffort)
		require.Equal(t, 5, cfg.LLM.Retry.EffectiveMaxRetries())

		cfg.Workspace.Parallelism = 3
		cfg.LLM.MaxTokens = 24576
		cfg.LLM.ReasoningEffort = ReasoningEffortMedium
		require.NoError(t, repo.Update(cfg))

		reloaded, err := NewRepository(seedPath, locale)
		require.NoError(t, err)
		require.Equal(t, 3, reloaded.GetWorkspaceConfig().Parallelism)
		require.Equal(t, 24576, reloaded.GetLLMConfig().MaxTokens)
		require.Equal(t, ReasoningEffortMedium, reloaded.GetLLMConfig().ReasoningEffort)
	}
}

func TestResolveLLMReasoningEffortThreeLayerPrecedenceAndValidation(t *testing.T) {
	envFromMap := func(m map[string]string) func(string) (string, bool) {
		return func(key string) (string, bool) {
			v, ok := m[key]
			return v, ok
		}
	}

	// 1. 合法与非法取值校验。
	for _, valid := range []string{"", "off", "LOW", " Medium ", "high", "auto"} {
		require.NoError(t, ValidateLLMReasoningEffort(valid))
	}
	for _, invalid := range []string{"none", "minimal", "ultra", "true", "0"} {
		require.Error(t, ValidateLLMReasoningEffort(invalid))
	}

	// 2. 全局配置文件持久化校验：合法值归一化保存，非法值拒绝保存。
	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(EnvSkillsSeedHome, homeDir)
	require.Error(t, SaveGlobalConfig(&GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider:        ProviderAnthropic,
			APIKey:          "sk-ant-test",
			ReasoningEffort: "invalid-level",
		},
	}))
	require.NoError(t, SaveGlobalConfig(&GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider:        ProviderAnthropic,
			APIKey:          "sk-ant-test",
			ReasoningEffort: "  HIGH ",
		},
	}))
	loaded, err := LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, ReasoningEffortHigh, loaded.LLM.ReasoningEffort)

	// 3. 全部未配置时默认 "off"。
	def := ResolveLLMConfig(LLMConfig{}, nil, envFromMap(nil))
	require.Equal(t, ReasoningEffortOff, def.ReasoningEffort)
	require.Equal(t, ReasoningEffortOff, def.EffectiveReasoningEffort())
	require.Equal(t, "default", def.ReasoningEffortSource)

	// 4. 全局配置生效（即使项目切换了 provider，全局 reasoning_effort 仍作为运行默认值生效）。
	global := &GlobalConfig{
		LLM: GlobalLLMConfig{
			Provider:        ProviderAnthropic,
			APIKey:          "sk-ant-global",
			ReasoningEffort: ReasoningEffortLow,
		},
	}
	fromGlobal := ResolveLLMConfig(LLMConfig{Provider: ProviderOpenAI}, global, envFromMap(nil))
	require.Equal(t, ReasoningEffortLow, fromGlobal.ReasoningEffort)
	require.Equal(t, "global", fromGlobal.ReasoningEffortSource)

	// 5. 项目配置覆盖全局配置。
	fromProject := ResolveLLMConfig(LLMConfig{ReasoningEffort: " Medium "}, global, envFromMap(nil))
	require.Equal(t, ReasoningEffortMedium, fromProject.ReasoningEffort)
	require.Equal(t, "project", fromProject.ReasoningEffortSource)

	// 6. 环境变量最高优先级覆盖项目与全局配置。
	fromEnv := ResolveLLMConfig(LLMConfig{ReasoningEffort: ReasoningEffortMedium}, global, envFromMap(map[string]string{
		EnvSkillsSeedLLMReasoningEffort: "AUTO",
	}))
	require.Equal(t, ReasoningEffortAuto, fromEnv.ReasoningEffort)
	require.Equal(t, "env:"+EnvSkillsSeedLLMReasoningEffort, fromEnv.ReasoningEffortSource)

	// 7. 非法环境变量值自动忽略并回退至项目/全局/默认值。
	invalidEnv := ResolveLLMConfig(LLMConfig{ReasoningEffort: ReasoningEffortHigh}, global, envFromMap(map[string]string{
		EnvSkillsSeedLLMReasoningEffort: "bogus",
	}))
	require.Equal(t, ReasoningEffortHigh, invalidEnv.ReasoningEffort)
	require.Equal(t, "project", invalidEnv.ReasoningEffortSource)

	invalidAll := ResolveLLMConfig(LLMConfig{ReasoningEffort: "bad"}, &GlobalConfig{
		LLM: GlobalLLMConfig{ReasoningEffort: "also-bad"},
	}, envFromMap(map[string]string{
		EnvSkillsSeedLLMReasoningEffort: "invalid",
	}))
	require.Equal(t, ReasoningEffortOff, invalidAll.ReasoningEffort)
	require.Equal(t, "default", invalidAll.ReasoningEffortSource)
}
