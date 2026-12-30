package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/stretchr/testify/require"
)

func TestCommandMetadataAndNilContainer(t *testing.T) {
	cmd := Cmd(nil)
	require.Equal(t, "workspace", cmd.Use)
	require.Len(t, cmd.Commands(), 2)
	cmd.SetArgs([]string{"add", "."})
	require.Error(t, cmd.Execute())
	cmd.SetArgs([]string{"remove", "api"})
	require.Error(t, cmd.Execute())
}

func TestSelectWorkspaceProjects(t *testing.T) {
	detected := []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Language: "go"},
		{ID: "web", Path: "apps/web", Language: "typescript"},
	}

	selected, err := selectWorkspaceProjects(detected, []string{".", "ignored"})
	require.Error(t, err)
	require.Nil(t, selected)

	selected, err = selectWorkspaceProjects(detected, []string{" . "})
	require.NoError(t, err)
	require.Equal(t, detected, selected)

	selected, err = selectWorkspaceProjects(detected, []string{"api", "./apps\\web", "api"})
	require.NoError(t, err)
	require.Equal(t, detected, selected)

	_, err = selectWorkspaceProjects(detected, nil)
	require.Error(t, err)
	_, err = selectWorkspaceProjects(detected, []string{"missing"})
	require.Error(t, err)
}

func TestProjectTargetHelpers(t *testing.T) {
	require.True(t, selectsAllDetectedProjects([]string{" ./ "}))
	require.False(t, selectsAllDetectedProjects([]string{".", "api"}))
	require.Empty(t, normalizeProjectTarget(" \t"))
	require.Equal(t, "services/api", normalizeProjectTarget(" ./services\\api/ "))
	require.Equal(t, "/", normalizeProjectTarget("/"))
}

func TestMergeWorkspaceProjectsReplacesByPathAndPreservesOrder(t *testing.T) {
	existing := []config.WorkspaceProjectConfig{
		{ID: "old-api", Path: "api"},
		{ID: "web", Path: "web"},
	}
	additions := []config.WorkspaceProjectConfig{
		{ID: "api", Path: "api", Language: "go"},
		{ID: "worker", Path: "worker"},
	}

	require.Equal(t, []config.WorkspaceProjectConfig{
		{ID: "api", Path: "api", Language: "go"},
		{ID: "web", Path: "web"},
		{ID: "worker", Path: "worker"},
	}, mergeWorkspaceProjects(existing, additions))
}

func TestRunAddWorkspaceProjectsValidatesPreconditions(t *testing.T) {
	root := t.TempDir()
	repo := newWorkspaceConfigRepository(t, root, domain.ModeProject)
	require.Error(t, runAddWorkspaceProjects(context.Background(), root, repo, []string{"api"}))
	require.Error(t, runAddWorkspaceProjects(context.Background(), root, repo, []string{"api"}, Dependencies{
		EnsureChildInitialized: func(string, config.WorkspaceProjectConfig, *config.Repository, string) error { return nil },
	}))

	repo = newWorkspaceConfigRepository(t, root, domain.ModeWorkspace)
	require.Error(t, runAddWorkspaceProjects(context.Background(), root, repo, []string{"api"}, Dependencies{
		EnsureChildInitialized: func(string, config.WorkspaceProjectConfig, *config.Repository, string) error { return nil },
	}))
}

func TestRunAddWorkspaceProjectsPersistsSelectedProjects(t *testing.T) {
	root := t.TempDir()
	createDetectedProject(t, root, "api")
	repo := newWorkspaceConfigRepository(t, root, domain.ModeWorkspace)
	called := 0
	deps := Dependencies{EnsureChildInitialized: func(workspaceRoot string, project config.WorkspaceProjectConfig, rootRepo *config.Repository, locale string) error {
		called++
		require.Equal(t, root, workspaceRoot)
		require.Equal(t, "api", project.ID)
		require.Same(t, repo, rootRepo)
		require.NotEmpty(t, locale)
		return nil
	}}

	require.NoError(t, runAddWorkspaceProjects(context.Background(), root, repo, []string{"api"}, deps))
	require.Equal(t, 1, called)
	require.Equal(t, []config.WorkspaceProjectConfig{{ID: "api", Path: "api", Type: "library", Language: "go"}}, repo.GetWorkspaceProjects())

	wantErr := errors.New("initialize child")
	deps.EnsureChildInitialized = func(string, config.WorkspaceProjectConfig, *config.Repository, string) error { return wantErr }
	require.ErrorIs(t, runAddWorkspaceProjects(context.Background(), root, repo, []string{"api"}, deps), wantErr)
}

func TestRunAddWorkspaceProjectsHonorsCancellation(t *testing.T) {
	root := t.TempDir()
	createDetectedProject(t, root, "api")
	repo := newWorkspaceConfigRepository(t, root, domain.ModeWorkspace)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := runAddWorkspaceProjects(ctx, root, repo, []string{"api"}, Dependencies{
		EnsureChildInitialized: func(string, config.WorkspaceProjectConfig, *config.Repository, string) error {
			t.Fatal("initializer must not run after cancellation")
			return nil
		},
	})
	require.ErrorIs(t, err, context.Canceled)
}

func newWorkspaceConfigRepository(t *testing.T, root, mode string) *config.Repository {
	t.Helper()
	repo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.RootPath = root
	cfg.Project.Mode = mode
	require.NoError(t, repo.Update(cfg))
	return repo
}

func createDetectedProject(t *testing.T, root, name string) {
	t.Helper()
	projectRoot := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".git"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "go.mod"), []byte("module example.com/"+name+"\n"), 0o644))
}

func TestRunRemoveWorkspaceProjectsValidatesAndPreservesChildRepoOnDisk(t *testing.T) {
	root := t.TempDir()
	createDetectedProject(t, root, "api")
	createDetectedProject(t, root, "web")

	projRepo := newWorkspaceConfigRepository(t, root, domain.ModeProject)
	_, err := runRemoveWorkspaceProjects(context.Background(), root, projRepo, []string{"api"})
	require.Error(t, err)

	wsRepo := newWorkspaceConfigRepository(t, root, domain.ModeWorkspace)
	cfg := wsRepo.Get()
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "services/api", Type: "backend", Language: "go"},
		{ID: "web", Path: "apps/web", Type: "frontend", Language: "typescript"},
	}
	require.NoError(t, wsRepo.Update(cfg))

	_, err = runRemoveWorkspaceProjects(context.Background(), root, wsRepo, nil)
	require.Error(t, err)
	_, err = runRemoveWorkspaceProjects(context.Background(), root, wsRepo, []string{"unknown"})
	require.Error(t, err)

	removed, err := runRemoveWorkspaceProjects(context.Background(), root, wsRepo, []string{"./services/api"})
	require.NoError(t, err)
	require.Equal(t, []string{"api"}, removed)
	require.Equal(t, []config.WorkspaceProjectConfig{
		{ID: "web", Path: "apps/web", Type: "frontend", Language: "typescript"},
	}, wsRepo.GetWorkspaceProjects())
	// 磁盘上的子仓源码目录决不能被误删。
	require.FileExists(t, filepath.Join(root, "api", "go.mod"))
}

func TestWorkspaceRemoveLastProjectCleansUpChildSymlinks(t *testing.T) {
	root := t.TempDir()
	createDetectedProject(t, root, "api")
	childSkill := filepath.Join(root, "api", ".agents", "skills", "api-dev")
	require.NoError(t, os.MkdirAll(childSkill, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(childSkill, "SKILL.md"), []byte("---\nname: \"api-dev\"\ndescription: \"api\"\n---\n\n# API\n"), 0o644))

	seedPath := filepath.Join(root, ".skills-seed")
	wsRepo := newWorkspaceConfigRepository(t, root, domain.ModeWorkspace)
	cfg := wsRepo.Get()
	cfg.Project.Name = "suite"
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills"}
	cfg.Workspace.ExposeChildSkills = true
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "api", Path: "api", Type: "backend", Language: "go"},
	}
	require.NoError(t, wsRepo.Update(cfg))

	wsGen := ws.NewWorkspaceGenerator(skills.NewLoader("en-US"), wsRepo, nil, nil, nil, nil)
	require.NoError(t, wsGen.GenerateWorkspaceSkills(context.Background()))

	rootChildLink := filepath.Join(root, ".agents", "skills", "api-dev")
	claudeChildLink := filepath.Join(root, ".claude", "skills", "api-dev")
	_, err := os.Lstat(rootChildLink)
	require.NoError(t, err)
	_, err = os.Lstat(claudeChildLink)
	require.NoError(t, err)

	cont := &container.Container{
		SeedPath:              seedPath,
		Config:                wsRepo.Get(),
		ConfigRepo:            wsRepo,
		WorkspaceGeneratorSvc: wsGen,
	}
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"remove", "api"})
	require.NoError(t, cmd.Execute())

	// 移除最后一个子项目后，根目录下残留的子仓受管软链必须全部清理，且子仓真实技能目录保持完好。
	_, err = os.Lstat(rootChildLink)
	require.True(t, os.IsNotExist(err), "last child symlink in skills.dir must be cleaned up")
	_, err = os.Lstat(claudeChildLink)
	require.True(t, os.IsNotExist(err), "last child symlink in skills.links must be cleaned up")
	require.FileExists(t, filepath.Join(childSkill, "SKILL.md"))
}
