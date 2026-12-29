package learncurrent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	statestore "github.com/silaswei-io/skills-seed/internal/infra/storage/state"
	workspacestore "github.com/silaswei-io/skills-seed/internal/infra/storage/workspace"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestLearnCurrentStepCount(t *testing.T) {
	require.Equal(t, 3, learnCurrentLocalOnlyStepTotal)
	require.Equal(t, 6, learnCurrentSemanticStepTotal)
}

func TestResolveFocusPaths(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "internal", "agent"), 0755))

	paths, err := resolveFocusPaths(projectRoot, []string{"internal/agent"})
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(projectRoot, "internal", "agent")}, paths)

	_, err = resolveFocusPaths(projectRoot, []string{"../outside"})
	require.Error(t, err)
}

func TestLocalLearningNeedsNoAgentOrSemanticStore(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the SDK integration test")
	}
	root := t.TempDir()
	seed := filepath.Join(root, ".skills-seed")
	cfg, err := config.NewRepository(seed, "en-US")
	require.NoError(t, err)
	value := cfg.Get()
	value.Project.RootPath = root
	require.NoError(t, cfg.Update(value))
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package sample\nfunc Reuse() {}\n"), 0600))
	// Agent、语义仓储、文件分析指纹均故意不注入；本地路径不得访问它们。
	cont := &container.Container{SeedPath: seed, ConfigRepo: cfg}
	result, err := RunWithStateScopeOptions(context.Background(), cont, "sync", "", CurrentRunOptions{})
	require.NoError(t, err)
	require.True(t, result.Summary.NavigationUpdated)
	require.Zero(t, result.Summary.PatternsFound)
	index, err := codegraph.Load(root)
	require.NoError(t, err)
	require.Len(t, index.Files, 1)
	result, err = RunWithStateScopeOptions(context.Background(), cont, "sync", "", CurrentRunOptions{})
	require.NoError(t, err)
	require.False(t, result.Summary.NavigationUpdated)
	// 权威规则变化也需要重新投影，不能因源码没变而跳过生成。
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("Do not run deployment commands."), 0600))
	result, err = RunWithStateScopeOptions(context.Background(), cont, "sync", "", CurrentRunOptions{})
	require.NoError(t, err)
	require.True(t, result.Summary.NavigationUpdated)
}

func TestLocalOnlyAndSemanticFlagsConflict(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	cfg, err := config.NewRepository(t.TempDir(), "en-US")
	require.NoError(t, err)
	_, err = runLearnCurrentProjectWithOptions(context.Background(), &container.Container{ConfigRepo: cfg}, learnCurrentProjectOptions{
		semantic:  true,
		localOnly: true,
	})
	require.Error(t, err)
}

func TestLocalScanFinishesBeforeSemanticProgressStarts(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the SDK integration test")
	}
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath
	writeLearnFile(t, root, "main.go", "package main\nfunc Decide() {}\n")
	gitAddAll(t, root)
	analyses := 0
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		analyses++
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: []agent.AnalyzeCurrentEvidenceResult{{
			FocusID:  req.Focuses[0].EvidenceFocus.ID,
			Patterns: []domain.Pattern{*admittedLearnCurrentPatternForTest("decision", "Decision", domain.CategoryBusiness, "main.go")},
		}}}, nil
	}
	active := ""
	var started, completed []string
	_, err := runLearnCurrentProjectWithOptions(context.Background(), cont, learnCurrentProjectOptions{
		semantic:   true,
		focusPaths: []string{"main.go"},
		onStepStart: func(label string) {
			require.Empty(t, active, "new step %q overlaps active step %q", label, active)
			active = label
			started = append(started, label)
		},
		onStepComplete: func(label string) {
			require.Equal(t, active, label)
			active = ""
			completed = append(completed, label)
		},
	})
	require.NoError(t, err)
	require.Empty(t, active)
	require.Len(t, started, learnCurrentSemanticStepTotal)
	require.Equal(t, started, completed)
	require.Equal(t, 1, analyses)

	// 零 LLM 模式动态精简为 3 步，不空跑语义规划和逐批补充步骤。
	var localStarted []string
	_, err = runLearnCurrentProjectWithOptions(context.Background(), cont, learnCurrentProjectOptions{
		localOnly: true,
		onStepStart: func(label string) {
			localStarted = append(localStarted, label)
		},
	})
	require.NoError(t, err)
	require.Len(t, localStarted, learnCurrentLocalOnlyStepTotal)
	require.NotContains(t, localStarted, i18n.Get("LearnLocalPlan"))
	require.NotContains(t, localStarted, i18n.Get("LearnLocalSupplement"))
}

func TestRunLearnWorkspaceCurrentRequiresInitializedChildProject(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	project := config.WorkspaceProjectConfig{ID: "backend", Path: "backend", Type: "backend", Language: "go"}
	cont := newLearnCurrentTestContainer(t, domain.ModeWorkspace, []config.WorkspaceProjectConfig{project})
	childRoot := filepath.Join(cont.ConfigRepo.GetProjectConfig().RootPath, "backend")
	require.NoError(t, os.MkdirAll(childRoot, 0755))
	require.NoError(t, exec.Command("git", "-C", childRoot, "init").Run())

	_, err := runLearnCurrent(context.Background(), cont, learnCurrentOptions{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "backend")
	require.Contains(t, err.Error(), "skills-seed workspace add")
}

func TestRunLearnWorkspaceCurrentRequiresChildGitRepository(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	project := config.WorkspaceProjectConfig{ID: "backend", Path: "backend", Type: "backend", Language: "go"}
	cont := newLearnCurrentTestContainer(t, domain.ModeWorkspace, []config.WorkspaceProjectConfig{project})
	childRoot := filepath.Join(cont.ConfigRepo.GetProjectConfig().RootPath, "backend")
	require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".skills-seed"), 0755))
	childConfigRepo, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	cfg := childConfigRepo.Get()
	cfg.Project.Mode = domain.ModeProject
	require.NoError(t, childConfigRepo.Update(cfg))

	_, err = runLearnCurrent(context.Background(), cont, learnCurrentOptions{})
	require.Error(t, err)
	require.Contains(t, err.Error(), "backend")
	require.Contains(t, err.Error(), "不是独立 Git 仓库")
	require.Contains(t, err.Error(), childRoot)
}

func admittedLearnCurrentPatternForTest(id, name string, category domain.Category, path string) *domain.Pattern {
	pattern := domain.NewPattern(id, name, category)
	pattern.Rule = "When changing this behavior, preserve the evidenced project constraint."
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: path, Kind: "file"}}
	pattern.Confidence = 0.9
	pattern.Frequency = 1
	return pattern
}

func newLearnCurrentTestContainer(t *testing.T, mode string, projects []config.WorkspaceProjectConfig) *container.Container {
	t.Helper()

	projectRoot := initLearnGitRepo(t)
	writeLearnFile(t, projectRoot, "main.go", "package main\n")
	gitAddAll(t, projectRoot)
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)

	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = mode
	cfg.Project.Language = "go"
	cfg.Project.RootPath = projectRoot
	cfg.Project.Locale = "zh-CN"
	cfg.LLM.Provider = "mock"
	cfg.Workspace.Projects = projects
	require.NoError(t, configRepo.Update(cfg))

	patternRepo, err := boltdb.NewPatternRepository(filepath.Join(seedPath, "store", "project.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, patternRepo.Close()) })

	mockAgent := &mocks.MockAgent{
		NameVal:      "mock",
		AvailableVal: true,
	}
	patternNormSvc := patternnorm.NewService(patternRepo)

	return &container.Container{
		SeedPath:             seedPath,
		Config:               configRepo.Get(),
		ConfigRepo:           configRepo,
		PatternRepo:          patternRepo,
		ProfileRepo:          profilestore.NewRepository(seedPath),
		StateRepo:            statestore.NewRepository(seedPath),
		WorkspaceProfileRepo: workspacestore.NewProfileRepository(seedPath),
		WorkspaceSpecRepo:    workspacestore.NewSpecRepository(seedPath),
		Agent:                mockAgent,
		AnalyzerSvc:          analyzer.NewAnalyzerService(mockAgent, configRepo),
		FileTracker:          patternRepo,
		PatternNormSvc:       patternNormSvc,
	}
}
