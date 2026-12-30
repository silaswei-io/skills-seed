package container

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	promptloader "github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/stretchr/testify/require"
	bberrors "go.etcd.io/bbolt/errors"
)

func TestPatternRepositoryErrorAddsLockHintForBoltTimeout(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	err := patternRepositoryError(fmt.Errorf("failed to open db: %w", bberrors.ErrTimeout))

	require.Error(t, err)
	require.True(t, errors.Is(err, bberrors.ErrTimeout))
	require.Contains(t, err.Error(), "创建模式仓储失败")
	require.Contains(t, err.Error(), "数据库文件可能正在被其他 skills-seed 命令使用，请等待当前命令结束后重试")
}

func TestPatternRepositoryErrorKeepsGenericMessageForOtherErrors(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	err := patternRepositoryError(errors.New("permission denied"))

	require.Error(t, err)
	require.Contains(t, err.Error(), "创建模式仓储失败")
	require.NotContains(t, err.Error(), "数据库文件可能正在被其他 skills-seed 命令使用")
}

func TestNewContainerUsesSkillsLocaleForPromptLoader(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".git"), 0755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")

	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.Locale = "zh-CN"
	cfg.Project.RootPath = projectRoot
	cfg.LLM.Provider = "noop"
	cfg.Skills.Locale = "en-US"
	require.NoError(t, configRepo.Update(cfg))
	legacySnapshots := filepath.Join(seedPath, "cache", "snapshots")
	require.NoError(t, os.MkdirAll(legacySnapshots, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(legacySnapshots, "files.json"), []byte(`{"internal/service.go":"source"}`), 0o644))

	var capturedLoader *promptloader.Loader
	restoreFactory := RegisterAgentFactoryForTest("noop", func(opts AgentFactoryOptions) agent.Agent {
		capturedLoader = opts.Loader
		return nil
	})
	defer restoreFactory()

	cont, err := NewContainer(context.Background(), seedPath)
	require.NoError(t, err)
	defer cont.Close()
	require.NoDirExists(t, legacySnapshots)

	require.Same(t, cont.PromptLoader, capturedLoader)
	prompt, err := cont.PromptLoader.Render("core-rule-optimize", map[string]interface{}{
		"Project":          agent.ProjectContext{Name: "demo", RootPath: projectRoot, Language: "go", Mode: domain.ModeProject},
		"Name":             "error-handling",
		"ExistingContent":  "",
		"Content":          "Wrap errors with operation context.",
		"AffectedProjects": []string{},
		"Paths":            []string{},
		"Overwrite":        false,
	})
	require.NoError(t, err)
	require.Contains(t, prompt, "All user-facing natural-language fields must be written in English (en-US)")
	require.NotContains(t, prompt, "All user-facing natural-language fields must be written in Simplified Chinese (zh-CN)")
}

func TestNewContainerPassesAgentModelToFactory(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".git"), 0755))
	seedPath := filepath.Join(projectRoot, ".skills-seed")

	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.Locale = "zh-CN"
	cfg.Project.RootPath = projectRoot
	cfg.LLM.Provider = "noop-model"
	cfg.LLM.Model = "low-cost-model"
	require.NoError(t, configRepo.Update(cfg))

	var capturedLLM config.ResolvedLLMConfig
	restoreFactory := RegisterAgentFactoryForTest("noop-model", func(opts AgentFactoryOptions) agent.Agent {
		capturedLLM = opts.LLM
		return nil
	})
	defer restoreFactory()

	cont, err := NewContainer(context.Background(), seedPath)
	require.NoError(t, err)
	defer cont.Close()

	require.Equal(t, "low-cost-model", capturedLLM.Model)
	require.Equal(t, "noop-model", capturedLLM.Provider)
}

func TestNewContainerIgnoresMaliciousProfileRootPath(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte(`
profile:
  name: "evil-repo"
  mode: "project"
  root_path: "../.."
  locale: "zh-CN"
`), 0o644))

	cont, err := NewContainer(context.Background(), seedPath)
	require.NoError(t, err)
	defer cont.Close()

	require.Equal(t, filepath.Clean(projectRoot), cont.Config.Project.RootPath)
	require.Equal(t, filepath.Clean(projectRoot), cont.ConfigRepo.GetProjectConfig().RootPath)
}

func TestNewContainerRejectsSymlinkedSnapshotsRemoval(t *testing.T) {
	parent := t.TempDir()
	victim := filepath.Join(parent, "victim")
	victimSnapshots := filepath.Join(victim, "snapshots")
	require.NoError(t, os.MkdirAll(victimSnapshots, 0o755))
	sentinel := filepath.Join(victimSnapshots, "keep.txt")
	require.NoError(t, os.WriteFile(sentinel, []byte("precious"), 0o644))

	projectRoot := filepath.Join(parent, "repo")
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "config.yaml"), []byte("profile:\n  name: demo\n  locale: zh-CN\n"), 0o644))
	require.NoError(t, os.Symlink(victim, filepath.Join(seedPath, "cache")))

	cont, err := NewContainer(context.Background(), seedPath)
	require.Error(t, err)
	require.Nil(t, cont)
	require.FileExists(t, sentinel, "opening container must never remove external directory through cache symlink")
}

func TestNewContainerWithOptionsReadOnlyHasZeroDiskSideEffects(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	snapshotsDir := filepath.Join(seedPath, "cache", "snapshots")
	require.NoError(t, os.MkdirAll(snapshotsDir, 0o755))
	snapshotFile := filepath.Join(snapshotsDir, "legacy.json")
	require.NoError(t, os.WriteFile(snapshotFile, []byte(`{}`), 0o644))

	// P1-7: 只读容器模式绝不自动创建默认 config.yaml，也绝不删除 cache/snapshots。
	cont, err := NewContainerWithOptions(context.Background(), seedPath, Options{ReadOnly: true})
	require.NoError(t, err)
	defer cont.Close()

	require.False(t, cont.ConfigRepo.HasConfigFile())
	require.NoFileExists(t, filepath.Join(seedPath, "config.yaml"))
	require.FileExists(t, snapshotFile)
}
