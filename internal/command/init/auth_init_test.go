package initcmd

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent/llm"
	authcmd "github.com/silaswei-io/skills-seed/internal/command/auth"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func clearAllLLMEnv(t *testing.T) {
	t.Helper()
	t.Setenv(config.EnvSkillsSeedHome, filepath.Join(t.TempDir(), "home"))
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
}

func TestInitSilentlyReusesExistingGlobalOrEnvKey(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	clearAllLLMEnv(t)
	t.Setenv("OPENAI_API_KEY", "sk-existing-env-key-123456")

	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)
	prevDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() { _ = os.Chdir(prevDir) })

	prevHook := initAuthWizardOptions
	initAuthWizardOptions = authcmd.WizardOptions{
		AllowSkip: true,
		IsTTY:     func(io.Reader) bool { return true },
	}
	t.Cleanup(func() { initAuthWizardOptions = prevHook })

	var out bytes.Buffer
	cmd := Cmd()
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--locale", "en-US"})
	require.NoError(t, cmd.Execute())
	// 已有可用 Key 时静默复用，不弹出引导、不写提示。
	require.NotContains(t, out.String(), "Configure global credentials")
	require.NotContains(t, out.String(), "No LLM API key configured")
}

func TestInitPromptsInTTYWhenMissingKeyAndSupportsSkipOrSave(t *testing.T) {
	t.Run("user skips setup in TTY", func(t *testing.T) {
		require.NoError(t, i18n.Init("en-US"))
		clearAllLLMEnv(t)

		projectRoot := t.TempDir()
		initGitDir(t, projectRoot)
		prevDir, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(projectRoot))
		t.Cleanup(func() { _ = os.Chdir(prevDir) })

		prevHook := initAuthWizardOptions
		initAuthWizardOptions = authcmd.WizardOptions{
			AllowSkip: true,
			IsTTY:     func(io.Reader) bool { return true },
		}
		t.Cleanup(func() { initAuthWizardOptions = prevHook })

		var out bytes.Buffer
		cmd := Cmd()
		cmd.SetIn(strings.NewReader("n\n"))
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"--locale", "en-US"})
		require.NoError(t, cmd.Execute())

		require.Contains(t, out.String(), "Configure global credentials")
		require.Contains(t, out.String(), "Zero-LLM")
		globalPath, _ := config.GlobalConfigPath()
		require.NoFileExists(t, globalPath)
	})

	t.Run("user completes global auth setup in TTY", func(t *testing.T) {
		require.NoError(t, i18n.Init("en-US"))
		clearAllLLMEnv(t)

		projectRoot := t.TempDir()
		initGitDir(t, projectRoot)
		prevDir, err := os.Getwd()
		require.NoError(t, err)
		require.NoError(t, os.Chdir(projectRoot))
		t.Cleanup(func() { _ = os.Chdir(prevDir) })

		prevHook := initAuthWizardOptions
		initAuthWizardOptions = authcmd.WizardOptions{
			AllowSkip: true,
			IsTTY:     func(io.Reader) bool { return true },
			Probe: func(_ context.Context, cfg config.ResolvedLLMConfig) (llm.ProbeResult, error) {
				return llm.ProbeResult{Provider: cfg.Provider, Model: cfg.Model, Duration: 10 * time.Millisecond}, nil
			},
		}
		t.Cleanup(func() { initAuthWizardOptions = prevHook })

		var out bytes.Buffer
		cmd := Cmd()
		cmd.SetIn(strings.NewReader("y\n1\n\ngpt-4o-mini\n3\nlow\nsk-init-wizard-key-123456\n"))
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"--locale", "en-US"})
		require.NoError(t, cmd.Execute())

		globalCfg, err := config.LoadGlobalConfig()
		require.NoError(t, err)
		require.Equal(t, config.ProviderOpenAI, globalCfg.LLM.Provider)
		require.Equal(t, "sk-init-wizard-key-123456", globalCfg.LLM.APIKey)
		require.Equal(t, 3, globalCfg.LLM.Parallelism)
		require.Equal(t, config.ReasoningEffortLow, globalCfg.LLM.ReasoningEffort)

		// 确保仓库 .skills-seed/config.yaml 绝对不包含明文 Key，且显式写出 workspace.parallelism、llm.max_tokens 与 llm.reasoning_effort。
		repoCfgData, err := os.ReadFile(filepath.Join(projectRoot, ".skills-seed", "config.yaml"))
		require.NoError(t, err)
		require.NotContains(t, string(repoCfgData), "sk-init-wizard-key-123456")
		require.Contains(t, string(repoCfgData), "parallelism: 0")
		require.Contains(t, string(repoCfgData), "max_tokens: 0")
		require.Contains(t, string(repoCfgData), `reasoning_effort: ""`)
	})
}

func TestInitNonTTYAndYesFlagNeverBlock(t *testing.T) {
	for _, tc := range []struct {
		name  string
		isTTY bool
		args  []string
	}{
		{name: "non-tty without --yes", isTTY: false, args: []string{"--locale", "en-US"}},
		{name: "tty with --yes", isTTY: true, args: []string{"--locale", "en-US", "--yes"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, i18n.Init("en-US"))
			clearAllLLMEnv(t)

			projectRoot := t.TempDir()
			initGitDir(t, projectRoot)
			prevDir, err := os.Getwd()
			require.NoError(t, err)
			require.NoError(t, os.Chdir(projectRoot))
			t.Cleanup(func() { _ = os.Chdir(prevDir) })

			prevHook := initAuthWizardOptions
			initAuthWizardOptions = authcmd.WizardOptions{
				AllowSkip: true,
				IsTTY:     func(io.Reader) bool { return tc.isTTY },
			}
			t.Cleanup(func() { initAuthWizardOptions = prevHook })

			var out bytes.Buffer
			cmd := Cmd()
			cmd.SetIn(strings.NewReader(""))
			cmd.SetOut(&out)
			cmd.SetArgs(tc.args)
			require.NoError(t, cmd.Execute())
			require.Contains(t, out.String(), "Zero-LLM")
			require.NotContains(t, out.String(), "Configure global credentials")
		})
	}
}
