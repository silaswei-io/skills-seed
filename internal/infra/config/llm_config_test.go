package config

import (
	"os"
	"path/filepath"
	"testing"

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
			APIKeyEnv: "CORP_CLAUDE_KEY",
		}
		// 没有 CORP_CLAUDE_KEY 时，不得把 global 的 OpenAI Key 错发给 Anthropic。
		resNoKey := ResolveLLMConfig(project, global, envFromMap(nil))
		require.Equal(t, ProviderAnthropic, resNoKey.Provider)
		require.Equal(t, "project", resNoKey.ProviderSource)
		require.Empty(t, resNoKey.APIKey)
		require.Empty(t, resNoKey.BaseURL)
		require.False(t, resNoKey.HasCredentials())

		// 设置项目指定环境变量 CORP_CLAUDE_KEY 后自动生效。
		resWithCustomEnv := ResolveLLMConfig(project, global, envFromMap(map[string]string{
			"CORP_CLAUDE_KEY": "sk-ant-corp-999999",
		}))
		require.Equal(t, "sk-ant-corp-999999", resWithCustomEnv.APIKey)
		require.Equal(t, "env:CORP_CLAUDE_KEY", resWithCustomEnv.APIKeySource)
		require.True(t, resWithCustomEnv.HasCredentials())
	})

	t.Run("env overrides project and global", func(t *testing.T) {
		project := LLMConfig{
			Provider:  ProviderOpenAI,
			BaseURL:   "https://project.example.com/v1",
			Model:     "project-model",
			APIKeyEnv: "CORP_OPENAI_KEY",
		}
		env := envFromMap(map[string]string{
			"CORP_OPENAI_KEY":      "sk-corp-key",
			"OPENAI_API_KEY":       "sk-openai-env",
			"SKILLS_SEED_API_KEY":  "sk-override-all",
			"SKILLS_SEED_PROVIDER": "google",
			"SKILLS_SEED_BASE_URL": "https://env.example.com",
			"SKILLS_SEED_MODEL":    "gemini-2.5-pro",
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

	t.Run("provider-specific env beats project api_key_env and auto-detects provider", func(t *testing.T) {
		res := ResolveLLMConfig(LLMConfig{APIKeyEnv: "CUSTOM_KEY"}, nil, envFromMap(map[string]string{
			"ANTHROPIC_API_KEY": "sk-ant-env-123456",
			"CUSTOM_KEY":        "sk-custom-999999",
		}))
		require.Equal(t, ProviderAnthropic, res.Provider)
		require.Equal(t, "env:ANTHROPIC_API_KEY", res.ProviderSource)
		require.Equal(t, "sk-ant-env-123456", res.APIKey)
		require.Equal(t, "env:ANTHROPIC_API_KEY", res.APIKeySource)
		require.Equal(t, DefaultModelForProvider(ProviderAnthropic), res.Model)
		require.Equal(t, "default", res.ModelSource)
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

func TestLegacyAgentConfigBackwardCompatibility(t *testing.T) {
	seedPath := t.TempDir()
	cfgPath := filepath.Join(seedPath, "config.yaml")
	require.NoError(t, os.WriteFile(cfgPath, []byte(`
profile:
  name: "legacy-repo"
  language: "go"
  locale: "zh-CN"
agent:
  engine: "claude"
  commands:
    claude: "claude"
    codex: "codex"
  timeout: 900
  max_turns: 80
  allow_user_plugins: false
  parallelism: 3
  model: "legacy-model"
  retry:
    max_retries: 5
    initial_interval: 10
    max_interval: 60
skills:
  locale: "en-US"
  paths:
    claude: ".claude/skills/legacy-repo-dev"
logging:
  level: "DEBUG"
exclude:
  gitignore: true
  paths: []
`), 0o644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := repo.Get()

	// 历史 CLI engine "claude" 被静默忽略，llm.provider 保持空值自动接管到全局/环境变量。
	require.Empty(t, cfg.LLM.Provider)
	require.Equal(t, 900, cfg.LLM.Timeout)
	require.Equal(t, 3, cfg.LLM.Parallelism)
	require.Equal(t, "legacy-model", cfg.LLM.Model)
	require.Equal(t, 5, cfg.LLM.Retry.MaxRetries)
	require.Equal(t, 10, cfg.LLM.Retry.InitialInterval)
	require.Equal(t, 60, cfg.LLM.Retry.MaxInterval)
	// skills.target 未显式设置时仍兼容沿用旧 agent.engine，保持输出目录不变。
	require.Equal(t, "claude", repo.GetEffectiveSkillsTarget())

	// 保存更新后应迁移为 llm: 并清理废弃的 agent: 区块。
	require.NoError(t, repo.Update(cfg))
	saved, err := os.ReadFile(cfgPath)
	require.NoError(t, err)
	require.Contains(t, string(saved), "llm:")
	require.NotContains(t, string(saved), "\nagent:")
	require.NotContains(t, string(saved), "commands:")
	require.NotContains(t, string(saved), "api_key:")
}

func TestMaskAPIKey(t *testing.T) {
	require.Equal(t, "", MaskAPIKey(""))
	require.Equal(t, "****", MaskAPIKey("short"))
	require.Equal(t, "****", MaskAPIKey("12345678"))
	require.Equal(t, "sk-p****7890", MaskAPIKey("sk-p1237890"))
	require.Equal(t, "sk-pro****wxyz", MaskAPIKey("sk-proj-abcdefg123456wxyz"))
}
