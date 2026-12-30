package initcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/stretchr/testify/require"
)

func TestInitializeWorkspaceInitializesDetectedChildProjects(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDirWithOrigin(t, workspaceRoot, "git@example.com:workspace.git")
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module backend\n"), 0644))
	initGitDir(t, childRoot)
	shellRoot := filepath.Join(workspaceRoot, "base-xengine")
	require.NoError(t, os.MkdirAll(shellRoot, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(shellRoot, "install.sh"), []byte("#!/bin/sh\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(shellRoot, "install.ini"), []byte("[install]\n"), 0644))
	initGitDir(t, shellRoot)

	require.NoError(t, initializeSkillWithOptions(workspaceRoot, "zh-CN", domain.ModeWorkspace, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
	}))

	require.FileExists(t, filepath.Join(workspaceRoot, ".skills-seed", "config.yaml"))
	require.FileExists(t, filepath.Join(childRoot, ".skills-seed", "config.yaml"))
	require.FileExists(t, filepath.Join(shellRoot, ".skills-seed", "config.yaml"))

	configRepo, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeWorkspace, configRepo.GetProjectConfig().Mode)
	require.Empty(t, configRepo.GetProjectConfig().Language)
	require.Equal(t, "git@example.com:workspace.git", configRepo.GetProjectConfig().GitRemote)
	require.Len(t, configRepo.GetWorkspaceConfig().Projects, 2)
	require.Equal(t, "backend", configRepo.GetWorkspaceConfig().Projects[0].Path)
	require.Equal(t, "base-xengine", configRepo.GetWorkspaceConfig().Projects[1].Path)
	require.Equal(t, "infra", configRepo.GetWorkspaceConfig().Projects[1].Type)
	require.Equal(t, "shell", configRepo.GetWorkspaceConfig().Projects[1].Language)

	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, childConfig.GetProjectConfig().Mode)
	require.Equal(t, "backend", childConfig.GetProjectConfig().Name)
}

func TestInitializeProjectStoresConfiguredParallelism(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:            true,
		showUserSummary:       true,
		agentTotalParallelism: 4,
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, 4, configRepo.GetLLMConfig().Parallelism)
	require.Equal(t, config.LearningModeNormal, configRepo.GetCurrentLearningConfig().Mode)
}

func TestInitializeProjectDoesNotCreateRuntimeWithoutArtifacts(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{initLogger: true}))
	require.NoDirExists(t, filepath.Join(projectRoot, ".skills-seed", "runtime"))
}

func TestInitializeProjectStoresConfiguredLLMModel(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     "openai",
		llmModel:        "gpt-4o-mini",
		llmBaseURL:      "https://api.deepseek.com/v1",
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "openai", configRepo.GetLLMConfig().Provider)
	require.Equal(t, "gpt-4o-mini", configRepo.GetLLMConfig().Model)
	require.Equal(t, "https://api.deepseek.com/v1", configRepo.GetLLMConfig().BaseURL)
}

func TestInitializeWorkspaceAllocatesTotalParallelism(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	for _, name := range []string{"api", "web", "worker"} {
		childRoot := filepath.Join(workspaceRoot, name)
		require.NoError(t, os.MkdirAll(childRoot, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module "+name+"\n"), 0644))
		initGitDir(t, childRoot)
	}

	require.NoError(t, initializeSkillWithOptions(workspaceRoot, "zh-CN", domain.ModeWorkspace, initializeSkillOptions{
		initLogger:            true,
		showUserSummary:       true,
		agentTotalParallelism: 6,
	}))

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, 3, rootConfig.GetLLMConfig().Parallelism)

	childConfig, err := config.NewRepository(filepath.Join(workspaceRoot, "api", ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, 0, childConfig.GetLLMConfig().Parallelism)
}

func TestAllocateWorkspaceParallelism(t *testing.T) {
	tests := []struct {
		name          string
		total         int
		projects      int
		wantWorkspace int
	}{
		{name: "disabled", total: 0, projects: 3, wantWorkspace: 0},
		{name: "no projects", total: 4, projects: 0, wantWorkspace: 0},
		{name: "more total than projects", total: 6, projects: 3, wantWorkspace: 3},
		{name: "fewer total than projects", total: 2, projects: 5, wantWorkspace: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotWorkspace := allocateWorkspaceParallelism(tt.total, tt.projects)
			require.Equal(t, tt.wantWorkspace, gotWorkspace)
		})
	}
}

func TestInitializeWorkspaceWithoutDetectedChildrenKeepsRootSeed(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)

	require.NoError(t, initializeSkillWithOptions(workspaceRoot, "zh-CN", domain.ModeWorkspace, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
	}))

	configRepo, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeWorkspace, configRepo.GetProjectConfig().Mode)
	require.Empty(t, configRepo.GetWorkspaceConfig().Projects)
}

func TestInitializeProjectWithProviderSetsLLMProvider(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     "google",
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, configRepo.GetProjectConfig().Mode)
	require.Equal(t, "gemini", configRepo.GetLLMConfig().Provider)
}

func TestInitializeProjectWithSkillsSetsTarget(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, configRepo.GetProjectConfig().Mode)
	require.Empty(t, configRepo.GetLLMConfig().Provider)
	require.Equal(t, ".agents/skills", configRepo.GetEffectiveSkillsDir())
	require.Empty(t, configRepo.GetEffectiveSkillsLinks())
	require.Equal(t, ".agents/skills/"+skillgen.GeneratedSkillName(filepath.Base(projectRoot)), configRepo.GetEffectiveSkillsPath())
}

func TestInitializeProjectWithSkillsLocaleSetsAISkillsContentLanguage(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		skillsLocale:    "zh-CN",
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "zh-CN", configRepo.GetToolLocale())
	require.Equal(t, "zh-CN", configRepo.GetSkillsLocale())
}

func TestCmdAcceptsSeparateSkillsLocale(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() {
		require.NoError(t, os.Chdir(previousDir))
	})

	cmd := Cmd()
	cmd.SetArgs([]string{"--locale", "zh-CN", "--skills-locale", "zh-CN"})
	require.NoError(t, cmd.Execute())

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "zh-CN", configRepo.GetToolLocale())
	require.Equal(t, "zh-CN", configRepo.GetSkillsLocale())
}

func TestCmdDefaultsSkillsLocaleToEnglishButKeepsContextTemplatesInToolLocale(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)
	previousDir, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(projectRoot))
	t.Cleanup(func() {
		require.NoError(t, os.Chdir(previousDir))
	})

	cmd := Cmd()
	cmd.SetArgs([]string{"--locale", "zh-CN"})
	require.NoError(t, cmd.Execute())

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "zh-CN", configRepo.GetToolLocale())
	require.Equal(t, "en-US", configRepo.GetSkillsLocale())

	profile, err := os.ReadFile(filepath.Join(projectRoot, ".skills-seed", "context", "background.md"))
	require.NoError(t, err)
	require.Contains(t, string(profile), "# 背景与外部事实")
	require.NotContains(t, string(profile), "# Background and External Facts")

	require.NoFileExists(t, filepath.Join(projectRoot, ".skills-seed", "context", "constraints.md"))
}

func TestInitializeProjectDetectsFrontendLanguage(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "src"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "package.json"), []byte(`{
  "scripts": {"dev": "vite --host 0.0.0.0"},
  "dependencies": {"@vitejs/plugin-react": "latest", "react": "latest"},
  "devDependencies": {"typescript": "latest", "vite": "latest"}
}`), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "tsconfig.json"), []byte(`{"compilerOptions": {}}`), 0644))

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "typescript", configRepo.GetProjectConfig().Language)
}

func TestInitializeProjectDetectsJavaScriptFrontendLanguage(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "src"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "package.json"), []byte(`{
  "scripts": {"dev": "vite --host 0.0.0.0"},
  "dependencies": {"@vitejs/plugin-react": "latest", "react": "latest"},
  "devDependencies": {"vite": "latest"}
}`), 0644))

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "javascript", configRepo.GetProjectConfig().Language)
}

func TestInitializeProjectWithProviderAndSkillsCanDiffer(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     "anthropic",
	}))

	configRepo, err := config.NewRepository(filepath.Join(projectRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "anthropic", configRepo.GetLLMConfig().Provider)
	require.Equal(t, ".agents/skills", configRepo.GetEffectiveSkillsDir())
	require.Equal(t, ".agents/skills/"+skillgen.GeneratedSkillName(filepath.Base(projectRoot)), configRepo.GetEffectiveSkillsPath())
}

func TestInitializeProjectSummaryUsesRelativeSeedPathAndDocumentationLink(t *testing.T) {
	projectRoot := t.TempDir()
	initGitDir(t, projectRoot)

	output := captureInitStdout(t, func() {
		require.NoError(t, initializeSkillWithOptions(projectRoot, "zh-CN", domain.ModeProject, initializeSkillOptions{
			initLogger:      false,
			showUserSummary: true,
		}))
	})

	require.Contains(t, output, "初始化成功: .skills-seed")
	require.Contains(t, output, "文档参考: https://github.com/silaswei-io/skills-seed/blob/"+metadata.ProgramVersion+"/README.md")
	require.NotContains(t, output, projectRoot)
	require.NotContains(t, output, "可选后续步骤")
	require.NotContains(t, output, "skills-seed learn current")
}

func TestInitializeWorkspaceInitializesChildProjectsWithRootProvider(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module backend\n"), 0644))
	initGitDir(t, childRoot)

	require.NoError(t, initializeSkillWithOptions(workspaceRoot, "zh-CN", domain.ModeWorkspace, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     "openai",
	}))

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeWorkspace, rootConfig.GetProjectConfig().Mode)
	require.Equal(t, "openai", rootConfig.GetLLMConfig().Provider)

	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, childConfig.GetProjectConfig().Mode)
	require.Equal(t, "backend", childConfig.GetProjectConfig().Name)
	require.Equal(t, "go", childConfig.GetProjectConfig().Language)
	require.Equal(t, childRoot, childConfig.GetProjectConfig().RootPath)
	require.Equal(t, "openai", childConfig.GetLLMConfig().Provider)
}

func TestInitializeWorkspaceInitializesChildProjectsWithRootSkills(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module backend\n"), 0644))
	initGitDir(t, childRoot)

	require.NoError(t, initializeSkillWithOptions(workspaceRoot, "zh-CN", domain.ModeWorkspace, initializeSkillOptions{
		initLogger:      true,
		showUserSummary: true,
		llmProvider:     "anthropic",
	}))

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeWorkspace, rootConfig.GetProjectConfig().Mode)
	require.Equal(t, "anthropic", rootConfig.GetLLMConfig().Provider)
	require.Equal(t, ".agents/skills", rootConfig.GetEffectiveSkillsDir())
	require.Equal(t, ".agents/skills/"+skillgen.GeneratedWorkspaceSkillName(filepath.Base(workspaceRoot)), rootConfig.GetEffectiveSkillsPath())

	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, childConfig.GetProjectConfig().Mode)
	require.Equal(t, "anthropic", childConfig.GetLLMConfig().Provider)
	require.Equal(t, ".agents/skills", childConfig.GetEffectiveSkillsDir())
	require.Equal(t, ".agents/skills/backend-dev", childConfig.GetEffectiveSkillsPath())
}

func TestInitializeWorkspaceChildrenFailsForConfiguredChildWithoutGitRepository(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "go.mod"), []byte("module backend\n"), 0644))

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	cfg := rootConfig.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.Locale = "zh-CN"
	cfg.Project.RootPath = workspaceRoot
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, rootConfig.Update(cfg))

	err = initializeWorkspaceChildrenWithRepo(workspaceRoot, "zh-CN", rootConfig)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(childRoot, ".skills-seed"))
}

func TestInitializeWorkspaceChildrenCreatesProjectModeSeeds(t *testing.T) {
	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	initGitDir(t, childRoot)

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	cfg := rootConfig.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.Locale = "zh-CN"
	cfg.Project.RootPath = workspaceRoot
	cfg.LLM.Model = "low-cost-model"
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, rootConfig.Update(cfg))

	require.NoError(t, initializeWorkspaceChildrenWithRepo(workspaceRoot, "zh-CN", rootConfig))

	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, domain.ModeProject, childConfig.GetProjectConfig().Mode)
	require.Equal(t, "backend", childConfig.GetProjectConfig().Name)
	require.Equal(t, "go", childConfig.GetProjectConfig().Language)
	require.Equal(t, childRoot, childConfig.GetProjectConfig().RootPath)
	require.Equal(t, "low-cost-model", childConfig.GetLLMConfig().Model)
	require.NoFileExists(t, filepath.Join(childRoot, ".skills-seed", "context", "workspace.md"))
}

func TestInitializeWorkspaceChildrenReportsExistingChildWithSameAgent(t *testing.T) {
	workspaceRoot, childRoot := initWorkspaceWithInitializedChild(t, "openai", "openai")
	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	output := captureInitStdout(t, func() {
		require.NoError(t, initializeWorkspaceChildrenWithRepo(workspaceRoot, "zh-CN", rootConfig))
	})

	require.Contains(t, output, "backend")
	require.Contains(t, output, "openai")
	require.Contains(t, output, "agent 相同")
	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "openai", childConfig.GetLLMConfig().Provider)
}

func TestInitializeWorkspaceChildrenReportsExistingChildWithDifferentAgent(t *testing.T) {
	workspaceRoot, childRoot := initWorkspaceWithInitializedChild(t, "openai", "anthropic")
	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	output := captureInitStdout(t, func() {
		require.NoError(t, initializeWorkspaceChildrenWithRepo(workspaceRoot, "zh-CN", rootConfig))
	})

	require.Contains(t, output, "backend")
	require.Contains(t, output, "openai")
	require.Contains(t, output, "anthropic")
	require.Contains(t, output, "agent 不同")
	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	require.Equal(t, "anthropic", childConfig.GetLLMConfig().Provider)
}

func TestEnsureWorkspaceContextFilesDoesNotCreateChildProjectContext(t *testing.T) {
	seedPath := t.TempDir()
	projectRoot := t.TempDir()
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := configRepo.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.Locale = "zh-CN"
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, configRepo.Update(cfg))

	require.NoError(t, ensureWorkspaceContextFiles(seedPath, projectRoot, "demo", configRepo))

	require.FileExists(t, filepath.Join(seedPath, "context", "workspace.md"))
	_, err = os.Stat(filepath.Join(seedPath, "context", "projects", "backend"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestEnsureWorkspaceContextFilesDoesNotWriteRuntimePathPlaceholders(t *testing.T) {
	seedPath := t.TempDir()
	projectRoot := t.TempDir()
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := configRepo.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.Locale = "zh-CN"
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "hsmwebapi", Path: "hsmwebapi", Type: "backend", Language: "go"},
	}
	require.NoError(t, configRepo.Update(cfg))

	require.NoError(t, ensureWorkspaceContextFiles(seedPath, projectRoot, "hsm-workspace", configRepo))

	content, err := os.ReadFile(filepath.Join(seedPath, "context", "workspace.md"))
	require.NoError(t, err)
	text := string(content)
	require.Contains(t, text, "# 工作区背景")
	require.NotContains(t, text, "# Workspace Background")
	require.Contains(t, text, "hsmwebapi")
	require.NotContains(t, text, "Workspace Profile Prompt")
	require.NotContains(t, text, "Analysis Goal")
	require.NotContains(t, text, "<workspace-input-file>")
	require.NotContains(t, text, "<workspace-profile-file>")
	require.NotContains(t, text, "<user-context-path>")
}

func initGitDir(t *testing.T, root string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git"), 0755))
}

func initGitDirWithOrigin(t *testing.T, root, origin string) {
	t.Helper()
	initGitDir(t, root)
	configDir := filepath.Join(root, ".git")
	require.NoError(t, os.WriteFile(filepath.Join(configDir, "config"), []byte("[remote \"origin\"]\n\turl = "+origin+"\n"), 0644))
}

func initWorkspaceWithInitializedChild(t *testing.T, rootAgent, childAgent string) (string, string) {
	t.Helper()

	workspaceRoot := t.TempDir()
	initGitDir(t, workspaceRoot)
	childRoot := filepath.Join(workspaceRoot, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	initGitDir(t, childRoot)

	rootConfig, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	cfg := rootConfig.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.Locale = "zh-CN"
	cfg.Project.RootPath = workspaceRoot
	cfg.LLM.Provider = rootAgent
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, rootConfig.Update(cfg))

	childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	childCfg := childConfig.Get()
	childCfg.Project.Mode = domain.ModeProject
	childCfg.Project.Locale = "zh-CN"
	childCfg.Project.RootPath = childRoot
	childCfg.LLM.Provider = childAgent
	require.NoError(t, childConfig.Update(childCfg))

	return workspaceRoot, childRoot
}

func captureInitStdout(t *testing.T, fn func()) string {
	t.Helper()

	tempFile, err := os.CreateTemp(t.TempDir(), "stdout")
	require.NoError(t, err)

	originalStderr := os.Stderr
	os.Stderr = tempFile
	defer func() {
		os.Stderr = originalStderr
	}()

	fn()

	require.NoError(t, tempFile.Close())
	data, err := os.ReadFile(tempFile.Name())
	require.NoError(t, err)
	return stripANSI(string(data))
}

func stripANSI(s string) string {
	replacer := strings.NewReplacer("\033[37m", "", "\033[33m", "", "\033[31m", "", "\033[0m", "")
	return replacer.Replace(s)
}

func TestResetAndInitRejectGlobalConfigDir(t *testing.T) {
	homeDir := t.TempDir()
	globalSeed := filepath.Join(homeDir, ".skills-seed")
	require.NoError(t, os.MkdirAll(globalSeed, 0o700))
	globalCfgPath := filepath.Join(globalSeed, "config.yaml")
	require.NoError(t, os.WriteFile(globalCfgPath, []byte("llm:\n  api_key: sk-precious\n"), 0o600))
	t.Setenv(config.EnvSkillsSeedHome, globalSeed)

	// ensureInitProjectRoot 拒绝操作全局配置目录。
	require.Error(t, ensureInitProjectRoot(homeDir, globalSeed))

	// 在 $HOME（或 SKILLS_SEED_HOME 父目录）运行 resetSkillWithOptions 必须拒绝并保留 ~/.skills-seed。
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(homeDir))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	err = resetSkillWithOptions("zh-CN", domain.ModeProject, initializeSkillOptions{})
	require.Error(t, err)
	require.FileExists(t, globalCfgPath)
	require.NoDirExists(t, filepath.Join(homeDir, ".skills-seed.backup"))
}

func TestGitOriginRemoteStripsCredentials(t *testing.T) {
	repo := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, ".git"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(repo, ".git", "config"), []byte(`[core]
	repositoryformatversion = 0
[remote "origin"]
	url = https://oauth2:glpat-secret-pat@gitlab.example.com/org/repo.git
`), 0o644))

	got := gitOriginRemote(repo)
	require.Equal(t, "https://gitlab.example.com/org/repo.git", got)
	require.NotContains(t, got, "glpat-secret-pat")
}

func TestInitializeWorkspaceChildAtRejectsEscapingAndSymlinkChild(t *testing.T) {
	parent := t.TempDir()
	workspaceRoot := filepath.Join(parent, "ws")
	outside := filepath.Join(parent, "outside-child")
	require.NoError(t, os.MkdirAll(workspaceRoot, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(outside, ".git"), 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(workspaceRoot, "linked")))

	rootRepo, err := config.NewRepository(filepath.Join(workspaceRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	err = initializeWorkspaceChildAt(workspaceRoot, config.WorkspaceProjectConfig{ID: "escape", Path: "../outside-child"}, rootRepo, "zh-CN")
	require.Error(t, err)

	err = initializeWorkspaceChildAt(workspaceRoot, config.WorkspaceProjectConfig{ID: "linked", Path: "linked"}, rootRepo, "zh-CN")
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(outside, ".skills-seed"))
}
