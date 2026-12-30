package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	stdsync "sync"
	"time"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/llm"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/learncurrent"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/service/syncflow"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type syncRunMode string

const (
	syncRunAuto    syncRunMode = "auto"
	syncRunResume  syncRunMode = "resume"
	syncRunRestart syncRunMode = "restart"
)

// Dependencies 描述 sync 命令需要调用的应用用例。
type Dependencies struct {
	LearnCurrent                func(ctx context.Context, cont *container.Container, req syncflow.LearnCurrentRequest, opts LearnCurrentOptions) (domain.LearnCurrentResult, error)
	Generate                    func(cont *container.Container) error
	GenerateWithContext         func(ctx context.Context, cont *container.Container) error
	GenerateChild               func(cont *container.Container, opts GenerateChildOptions) error
	LearnWorkspaceRelationships func(cont *container.Container, userContext string) (bool, error)
	GenerateWorkspaceRoot       func(cont *container.Container) error
}

// LearnCurrentOptions 描述 sync 命令层对子项目学习过程的展示控制。
type LearnCurrentOptions struct {
	Quiet          bool
	OnStepStart    func(label string)
	OnStepUpdate   func(label string)
	OnStepComplete func(label string)
}

// GenerateChildOptions 描述工作区同步时子项目生成阶段的进度回调与可复用扫描快照。
type GenerateChildOptions struct {
	OnStepStart              func(label string)
	OnStepUpdate             func(label string)
	OnStepComplete           func(label string)
	NavigationIndex          *codegraph.Index
	NavigationHash           string
	FileChanges              *fileanalysis.FileChanges
	ProjectedRules           []domain.Rule
	WorkspaceRules           []domain.Rule
	WorkspaceSkillOutputPath string
	WorkspaceProjectPath     string
}

// Cmd 返回 sync 命令
func Cmd(cont *container.Container, deps ...Dependencies) *cobra.Command {
	dependencies := Dependencies{}
	if len(deps) > 0 {
		dependencies = deps[0]
	}
	userContext := ""
	contextPath := []string{}
	focusPaths := []string{}
	resume := false
	restart := false
	localOnly := false
	semantic := false
	dryRun := false
	projectParallelism := 0

	cmd := &cobra.Command{
		Use:     "sync",
		Short:   i18n.Get("SyncShort"),
		Long:    i18n.Get("SyncLongDesc"),
		Example: i18n.Get("SyncExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			ctx := cmd.Context()
			resolvedMode, err := syncModeFromFlags(resume, restart)
			if err != nil {
				return err
			}
			semanticMode, err := semanticModeFromFlags(localOnly, semantic)
			if err != nil {
				return err
			}
			stateScope := commandutil.CommandStateScopeForCobra(cmd)
			resolvedContext, err := commandutil.ResolveRuntimeContext(userContext, contextPath...)
			if err != nil {
				return err
			}
			inputs, err := normalizeSyncInputs(syncInputs{
				UserContext: resolvedContext,
			})
			if err != nil {
				return err
			}
			if err := validateSyncFocusInputs(cont, focusPaths); err != nil {
				return err
			}
			if resolvedMode == syncRunResume {
				resumable, err := hasResumableSyncCommandStateForTarget(ctx, cont, stateScope)
				if err != nil {
					return err
				}
				if !resumable {
					return fmt.Errorf("%s", i18n.Get("SyncResumeStateMissing"))
				}
			}
			if dryRun {
				return runSyncDryRun(ctx, cmd.OutOrStdout(), cont, focusPaths, resolvedMode == syncRunRestart, semanticMode, semantic)
			}
			if projectParallelism < 0 {
				return fmt.Errorf("%s", i18n.Get("SyncProjectParallelismInvalid"))
			}
			if resolvedMode == syncRunRestart {
				if err := clearSyncCommandStates(cont, stateScope); err != nil {
					return err
				}
			}
			_, err = syncLearnWithProjectParallelism(ctx, cont, stateScope, inputs.UserContext, focusPaths, resolvedMode, semanticMode, semantic, projectParallelism, dependencies)
			return err
		},
	}

	cmd.Flags().StringVar(&userContext, "context", "", i18n.Get("SyncFlagContext"))
	cmd.Flags().StringArrayVar(&contextPath, "context-path", nil, i18n.Get("SyncFlagContextPath"))
	cmd.Flags().StringArrayVarP(&focusPaths, "focus", "f", nil, i18n.Get("SyncFlagFocus"))
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, i18n.Get("SyncFlagDryRun"))
	cmd.Flags().BoolVar(&resume, "resume", false, i18n.Get("SyncFlagResume"))
	cmd.Flags().BoolVar(&restart, "restart", false, i18n.Get("SyncFlagRestart"))
	cmd.Flags().BoolVar(&localOnly, "local-only", false, i18n.Get("SyncFlagLocalOnly"))
	cmd.Flags().BoolVar(&semantic, "semantic", false, i18n.Get("SyncFlagSemantic"))
	cmd.Flags().IntVar(&projectParallelism, "project-parallelism", 0, i18n.Get("SyncFlagProjectParallelism"))

	return cmd
}

func semanticModeFromFlags(localOnly, semantic bool) (config.SemanticMode, error) {
	if localOnly && semantic {
		return "", fmt.Errorf("%s", i18n.Get("SemanticModeFlagsConflict"))
	}
	if localOnly {
		return config.SemanticModeOff, nil
	}
	if semantic {
		return config.SemanticModeSignature, nil
	}
	return "", nil
}

func syncModeFromFlags(resume, restart bool) (syncRunMode, error) {
	if resume && restart {
		return syncRunAuto, fmt.Errorf("%s", i18n.Get("SyncRunModeConflict"))
	}
	if resume {
		return syncRunResume, nil
	}
	if restart {
		return syncRunRestart, nil
	}
	return syncRunAuto, nil
}

type syncInputs struct {
	UserContext string
}

func normalizeSyncInputs(inputs syncInputs) (syncInputs, error) {
	inputs.UserContext = strings.TrimSpace(inputs.UserContext)
	return inputs, nil
}

func syncCommandStateSeedPaths(cont *container.Container) ([]string, error) {
	if cont == nil {
		return nil, nil
	}
	if strings.TrimSpace(cont.SeedPath) == "" {
		return nil, fmt.Errorf("seed path is empty")
	}
	seedPaths := []string{cont.SeedPath}
	if cont.ConfigRepo == nil || cont.ConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return seedPaths, nil
	}
	projectRoot, err := resolveProjectRoot(cont)
	if err != nil {
		return nil, err
	}
	for _, project := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
		projectRootPath, err := workspacediscovery.ResolveProjectRoot(projectRoot, project)
		if err != nil {
			return nil, err
		}
		childSeedPath := filepath.Join(projectRootPath, ".skills-seed")
		if _, err := projectpath.CanonicalWithinRoot(projectRoot, childSeedPath); err != nil {
			return nil, err
		}
		seedPaths = append(seedPaths, childSeedPath)
	}
	return seedPaths, nil
}

func clearSyncCommandStates(cont *container.Container, _ string) error {
	seedPaths, err := syncCommandStateSeedPaths(cont)
	if err != nil {
		return err
	}
	for _, seedPath := range seedPaths {
		if err := clearSeedSyncCommandState(seedPath); err != nil {
			return err
		}
	}
	return nil
}

func clearSeedSyncCommandState(seedPath string) error {
	trimmedSeed := strings.TrimSpace(seedPath)
	if trimmedSeed == "" {
		return fmt.Errorf("seed path is empty")
	}
	seedInfo, err := os.Lstat(trimmedSeed)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if seedInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to clear sync state inside symlinked seed directory %q", trimmedSeed)
	}
	projectRoot, err := projectpath.ProjectRootFromSeedPath(trimmedSeed)
	if err != nil {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(projectRoot, trimmedSeed); err != nil {
		return err
	}

	supplementPath := filepath.Join(trimmedSeed, "runtime", "local-supplement.json")
	if info, err := os.Lstat(supplementPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to remove symlinked sync state file %q", supplementPath)
		}
		canonicalSupplement, err := projectpath.CanonicalWithinRoot(trimmedSeed, supplementPath)
		if err != nil {
			return err
		}
		if err := os.Remove(canonicalSupplement); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	cacheDir := filepath.Join(trimmedSeed, "cache")
	if info, err := os.Lstat(cacheDir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to clear commands inside symlinked cache directory %q", cacheDir)
	}
	commandsDir := filepath.Join(cacheDir, "commands")
	if info, err := os.Lstat(commandsDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to clear symlinked commands directory %q", commandsDir)
		}
		canonicalCommands, err := projectpath.CanonicalWithinRoot(trimmedSeed, commandsDir)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(canonicalCommands); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func hasResumableSyncCommandState(_ context.Context, seedPath, _ string) (bool, error) {
	return hasPendingLocalSupplement(seedPath)
}

func hasPendingLocalSupplement(seedPath string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(seedPath, "runtime", "local-supplement.json"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var status struct {
		PendingModules []json.RawMessage `json:"pending_modules"`
		Pending        []json.RawMessage `json:"pending"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return false, err
	}
	return len(status.PendingModules) > 0 || len(status.Pending) > 0, nil
}

func hasResumableSyncCommandStateForTarget(ctx context.Context, cont *container.Container, stateScope string) (bool, error) {
	seedPaths, err := syncCommandStateSeedPaths(cont)
	if err != nil {
		return false, err
	}
	for _, seedPath := range seedPaths {
		resumable, err := hasResumableSyncCommandState(ctx, seedPath, stateScope)
		if err != nil {
			return false, err
		}
		if resumable {
			return true, nil
		}
	}
	return false, nil
}

// syncLearn 学习当前代码并生成 Skills。
func syncLearn(ctx context.Context, cont *container.Container, stateScope string, userContext string, mode syncRunMode, deps ...Dependencies) (domain.LearnCurrentResult, error) {
	return syncLearnWithOptions(ctx, cont, stateScope, userContext, nil, mode, "", false, deps...)
}

func syncLearnWithOptions(ctx context.Context, cont *container.Container, stateScope string, userContext string, focusPaths []string, mode syncRunMode, semanticMode config.SemanticMode, explicitSemantic bool, deps ...Dependencies) (domain.LearnCurrentResult, error) {
	return syncLearnWithProjectParallelism(ctx, cont, stateScope, userContext, focusPaths, mode, semanticMode, explicitSemantic, 0, deps...)
}

func syncLearnWithProjectParallelism(ctx context.Context, cont *container.Container, stateScope string, userContext string, focusPaths []string, mode syncRunMode, semanticMode config.SemanticMode, explicitSemantic bool, projectParallelismOverride int, deps ...Dependencies) (domain.LearnCurrentResult, error) {
	dependencies := Dependencies{}
	if len(deps) > 0 {
		dependencies = deps[0]
	}
	if err := validateSyncFocusInputs(cont, focusPaths); err != nil {
		return domain.LearnCurrentResult{}, err
	}
	if cont != nil && cont.ConfigRepo != nil && cont.ConfigRepo.GetProjectConfig().Mode == domain.ModeWorkspace {
		return syncWorkspaceLearn(ctx, cont, stateScope, userContext, focusPaths, mode, semanticMode, explicitSemantic, projectParallelismOverride, dependencies)
	}
	startedAt := time.Now()
	effectiveMode := learncurrent.EffectiveSemanticMode(cont, semanticMode, explicitSemantic)
	renderSyncHeader(ui.Stderr(), targetDisplayName(cont), effectiveMode, false, 0, 0, 0)

	var learnCurrent syncflow.LearnCurrentFunc
	if dependencies.LearnCurrent != nil {
		learnCurrent = func(ctx context.Context, req syncflow.LearnCurrentRequest) (domain.LearnCurrentResult, error) {
			return dependencies.LearnCurrent(ctx, cont, req, LearnCurrentOptions{})
		}
	}
	generated := false
	var generate syncflow.GenerateFunc
	if dependencies.GenerateWithContext != nil {
		generate = func(ctx context.Context) error {
			generated = true
			return dependencies.GenerateWithContext(ctx, cont)
		}
	} else if dependencies.Generate != nil {
		generate = func(ctx context.Context) error {
			generated = true
			return dependencies.Generate(cont)
		}
	}
	service := syncflow.Service{
		LearnCurrent: learnCurrent,
		Generate:     generate,
		OutputMissing: func() bool {
			return syncGeneratedSkillMissing(cont)
		},
		SkipDefaultSummary: true,
	}
	result, err := service.Run(ctx, syncflow.Request{
		Learn: syncflow.LearnCurrentRequest{
			StateScope:       stateScope,
			UserContext:      userContext,
			FocusPaths:       focusPaths,
			Force:            mode == syncRunRestart,
			SemanticMode:     semanticMode,
			ExplicitSemantic: explicitSemantic,
		},
	})
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}
	// 先执行质量体检，再统一输出最终结算卡与完成状态，彻底消除顺序倒置。
	audit := collectProjectQualityAudit(ctx, cont, "")
	renderSyncSummaryCard(ui.Stderr(), syncSummaryInput{
		TargetName:      targetDisplayName(cont),
		OutputPath:      outputPathForCurrentTarget(cont),
		Duration:        time.Since(startedAt),
		SemanticMode:    effectiveMode,
		SkippedGenerate: !generated,
		Summary:         result.Summary,
		Audit:           audit,
	})
	return result, nil
}

func syncWorkspaceLearn(ctx context.Context, cont *container.Container, stateScope string, userContext string, focusPaths []string, mode syncRunMode, semanticMode config.SemanticMode, explicitSemantic bool, projectParallelismOverride int, dependencies Dependencies) (domain.LearnCurrentResult, error) {
	if dependencies.LearnCurrent == nil {
		return domain.LearnCurrentResult{}, fmt.Errorf("sync learn dependency is not configured")
	}
	if dependencies.GenerateChild == nil {
		return domain.LearnCurrentResult{}, fmt.Errorf("sync child generate dependency is not configured")
	}
	if dependencies.LearnWorkspaceRelationships == nil {
		return domain.LearnCurrentResult{}, fmt.Errorf("sync workspace relationships dependency is not configured")
	}
	if dependencies.GenerateWorkspaceRoot == nil {
		return domain.LearnCurrentResult{}, fmt.Errorf("sync workspace root generate dependency is not configured")
	}

	workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
	if len(workspaceConfig.Projects) == 0 {
		return domain.LearnCurrentResult{}, fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	projectRoot, err := resolveProjectRoot(cont)
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}

	var workspaceRules []domain.Rule
	if cont.RuleRepo != nil {
		if listed, listErr := cont.RuleRepo.List(); listErr == nil {
			workspaceRules = listed
		}
	}
	workspaceSkillOutputPath := resolveWorkspaceRootSkillOutputPath(cont, projectRoot)
	var managedWorkspaceFiles []string
	if strings.TrimSpace(cont.SeedPath) != "" {
		manifestPath := skilloutput.ManifestPath(cont.SeedPath, cont.ConfigRepo.GetEffectiveSkillsTarget())
		managedWorkspaceFiles = skilloutput.ReadManagedFiles(manifestPath)
	}
	rootRulesChanged, err := preSyncWorkspaceRootRules(projectRoot, workspaceSkillOutputPath, workspaceRules, managedWorkspaceFiles)
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}

	focusTargets, err := resolveWorkspaceFocusPlan(projectRoot, workspaceConfig.Projects, focusPaths)
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}
	selectedProjects := make([]config.WorkspaceProjectConfig, 0, len(focusTargets))
	childFocusByScope := make(map[string][]string, len(focusTargets))
	for _, target := range focusTargets {
		selectedProjects = append(selectedProjects, target.Project)
		childFocusByScope[workspaceProjectScope(target.Project)] = target.FocusPaths
	}

	startedAt := time.Now()
	effectiveMode := learncurrent.EffectiveSemanticMode(cont, semanticMode, explicitSemantic)
	// 两档独立并发：项目学习并发由 workspace.parallelism（及环境变量/--project-parallelism）控制，
	// LLM 并发由三层解析的 llm.parallelism + 进程级全局信号量独立严格约束。
	projectParallelism := workspacediscovery.EffectiveProjectParallelism(
		domain.ModeWorkspace,
		config.ResolveCurrentWorkspaceParallelism(projectParallelismOverride, workspaceConfig),
		len(selectedProjects),
	)
	agentParallelism := config.ResolveCurrentLLMParallelism(cont.ConfigRepo.GetLLMConfig())
	renderSyncHeader(ui.Stderr(), targetDisplayName(cont), effectiveMode, true, len(selectedProjects), projectParallelism, agentParallelism)

	ctx = agent.WithCallBudget(ctx, agentParallelism)
	baseLearnReq := syncflow.LearnCurrentRequest{
		StateScope:       stateScope,
		UserContext:      userContext,
		Force:            mode == syncRunRestart,
		SemanticMode:     semanticMode,
		ExplicitSemantic: explicitSemantic,
	}
	var mu stdsync.Mutex
	changedProjects := map[string]bool{}
	languageHintsByID := map[string][]string{}
	childTotals := domain.LearnCurrentSummary{}
	workspaceAudit := skilloutput.QualityAudit{}
	childGenerated := false
	childProgress := progress.NewMulti(commandutil.WorkspaceProjectProgressNames(selectedProjects))
	defer childProgress.Stop()
	childProgress.SetLabel(i18n.Get("ProgressLearnWorkspaceProjects"))
	childStepTotal := learncurrent.ExpectedProjectStepTotal(cont, semanticMode, explicitSemantic) + generator.GenerateProjectStepTotal
	childProgress.SetTaskTotal(childStepTotal)

	stopMeta := make(chan struct{})
	if effectiveMode != config.SemanticModeOff {
		go func() {
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopMeta:
					return
				case <-ticker.C:
					inFlight, cooldown := llm.GlobalLimiterStatus()
					var metaParts []string
					if inFlight > 0 {
						metaParts = append(metaParts, i18n.GetWithParams("SyncWorkspaceMetaLLMInFlight", map[string]interface{}{
							"InFlight": inFlight,
							"Limit":    agentParallelism,
						}))
					}
					if cooldown > 0 {
						waitText := cooldown.Round(time.Second).String()
						if cooldown < time.Second {
							waitText = cooldown.Round(100 * time.Millisecond).String()
						}
						metaParts = append(metaParts, i18n.GetWithParams("SyncWorkspaceMetaCooldown", map[string]interface{}{
							"Wait": waitText,
						}))
					}
					childProgress.SetMeta(strings.Join(metaParts, " · "))
				}
			}
		}()
	}

	runErr := workspacediscovery.RunProjectTasks(ctx, selectedProjects, projectParallelism, func(ctx context.Context, project config.WorkspaceProjectConfig) error {
		progressName := commandutil.WorkspaceProjectProgressName(project)
		childCont, err := syncOpenWorkspaceChild(ctx, projectRoot, project)
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				childProgress.Fail(progressName, i18n.Get("LearnWorkspaceProjectProgressFailed"))
			}
			return err
		}
		defer childCont.Close()

		applicableRules := ruleoutput.ApplicableToProject(workspaceRules, project.ID, project.Path)
		childLearnCtx, collector := generator.WithScanCollector(maintained.WithScopedRules(ctx, applicableRules))
		learnReq := baseLearnReq
		learnReq.FocusPaths = childFocusByScope[workspaceProjectScope(project)]
		result, err := dependencies.LearnCurrent(childLearnCtx, childCont, learnReq, LearnCurrentOptions{
			Quiet: true,
			OnStepStart: func(label string) {
				childProgress.Start(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseLearn", label))
			},
			OnStepUpdate: func(label string) {
				childProgress.Update(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseLearn", label))
			},
			OnStepComplete: func(label string) {
				childProgress.CompleteStep(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseLearn", label))
			},
		})
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				childProgress.Fail(progressName, i18n.Get("LearnWorkspaceProjectProgressFailed"))
			}
			return fmt.Errorf("%s: %w", i18n.Get("SyncLearnFailed"), err)
		}
		learnChanged := syncflow.ShouldGenerateAfterLearn(result)
		outputMissing := syncGeneratedSkillMissing(childCont) || childSkillWorkspaceRuleBacklinksOutOfSync(childCont, workspaceSkillOutputPath, project.Path, applicableRules)
		shouldGenerate := learnChanged || outputMissing
		if shouldGenerate {
			childGenOpts := GenerateChildOptions{
				OnStepStart: func(label string) {
					childProgress.Start(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseGenerate", label))
				},
				OnStepUpdate: func(label string) {
					childProgress.Update(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseGenerate", label))
				},
				OnStepComplete: func(label string) {
					childProgress.CompleteStep(progressName, workspacePhaseStepLabel("ProgressSyncWorkspacePhaseGenerate", label))
				},
				WorkspaceRules:           applicableRules,
				WorkspaceSkillOutputPath: workspaceSkillOutputPath,
				WorkspaceProjectPath:     project.Path,
			}
			if precomputed := collector.Latest(); precomputed != nil {
				childGenOpts.NavigationIndex = precomputed.NavigationIndex
				childGenOpts.NavigationHash = precomputed.NavigationHash
				childGenOpts.FileChanges = precomputed.FileChanges
			}
			if err := dependencies.GenerateChild(childCont, childGenOpts); err != nil {
				if !errors.Is(err, context.Canceled) {
					childProgress.Fail(progressName, i18n.Get("GenerateWorkspaceProjectProgressFailed"))
				}
				return fmt.Errorf("%s: %w", i18n.Get("SyncGenerateFailed"), err)
			}
		}
		childProgress.Complete(progressName, syncWorkspaceProjectProgressLabel(result, outputMissing, effectiveMode))

		childHints := collectChildConcreteLanguageHints(ctx, childCont, collector.Latest())
		childAudit := collectProjectQualityAudit(ctx, childCont, workspaceSkillOutputPath)

		mu.Lock()
		mergeProjectLearnSummary(&childTotals, result.Summary)
		workspaceAudit.Merge(childAudit)
		if len(childHints) > 0 {
			languageHintsByID[project.ID] = append(languageHintsByID[project.ID], childHints...)
		}
		if learnChanged {
			changedProjects[workspaceProjectScope(project)] = true
		}
		if shouldGenerate {
			childGenerated = true
		}
		mu.Unlock()
		return nil
	})
	close(stopMeta)
	childProgress.Stop()
	if runErr != nil {
		return domain.LearnCurrentResult{}, runErr
	}

	// 工作区汇总阶段同样提供折叠步骤反馈，消除多仓完成后的静默等待。
	finalizeTracker := progress.New(2)
	var languageHealed bool
	var relationshipsChanged bool
	if err := finalizeTracker.RunStep(i18n.Get("ProgressSyncWorkspaceRelations"), func() error {
		var err error
		languageHealed, err = healStaleWorkspaceLanguages(ctx, cont, projectRoot, languageHintsByID)
		if err != nil {
			return err
		}
		relationshipsChanged, err = dependencies.LearnWorkspaceRelationships(cont, userContext)
		if err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("SyncLearnFailed"), err)
		}
		return nil
	}); err != nil {
		return domain.LearnCurrentResult{}, err
	}

	childTotals.Projects = len(selectedProjects)
	childTotals.ChangedProjects = len(changedProjects)
	childTotals.WorkspaceChanged = relationshipsChanged || languageHealed
	childTotals.NoFileChanges = !relationshipsChanged && !languageHealed && len(changedProjects) == 0
	result := domain.LearnCurrentResult{Summary: childTotals}

	rootMissing := syncWorkspaceRootOutOfSync(cont, projectRoot, cont.ConfigRepo.GetEffectiveSkillsPath()) ||
		rootRulesChanged || languageHealed
	shouldGenerateRoot := syncflow.ShouldGenerateAfterLearn(result) || childGenerated || rootMissing
	if shouldGenerateRoot {
		if err := finalizeTracker.RunStep(i18n.Get("ProgressSyncWorkspaceGenerateRoot"), func() error {
			return syncflow.RunAfterLearnQuiet(result, childGenerated || rootMissing, func() error {
				return dependencies.GenerateWorkspaceRoot(cont)
			})
		}); err != nil {
			return domain.LearnCurrentResult{}, err
		}
	} else {
		finalizeTracker.StartStep(i18n.Get("ProgressSyncWorkspaceGenerateRoot"))
		finalizeTracker.CompleteStepWithSummary(i18n.Get("ProgressSyncWorkspaceGenerateRoot"), i18n.Get("SyncWorkspaceRootUpToDate"))
	}

	// 先完成根技能质量体检，再统一渲染最终结算卡与完成状态。
	if strings.TrimSpace(workspaceSkillOutputPath) != "" {
		rootAudit := skilloutput.AuditGeneratedQuality(workspaceSkillOutputPath, nil, nil)
		workspaceAudit.Merge(rootAudit)
	}
	renderSyncSummaryCard(ui.Stderr(), syncSummaryInput{
		TargetName:         targetDisplayName(cont),
		OutputPath:         workspaceSkillOutputPath,
		Duration:           time.Since(startedAt),
		SemanticMode:       effectiveMode,
		IsWorkspace:        true,
		ProjectsTotal:      len(selectedProjects),
		ProjectsChanged:    len(changedProjects),
		ProjectsFailed:     childProgress.FailedCount(),
		SkippedGenerate:    !shouldGenerateRoot && !childGenerated,
		Summary:            childTotals,
		Audit:              workspaceAudit,
		ProjectParallelism: projectParallelism,
		LLMParallelism:     agentParallelism,
	})
	return result, nil
}

func collectChildConcreteLanguageHints(ctx context.Context, childCont *container.Container, precomputed *generator.PrecomputedScan) []string {
	if childCont == nil {
		return nil
	}
	var hints []string
	if childCont.ConfigRepo != nil {
		if lang := workspacediscovery.NormalizeConcreteLanguage(childCont.ConfigRepo.GetProjectConfig().Language); lang != "" {
			hints = append(hints, lang)
		}
	}
	if childCont.ProfileRepo != nil {
		if profile, err := childCont.ProfileRepo.Get(ctx); err == nil && profile != nil {
			if lang := workspacediscovery.NormalizeConcreteLanguage(profile.Language); lang != "" {
				hints = append(hints, lang)
			}
		}
	}
	if precomputed != nil && precomputed.NavigationIndex != nil {
		if lang := workspacediscovery.InferLanguageFromNavigation(precomputed.NavigationIndex); lang != "" {
			hints = append(hints, lang)
		}
	}
	return hints
}

// healStaleWorkspaceLanguages 在工作区 sync 阶段自动自愈根 .skills-seed/config.yaml 与持久化工作区画像中陈旧的空/"unknown" 语言。
func healStaleWorkspaceLanguages(ctx context.Context, cont *container.Container, workspaceRoot string, hintsByID map[string][]string) (bool, error) {
	if cont == nil || cont.ConfigRepo == nil {
		return false, nil
	}
	workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
	healedProjects, changed := workspacediscovery.HealWorkspaceProjectsLanguage(workspaceRoot, workspaceConfig.Projects, cont.ConfigRepo, hintsByID)
	if !changed {
		return false, nil
	}
	workspaceConfig.Projects = healedProjects
	if err := cont.ConfigRepo.SetWorkspaceConfig(workspaceConfig); err != nil {
		return false, err
	}
	if cont.WorkspaceProfileRepo != nil {
		if storedProfile, err := cont.WorkspaceProfileRepo.Get(ctx); err == nil && storedProfile != nil {
			healedByID := make(map[string]string, len(healedProjects))
			for _, p := range healedProjects {
				healedByID[p.ID] = p.Language
			}
			profileChanged := false
			for i := range storedProfile.Projects {
				if workspacediscovery.IsUnknownLanguage(storedProfile.Projects[i].Language) {
					if lang := healedByID[storedProfile.Projects[i].ID]; !workspacediscovery.IsUnknownLanguage(lang) {
						storedProfile.Projects[i].Language = lang
						profileChanged = true
					}
				}
			}
			if profileChanged {
				if err := cont.WorkspaceProfileRepo.Save(ctx, storedProfile); err != nil {
					return false, err
				}
			}
		}
	}
	return true, nil
}

func syncOpenWorkspaceChild(ctx context.Context, projectRoot string, project config.WorkspaceProjectConfig) (*container.Container, error) {
	return syncOpenWorkspaceChildWithOptions(ctx, projectRoot, project, container.Options{})
}

func syncOpenWorkspaceChildWithOptions(ctx context.Context, projectRoot string, project config.WorkspaceProjectConfig, opts container.Options) (*container.Container, error) {
	projectRootPath, err := workspacediscovery.ResolveProjectRoot(projectRoot, project)
	if err != nil {
		return nil, err
	}
	return commandutil.OpenWorkspaceChildContainerWithOptions(ctx, projectRootPath, project, commandutil.WorkspaceChildErrorKeys{
		NotInitialized: "LearnWorkspaceChildNotInitialized",
		NotGitRepo:     "LearnWorkspaceChildNotGitRepo",
		ModeInvalid:    "LearnWorkspaceChildModeInvalid",
	}, opts)
}

func workspaceProjectScope(project config.WorkspaceProjectConfig) string {
	if strings.TrimSpace(project.ID) != "" {
		return strings.TrimSpace(project.ID)
	}
	return strings.TrimSpace(project.Path)
}

func workspacePhaseStepLabel(phaseKey, label string) string {
	phase := i18n.Get(phaseKey)
	if strings.TrimSpace(label) == "" {
		return phase
	}
	return phase + " · " + label
}

func syncWorkspaceProjectProgressLabel(result domain.LearnCurrentResult, outputMissing bool, mode config.SemanticMode) string {
	if syncflow.ShouldGenerateAfterLearn(result) {
		summary := result.Summary
		if mode == config.SemanticModeOff && summary.PatternsFound == 0 && summary.PatternsSaved == 0 && summary.PatternsRetired == 0 {
			return i18n.GetWithParams("SyncWorkspaceProjectProgressChangedLocal", map[string]interface{}{
				"Changed": summary.ChangedFiles,
				"Deleted": summary.DeletedFiles,
			})
		}
		return i18n.GetWithParams("SyncWorkspaceProjectProgressChanged", map[string]interface{}{
			"Changed":  summary.ChangedFiles,
			"Deleted":  summary.DeletedFiles,
			"Patterns": summary.PatternsFound,
			"Saved":    summary.PatternsSaved,
			"Retired":  summary.PatternsRetired,
		})
	}
	if outputMissing {
		return i18n.Get("SyncWorkspaceProjectProgressRestored")
	}
	return i18n.Get("SyncWorkspaceProjectProgressUnchanged")
}

func mergeProjectLearnSummary(total *domain.LearnCurrentSummary, project domain.LearnCurrentSummary) {
	total.PendingFiles += project.PendingFiles
	total.ChangedFiles += project.ChangedFiles
	total.DeletedFiles += project.DeletedFiles
	total.SkippedFiles += project.SkippedFiles
	total.PatternsFound += project.PatternsFound
	total.PatternsSaved += project.PatternsSaved
	total.PatternsRetired += project.PatternsRetired
	total.FilteredDeadModules += project.FilteredDeadModules
	total.FilteredDeadFiles += project.FilteredDeadFiles
	total.QualityRetries += project.QualityRetries
	total.QualityRetryRecovered += project.QualityRetryRecovered
}

func collectProjectQualityAudit(ctx context.Context, cont *container.Container, workspaceSkillOutputPath string) skilloutput.QualityAudit {
	if cont == nil || cont.ConfigRepo == nil {
		return skilloutput.QualityAudit{}
	}
	projectRoot := strings.TrimSpace(cont.ConfigRepo.GetProjectConfig().RootPath)
	if projectRoot == "" && strings.TrimSpace(cont.SeedPath) != "" {
		projectRoot = filepath.Dir(cont.SeedPath)
	}
	outPath := strings.TrimSpace(cont.ConfigRepo.GetEffectiveSkillsPath())
	if outPath != "" && !filepath.IsAbs(outPath) && projectRoot != "" {
		outPath = filepath.Join(projectRoot, filepath.FromSlash(outPath))
	}
	var allowedExternalRoots []string
	if strings.TrimSpace(workspaceSkillOutputPath) != "" {
		allowedExternalRoots = append(allowedExternalRoots, filepath.Join(workspaceSkillOutputPath, filepath.FromSlash(ruleoutput.RuleOutputDir())))
	} else if projectRoot != "" {
		if wsRulesDir := generator.DiscoverEnclosingWorkspaceRulesDir(projectRoot, cont.ConfigRepo.GetToolLocale()); wsRulesDir != "" {
			allowedExternalRoots = append(allowedExternalRoots, wsRulesDir)
		}
	}
	var patterns []domain.Pattern
	if cont.PatternReader != nil {
		if loaded, err := cont.PatternReader.GetAll(ctx); err == nil {
			patterns = loaded
		}
	}
	return skilloutput.AuditGeneratedQuality(outPath, allowedExternalRoots, patterns)
}

func syncGeneratedSkillMissing(cont *container.Container) bool {
	if cont == nil || cont.ConfigRepo == nil {
		return false
	}
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	if projectConfig.Mode == domain.ModeWorkspace {
		return syncWorkspaceGeneratedSkillMissing(cont)
	}
	var manifest *skilloutput.Manifest
	{
		hash, err := navigation.Hash(projectConfig.RootPath)
		if err != nil {
			return true
		}
		manifest, err = skilloutput.ReadManifest(skilloutput.ManifestPath(cont.SeedPath, cont.ConfigRepo.GetEffectiveSkillsTarget()))
		if err != nil || manifest == nil || manifest.NavigationHash != hash {
			return true
		}
		currentTemplatesHash := metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS))
		if manifest.TemplatesHash != "" && manifest.TemplatesHash != currentTemplatesHash {
			return true
		}
	}
	outputPath := strings.TrimSpace(cont.ConfigRepo.GetEffectiveSkillsPath())
	if manifest != nil && strings.TrimSpace(manifest.OutputPath) != "" &&
		filepath.ToSlash(filepath.Clean(manifest.OutputPath)) != filepath.ToSlash(filepath.Clean(outputPath)) {
		return true
	}
	if syncSkillOutputMissing(projectConfig.RootPath, outputPath) {
		return true
	}
	return skilloutput.ManagedSymlinksOutOfSync(projectConfig.RootPath, outputPath, cont.ConfigRepo.GetEffectiveSkillsLinks(), manifest)
}

func resolveWorkspaceRootSkillOutputPath(cont *container.Container, workspaceRoot string) string {
	if cont == nil || cont.ConfigRepo == nil || strings.TrimSpace(workspaceRoot) == "" {
		return ""
	}
	if cont.WorkspaceGeneratorSvc != nil {
		if out, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(struct{ RootOutputPath string }{}); err == nil && strings.TrimSpace(out) != "" {
			if _, canonErr := projectpath.ResolveCanonicalOutput(workspaceRoot, out); canonErr == nil {
				return out
			}
			return ""
		}
	}
	wsName := strings.TrimSpace(cont.ConfigRepo.GetProjectConfig().Name)
	if wsName == "" {
		wsName = "workspace"
	}
	wsSkillName := skillgen.ConfiguredSkillName(config.ProjectConfig{Name: wsName, Mode: domain.ModeWorkspace}, cont.ConfigRepo.GetSkillsConfig())
	resolvedOut, err := projectpath.ConfiguredSkillOutput(workspaceRoot, cont.ConfigRepo)
	if err != nil {
		return ""
	}
	candidate := filepath.Join(filepath.Dir(resolvedOut), wsSkillName)
	if _, err := projectpath.ResolveCanonicalOutput(workspaceRoot, candidate); err != nil {
		return ""
	}
	resolvedCandidate, err := projectpath.ResolveOutput(workspaceRoot, candidate)
	if err != nil {
		return ""
	}
	return resolvedCandidate
}

// preSyncWorkspaceRootRules 在子项目生成前以非破坏性受管方式同步工作区根技能 rules/ 目录：
// 规则非空时落盘最新规则原文；规则缩减或清空时仅清理 manifest 登记的过期受管规则文件，绝不删除用户自建文件。
func preSyncWorkspaceRootRules(workspaceRoot, workspaceSkillOutputPath string, workspaceRules []domain.Rule, managedFiles []string) (bool, error) {
	if strings.TrimSpace(workspaceSkillOutputPath) == "" {
		return false, nil
	}
	targetSkillDir := workspaceSkillOutputPath
	if strings.TrimSpace(workspaceRoot) != "" {
		canonicalSkillDir, err := projectpath.ResolveCanonicalOutput(workspaceRoot, workspaceSkillOutputPath)
		if err != nil {
			return false, err
		}
		targetSkillDir = canonicalSkillDir
	}
	rulesDir := filepath.Join(targetSkillDir, filepath.FromSlash(ruleoutput.RuleOutputDir()))
	effectiveManaged := managedFiles
	if len(effectiveManaged) == 0 {
		effectiveManaged = linkedWorkspaceRuleFiles(targetSkillDir, rulesDir)
	}
	changed := workspaceRootSkillRulesOutOfSync(targetSkillDir, rulesDir, workspaceRules, effectiveManaged)

	if err := ruleoutput.SyncManaged(workspaceRules, targetSkillDir, effectiveManaged); err != nil {
		return false, err
	}
	return changed, nil
}

func linkedWorkspaceRuleFiles(workspaceSkillOutputPath, rulesDir string) []string {
	rootSkillData, err := os.ReadFile(filepath.Join(workspaceSkillOutputPath, "SKILL.md"))
	if err != nil {
		return nil
	}
	absRulesDir := canonicalizeSyncDir(rulesDir)
	prefix := filepath.ToSlash(ruleoutput.RuleOutputDir()) + "/"
	seen := make(map[string]bool)
	out := make([]string, 0)
	for _, linkTarget := range skilloutput.LocalMarkdownLinkTargets(string(rootSkillData)) {
		resolved := canonicalizeSyncFilePath(filepath.Join(workspaceSkillOutputPath, filepath.FromSlash(linkTarget)))
		if filepath.Dir(resolved) != absRulesDir || !strings.EqualFold(filepath.Ext(resolved), ".md") {
			continue
		}
		rel := prefix + filepath.Base(resolved)
		if !seen[rel] {
			seen[rel] = true
			out = append(out, rel)
		}
	}
	return out
}

func workspaceRootSkillRulesOutOfSync(workspaceSkillOutputPath, rulesDir string, workspaceRules []domain.Rule, managedFiles []string) bool {
	expectedByID := make(map[string]string, len(workspaceRules))
	for _, r := range workspaceRules {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			continue
		}
		expectedByID[id] = strings.TrimSpace(r.Content) + "\n"
	}

	managedRuleIDs := make(map[string]bool)
	rulesPrefix := filepath.ToSlash(ruleoutput.RuleOutputDir()) + "/"
	for _, rel := range managedFiles {
		cleaned := filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
		if !strings.HasPrefix(cleaned, rulesPrefix) {
			continue
		}
		name := strings.TrimPrefix(cleaned, rulesPrefix)
		if name != "" && !strings.Contains(name, "/") && strings.EqualFold(filepath.Ext(name), ".md") {
			managedRuleIDs[strings.TrimSuffix(name, filepath.Ext(name))] = true
		}
	}

	entries, err := os.ReadDir(rulesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return len(expectedByID) > 0
		}
		return true
	}
	matchedExpected := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		wantContent, ok := expectedByID[id]
		if !ok {
			if len(managedRuleIDs) == 0 || managedRuleIDs[id] {
				return true
			}
			continue
		}
		matchedExpected++
		gotBytes, readErr := os.ReadFile(filepath.Join(rulesDir, entry.Name()))
		if readErr != nil || string(gotBytes) != wantContent {
			return true
		}
	}
	if matchedExpected != len(expectedByID) {
		return true
	}

	rootSkillData, skillErr := os.ReadFile(filepath.Join(workspaceSkillOutputPath, "SKILL.md"))
	if skillErr != nil {
		return false
	}
	linkedRootRules := make(map[string]bool)
	absRulesDir := canonicalizeSyncDir(rulesDir)
	for _, linkTarget := range skilloutput.LocalMarkdownLinkTargets(string(rootSkillData)) {
		resolved := canonicalizeSyncFilePath(filepath.Join(workspaceSkillOutputPath, filepath.FromSlash(linkTarget)))
		if filepath.Dir(resolved) == absRulesDir && strings.EqualFold(filepath.Ext(resolved), ".md") {
			id := strings.TrimSuffix(filepath.Base(resolved), filepath.Ext(resolved))
			linkedRootRules[id] = true
		}
	}
	if len(linkedRootRules) != len(expectedByID) {
		return true
	}
	for id := range expectedByID {
		if !linkedRootRules[id] {
			return true
		}
	}
	return false
}

// childSkillWorkspaceRuleBacklinksOutOfSync 对子项目已生成文档中的工作区规则回链执行双向集合相等校验：
// 无论缺少新增适用回链，还是残留已缩减作用域或已从 Git 删除的旧回链，均返回 true 触发重生成。
func childSkillWorkspaceRuleBacklinksOutOfSync(childCont *container.Container, workspaceSkillOutputPath, childProjectPath string, applicableRules []domain.Rule) bool {
	if childCont == nil || childCont.ConfigRepo == nil || strings.TrimSpace(workspaceSkillOutputPath) == "" {
		return false
	}
	childRoot := strings.TrimSpace(childCont.ConfigRepo.GetProjectConfig().RootPath)
	if childRoot == "" && strings.TrimSpace(childCont.SeedPath) != "" {
		childRoot = filepath.Dir(childCont.SeedPath)
	}
	outPath := strings.TrimSpace(childCont.ConfigRepo.GetEffectiveSkillsPath())
	if outPath == "" {
		return false
	}
	if !filepath.IsAbs(outPath) {
		outPath = filepath.Join(childRoot, filepath.FromSlash(outPath))
	}
	content, err := os.ReadFile(filepath.Join(outPath, "SKILL.md"))
	if err != nil {
		return true
	}
	refs, err := ruleoutput.WorkspaceBacklinkReferences(applicableRules, outPath, workspaceSkillOutputPath, childProjectPath)
	if err != nil {
		return true
	}

	expectedPaths := make(map[string]bool, len(refs))
	for _, ref := range refs {
		expectedPaths[filepath.ToSlash(filepath.Clean(ref.Path))] = true
	}

	absWsRulesDir := canonicalizeSyncDir(filepath.Join(workspaceSkillOutputPath, filepath.FromSlash(ruleoutput.RuleOutputDir())))
	actualPaths := make(map[string]bool)
	for _, linkTarget := range skilloutput.LocalMarkdownLinkTargets(string(content)) {
		resolved := canonicalizeSyncFilePath(filepath.Join(outPath, filepath.FromSlash(linkTarget)))
		if filepath.Dir(resolved) == absWsRulesDir && strings.EqualFold(filepath.Ext(resolved), ".md") {
			actualPaths[filepath.ToSlash(filepath.Clean(linkTarget))] = true
		}
	}

	if len(actualPaths) != len(expectedPaths) {
		return true
	}
	for want := range expectedPaths {
		if !actualPaths[want] {
			return true
		}
	}
	return false
}

func canonicalizeSyncDir(dir string) string {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		abs = filepath.Clean(dir)
	}
	if eval, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		return filepath.Clean(eval)
	}
	if evalParent, evalErr := filepath.EvalSymlinks(filepath.Dir(abs)); evalErr == nil {
		return filepath.Join(filepath.Clean(evalParent), filepath.Base(abs))
	}
	return abs
}

func canonicalizeSyncFilePath(filePath string) string {
	abs, err := filepath.Abs(filepath.Clean(filePath))
	if err != nil {
		abs = filepath.Clean(filePath)
	}
	return filepath.Join(canonicalizeSyncDir(filepath.Dir(abs)), filepath.Base(abs))
}

func syncWorkspaceGeneratedSkillMissing(cont *container.Container) bool {
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	if syncWorkspaceRootOutOfSync(cont, projectConfig.RootPath, cont.ConfigRepo.GetEffectiveSkillsPath()) {
		return true
	}
	for _, project := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
		target, err := workspacediscovery.ResolveChildSkillTarget(projectConfig.RootPath, project, cont.ConfigRepo)
		if err != nil {
			continue
		}
		if syncSkillFileMissing(target.OutputPath) {
			return true
		}
	}
	return false
}

func syncWorkspaceRootOutOfSync(cont *container.Container, workspaceRoot, outputPath string) bool {
	if cont == nil || cont.ConfigRepo == nil {
		return false
	}
	effectiveOutputPath := strings.TrimSpace(outputPath)
	if cont.WorkspaceGeneratorSvc != nil {
		if resolved, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(ws.WorkspaceGenerateOptions{}); err == nil && strings.TrimSpace(resolved) != "" {
			effectiveOutputPath = resolved
		}
	}
	if syncSkillOutputMissing(workspaceRoot, effectiveOutputPath) {
		return true
	}
	resolvedOutput := effectiveOutputPath
	if !filepath.IsAbs(resolvedOutput) {
		resolvedOutput = filepath.Join(workspaceRoot, filepath.FromSlash(resolvedOutput))
	}
	manifest, _ := skilloutput.ReadManifest(skilloutput.ManifestPath(cont.SeedPath, cont.ConfigRepo.GetEffectiveSkillsTarget()))
	currentTemplatesHash := metadata.HashOrUnavailable(metadata.SkillsTemplatesHash(embedfs.FS))
	if manifest != nil && manifest.TemplatesHash != "" && manifest.TemplatesHash != currentTemplatesHash {
		return true
	}
	if manifest != nil && strings.TrimSpace(manifest.OutputPath) != "" {
		if rel, err := filepath.Rel(workspaceRoot, resolvedOutput); err == nil {
			expectedRel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
			actualRel := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(filepath.FromSlash(strings.TrimSpace(manifest.OutputPath)))), "./")
			if expectedRel != "" && actualRel != expectedRel {
				return true
			}
		}
	}
	if skilloutput.ManagedSymlinksOutOfSync(workspaceRoot, resolvedOutput, cont.ConfigRepo.GetEffectiveSkillsLinks(), manifest) {
		return true
	}
	wsConfig := cont.ConfigRepo.GetWorkspaceConfig()
	childSpecs := make([]skilloutput.ChildSymlinkSpec, 0, len(wsConfig.Projects))
	for _, project := range wsConfig.Projects {
		target, err := workspacediscovery.ResolveChildSkillTarget(workspaceRoot, project, cont.ConfigRepo)
		if err != nil {
			// 解析子仓技能目标失败时触发根生成，确保配置错误显式暴露而非静默跳过。
			return true
		}
		childSpecs = append(childSpecs, skilloutput.ChildSymlinkSpec{
			SkillName:  target.SkillName,
			TargetPath: target.OutputPath,
		})
	}
	if skilloutput.ManagedChildSymlinksOutOfSync(workspaceRoot, resolvedOutput, cont.ConfigRepo.GetEffectiveSkillsLinks(), wsConfig.ExposeChildSkills, childSpecs, manifest) {
		return true
	}
	if manifest != nil {
		overviewPath := filepath.Join(resolvedOutput, "references", "workspace-overview.md")
		if info, statErr := os.Stat(overviewPath); statErr != nil || info.IsDir() {
			return true
		}
	}
	return ws.WorkspaceOverviewChildReferencesDrifted(workspaceRoot, resolvedOutput, wsConfig.Projects, cont.ConfigRepo)
}

func syncSkillOutputMissing(projectRoot, outputPath string) bool {
	outputPath = strings.TrimSpace(outputPath)
	if outputPath == "" {
		return false
	}
	if !filepath.IsAbs(outputPath) {
		outputPath = filepath.Join(projectRoot, filepath.FromSlash(outputPath))
	}
	return syncSkillFileMissing(outputPath)
}

func syncSkillFileMissing(outputPath string) bool {
	_, err := os.Stat(filepath.Join(outputPath, "SKILL.md"))
	return errors.Is(err, os.ErrNotExist)
}
