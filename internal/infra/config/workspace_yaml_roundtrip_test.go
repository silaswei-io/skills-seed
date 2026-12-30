package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestSetWorkspaceConfigAndUpdatePersistExposeChildSkillsRoundTrip(t *testing.T) {
	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := repo.Get()
	cfg.Project.Name = "suite"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Workspace.Parallelism = 3
	cfg.Workspace.ExposeChildSkills = true
	cfg.Workspace.Projects = []WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	// P1-2: 重新从磁盘实例化 Repository 校验 workspace.expose_child_skills 已真实持久化落盘。
	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.True(t, reloaded.GetWorkspaceConfig().ExposeChildSkills)
	require.Equal(t, 3, reloaded.GetWorkspaceConfig().Parallelism)

	// 通过 SetWorkspaceConfig 关闭后再次落盘重读验证。
	wsCfg := reloaded.GetWorkspaceConfig()
	wsCfg.ExposeChildSkills = false
	require.NoError(t, reloaded.SetWorkspaceConfig(wsCfg))

	reloadedAgain, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.False(t, reloadedAgain.GetWorkspaceConfig().ExposeChildSkills)
}

func TestLegacyV101WorkspaceConfigWithoutExposeChildSkillsUpgradesCleanly(t *testing.T) {
	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	legacyYAML := `profile:
  name: "legacy-ws"
  mode: "workspace"
  locale: "zh-CN"
workspace:
  parallelism: 2
  projects:
    - id: "api"
      path: "api"
      type: "backend"
      language: "go"
`
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(legacyYAML), 0o644))

	repo, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.False(t, repo.GetWorkspaceConfig().ExposeChildSkills)

	wsCfg := repo.GetWorkspaceConfig()
	wsCfg.ExposeChildSkills = true
	require.NoError(t, repo.SetWorkspaceConfig(wsCfg))

	reloaded, err := NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.True(t, reloaded.GetWorkspaceConfig().ExposeChildSkills)
	require.Equal(t, 2, reloaded.GetWorkspaceConfig().Parallelism)
}

func TestOpenReadOnlyRepositoryNeverCreatesDefaultConfigFile(t *testing.T) {
	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))

	repo, err := OpenReadOnlyRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.False(t, repo.HasConfigFile())
	require.NoFileExists(t, filepath.Join(seedPath, "config.yaml"))

	// 存在 config.yaml 时，只读打开应正常读取且标记 HasConfigFile() == true。
	rwRepo, err := NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	require.True(t, rwRepo.HasConfigFile())

	roLoaded, err := OpenReadOnlyRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	require.True(t, roLoaded.HasConfigFile())
	require.Equal(t, "en-US", roLoaded.GetToolLocale())
}
