package sync

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/service/syncflow"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestWorkspacePhaseStepLabel(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	require.Equal(t, "学习 · 解析输出目录", workspacePhaseStepLabel("ProgressSyncWorkspacePhaseLearn", "解析输出目录"))
	require.Equal(t, "生成", workspacePhaseStepLabel("ProgressSyncWorkspacePhaseGenerate", ""))
}

func TestSyncWorkspaceProjectProgressLabelDistinguishesOutcomes(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	changed := syncWorkspaceProjectProgressLabel(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{
		ChangedFiles:    39,
		DeletedFiles:    1,
		PatternsFound:   5,
		PatternsSaved:   7,
		PatternsRetired: 2,
	}}, false, config.SemanticModeSignature)
	require.Equal(t, "完成 · 变更 39 · 删除 1 · 候选 5 · 写入 7 · 移除 2", changed)

	localChanged := syncWorkspaceProjectProgressLabel(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{
		ChangedFiles: 12,
		DeletedFiles: 0,
	}}, false, config.SemanticModeOff)
	require.Equal(t, "变更 12 · 删除 0", localChanged)

	unchanged := domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}
	require.Equal(t, "完成 · 无学习变化 · 跳过生成", syncWorkspaceProjectProgressLabel(unchanged, false, config.SemanticModeOff))
	require.Equal(t, "完成 · 无学习变化 · 补全 skills", syncWorkspaceProjectProgressLabel(unchanged, true, config.SemanticModeOff))
}

func TestSyncLearnAfterLearnGeneratesWhenLearnChanged(t *testing.T) {
	generateCalled := false

	err := syncflow.RunAfterLearn(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{ChangedFiles: 1}}, false, func() error {
		generateCalled = true
		return nil
	})

	require.NoError(t, err)
	require.True(t, generateCalled)
}

func TestSyncLearnAfterLearnSkipsGenerateWhenNoFileChanges(t *testing.T) {
	generateCalled := false

	err := syncflow.RunAfterLearn(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, false, func() error {
		generateCalled = true
		return nil
	})

	require.NoError(t, err)
	require.False(t, generateCalled)
}

func TestSyncLearnAfterLearnWrapsGenerateError(t *testing.T) {
	errGenerate := errors.New("boom")

	err := syncflow.RunAfterLearn(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{ChangedFiles: 1}}, false, func() error {
		return errGenerate
	})

	require.ErrorIs(t, err, errGenerate)
}

func TestSyncLearnAfterLearnGeneratesWhenOutputMissing(t *testing.T) {
	generateCalled := false

	err := syncflow.RunAfterLearn(domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, true, func() error {
		generateCalled = true
		return nil
	})

	require.NoError(t, err)
	require.True(t, generateCalled)
}

func TestSyncGeneratedSkillMissing(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.RootPath = projectRoot
	cfg.Skills.Name = "demo"
	require.NoError(t, configRepo.Update(cfg))
	cont := &container.Container{
		Config:     configRepo.Get(),
		ConfigRepo: configRepo,
	}

	require.True(t, syncGeneratedSkillMissing(cont))

	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, ".agents", "skills", "demo"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, ".agents", "skills", "demo", "SKILL.md"), []byte("# skill\n"), 0644))

	require.True(t, syncGeneratedSkillMissing(cont), "entry alone cannot replace the navigation manifest")
}

func TestSyncGeneratedSkillMissingInWorkspaceChecksChildSkills(t *testing.T) {
	workspaceRoot := t.TempDir()
	rootSeedPath := filepath.Join(workspaceRoot, ".skills-seed")
	rootConfigRepo, err := config.NewRepository(rootSeedPath, "zh-CN")
	require.NoError(t, err)
	rootCfg := rootConfigRepo.Get()
	rootCfg.Project.Name = "demo"
	rootCfg.Project.Mode = domain.ModeWorkspace
	rootCfg.Project.RootPath = workspaceRoot
	rootCfg.Skills.Dir = ".agents/skills"
	rootCfg.Workspace.Projects = []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}}
	require.NoError(t, rootConfigRepo.Update(rootCfg))

	childRoot := filepath.Join(workspaceRoot, "backend")
	childSeedPath := filepath.Join(childRoot, ".skills-seed")
	childConfigRepo, err := config.NewRepository(childSeedPath, "zh-CN")
	require.NoError(t, err)
	childCfg := childConfigRepo.Get()
	childCfg.Project.Name = "backend"
	childCfg.Project.Mode = domain.ModeProject
	childCfg.Project.RootPath = childRoot
	childCfg.Skills.Dir = ".agents/skills"
	require.NoError(t, childConfigRepo.Update(childCfg))

	require.NoError(t, os.MkdirAll(filepath.Join(workspaceRoot, ".agents", "skills", "demo-workspace-dev"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(workspaceRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md"), []byte("# workspace\n"), 0644))
	cont := &container.Container{
		SeedPath:   rootSeedPath,
		Config:     rootConfigRepo.Get(),
		ConfigRepo: rootConfigRepo,
	}

	require.True(t, syncGeneratedSkillMissing(cont))

	require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".agents", "skills", "backend-dev"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, ".agents", "skills", "backend-dev", "SKILL.md"), []byte("# backend\n"), 0644))

	require.False(t, syncGeneratedSkillMissing(cont))
}

func TestSyncWorkspaceLearnGeneratesChildBeforeWorkspaceRoot(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)

	workspaceRoot := t.TempDir()
	project := config.WorkspaceProjectConfig{ID: "backend", Path: "backend", Type: "backend", Language: "go"}
	cont := newSyncWorkspaceFlowTestContainer(t, workspaceRoot, []config.WorkspaceProjectConfig{project})
	initSyncWorkspaceFlowChild(t, workspaceRoot, project)

	var calls []string
	wantSummary := domain.LearnCurrentSummary{
		ChangedFiles:    39,
		DeletedFiles:    1,
		SkippedFiles:    2,
		PatternsFound:   5,
		PatternsSaved:   7,
		PatternsRetired: 2,
	}
	result, err := syncLearn(context.Background(), cont, "sync", "", syncRunAuto, Dependencies{
		LearnCurrent: func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			require.True(t, opts.Quiet)
			require.NotNil(t, opts.OnStepStart)
			require.NotNil(t, opts.OnStepComplete)
			calls = append(calls, "learn:"+cont.ConfigRepo.GetProjectConfig().Name)
			opts.OnStepStart("learn")
			opts.OnStepComplete("learn")
			return domain.LearnCurrentResult{Summary: wantSummary}, nil
		},
		Generate: func(cont *container.Container) error {
			calls = append(calls, "generate-default:"+cont.ConfigRepo.GetProjectConfig().Name)
			return nil
		},
		GenerateChild: func(cont *container.Container, opts GenerateChildOptions) error {
			require.NotNil(t, opts.OnStepStart)
			require.NotNil(t, opts.OnStepUpdate)
			require.NotNil(t, opts.OnStepComplete)
			calls = append(calls, "generate:"+cont.ConfigRepo.GetProjectConfig().Name)
			opts.OnStepStart("load")
			opts.OnStepUpdate("audit")
			opts.OnStepComplete("load")
			return nil
		},
		LearnWorkspaceRelationships: func(cont *container.Container, userContext string) (bool, error) {
			calls = append(calls, "relationships")
			return false, nil
		},
		GenerateWorkspaceRoot: func(cont *container.Container) error {
			calls = append(calls, "generate:workspace")
			return nil
		},
	})

	require.NoError(t, err)
	require.Equal(t, []string{"learn:backend", "generate:backend", "relationships", "generate:workspace"}, calls)
	wantSummary.Projects = 1
	wantSummary.ChangedProjects = 1
	require.Equal(t, wantSummary, result.Summary)
}

func newSyncWorkspaceFlowTestContainer(t *testing.T, workspaceRoot string, projects []config.WorkspaceProjectConfig) *container.Container {
	t.Helper()
	seedPath := filepath.Join(workspaceRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo-workspace"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = workspaceRoot
	cfg.LLM.Provider = "mock"
	cfg.LLM.Parallelism = 1
	cfg.Workspace.Projects = projects
	cfg.Skills.Dir = ".agents/skills"
	require.NoError(t, configRepo.Update(cfg))
	return &container.Container{
		SeedPath:   seedPath,
		Config:     configRepo.Get(),
		ConfigRepo: configRepo,
	}
}

func initSyncWorkspaceFlowChild(t *testing.T, workspaceRoot string, project config.WorkspaceProjectConfig) {
	t.Helper()
	childRoot := filepath.Join(workspaceRoot, filepath.FromSlash(project.Path))
	require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".git"), 0755))
	childSeedPath := filepath.Join(childRoot, ".skills-seed")
	configRepo, err := config.NewRepository(childSeedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = project.ID
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = childRoot
	cfg.Project.Language = project.Language
	cfg.LLM.Provider = "mock"
	cfg.Skills.Dir = ".agents/skills"
	require.NoError(t, configRepo.Update(cfg))
}

func TestHasResumableSyncCommandStateForTargetFindsWorkspaceChildState(t *testing.T) {
	ctx := context.Background()
	workspaceRoot := t.TempDir()
	cont := newSyncWorkspaceStateTestContainer(t, workspaceRoot)
	childSeedPath := filepath.Join(workspaceRoot, "backend", ".skills-seed")
	childStatus := filepath.Join(childSeedPath, "runtime", "local-supplement.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(childStatus), 0o700))
	require.NoError(t, os.WriteFile(childStatus, []byte(`{"pending_modules":[{"id":"mod-a","path":"internal/a"}]}`), 0o600))

	resumable, err := hasResumableSyncCommandStateForTarget(ctx, cont, "sync")
	require.NoError(t, err)
	require.True(t, resumable)
}

func TestSyncResumeRecognizesPendingModulesAndLegacyPending(t *testing.T) {
	seedPath := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "runtime"), 0700))
	statusPath := filepath.Join(seedPath, "runtime", "local-supplement.json")
	cont := &container.Container{SeedPath: seedPath}

	require.NoError(t, os.WriteFile(statusPath, []byte(`{"pending_modules":[{"id":"mod-a","path":"internal/a"}]}`), 0600))
	resumable, err := hasResumableSyncCommandStateForTarget(context.Background(), cont, "sync")
	require.NoError(t, err)
	require.True(t, resumable)

	require.NoError(t, os.WriteFile(statusPath, []byte(`{"pending_modules":[]}`), 0600))
	resumable, err = hasResumableSyncCommandStateForTarget(context.Background(), cont, "sync")
	require.NoError(t, err)
	require.False(t, resumable)

	require.NoError(t, os.WriteFile(statusPath, []byte(`{"pending":[{"path":"domain/flow.go"}]}`), 0600))
	resumable, err = hasResumableSyncCommandStateForTarget(context.Background(), cont, "sync")
	require.NoError(t, err)
	require.True(t, resumable)
}

func TestClearSyncCommandStatesClearsWorkspaceChildState(t *testing.T) {
	workspaceRoot := t.TempDir()
	cont := newSyncWorkspaceStateTestContainer(t, workspaceRoot)
	rootStatus := filepath.Join(cont.SeedPath, "runtime", "local-supplement.json")
	childStatus := filepath.Join(workspaceRoot, "backend", ".skills-seed", "runtime", "local-supplement.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(rootStatus), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(childStatus), 0o700))
	require.NoError(t, os.WriteFile(rootStatus, []byte(`{"pending_modules":[{"id":"root"}]}`), 0o600))
	require.NoError(t, os.WriteFile(childStatus, []byte(`{"pending_modules":[{"id":"child"}]}`), 0o600))

	require.NoError(t, clearSyncCommandStates(cont, "sync"))

	require.NoFileExists(t, rootStatus)
	require.NoFileExists(t, childStatus)
}

func newSyncWorkspaceStateTestContainer(t *testing.T, workspaceRoot string) *container.Container {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(workspaceRoot, "backend"), 0755))
	seedPath := filepath.Join(workspaceRoot, ".skills-seed")
	configRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := configRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = workspaceRoot
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}}
	require.NoError(t, configRepo.Update(cfg))
	return &container.Container{
		SeedPath:   seedPath,
		Config:     configRepo.Get(),
		ConfigRepo: configRepo,
	}
}

func TestNormalizeSyncInputsTrimsAndRejectsUnsafeFiles(t *testing.T) {
	inputs, err := normalizeSyncInputs(syncInputs{
		UserContext: " context ",
	})
	require.NoError(t, err)
	require.Equal(t, "context", inputs.UserContext)
}

func TestSyncCmdOnlyExposesSyncFlags(t *testing.T) {
	cmd := Cmd(&container.Container{})

	require.NotNil(t, cmd.Flags().Lookup("context"))
	require.NotNil(t, cmd.Flags().Lookup("context-path"))
	require.NotNil(t, cmd.Flags().Lookup("focus"))
	require.NotNil(t, cmd.Flags().Lookup("dry-run"))
	require.NotNil(t, cmd.Flags().Lookup("resume"))
	require.NotNil(t, cmd.Flags().Lookup("restart"))
	require.NotNil(t, cmd.Flags().Lookup("local-only"))
	require.NotNil(t, cmd.Flags().Lookup("semantic"))
	require.Nil(t, cmd.Flags().Lookup("no-interactive"))
	require.Nil(t, cmd.Flags().Lookup("pattern"))
	require.Nil(t, cmd.Flags().Lookup("files"))
	require.Nil(t, cmd.Flags().Lookup("category"))
}

func TestSyncLearnPassesStateScopeFocusExplicitSemanticAndForceToLearning(t *testing.T) {
	var received syncflow.LearnCurrentRequest
	_, err := syncLearnWithOptions(context.Background(), nil, "sync", "context", []string{"internal/service"}, syncRunRestart, config.SemanticModeSignature, true, Dependencies{
		LearnCurrent: func(_ context.Context, _ *container.Container, req syncflow.LearnCurrentRequest, _ LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			received = req
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, nil
		},
		Generate: func(*container.Container) error { return nil },
	})

	require.NoError(t, err)
	require.Equal(t, syncflow.LearnCurrentRequest{
		StateScope:       "sync",
		UserContext:      "context",
		FocusPaths:       []string{"internal/service"},
		Force:            true,
		SemanticMode:     config.SemanticModeSignature,
		ExplicitSemantic: true,
	}, received)
}

func TestSyncContextPathFlagIsRepeatable(t *testing.T) {
	cmd := Cmd(&container.Container{})

	err := cmd.ParseFlags([]string{"--context-path", "docs/plan.md", "--context-path", "docs/specs"})

	require.NoError(t, err)
	values, err := cmd.Flags().GetStringArray("context-path")
	require.NoError(t, err)
	require.Equal(t, []string{"docs/plan.md", "docs/specs"}, values)
}

func TestSyncContextPathDoesNotConsumePositionalArgs(t *testing.T) {
	cmd := Cmd(&container.Container{})
	cmd.SetArgs([]string{"--context-path", "docs/plan.md", "docs/specs"})

	err := cmd.Execute()

	require.Error(t, err)
	require.Contains(t, err.Error(), "unknown command")
}

func TestSyncModeFromFlagsRejectsConflict(t *testing.T) {
	_, err := syncModeFromFlags(true, true)
	require.Error(t, err)
}

func TestSyncModeFromFlagsResolvesExplicitModes(t *testing.T) {
	mode, err := syncModeFromFlags(true, false)
	require.NoError(t, err)
	require.Equal(t, syncRunResume, mode)

	mode, err = syncModeFromFlags(false, true)
	require.NoError(t, err)
	require.Equal(t, syncRunRestart, mode)

	mode, err = syncModeFromFlags(false, false)
	require.NoError(t, err)
	require.Equal(t, syncRunAuto, mode)
}

func TestSyncRestartClearsLocalSupplementAndLegacyCommandCacheOnly(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	supplementPath := filepath.Join(seedPath, "runtime", "local-supplement.json")
	legacyCmdPath := filepath.Join(seedPath, "cache", "commands", "sync", "state.json")
	manifestPath := skilloutput.RuntimeManifestPath(seedPath, "codex")
	require.NoError(t, os.MkdirAll(filepath.Dir(supplementPath), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(legacyCmdPath), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(manifestPath), 0o700))
	require.NoError(t, os.WriteFile(supplementPath, []byte(`{"pending_modules":[{"id":"m1"}]}`), 0o600))
	require.NoError(t, os.WriteFile(legacyCmdPath, []byte(`{}`), 0o600))
	require.NoError(t, os.WriteFile(manifestPath, []byte(`{}`), 0o600))

	require.NoError(t, clearSyncCommandStates(&container.Container{SeedPath: seedPath}, "sync"))

	require.NoFileExists(t, supplementPath)
	require.NoFileExists(t, legacyCmdPath)
	require.FileExists(t, manifestPath)
}

func TestLocalScanCannotConsumePendingGeneration(t *testing.T) {
	root := t.TempDir()
	seed := filepath.Join(root, ".skills-seed")
	cfg, err := config.NewRepository(seed, "en-US")
	require.NoError(t, err)
	value := cfg.Get()
	value.Project.RootPath = root
	value.Skills.Name = "demo"
	value.Skills.Dir = ".agents/skills"
	require.NoError(t, cfg.Update(value))
	cont := &container.Container{SeedPath: seed, ConfigRepo: cfg}
	navPath := navigation.SnapshotPath(root)
	require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0700))
	require.NoError(t, os.WriteFile(navPath, []byte("old graph"), 0600))
	hash, err := navigation.Hash(root)
	require.NoError(t, err)
	output := filepath.Join(root, ".agents/skills/demo")
	require.NoError(t, os.MkdirAll(output, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(output, "SKILL.md"), []byte("skill"), 0600))
	manifestPath := skilloutput.RuntimeManifestPath(seed, config.DefaultSkillsTarget)
	require.NoError(t, os.MkdirAll(filepath.Dir(manifestPath), 0700))
	require.NoError(t, skilloutput.WriteManifest(output, manifestPath, skilloutput.Manifest{NavigationHash: hash}))
	require.False(t, syncGeneratedSkillMissing(cont))
	// 查询预先更新了导航快照，后续无源码变化的 sync 仍须补生成。
	require.NoError(t, os.WriteFile(navPath, []byte("new graph from query"), 0600))
	require.True(t, syncGeneratedSkillMissing(cont))
}

func TestSyncWorkspaceLearnReusesPrecomputedScanInGenerateChild(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)

	workspaceRoot := t.TempDir()
	project := config.WorkspaceProjectConfig{ID: "backend", Path: "backend", Type: "backend", Language: "go"}
	cont := newSyncWorkspaceFlowTestContainer(t, workspaceRoot, []config.WorkspaceProjectConfig{project})
	initSyncWorkspaceFlowChild(t, workspaceRoot, project)

	wantIndex := &codegraph.Index{Files: []codegraph.File{{Path: "main.go", Language: "go"}}}
	wantChanges := &fileanalysis.FileChanges{PreviousAnalyzedCount: 1, Unchanged: []string{"main.go"}}
	var receivedOpts GenerateChildOptions

	_, err := syncLearnWithOptions(context.Background(), cont, "sync", "", nil, syncRunAuto, config.SemanticModeOff, false, Dependencies{
		LearnCurrent: func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			require.Equal(t, config.SemanticModeOff, req.SemanticMode)
			generator.RecordPrecomputedScan(ctx, &generator.PrecomputedScan{
				NavigationIndex: wantIndex,
				NavigationHash:  "nav-hash-123",
				FileChanges:     wantChanges,
			})
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NavigationUpdated: true}}, nil
		},
		GenerateChild: func(cont *container.Container, opts GenerateChildOptions) error {
			receivedOpts = opts
			return nil
		},
		LearnWorkspaceRelationships: func(cont *container.Container, userContext string) (bool, error) {
			return false, nil
		},
		GenerateWorkspaceRoot: func(cont *container.Container) error {
			return nil
		},
	})
	require.NoError(t, err)
	require.Same(t, wantIndex, receivedOpts.NavigationIndex)
	require.Equal(t, "nav-hash-123", receivedOpts.NavigationHash)
	require.Same(t, wantChanges, receivedOpts.FileChanges)
}

func TestSyncSemanticModeFromFlags(t *testing.T) {
	cmd := Cmd(&container.Container{})
	require.NotNil(t, cmd.Flags().Lookup("local-only"))
	require.NotNil(t, cmd.Flags().Lookup("semantic"))

	mode, err := semanticModeFromFlags(false, false)
	require.NoError(t, err)
	require.Empty(t, mode)

	mode, err = semanticModeFromFlags(true, false)
	require.NoError(t, err)
	require.Equal(t, config.SemanticModeOff, mode)

	mode, err = semanticModeFromFlags(false, true)
	require.NoError(t, err)
	require.Equal(t, config.SemanticModeSignature, mode)

	_, err = semanticModeFromFlags(true, true)
	require.Error(t, err)
}

func TestSyncDryRunOnFreshProjectDoesNotCreateDB(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644))
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "fresh"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{
		SeedPath:   seedPath,
		Config:     cfgRepo.Get(),
		ConfigRepo: cfgRepo,
	}
	cmd := Cmd(cont)
	var out strings.Builder
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--dry-run"})
	require.NoError(t, cmd.Execute())
	require.NoFileExists(t, filepath.Join(seedPath, "store", "project.db"))
	require.Contains(t, out.String(), "main.go")
}

func TestSyncDryRunFocusRejectsOutsideAndMissingPaths(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "fresh"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{SeedPath: seedPath, Config: cfgRepo.Get(), ConfigRepo: cfgRepo}

	cmd := Cmd(cont)
	cmd.SetArgs([]string{"--dry-run", "--focus", "../outside"})
	require.Error(t, cmd.Execute())

	cmd = Cmd(cont)
	cmd.SetArgs([]string{"--dry-run", "--focus", "nonexistent/dir"})
	require.Error(t, cmd.Execute())
}

func TestResolveWorkspaceFocusPlanRoutesToMatchedChildren(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	wsRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "api", "internal", "service"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "web", "src"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, "docs"), 0o755))

	projects := []config.WorkspaceProjectConfig{
		{ID: "api", Path: "api", Language: "go"},
		{ID: "web", Path: "web", Language: "typescript"},
	}

	// 定向子目录只命中 api，且转换为子仓相对路径 internal/service。
	targets, err := resolveWorkspaceFocusPlan(wsRoot, projects, []string{"api/internal/service"})
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, "api", targets[0].Project.ID)
	require.Equal(t, []string{"internal/service"}, targets[0].FocusPaths)

	// 指向整个子仓目录时 FocusPaths 为空（整仓扫描）。
	targets, err = resolveWorkspaceFocusPlan(wsRoot, projects, []string{"web"})
	require.NoError(t, err)
	require.Len(t, targets, 1)
	require.Equal(t, "web", targets[0].Project.ID)
	require.Empty(t, targets[0].FocusPaths)

	// 指向未命中任何子仓的根目录路径时明确报错。
	_, err = resolveWorkspaceFocusPlan(wsRoot, projects, []string{"docs"})
	require.Error(t, err)
}

func TestSyncValidatesFocusContextPathAndResumeBeforeDryRunAndOffMode(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644))
	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "demo"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	cont := &container.Container{SeedPath: seedPath, Config: cfgRepo.Get(), ConfigRepo: cfgRepo}

	// 1. 单项目默认 off 模式（非 --dry-run）下传入越界或不存在的 --focus 必须立即报错，不得触发学习或生成。
	learnCalled := false
	deps := Dependencies{
		LearnCurrent: func(context.Context, *container.Container, syncflow.LearnCurrentRequest, LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			learnCalled = true
			return domain.LearnCurrentResult{}, nil
		},
		GenerateWithContext: func(context.Context, *container.Container) error { return nil },
	}
	for _, badFocus := range []string{"../outside", "missing/pkg"} {
		cmd := Cmd(cont, deps)
		cmd.SetArgs([]string{"--focus", badFocus})
		require.Error(t, cmd.Execute())
		require.False(t, learnCalled)
	}

	// 2. --dry-run 也必须前置校验 --context-path 与 --resume。
	cmd := Cmd(cont, deps)
	cmd.SetArgs([]string{"--dry-run", "--context-path", filepath.Join(root, "no-such-context.md")})
	require.Error(t, cmd.Execute())

	cmd = Cmd(cont, deps)
	cmd.SetArgs([]string{"--dry-run", "--resume"})
	require.Error(t, cmd.Execute())
}

func TestSyncSemanticDryRunPreviewsPendingModulesAgainstSemanticBaseline(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	root := t.TempDir()
	ordersSrc := "package orders\ntype OrderDTO struct {\n\tID string\n}\nfunc CreateOrder(req OrderDTO) error { return nil }\n"
	billingSrc := "package billing\nfunc ChargeOrder(id string) error { return nil }\n"
	require.NoError(t, os.MkdirAll(filepath.Join(root, "orders"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "billing"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "orders", "service.go"), []byte(ordersSrc), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "billing", "charge.go"), []byte(billingSrc), 0o644))

	seedPath := filepath.Join(root, ".skills-seed")
	cfgRepo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Name = "shop"
	cfg.Project.Mode = domain.ModeProject
	cfg.Project.RootPath = root
	require.NoError(t, cfgRepo.Update(cfg))

	repo, err := boltdb.NewPatternRepository(layout.New(seedPath).ProjectDB())
	require.NoError(t, err)
	defer repo.Close()

	cont := &container.Container{
		SeedPath:      seedPath,
		Config:        cfgRepo.Get(),
		ConfigRepo:    cfgRepo,
		PatternReader: repo,
		FileTracker:   repo,
	}

	// 模拟刚完成一次默认 off 模式 sync：FileTracker 已记录全部最新文件哈希，且 .codegraph/navigation.json 已落盘。
	changes, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), repo, cfgRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	require.NoError(t, fileanalysis.CommitCurrentChanges(context.Background(), repo, changes))

	shaHex := func(s string) string {
		sum := sha256.Sum256([]byte(s))
		return hex.EncodeToString(sum[:])
	}
	navIndex := codegraph.Index{
		Files: []codegraph.File{
			{Path: "billing/charge.go", Language: "go", Hash: shaHex(billingSrc)},
			{Path: "orders/service.go", Language: "go", Hash: shaHex(ordersSrc)},
		},
		Nodes: []codegraph.Node{
			{ID: "charge", Path: "billing/charge.go", Name: "ChargeOrder", Kind: "function", Signature: "(id string) error", Exported: true, Line: 2, EndLine: 2},
			{ID: "dto", Path: "orders/service.go", Name: "OrderDTO", Kind: "struct", Exported: true, Line: 2, EndLine: 4},
			{ID: "create", Path: "orders/service.go", Name: "CreateOrder", Kind: "function", Signature: "(req OrderDTO) error", Exported: true, Line: 5, EndLine: 5},
		},
	}
	codegraph.PopulateStructuralSignatures(root, &navIndex)
	require.NoError(t, os.MkdirAll(filepath.Join(root, codegraph.IndexDir), 0o700))
	navBytes, err := json.Marshal(navIndex)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(navigation.SnapshotPath(root), navBytes, 0o600))

	// 1. 默认 off 模式下 --dry-run 看到 Changed: 0。
	var out strings.Builder
	cmd := Cmd(cont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--dry-run"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "Changed: 0")

	// 2. 无 semantic-baseline.json 时，--semantic --dry-run 必须真实预览 2 个待合成模块及文件（而非失真报 Changed: 0）。
	out.Reset()
	cmd = Cmd(cont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--semantic", "--dry-run"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "Changed: 2")
	require.Contains(t, out.String(), "Pending semantic modules: 2")
	require.Contains(t, out.String(), "orders/service.go")
	require.Contains(t, out.String(), "billing/charge.go")

	// 3. 叠加 --focus orders 时，仅预览 orders 模块。
	out.Reset()
	cmd = Cmd(cont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--semantic", "--dry-run", "--focus", "orders"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "Pending semantic modules: 1")
	require.Contains(t, out.String(), "orders/service.go")
	require.NotContains(t, out.String(), "billing/charge.go")

	// 4. 写入已完成基线后，再修改 OrderDTO struct 字段并模拟一次 off 模式 sync，
	// --semantic --dry-run 应精准检出 orders 模块结构变更，而跳过未变的 billing 模块。
	hashByPath := map[string]string{}
	tracked, err := repo.ListAnalyzedFiles(context.Background(), domain.FileAnalysisScope{})
	require.NoError(t, err)
	for _, rec := range tracked {
		hashByPath[rec.Path] = rec.Hash
	}
	baselinePayload := map[string]any{
		"version":     1,
		"files":       navIndex.Files,
		"nodes":       navIndex.Nodes,
		"file_hashes": hashByPath,
	}
	baselineBytes, err := json.Marshal(baselinePayload)
	require.NoError(t, err)
	baselinePath := layout.New(seedPath).SemanticBaseline()
	require.NoError(t, os.MkdirAll(filepath.Dir(baselinePath), 0o700))
	require.NoError(t, os.WriteFile(baselinePath, baselineBytes, 0o600))

	ordersSrcV2 := "package orders\ntype OrderDTO struct {\n\tID     string\n\tAmount int64\n}\nfunc CreateOrder(req OrderDTO) error { return nil }\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "orders", "service.go"), []byte(ordersSrcV2), 0o644))
	changesV2, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), repo, cfgRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	require.NoError(t, fileanalysis.CommitCurrentChanges(context.Background(), repo, changesV2))
	navIndex.Files[1].Hash = shaHex(ordersSrcV2)
	navIndex.Nodes[1].EndLine = 5
	navIndex.Nodes[2].Line = 6
	navIndex.Nodes[2].EndLine = 6
	codegraph.RefreshStructuralSignatures(root, &navIndex)
	navBytesV2, err := json.Marshal(navIndex)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(navigation.SnapshotPath(root), navBytesV2, 0o600))

	out.Reset()
	cmd = Cmd(cont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--semantic", "--dry-run"})
	require.NoError(t, cmd.Execute())
	require.Contains(t, out.String(), "Changed: 1")
	require.Contains(t, out.String(), "Pending semantic modules: 1")
	require.Contains(t, out.String(), "orders/service.go")
	require.NotContains(t, out.String(), "billing/charge.go")
}

func TestSyncWorkspaceLearnCleansStaleChildRuleBacklinksAfterExternalRuleDeletion(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)

	workspaceRoot := t.TempDir()
	project := config.WorkspaceProjectConfig{ID: "billing", Path: "services/billing", Type: "backend", Language: "go"}
	cont := newSyncWorkspaceFlowTestContainer(t, workspaceRoot, []config.WorkspaceProjectConfig{project})
	initSyncWorkspaceFlowChild(t, workspaceRoot, project)

	wsSkillOut := filepath.Join(workspaceRoot, ".agents", "skills", "demo-workspace-dev")
	staleRule := domain.Rule{
		ID:               "billing-storage",
		Name:             "Billing Storage Rule",
		Content:          "# Billing Storage\n\nKeep storage boundary.",
		AffectedProjects: []string{"billing"},
	}
	require.NoError(t, ruleoutput.Write([]domain.Rule{staleRule}, wsSkillOut))
	require.NoError(t, os.WriteFile(filepath.Join(wsSkillOut, "SKILL.md"), []byte("---\nname: \"demo-workspace-dev\"\ndescription: \"ws\"\n---\n\n[Rule](./rules/billing-storage.md)\n"), 0o644))

	childRoot := filepath.Join(workspaceRoot, "services", "billing")
	childSeed := filepath.Join(childRoot, ".skills-seed")
	navPath := navigation.SnapshotPath(childRoot)
	require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0o755))
	require.NoError(t, os.WriteFile(navPath, []byte(`{"files":[]}`), 0o600))
	navHash, err := navigation.Hash(childRoot)
	require.NoError(t, err)

	childSkillOut := filepath.Join(childRoot, ".agents", "skills", "billing-dev")
	require.NoError(t, os.MkdirAll(childSkillOut, 0o755))
	staleChildSkill := "---\nname: \"billing-dev\"\ndescription: \"billing\"\n---\n\n[Stale](../../../../../.agents/skills/demo-workspace-dev/rules/billing-storage.md)\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkillOut, "SKILL.md"), []byte(staleChildSkill), 0o644))
	manifestPath := skilloutput.RuntimeManifestPath(childSeed, "codex")
	require.NoError(t, os.MkdirAll(filepath.Dir(manifestPath), 0o755))
	require.NoError(t, skilloutput.WriteManifest(childSkillOut, manifestPath, skilloutput.Manifest{
		NavigationHash: navHash,
		TemplatesHash:  metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS)),
	}))

	// 模拟外部 Git 删除了 .skills-seed/rules/billing-storage（当前 RuleRepo 为空），且子项目无任何源码变动。
	childGenerated := false
	rootGenerated := false
	_, err = syncLearnWithOptions(context.Background(), cont, "sync", "", nil, syncRunAuto, config.SemanticModeOff, false, Dependencies{
		LearnCurrent: func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, nil
		},
		GenerateChild: func(childCont *container.Container, opts GenerateChildOptions) error {
			childGenerated = true
			require.Empty(t, opts.WorkspaceRules)
			return nil
		},
		LearnWorkspaceRelationships: func(cont *container.Container, userContext string) (bool, error) {
			return false, nil
		},
		GenerateWorkspaceRoot: func(cont *container.Container) error {
			rootGenerated = true
			return nil
		},
	})
	require.NoError(t, err)
	require.True(t, childGenerated, "stale workspace rule backlink in child SKILL.md must trigger child regeneration")
	require.True(t, rootGenerated, "removed workspace rule must trigger workspace root regeneration")
	require.NoDirExists(t, filepath.Join(wsSkillOut, "rules"))
}

func TestSyncWorkspaceLearnAutoHealsStaleUnknownLanguagesAndTriggersRootRegen(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)
	wsRoot := t.TempDir()
	wsSeed := filepath.Join(wsRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(wsSeed, 0o755))

	initChild := func(id, childLang string, files map[string]string) {
		childRoot := filepath.Join(wsRoot, id)
		require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".git"), 0o755))
		childSeed := filepath.Join(childRoot, ".skills-seed")
		require.NoError(t, os.MkdirAll(childSeed, 0o755))
		for rel, body := range files {
			p := filepath.Join(childRoot, filepath.FromSlash(rel))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
			require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
		}
		childRepo, err := config.NewRepository(childSeed, "zh-CN")
		require.NoError(t, err)
		childCfg := childRepo.Get()
		childCfg.Project = config.ProjectConfig{
			Name:     id,
			Mode:     domain.ModeProject,
			RootPath: childRoot,
			Language: childLang,
			Locale:   "zh-CN",
		}
		childCfg.LLM.Provider = "mock"
		childCfg.Skills.Dir = ".agents/skills"
		require.NoError(t, childRepo.Update(childCfg))
		// 预先准备子项目 SKILL.md 与最新 manifest，使 NoFileChanges 时子项目无需重生成。
		childSkillOut := filepath.Join(childRoot, ".agents", "skills", id+"-dev")
		require.NoError(t, os.MkdirAll(childSkillOut, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(childSkillOut, "SKILL.md"), []byte("---\nname: "+id+"-dev\ndescription: child\n---\n"), 0o644))
		navPath := navigation.SnapshotPath(childRoot)
		require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0o755))
		require.NoError(t, os.WriteFile(navPath, []byte(`{"files":[]}`), 0o600))
		navHash, hashErr := navigation.Hash(childRoot)
		require.NoError(t, hashErr)
		manifestPath := skilloutput.RuntimeManifestPath(childSeed, "codex")
		require.NoError(t, os.MkdirAll(filepath.Dir(manifestPath), 0o755))
		require.NoError(t, skilloutput.WriteManifest(childSkillOut, manifestPath, skilloutput.Manifest{
			NavigationHash: navHash,
			TemplatesHash:  metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS)),
		}))
	}

	// py-api 通过子项目自身 config.yaml 已知 python；tpl-pack 自身也是 unknown，靠目录 .tpl 自愈为 template；
	// rust-svc 自身是 unknown 且无清单文件，靠 LearnCurrent 预计算 NavigationIndex 自愈为 rust；
	// ts-web 在根配置中已明确为 typescript，不得被覆盖。
	initChild("py-api", "python", map[string]string{"app/main.py": "print('ok')\n"})
	initChild("tpl-pack", "unknown", map[string]string{"templates/handler.tpl": "package {{.Pkg}}\n"})
	initChild("rust-svc", "unknown", map[string]string{"README.md": "# rust svc\n"})
	initChild("ts-web", "typescript", map[string]string{"src/app.ts": "export const x = 1;\n"})

	wsRepo, err := config.NewRepository(wsSeed, "zh-CN")
	require.NoError(t, err)
	wsCfg := wsRepo.Get()
	wsCfg.Project = config.ProjectConfig{
		Name:     "heal-ws",
		Mode:     domain.ModeWorkspace,
		RootPath: wsRoot,
		Locale:   "zh-CN",
	}
	wsCfg.LLM.Provider = "mock"
	wsCfg.Skills.Dir = ".agents/skills"
	wsCfg.Skills.Name = "heal-ws-workspace-dev"
	wsCfg.Workspace = config.WorkspaceConfig{
		Projects: []config.WorkspaceProjectConfig{
			{ID: "py-api", Path: "py-api", Type: "backend", Language: "unknown"},
			{ID: "tpl-pack", Path: "tpl-pack", Type: "library", Language: ""},
			{ID: "rust-svc", Path: "rust-svc", Type: "service", Language: "unknown"},
			{ID: "ts-web", Path: "ts-web", Type: "frontend", Language: "typescript"},
		},
	}
	require.NoError(t, wsRepo.Update(wsCfg))

	// 预先存在工作区根 SKILL.md，验证仅因语言自愈即可强制触发根技能重生成。
	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "heal-ws-workspace-dev")
	require.NoError(t, os.MkdirAll(wsSkillOut, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(wsSkillOut, "SKILL.md"), []byte("---\nname: heal-ws-workspace-dev\ndescription: ws\n---\n"), 0o644))

	cont := &container.Container{
		SeedPath:   wsSeed,
		ConfigRepo: wsRepo,
	}

	rootGenerated := false
	_, err = syncLearnWithOptions(context.Background(), cont, "sync", "", nil, syncRunAuto, config.SemanticModeOff, false, Dependencies{
		LearnCurrent: func(ctx context.Context, childCont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			if childCont.ConfigRepo.GetProjectConfig().Name == "rust-svc" {
				generator.RecordPrecomputedScan(ctx, &generator.PrecomputedScan{
					NavigationIndex: &codegraph.Index{
						Files: []codegraph.File{
							{Path: "src/lib.rs", Language: "rust"},
							{Path: "src/main.rs", Language: "rust"},
						},
					},
				})
			}
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, nil
		},
		GenerateChild: func(childCont *container.Container, opts GenerateChildOptions) error {
			return nil
		},
		LearnWorkspaceRelationships: func(cont *container.Container, userContext string) (bool, error) {
			// 在关系学习阶段前，根 config.yaml 与内存配置都必须已经完成自愈。
			langs := make(map[string]string)
			for _, p := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
				langs[p.ID] = p.Language
			}
			require.Equal(t, "python", langs["py-api"])
			require.Equal(t, "template", langs["tpl-pack"])
			require.Equal(t, "rust", langs["rust-svc"])
			require.Equal(t, "typescript", langs["ts-web"])
			return false, nil
		},
		GenerateWorkspaceRoot: func(cont *container.Container) error {
			rootGenerated = true
			return nil
		},
	})
	require.NoError(t, err)
	require.True(t, rootGenerated, "healed stale workspace language must trigger workspace root regeneration even when no source files changed")

	// 重新从磁盘读取根 .skills-seed/config.yaml 验证已原子持久化。
	reloaded, err := config.NewRepository(wsSeed, "zh-CN")
	require.NoError(t, err)
	persisted := make(map[string]string)
	for _, p := range reloaded.GetWorkspaceConfig().Projects {
		persisted[p.ID] = p.Language
	}
	require.Equal(t, map[string]string{
		"py-api":   "python",
		"tpl-pack": "template",
		"rust-svc": "rust",
		"ts-web":   "typescript",
	}, persisted)
}

func TestSyncWorkspaceDryRunDoesNotMutateStaleUnknownConfigOnDisk(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)

	wsRoot := t.TempDir()
	wsSeed := filepath.Join(wsRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(wsSeed, 0o755))

	childRoot := filepath.Join(wsRoot, "py-svc")
	require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".git"), 0o755))
	childSeed := filepath.Join(childRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(childSeed, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "pyproject.toml"), []byte("[project]\nname = \"py-svc\"\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "main.py"), []byte("print('hi')\n"), 0o644))

	childRepo, err := config.NewRepository(childSeed, "zh-CN")
	require.NoError(t, err)
	childCfg := childRepo.Get()
	childCfg.Project = config.ProjectConfig{
		Name:     "py-svc",
		Mode:     domain.ModeProject,
		RootPath: childRoot,
		Language: "python",
		Locale:   "zh-CN",
	}
	childCfg.LLM.Provider = "mock"
	childCfg.Skills.Dir = ".agents/skills"
	require.NoError(t, childRepo.Update(childCfg))

	wsRepo, err := config.NewRepository(wsSeed, "zh-CN")
	require.NoError(t, err)
	wsCfg := wsRepo.Get()
	wsCfg.Project = config.ProjectConfig{
		Name:     "dryrun-ws",
		Mode:     domain.ModeWorkspace,
		RootPath: wsRoot,
		Locale:   "zh-CN",
	}
	wsCfg.LLM.Provider = "mock"
	wsCfg.Skills.Dir = ".agents/skills"
	wsCfg.Workspace = config.WorkspaceConfig{
		Projects: []config.WorkspaceProjectConfig{
			{ID: "py-svc", Path: "py-svc", Type: "backend", Language: "unknown"},
		},
	}
	require.NoError(t, wsRepo.Update(wsCfg))

	configPath := filepath.Join(wsSeed, "config.yaml")
	beforeBytes, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Contains(t, string(beforeBytes), `language: "unknown"`)

	cont := &container.Container{
		SeedPath:   wsSeed,
		ConfigRepo: wsRepo,
	}
	var out strings.Builder
	cmd := Cmd(cont)
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--dry-run"})
	require.NoError(t, cmd.Execute())

	afterBytes, err := os.ReadFile(configPath)
	require.NoError(t, err)
	require.Equal(t, string(beforeBytes), string(afterBytes), "sync --dry-run must never write or mutate root config.yaml")
}

func TestSyncWorkspaceTwoTierDecoupledParallelism(t *testing.T) {
	require.NoError(t, i18n.Init("en-US"))
	t.Setenv(config.EnvSkillsSeedHome, filepath.Join(t.TempDir(), "home"))
	t.Setenv(config.EnvSkillsSeedLLMParallelism, "")
	t.Setenv(config.EnvSkillsSeedWorkspaceParallelism, "")

	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(opts container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock", AvailableVal: true}
	})
	t.Cleanup(restoreFactory)

	workspaceRoot := t.TempDir()
	projects := []config.WorkspaceProjectConfig{
		{ID: "svc-a", Path: "svc-a", Type: "backend", Language: "go"},
		{ID: "svc-b", Path: "svc-b", Type: "backend", Language: "go"},
		{ID: "svc-c", Path: "svc-c", Type: "backend", Language: "go"},
		{ID: "svc-d", Path: "svc-d", Type: "backend", Language: "go"},
		{ID: "svc-e", Path: "svc-e", Type: "backend", Language: "go"},
		{ID: "svc-f", Path: "svc-f", Type: "backend", Language: "go"},
	}
	cont := newSyncWorkspaceFlowTestContainer(t, workspaceRoot, projects)
	for _, p := range projects {
		initSyncWorkspaceFlowChild(t, workspaceRoot, p)
	}
	cfg := cont.ConfigRepo.Get()
	cfg.Workspace.Parallelism = 4
	cfg.LLM.Parallelism = 2
	require.NoError(t, cont.ConfigRepo.Update(cfg))

	// 1. workspace.parallelism=4 + llm.parallelism=2：子项目并发 <= 4（且可并行跑 4 个），LLM 调用并发严格 <= 2。
	var projActive, projPeak atomic.Int32
	var llmActive, llmPeak atomic.Int32
	_, err := syncLearnWithProjectParallelism(context.Background(), cont, "sync", "", nil, syncRunAuto, config.SemanticModeOff, false, 0, Dependencies{
		LearnCurrent: func(ctx context.Context, childCont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			curProj := projActive.Add(1)
			for {
				prev := projPeak.Load()
				if curProj <= prev || projPeak.CompareAndSwap(prev, curProj) {
					break
				}
			}
			defer projActive.Add(-1)

			require.Equal(t, 2, agent.CallBudgetLimit(ctx))
			_, callErr := agent.RunRetryingCall(ctx, agent.RetryingCallOptions[string]{
				Operation: "test-llm-call",
				Call: func(int) (string, string, time.Duration, bool, error) {
					curLLM := llmActive.Add(1)
					for {
						prev := llmPeak.Load()
						if curLLM <= prev || llmPeak.CompareAndSwap(prev, curLLM) {
							break
						}
					}
					time.Sleep(25 * time.Millisecond)
					llmActive.Add(-1)
					return "ok", "", 0, false, nil
				},
			})
			require.NoError(t, callErr)
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, nil
		},
		GenerateChild:               func(*container.Container, GenerateChildOptions) error { return nil },
		LearnWorkspaceRelationships: func(*container.Container, string) (bool, error) { return false, nil },
		GenerateWorkspaceRoot:       func(*container.Container) error { return nil },
	})
	require.NoError(t, err)
	require.LessOrEqual(t, projPeak.Load(), int32(4))
	require.GreaterOrEqual(t, projPeak.Load(), int32(3), "4 project workers should run concurrently")
	require.LessOrEqual(t, llmPeak.Load(), int32(2), "LLM calls must stay strictly <= llm.parallelism (2)")

	// 2. --project-parallelism 1 强制子项目严格串行。
	var serialActive, serialPeak atomic.Int32
	cmd := Cmd(cont, Dependencies{
		LearnCurrent: func(ctx context.Context, childCont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			cur := serialActive.Add(1)
			for {
				prev := serialPeak.Load()
				if cur <= prev || serialPeak.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
			serialActive.Add(-1)
			return domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{NoFileChanges: true}}, nil
		},
		GenerateChild:               func(*container.Container, GenerateChildOptions) error { return nil },
		LearnWorkspaceRelationships: func(*container.Container, string) (bool, error) { return false, nil },
		GenerateWorkspaceRoot:       func(*container.Container) error { return nil },
	})
	cmd.SetArgs([]string{"--project-parallelism", "1"})
	require.NoError(t, cmd.Execute())
	require.Equal(t, int32(1), serialPeak.Load(), "--project-parallelism 1 must execute child projects serially")

	// 3. --project-parallelism 负数应报错。
	badCmd := Cmd(cont)
	badCmd.SetArgs([]string{"--project-parallelism", "-1"})
	require.Error(t, badCmd.Execute())
}

func TestPreSyncWorkspaceRootRulesNonDestructiveAndCanonicalGuard(t *testing.T) {
	parent := t.TempDir()
	wsRoot := filepath.Join(parent, "ws")
	wsSkillDir := filepath.Join(wsRoot, ".agents", "skills", "demo-workspace-dev")
	rulesDir := filepath.Join(wsSkillDir, "rules")
	require.NoError(t, os.MkdirAll(rulesDir, 0o755))

	userFile := filepath.Join(rulesDir, "user-owned.md")
	staleRule := filepath.Join(rulesDir, "stale-rule.md")
	require.NoError(t, os.WriteFile(userFile, []byte("custom user note"), 0o644))
	require.NoError(t, os.WriteFile(staleRule, []byte("old rule"), 0o644))

	changed, err := preSyncWorkspaceRootRules(wsRoot, wsSkillDir, []domain.Rule{
		{ID: "active-rule", Name: "Active", Content: "# Active"},
	}, []string{"SKILL.md", "rules/stale-rule.md"})
	require.NoError(t, err)
	require.True(t, changed)
	require.FileExists(t, userFile)
	require.NoFileExists(t, staleRule)
	require.FileExists(t, filepath.Join(rulesDir, "active-rule.md"))

	// 工作区根技能路径为指向外部目录的符号链接时，必须拒绝写入。
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	linkedSkillDir := filepath.Join(wsRoot, ".agents", "skills", "workspace-workspace-dev")
	require.NoError(t, os.Symlink(outside, linkedSkillDir))

	_, err = preSyncWorkspaceRootRules(wsRoot, linkedSkillDir, []domain.Rule{
		{ID: "active-rule", Name: "Active", Content: "# Active"},
	}, nil)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(outside, "rules"))
}

func TestFocusAndClearSyncStateRejectSymlinkEscapes(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(projectRoot, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("keep"), 0o644))

	// 1. --focus 符号链接逃逸项目根目录必须拒绝。
	require.NoError(t, os.Symlink(outside, filepath.Join(projectRoot, "linked-dir")))
	_, err := resolveProjectFocusPaths(projectRoot, []string{"linked-dir"})
	require.Error(t, err)

	// 2. .skills-seed/cache/commands 为符号链接时必须拒绝清空外部目录。
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "cache"), 0o755))
	require.NoError(t, os.Symlink(outside, filepath.Join(seedPath, "cache", "commands")))

	err = clearSeedSyncCommandState(seedPath)
	require.Error(t, err)
	require.FileExists(t, filepath.Join(outside, "secret.txt"))
}
