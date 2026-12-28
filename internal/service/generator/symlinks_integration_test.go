package generator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestGeneratorServiceManagesRelativeSymlinksLifecycle(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.Language = "go"
	cfg.Project.RootPath = projectRoot
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills", ".cursor/skills"}
	require.NoError(t, cfgRepo.Update(cfg))

	// 同级预放用户自有技能，确保后续移除软链时绝不误删。
	userSkill := filepath.Join(projectRoot, ".cursor", "skills", "user-own", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(userSkill), 0o755))
	require.NoError(t, os.WriteFile(userSkill, []byte("# User Own\n"), 0o644))

	patternRepo := &mocks.MockPatternRepository{}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{ProjectName: "demo", Language: "go"}, nil
		},
	}
	loader := skills.NewLoader("en-US")
	svc := NewGeneratorService(patternRepo, nil, profileRepo, loader, cfgRepo, nil, nil)

	nav := &codegraph.Index{}
	opts := GenerateOptions{NavigationIndex: nav, NavigationHash: "nav-1"}

	// 1. 首次生成：主目录落盘 + 两条相对软链创建 + manifest 登记。
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), cfgRepo.GetEffectiveSkillsPath(), opts))

	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	require.FileExists(t, filepath.Join(primary, "SKILL.md"))
	for _, mirror := range []string{".claude/skills/demo-dev", ".cursor/skills/demo-dev"} {
		target, readErr := os.Readlink(filepath.Join(projectRoot, filepath.FromSlash(mirror)))
		require.NoError(t, readErr)
		require.False(t, filepath.IsAbs(target))
		require.Equal(t, "../../.agents/skills/demo-dev", filepath.ToSlash(target))
	}

	manifestPath := skilloutput.ManifestPath(seedPath, cfgRepo.GetEffectiveSkillsTarget())
	manifest, err := skilloutput.ReadManifest(manifestPath)
	require.NoError(t, err)
	require.Len(t, manifest.ManagedSymlinks, 2)

	// 2. 移除 .cursor/skills 镜像后重新生成：安全删除 .cursor/skills/demo-dev，保留用户自有技能与 .claude/skills/demo-dev。
	cfg = cfgRepo.Get()
	cfg.Skills.Links = []string{".claude/skills"}
	require.NoError(t, cfgRepo.Update(cfg))

	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), cfgRepo.GetEffectiveSkillsPath(), opts))
	_, err = os.Lstat(filepath.Join(projectRoot, ".cursor", "skills", "demo-dev"))
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, userSkill)
	require.FileExists(t, filepath.Join(projectRoot, ".claude", "skills", "demo-dev", "SKILL.md"))

	manifest, err = skilloutput.ReadManifest(manifestPath)
	require.NoError(t, err)
	require.Equal(t, []skilloutput.ManagedSymlink{
		{LinkPath: ".claude/skills/demo-dev", Target: "../../.agents/skills/demo-dev"},
	}, manifest.ManagedSymlinks)
}

func TestGeneratorServiceMigratingSkillsDirToHistoricalManagedSymlinkDir(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.Language = "go"
	cfg.Project.RootPath = projectRoot
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills"}
	require.NoError(t, cfgRepo.Update(cfg))

	patternRepo := &mocks.MockPatternRepository{}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) {
			return &domain.ProjectProfile{ProjectName: "demo", Language: "go"}, nil
		},
	}
	svc := NewGeneratorService(patternRepo, nil, profileRepo, skills.NewLoader("en-US"), cfgRepo, nil, nil)
	opts := GenerateOptions{NavigationIndex: &codegraph.Index{}, NavigationHash: "nav-1"}

	// 1. 初始状态：主目录 .agents/skills/demo-dev，受管软链 .claude/skills/demo-dev -> ../../.agents/skills/demo-dev。
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), cfgRepo.GetEffectiveSkillsPath(), opts))
	claudePath := filepath.Join(projectRoot, ".claude", "skills", "demo-dev")
	info, err := os.Lstat(claudePath)
	require.NoError(t, err)
	require.NotZero(t, info.Mode()&os.ModeSymlink)

	// 在旧主目录放置标记文件，验证迁移到 .claude/skills 时绝不会穿透软链误写旧主目录。
	oldPrimary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	sentinelPath := filepath.Join(oldPrimary, "old-sentinel.txt")
	require.NoError(t, os.WriteFile(sentinelPath, []byte("old-primary\n"), 0o644))

	// 2. 迁移 skills.dir 到历史受管软链目录 .claude/skills 并清空 links。
	cfg = cfgRepo.Get()
	cfg.Skills.Dir = ".claude/skills"
	cfg.Skills.Links = []string{}
	require.NoError(t, cfgRepo.Update(cfg))

	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), cfgRepo.GetEffectiveSkillsPath(), opts))

	// 新主目录必须是真实目录（非软链）且完整存在，不得被 Reconcile/SyncManagedSymlinks 误删！
	newInfo, err := os.Lstat(claudePath)
	require.NoError(t, err)
	require.Zero(t, newInfo.Mode()&os.ModeSymlink, "migrated primary dir must be a real directory, not a symlink")
	require.True(t, newInfo.IsDir())
	require.FileExists(t, filepath.Join(claudePath, "SKILL.md"))
	require.NoFileExists(t, filepath.Join(claudePath, "old-sentinel.txt"))
	require.FileExists(t, sentinelPath)

	manifestPath := skilloutput.ManifestPath(seedPath, cfgRepo.GetEffectiveSkillsTarget())
	manifest, err := skilloutput.ReadManifest(manifestPath)
	require.NoError(t, err)
	require.Equal(t, ".claude/skills/demo-dev", manifest.OutputPath)
	require.Empty(t, manifest.ManagedSymlinks)
}
