package auth

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent/llm"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestAuthSetStatusClearAnd0600Perm(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	homeDir := filepath.Join(t.TempDir(), "skills-seed-home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)
	t.Setenv(config.EnvSkillsSeedAPIKey, "")
	t.Setenv(config.EnvSkillsSeedProvider, "")
	t.Setenv(config.EnvSkillsSeedBaseURL, "")
	t.Setenv(config.EnvSkillsSeedModel, "")
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "")
	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	secret := "sk-proj-secret-value-99887766"

	// 1. auth set 非交互写入 0600 全局凭据，且不回显明文。
	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{
		"set",
		"--provider", "openai",
		"--base-url", "https://api.deepseek.com/v1",
		"--model", "deepseek-chat",
		"--api-key", secret,
	})
	require.NoError(t, cmd.Execute())
	require.NotContains(t, out.String(), secret)
	require.Contains(t, out.String(), "sk-pro****7766")

	cfgPath := filepath.Join(homeDir, "config.yaml")
	info, err := os.Stat(cfgPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	// 2. auth status 脱敏显示全局来源。
	out.Reset()
	statusCommand := NewCmd(WizardOptions{})
	statusCommand.SetOut(&out)
	statusCommand.SetArgs([]string{"status"})
	require.NoError(t, statusCommand.Execute())
	require.Contains(t, out.String(), "openai (global)")
	require.Contains(t, out.String(), "deepseek-chat (global)")
	require.Contains(t, out.String(), "sk-pro****7766 (global)")
	require.NotContains(t, out.String(), secret)

	// 3. 环境变量覆盖全局凭据并准确标出来源。
	envSecret := "sk-env-override-11223344"
	t.Setenv("OPENAI_API_KEY", envSecret)
	out.Reset()
	statusCommand = NewCmd(WizardOptions{})
	statusCommand.SetOut(&out)
	statusCommand.SetArgs([]string{"status"})
	require.NoError(t, statusCommand.Execute())
	require.Contains(t, out.String(), "env:OPENAI_API_KEY")
	require.NotContains(t, out.String(), envSecret)

	// 4. auth clear 删除全局文件并提示环境变量仍生效。
	out.Reset()
	clearCommand := NewCmd(WizardOptions{})
	clearCommand.SetOut(&out)
	clearCommand.SetArgs([]string{"clear"})
	require.NoError(t, clearCommand.Execute())
	require.NoFileExists(t, cfgPath)
	require.Contains(t, out.String(), "env:OPENAI_API_KEY")
}

func TestAuthInteractiveWizardWithProbe(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)

	var probed config.ResolvedLLMConfig
	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{
		IsTTY: func(io.Reader) bool { return true },
		Probe: func(_ context.Context, cfg config.ResolvedLLMConfig) (llm.ProbeResult, error) {
			probed = cfg
			return llm.ProbeResult{Provider: cfg.Provider, Model: cfg.Model, Duration: 42 * time.Millisecond}, nil
		},
	})
	cmd.SetIn(strings.NewReader("2\n\nclaude-sonnet-4-5\n4\nlow\nsk-ant-wizard-key-556677\n"))
	cmd.SetOut(&out)
	cmd.SetArgs(nil)

	require.NoError(t, cmd.Execute())
	require.Equal(t, config.ProviderAnthropic, probed.Provider)
	require.Equal(t, "sk-ant-wizard-key-556677", probed.APIKey)
	require.Equal(t, config.ReasoningEffortLow, probed.ReasoningEffort)
	require.Contains(t, out.String(), "连通性测试通过")
	require.NotContains(t, out.String(), "sk-ant-wizard-key-556677")

	loaded, err := config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, config.ProviderAnthropic, loaded.LLM.Provider)
	require.Equal(t, "sk-ant-wizard-key-556677", loaded.LLM.APIKey)
	require.Equal(t, 4, loaded.LLM.Parallelism)
	require.Equal(t, config.ReasoningEffortLow, loaded.LLM.ReasoningEffort)
}

func TestAuthInteractiveWizardProbeFailureCancel(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)

	var out bytes.Buffer
	saved, err := RunInteractiveWizard(context.Background(),
		strings.NewReader("1\n\n\n\n\nsk-bad-key-123456\nn\n"),
		&out,
		WizardOptions{
			IsTTY: func(io.Reader) bool { return true },
			Probe: func(_ context.Context, _ config.ResolvedLLMConfig) (llm.ProbeResult, error) {
				return llm.ProbeResult{}, errors.New("HTTP 401 unauthorized")
			},
		},
	)
	require.NoError(t, err)
	require.False(t, saved)
	require.Contains(t, out.String(), "Connectivity check failed")
	require.NoFileExists(t, filepath.Join(homeDir, "config.yaml"))
}

func TestAuthInteractiveRequiresTTY(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{
		IsTTY: func(io.Reader) bool { return false },
	})
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&out)
	cmd.SetArgs(nil)
	err := cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), "auth set")
}

func TestAuthStatusReportsGlobalSourceOutsideProjectAndUnderHome(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	fakeHome := t.TempDir()
	globalDir := filepath.Join(fakeHome, ".skills-seed")
	t.Setenv(config.EnvSkillsSeedHome, globalDir)
	t.Setenv(config.EnvSkillsSeedAPIKey, "")
	t.Setenv(config.EnvSkillsSeedProvider, "")
	t.Setenv(config.EnvSkillsSeedBaseURL, "")
	t.Setenv(config.EnvSkillsSeedModel, "")
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "")
	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	// 通过 auth set 写入全局配置（不传 --parallelism，默认并发应为 2 (default)）。
	var out bytes.Buffer
	setCommand := NewCmd(WizardOptions{})
	setCommand.SetOut(&out)
	setCommand.SetArgs([]string{
		"set",
		"--provider", "anthropic",
		"--base-url", "https://gateway.example.com/anthropic",
		"--model", "claude-sonnet-4-5",
		"--api-key", "sk-ant-global-secret-123456",
	})
	require.NoError(t, setCommand.Execute())

	// 在 fakeHome 下的未初始化子目录运行 auth status：不得把 ~/.skills-seed 误判为 (project)。
	subDir := filepath.Join(fakeHome, "work", "uninitialized")
	require.NoError(t, os.MkdirAll(subDir, 0o755))
	origDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(subDir))
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	out.Reset()
	statusCmd := NewCmd(WizardOptions{})
	statusCmd.SetOut(&out)
	statusCmd.SetArgs([]string{"status"})
	require.NoError(t, statusCmd.Execute())
	require.Contains(t, out.String(), "anthropic (global)")
	require.Contains(t, out.String(), "claude-sonnet-4-5 (global)")
	require.Contains(t, out.String(), "https://gateway.example.com/anthropic (global)")
	require.Contains(t, out.String(), "(global)")
	require.Contains(t, out.String(), "2 (default)")
	require.NotContains(t, out.String(), "(project)")

	// 在已初始化但未覆盖 llm 字段的项目中运行 auth status，同样应标注 (global)。
	projDir := filepath.Join(fakeHome, "work", "initialized-repo")
	require.NoError(t, os.MkdirAll(filepath.Join(projDir, ".skills-seed"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
  mode: "project"
llm:
  provider: ""
  base_url: ""
  model: ""
  parallelism: 0
`), 0o644))
	require.NoError(t, os.Chdir(projDir))

	out.Reset()
	statusCmd = NewCmd(WizardOptions{})
	statusCmd.SetOut(&out)
	statusCmd.SetArgs([]string{"status"})
	require.NoError(t, statusCmd.Execute())
	require.Contains(t, out.String(), "anthropic (global)")
	require.Contains(t, out.String(), "claude-sonnet-4-5 (global)")
	require.Contains(t, out.String(), "2 (default)")
	require.NotContains(t, out.String(), "(project)")
}

func TestAuthSetParallelismAndThreeLayerStatusPrecedence(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)
	t.Setenv(config.EnvSkillsSeedAPIKey, "")
	t.Setenv(config.EnvSkillsSeedProvider, "")
	t.Setenv(config.EnvSkillsSeedBaseURL, "")
	t.Setenv(config.EnvSkillsSeedModel, "")
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "")
	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	projDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projDir, ".skills-seed"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
llm:
  parallelism: 0
`), 0o644))
	origDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projDir))
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	// 1. auth set --parallelism 2 写入全局配置。
	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{
		"set",
		"--provider", "openai",
		"--api-key", "sk-parallel-key-123456",
		"--parallelism", "2",
	})
	require.NoError(t, cmd.Execute())

	loaded, err := config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, 2, loaded.LLM.Parallelism)

	// 2. 单独更新 --parallelism 3，保留既有 provider 与 key。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--parallelism", "3"})
	require.NoError(t, cmd.Execute())

	loaded, err = config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, 3, loaded.LLM.Parallelism)
	require.Equal(t, "sk-parallel-key-123456", loaded.LLM.APIKey)

	// 负数应被拒绝。
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--parallelism", "-1"})
	require.Error(t, cmd.Execute())

	// 3. auth status 显示全局并发 3 (global)。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "3 (global)")

	// 4. 项目配置覆盖全局并发 -> 5 (project)。
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
llm:
  parallelism: 5
`), 0o644))
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "5 (project)")

	// 5. 环境变量 SKILLS_SEED_LLM_PARALLELISM 最高优先级覆盖 -> 1 (env:SKILLS_SEED_LLM_PARALLELISM)。
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "1")
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "1 (env:SKILLS_SEED_LLM_PARALLELISM)")
}

func TestAuthSetReasoningEffortPartialUpdateAndThreeLayerPrecedence(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)
	t.Setenv(config.EnvSkillsSeedAPIKey, "")
	t.Setenv(config.EnvSkillsSeedProvider, "")
	t.Setenv(config.EnvSkillsSeedBaseURL, "")
	t.Setenv(config.EnvSkillsSeedModel, "")
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "")
	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	projDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projDir, ".skills-seed"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
llm:
  reasoning_effort: ""
`), 0o644))
	origDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projDir))
	t.Cleanup(func() { _ = os.Chdir(origDir) })

	// 1. 写入完整全局配置（含 max_tokens 等扩展字段）。
	require.NoError(t, config.SaveGlobalConfig(&config.GlobalConfig{
		LLM: config.GlobalLLMConfig{
			Provider:    config.ProviderAnthropic,
			BaseURL:     "https://gateway.example.com/anthropic",
			Model:       "claude-sonnet-4-5",
			APIKey:      "sk-ant-keep-me-99887766",
			Parallelism: 2,
			MaxTokens:   24576,
		},
	}))

	// 未设置 reasoning_effort 时 auth status 默认展示 off (default)。
	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "Reasoning")
	require.Contains(t, out.String(), "off (default)")

	// 2. 仅更新 --reasoning-effort low：不得清空既有 api_key / base_url / model / provider / parallelism / max_tokens。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--reasoning-effort", "low"})
	require.NoError(t, cmd.Execute())

	loaded, err := config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, config.ProviderAnthropic, loaded.LLM.Provider)
	require.Equal(t, "https://gateway.example.com/anthropic", loaded.LLM.BaseURL)
	require.Equal(t, "claude-sonnet-4-5", loaded.LLM.Model)
	require.Equal(t, "sk-ant-keep-me-99887766", loaded.LLM.APIKey)
	require.Equal(t, 2, loaded.LLM.Parallelism)
	require.Equal(t, 24576, loaded.LLM.MaxTokens)
	require.Equal(t, config.ReasoningEffortLow, loaded.LLM.ReasoningEffort)

	// 3. 仅更新 --parallelism 4：同样保留 reasoning_effort 与全部既有字段。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--parallelism", "4"})
	require.NoError(t, cmd.Execute())

	loaded, err = config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, "https://gateway.example.com/anthropic", loaded.LLM.BaseURL)
	require.Equal(t, "claude-sonnet-4-5", loaded.LLM.Model)
	require.Equal(t, "sk-ant-keep-me-99887766", loaded.LLM.APIKey)
	require.Equal(t, 4, loaded.LLM.Parallelism)
	require.Equal(t, config.ReasoningEffortLow, loaded.LLM.ReasoningEffort)

	// 4. 非法 --reasoning-effort 被拒绝且不破坏既有文件。
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--reasoning-effort", "ultra"})
	require.Error(t, cmd.Execute())
	loaded, err = config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, config.ReasoningEffortLow, loaded.LLM.ReasoningEffort)

	// 5. 三层优先级在 auth status 中正确展示：global -> project -> env。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "low (global)")

	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
llm:
  reasoning_effort: "medium"
`), 0o644))
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "medium (project)")

	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "high")
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "high (env:SKILLS_SEED_LLM_REASONING_EFFORT)")

	// 6. 中文 locale 展示「推理强度」。
	require.NoError(t, i18n.Init("zh-CN"))
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "推理强度")
	require.Contains(t, out.String(), "high (env:SKILLS_SEED_LLM_REASONING_EFFORT)")

	// 7. 传 "-" 清除全局 reasoning_effort（回退默认）且保留凭据。
	t.Setenv(config.EnvSkillsSeedLLMReasoningEffort, "")
	require.NoError(t, os.WriteFile(filepath.Join(projDir, ".skills-seed", "config.yaml"), []byte(`
profile:
  name: "demo"
llm:
  reasoning_effort: ""
`), 0o644))
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"set", "--reasoning-effort", "-"})
	require.NoError(t, cmd.Execute())
	loaded, err = config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Empty(t, loaded.LLM.ReasoningEffort)
	require.Equal(t, "sk-ant-keep-me-99887766", loaded.LLM.APIKey)

	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "推理强度")
	require.Contains(t, out.String(), "off (default)")
}

// P1-7: auth set 拒绝非回环明文 http:// BaseURL；auth status 脱敏 BaseURL 中的 userinfo 凭据。
func TestP17AuthSetRejectsInsecureHTTPAndStatusRedactsURLUserinfo(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))

	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)
	t.Setenv(config.EnvSkillsSeedAPIKey, "")
	t.Setenv(config.EnvSkillsSeedProvider, "")
	t.Setenv(config.EnvSkillsSeedBaseURL, "")
	t.Setenv(config.EnvSkillsSeedModel, "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")

	var out bytes.Buffer
	cmd := NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{
		"set",
		"--provider", "openai",
		"--base-url", "http://remote-proxy.example.com/v1",
		"--api-key", "sk-secret-1234",
	})
	err := cmd.Execute()
	require.Error(t, err)
	require.Contains(t, err.Error(), "insecure non-loopback HTTP")

	// 带 user:pass 的 https:// BaseURL 允许保存，但 auth status 展示必须对密码脱敏。
	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{
		"set",
		"--provider", "openai",
		"--base-url", "https://alice:super-secret-pw@proxy.example.com/v1",
		"--api-key", "sk-secret-1234567890",
	})
	require.NoError(t, cmd.Execute())

	out.Reset()
	cmd = NewCmd(WizardOptions{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"status"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "https://alice:xxxxx@proxy.example.com/v1")
	require.NotContains(t, out.String(), "super-secret-pw")
}
