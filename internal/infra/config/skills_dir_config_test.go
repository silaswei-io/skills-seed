package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSkillsDirAndLinksDefaultDecoupledFromLLMProvider(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := repo.Get()
	cfg.Project.Name = "payments-api"
	cfg.LLM.Provider = ProviderAnthropic
	require.NoError(t, repo.Update(cfg))

	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.Equal(t, DefaultSkillsDir, reloaded.GetEffectiveSkillsDir())
	require.Empty(t, reloaded.GetEffectiveSkillsLinks())
	require.Equal(t, ".agents/skills/payments-api-dev", reloaded.GetEffectiveSkillsPath())

	raw, err := os.ReadFile(filepath.Join(seedPath, "config.yaml"))
	require.NoError(t, err)
	require.Contains(t, string(raw), `dir: ".agents/skills"`)
	require.Contains(t, string(raw), "links: []")
	require.NotContains(t, string(raw), "\n  target:")
}

func TestLegacySkillsTargetAndPathsBackwardCompatibility(t *testing.T) {
	t.Run("explicit legacy paths is preserved", func(t *testing.T) {
		seedPath := filepath.Join(t.TempDir(), ".skills-seed")
		require.NoError(t, os.MkdirAll(seedPath, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "legacy-app"
  locale: "zh-CN"
skills:
  target: "claude"
  locale: "en-US"
  paths:
    claude: ".claude/skills/legacy-app-dev"
    codex: ".agents/skills/legacy-app-dev"
`), 0o644))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)
		require.Equal(t, ".claude/skills", repo.GetEffectiveSkillsDir())
		require.Equal(t, ".claude/skills/legacy-app-dev", repo.GetEffectiveSkillsPath())
		require.Empty(t, repo.GetEffectiveSkillsLinks())

		// 保存迁移后仍保持兼容路径。
		require.NoError(t, repo.Update(repo.Get()))
		reloaded, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)
		require.Equal(t, ".claude/skills", reloaded.GetEffectiveSkillsDir())
		require.Equal(t, ".claude/skills/legacy-app-dev", reloaded.GetEffectiveSkillsPath())
	})

	t.Run("explicit legacy paths with custom leaf survives save and reload", func(t *testing.T) {
		seedPath := filepath.Join(t.TempDir(), ".skills-seed")
		require.NoError(t, os.MkdirAll(seedPath, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
  locale: "en-US"
skills:
  target: "claude"
  paths:
    claude: ".claude/skills/custom-leaf"
`), 0o644))

		repo, err := NewRepository(seedPath, "en-US")
		require.NoError(t, err)
		require.Equal(t, ".claude/skills", repo.GetEffectiveSkillsDir())
		require.Equal(t, ".claude/skills/custom-leaf", repo.GetEffectiveSkillsPath())

		require.NoError(t, repo.Update(repo.Get()))
		reloaded, err := NewRepository(seedPath, "en-US")
		require.NoError(t, err)
		require.Equal(t, ".claude/skills", reloaded.GetEffectiveSkillsDir())
		require.Equal(t, ".claude/skills/custom-leaf", reloaded.GetEffectiveSkillsPath())
		require.Equal(t, "custom-leaf", reloaded.GetSkillsConfig().Name)
	})

	t.Run("legacy target without explicit paths defaults to .agents/skills", func(t *testing.T) {
		seedPath := filepath.Join(t.TempDir(), ".skills-seed")
		require.NoError(t, os.MkdirAll(seedPath, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "modern-app"
  locale: "zh-CN"
agent:
  engine: "claude"
skills:
  target: "claude"
`), 0o644))

		repo, err := NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)
		require.Equal(t, DefaultSkillsDir, repo.GetEffectiveSkillsDir())
		require.Equal(t, ".agents/skills/modern-app-dev", repo.GetEffectiveSkillsPath())
		require.Empty(t, repo.GetEffectiveSkillsLinks())
	})

	t.Run("explicit skills.dir overrides legacy target and paths", func(t *testing.T) {
		seedPath := filepath.Join(t.TempDir(), ".skills-seed")
		require.NoError(t, os.MkdirAll(seedPath, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "demo"
skills:
  dir: "team-skills"
  links:
    - ".claude/skills"
    - "team-skills"
    - ".cursor/skills"
  target: "claude"
  paths:
    claude: ".claude/skills/old"
`), 0o644))

		repo, err := NewRepository(seedPath, "en-US")
		require.NoError(t, err)
		require.Equal(t, "team-skills", repo.GetEffectiveSkillsDir())
		require.Equal(t, "team-skills/demo-dev", repo.GetEffectiveSkillsPath())
		require.Equal(t, []string{".claude/skills", ".cursor/skills"}, repo.GetEffectiveSkillsLinks())
	})
}

func TestValidateSkillsDirAndLinksRejectsEscapes(t *testing.T) {
	for _, invalid := range []string{"../escape", "a/../../escape", "/abs/skills", "~/skills", `~\skills`, ".", `C:\skills`} {
		t.Run("dir/"+invalid, func(t *testing.T) {
			require.Error(t, ValidateSkillsDir(invalid))
			require.Error(t, ValidateSkillsLinks([]string{invalid}))
		})
	}
	require.Error(t, ValidateSkillsLinks([]string{""}))
	require.NoError(t, ValidateSkillsDir(""))
	require.NoError(t, ValidateSkillsDir(".agents/skills"))
	require.NoError(t, ValidateSkillsLinks([]string{".claude/skills", ".cursor/skills"}))

	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("skills:\n  dir: '../outside'\n"), 0o644))
	_, err := NewRepository(seedPath, "en-US")
	require.Error(t, err)

	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("skills:\n  dir: '.agents/skills'\n  links:\n    - '../outside'\n"), 0o644))
	_, err = NewRepository(seedPath, "en-US")
	require.Error(t, err)
}
