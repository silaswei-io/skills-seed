package repositoryscopeconfig

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestGeneratedSkillDirsUsesConfiguredProjectRelativePaths(t *testing.T) {
	projectRoot := t.TempDir()
	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Skills.Dir = "custom-skills"
	cfg.Skills.Links = []string{".claude/skills", "mirrors/cursor"}
	require.NoError(t, configRepo.Update(cfg))

	dirs := GeneratedSkillDirs(configRepo, projectRoot)
	require.Contains(t, dirs, "custom-skills")
	require.Contains(t, dirs, "custom-skills/demo-dev")
	require.Contains(t, dirs, ".claude/skills")
	require.Contains(t, dirs, "mirrors/cursor")
	require.Empty(t, GeneratedSkillDirs(nil, t.TempDir()))

	// 验证扫描范围自动排除用户自定义 skills.dir 与 skills.links，防止自扫技能目录。
	scope := KnowledgeScope(configRepo, projectRoot)
	require.False(t, scope.AllowsKnowledge("custom-skills/demo-dev/SKILL.md"))
	require.False(t, scope.AllowsKnowledge("mirrors/cursor/demo-dev/SKILL.md"))
	require.True(t, scope.AllowsKnowledge("internal/app/service.go"))
}

func TestKnowledgeExcludesIncludesConfiguredAndGeneratedPaths(t *testing.T) {
	projectRoot := t.TempDir()
	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Exclude.Paths = []string{"private/**"}
	cfg.Skills.Dir = "custom-skills"
	cfg.Skills.Name = "demo"
	cfg.Skills.Links = []string{"custom-links"}
	require.NoError(t, configRepo.Update(cfg))

	excludes := KnowledgeExcludes(configRepo, projectRoot)
	require.Contains(t, excludes, "private/**")
	require.Contains(t, excludes, "custom-skills/**")
	require.Contains(t, excludes, "custom-skills/demo/**")
	require.Contains(t, excludes, "custom-links/**")
	require.NotEmpty(t, KnowledgeExcludes(nil, projectRoot))
}

func TestKnowledgeScopeCombinesConfigAndGitIgnore(t *testing.T) {
	projectRoot := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = projectRoot
	require.NoError(t, cmd.Run())
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, ".gitignore"), []byte("ignored.go\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "ignored.go"), []byte("package ignored\n"), 0o644))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Exclude.GitIgnore = true
	cfg.Exclude.Paths = []string{"private/**"}
	require.NoError(t, configRepo.Update(cfg))

	scope := KnowledgeScope(configRepo, projectRoot)
	require.False(t, scope.AllowsKnowledge("ignored.go"))
	require.False(t, scope.AllowsKnowledge("private/value.go"))
	require.True(t, scope.AllowsKnowledge("internal/value.go"))

	cfg.Exclude.GitIgnore = false
	require.NoError(t, configRepo.Update(cfg))
	require.True(t, KnowledgeScope(configRepo, projectRoot).AllowsKnowledge("ignored.go"))
	require.False(t, KnowledgeScope(nil, projectRoot).AllowsKnowledge(".git/config"))
	require.False(t, DefaultKnowledgeScope().AllowsKnowledge("vendor/module.go"))
}

func TestKnowledgeScopeFallsBackWhenGitRepositoryIsUnavailable(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Exclude.GitIgnore = true
	require.NoError(t, configRepo.Update(cfg))

	scope := KnowledgeScope(configRepo, filepath.Join(t.TempDir(), "missing"))
	require.True(t, scope.AllowsKnowledge("ignored.go"))
}

func TestWorkspaceProjectDirsExcludedFromRootKnowledgeScope(t *testing.T) {
	workspaceRoot := t.TempDir()
	configRepo, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Mode = "workspace"
	cfg.Project.RootPath = workspaceRoot
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "services/backend", Type: "backend", Language: "go"},
		{ID: "frontend", Path: "web/frontend", Type: "frontend", Language: "typescript"},
		{ID: "escape", Path: "../outside", Type: "library", Language: "go"},
	}
	require.NoError(t, configRepo.Update(cfg))

	dirs := WorkspaceProjectDirs(configRepo, workspaceRoot)
	require.Equal(t, []string{"services/backend", "web/frontend"}, dirs)

	scope := KnowledgeScope(configRepo, workspaceRoot)
	require.False(t, scope.AllowsKnowledge("services/backend"))
	require.False(t, scope.AllowsKnowledge("services/backend/main.go"))
	require.False(t, scope.AllowsKnowledge("web/frontend/src/app.ts"))
	require.True(t, scope.AllowsKnowledge("scripts/deploy.go"))
	require.True(t, scope.AllowsKnowledge("shared/contract.go"))

	// 不同根目录（如子项目路径）不应被误排除。
	childRoot := filepath.Join(workspaceRoot, "services", "backend")
	require.Empty(t, WorkspaceProjectDirs(configRepo, childRoot))
}
