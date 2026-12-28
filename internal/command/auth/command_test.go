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
	cmd.SetIn(strings.NewReader("2\n\nclaude-sonnet-4-5\nsk-ant-wizard-key-556677\n"))
	cmd.SetOut(&out)
	cmd.SetArgs(nil)

	require.NoError(t, cmd.Execute())
	require.Equal(t, config.ProviderAnthropic, probed.Provider)
	require.Equal(t, "sk-ant-wizard-key-556677", probed.APIKey)
	require.Contains(t, out.String(), "连通性测试通过")
	require.NotContains(t, out.String(), "sk-ant-wizard-key-556677")

	loaded, err := config.LoadGlobalConfig()
	require.NoError(t, err)
	require.Equal(t, config.ProviderAnthropic, loaded.LLM.Provider)
	require.Equal(t, "sk-ant-wizard-key-556677", loaded.LLM.APIKey)
}

func TestAuthInteractiveWizardProbeFailureCancel(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	homeDir := filepath.Join(t.TempDir(), "home")
	t.Setenv(config.EnvSkillsSeedHome, homeDir)

	var out bytes.Buffer
	saved, err := RunInteractiveWizard(context.Background(),
		strings.NewReader("1\n\n\nsk-bad-key-123456\nn\n"),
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
