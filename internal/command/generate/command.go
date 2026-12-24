package generate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/changelog"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/runjournal"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

var sleepAfterGenerateChildStep = time.Sleep

type generateOptions struct {
	ctx           context.Context
	outputPath    string
	outputChanged bool
	quiet         bool
	progress      generator.GenerateProgressHooks
	navIndex      *codegraph.Index
	navHash       string
	fileChanges   *fileanalysis.FileChanges
}

// Cmd 返回 generate 命令
func Cmd(cont *container.Container) *cobra.Command {
	generateCmd := &cobra.Command{
		Use:     "generate",
		Short:   i18n.Get("GenerateShort"),
		Long:    i18n.Get("GenerateLongDesc"),
		Example: i18n.Get("GenerateExample"),
	}
	generateCmd.AddCommand(skillsCmd(cont))
	return generateCmd
}

func skillsCmd(cont *container.Container) *cobra.Command {
	opts := generateOptions{}
	cmd := &cobra.Command{
		Use:     "skills",
		Short:   i18n.Get("GenerateSkillsShort"),
		Long:    i18n.Get("GenerateSkillsLongDesc"),
		Example: i18n.Get("GenerateSkillsExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			// 检查 container 是否初始化
			if cont == nil {
				logger.Error(i18n.Get("GenerateNotInitialized"))
				logger.Debug(i18n.Get("GenerateRunInitFirst"))
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			opts.outputChanged = cmd.Flags().Changed("output")
			if err := runGenerate(cont, opts); err != nil {
				return err
			}
			change := changelog.Start(cont.SeedPath, "generate skills")
			change.Detail(i18n.Get("ChangeLogGenerateCompletedAll"))
			return change.Save(i18n.Get("ChangeLogSummaryGenerateSkills"))
		},
	}

	// 添加 flags
	defaultOutputPath := ""
	if cont != nil {
		defaultOutputPath = outputPathForCurrentTarget(cont)
	}
	opts.outputPath = defaultOutputPath
	cmd.Flags().StringVarP(&opts.outputPath, "output", "o", defaultOutputPath, i18n.Get("GenerateFlagOutput"))
	return cmd
}

// RunGenerate 导出：生成 skills（供 sync 调用）
func RunGenerate(cont *container.Container) error {
	return runGenerate(cont, generateOptions{})
}

// RunGenerateWithContext 使用调用方上下文生成 skills（可复用学习阶段预计算扫描结果）。
func RunGenerateWithContext(ctx context.Context, cont *container.Container) error {
	return runGenerate(cont, generateOptions{ctx: ctx})
}

// RunGenerateQuiet 生成 skills，但不直接输出项目级进度和提示。
func RunGenerateQuiet(cont *container.Container) error {
	return runGenerate(cont, generateOptions{quiet: true})
}

// RunGenerateQuietWithProgress 生成 skills，并把实际生成子阶段回传给上层流程。
func RunGenerateQuietWithProgress(cont *container.Container, hooks generator.GenerateProgressHooks) error {
	return runGenerate(cont, generateOptions{quiet: true, progress: hooks})
}

// RunGenerateQuietWithOptions 使用显式生成选项（含可复用的导航索引与文件变更）静默生成 skills。
func RunGenerateQuietWithOptions(cont *container.Container, opts generator.GenerateOptions) error {
	return runGenerate(cont, generateOptions{
		quiet:       true,
		progress:    opts.Progress,
		navIndex:    opts.NavigationIndex,
		navHash:     opts.NavigationHash,
		fileChanges: opts.FileChanges,
	})
}

// RunGenerateWorkspaceRoot 只生成工作区根 skill。
func RunGenerateWorkspaceRoot(cont *container.Container) error {
	if cont == nil {
		return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	startedAt := time.Now()
	ctx := runtimecontext.WithSeedPath(context.Background(), cont.SeedPath)
	if err := commandutil.LockConfiguredMode(ctx, cont); err != nil {
		return err
	}
	if err := cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkillsWithOptions(ctx, ws.WorkspaceGenerateOptions{}); err != nil {
		return err
	}
	if err := commandutil.MarkSkillsGenerated(ctx, cont); err != nil {
		return err
	}
	if err := recordGenerateJournal(cont, outputPathForCurrentTarget(cont), startedAt, runjournal.ScopeProject); err != nil {
		logger.Warn(i18n.GetWithParams("GenerateJournalWriteFailed", map[string]interface{}{"Error": err.Error()}))
	}
	return nil
}

func runGenerate(cont *container.Container, opts generateOptions) error {
	baseCtx := opts.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx := runtimecontext.WithSeedPath(baseCtx, cont.SeedPath)
	startedAt := time.Now()

	if !opts.quiet {
		logger.Info(i18n.Get("GenerateStarting"))
	}
	if err := commandutil.LockConfiguredMode(ctx, cont); err != nil {
		return err
	}

	// 模式数量只用于提前判断是否有可生成资源，不属于生成流水线阶段。
	var count int
	isWorkspaceMode := cont.ConfigRepo.GetProjectConfig().Mode == domain.ModeWorkspace
	var tracker *progress.Tracker
	if !isWorkspaceMode {
		tracker = progress.New(generator.GenerateProjectStepTotal)
		var countErr error
		count, countErr = cont.PatternRepo.Count(ctx)
		if countErr != nil {
			logger.Error(i18n.GetWithParams("GenerateCountFailed", map[string]interface{}{"Error": countErr.Error()}))
			return countErr
		}
	} else {
		var countErr error
		count, countErr = cont.PatternRepo.Count(ctx)
		if countErr != nil {
			logger.Error(i18n.GetWithParams("GenerateCountFailed", map[string]interface{}{"Error": countErr.Error()}))
			return countErr
		}
	}

	if !opts.quiet {
		logger.Debug(i18n.GetWithParams("GenerateFoundPatterns", map[string]interface{}{"Count": count}) + "\n")
	}

	effectiveOutputPath := opts.outputPath
	if !opts.outputChanged {
		effectiveOutputPath = outputPathForCurrentTarget(cont)
	}

	// 生成 Skills
	generatedOutputPath := effectiveOutputPath
	if isWorkspaceMode {
		rootOutputPath, err := runGenerateWorkspace(ctx, cont, opts)
		if err != nil {
			return err
		}
		generatedOutputPath = rootOutputPath
	} else {
		lastStage := i18n.Get("ProgressGenerateWriteSkills")
		if err := cont.GeneratorSvc.GenerateSkillsWithOptions(ctx, effectiveOutputPath, generator.GenerateOptions{
			Progress:        generateProjectProgressHooks(tracker, opts, &lastStage),
			NavigationIndex: opts.navIndex,
			NavigationHash:  opts.navHash,
			FileChanges:     opts.fileChanges,
		}); err != nil {
			if !opts.quiet {
				tracker.FailStep(lastStage)
			}
			logger.Error(i18n.GetWithParams("GenerateFailed", map[string]interface{}{"Error": err.Error()}))
			return err
		}
	}

	if !opts.quiet {
		logger.Info(i18n.Get("GenerateSuccessMsg"))
		logger.Info(i18n.GetWithParams("GenerateOutputPath", map[string]interface{}{"Path": generatedOutputPath}))
	}
	if err := commandutil.MarkSkillsGenerated(ctx, cont); err != nil {
		return err
	}
	if err := recordGenerateJournal(cont, generatedOutputPath, startedAt, runjournal.ScopeProject); err != nil {
		logger.Warn(i18n.GetWithParams("GenerateJournalWriteFailed", map[string]interface{}{"Error": err.Error()}))
	}

	return nil
}

func generateProjectProgressHooks(tracker *progress.Tracker, opts generateOptions, lastStage *string) generator.GenerateProgressHooks {
	if opts.quiet {
		return opts.progress
	}
	return generator.GenerateProgressHooks{
		OnStepStart: func(label string) {
			*lastStage = label
			tracker.StartStep(label)
		},
		OnStepUpdate: func(label string) {
			*lastStage = label
			tracker.UpdateStep(label)
		},
		OnStepComplete: tracker.CompleteStep,
	}
}

func runGenerateWorkspace(ctx context.Context, cont *container.Container, opts generateOptions) (string, error) {
	workspaceOpts := workspaceGenerateOptions(opts)
	rootOutputPath, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(workspaceOpts)
	if err != nil {
		return "", err
	}
	projects := cont.ConfigRepo.GetWorkspaceConfig().Projects
	childProgress := progress.NewMulti(commandutil.WorkspaceProjectProgressNames(projects))
	defer childProgress.Stop()
	childProgress.SetLabel(i18n.Get("ProgressGenerateWorkspaceProjects"))
	childProgress.SetTaskTotal(ws.GenerateProjectStepTotal)
	if err := generateWorkspaceChildSkillsWithOptions(ctx, cont, opts, childProgress); err != nil {
		logger.Error(i18n.GetWithParams("GenerateFailed", map[string]interface{}{"Error": err.Error()}))
		return "", err
	}
	rootTracker := progress.New(1)
	rootLabel := i18n.Get("ProgressGenerateWriteRootSkills")
	retryProgress := agent.NewRetryProgressBinder(rootTracker.UpdateStep)
	rootCtx := retryProgress.WithContext(ctx)
	if err := rootTracker.RunStep(rootLabel, func() error {
		retryProgress.StartStep(rootLabel)
		callErr := cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkillsWithOptions(rootCtx, workspaceOpts)
		retryProgress.FinishStep(rootLabel, callErr == nil)
		return callErr
	}); err != nil {
		logger.Error(i18n.GetWithParams("GenerateFailed", map[string]interface{}{"Error": err.Error()}))
		return "", err
	}
	return rootOutputPath, nil
}

func workspaceGenerateOptions(opts generateOptions) ws.WorkspaceGenerateOptions {
	workspaceOpts := ws.WorkspaceGenerateOptions{}
	if opts.outputChanged {
		workspaceOpts.RootOutputPath = opts.outputPath
	}
	return workspaceOpts
}

func generateWorkspaceChildSkillsWithOptions(ctx context.Context, cont *container.Container, opts generateOptions, trackers ...*progress.MultiTracker) error {
	workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	if len(workspaceConfig.Projects) == 0 {
		return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	projects := workspaceConfig.Projects
	var workspaceRules []domain.Rule
	if cont.RuleRepo != nil {
		var err error
		workspaceRules, err = cont.RuleRepo.List()
		if err != nil {
			return err
		}
	}

	projectRoot := projectConfig.RootPath
	if projectRoot == "" {
		var err error
		projectRoot, err = os.Getwd()
		if err != nil {
			return err
		}
	}

	// generate 仅包含本地静态扫描与模板渲染，按 CPU 核数并发，不与 agent.parallelism 耦合。
	parallelism := workspacediscovery.EffectiveLocalParallelism(domain.ModeWorkspace, len(workspaceConfig.Projects))
	var multiTracker *progress.MultiTracker
	if len(trackers) > 0 {
		multiTracker = trackers[0]
	}
	return workspacediscovery.RunProjectTasks(ctx, projects, parallelism, func(ctx context.Context, project config.WorkspaceProjectConfig) error {
		projectRootPath, err := workspacediscovery.ResolveProjectRoot(projectRoot, project)
		if err != nil {
			return err
		}
		progressName := commandutil.WorkspaceProjectProgressName(project)
		stepStartedAt := time.Now()
		startStep := func(label string) {
			if multiTracker != nil {
				stepStartedAt = time.Now()
				multiTracker.Start(progressName, label)
			}
		}
		updateStep := func(label string) {
			if multiTracker != nil {
				multiTracker.Update(progressName, label)
			}
		}
		completeStep := func(label string) {
			if multiTracker != nil {
				multiTracker.CompleteStep(progressName, label)
				pauseAfterFastGenerateChildStep(stepStartedAt)
			}
		}
		failProgress := true
		defer func() {
			if failProgress && multiTracker != nil {
				multiTracker.Fail(progressName, i18n.Get("GenerateWorkspaceProjectProgressFailed"))
			}
		}()
		startStep(i18n.Get("ProgressGenerateResolveOutput"))
		logger.Info(i18n.GetWithParams("GenerateWorkspaceChildGenerating", map[string]interface{}{"ProjectName": project.ID}))
		childCont, err := commandutil.OpenWorkspaceChildContainer(ctx, projectRootPath, project, commandutil.WorkspaceChildErrorKeys{
			NotInitialized: "GenerateWorkspaceChildNotInitialized",
			NotGitRepo:     "GenerateWorkspaceChildNotGitRepo",
			ModeInvalid:    "GenerateWorkspaceChildModeInvalid",
		})
		if err != nil {
			return err
		}
		defer childCont.Close()

		if err := commandutil.LockConfiguredMode(ctx, childCont); err != nil {
			return err
		}
		childCtx := runtimecontext.WithoutUserContext(ctx)
		childCtx = runtimecontext.WithSeedPath(childCtx, childCont.SeedPath)
		childOutputPath := outputPathForCurrentTarget(childCont)
		childStartedAt := time.Now()
		loggingConfig := childCont.ConfigRepo.GetLoggingConfig()
		generateChild := func(scopedCtx context.Context, _ string) error {
			return childCont.GeneratorSvc.GenerateSkillsWithOptions(scopedCtx, childOutputPath, generator.GenerateOptions{
				Progress: generator.GenerateProgressHooks{
					OnStepStart:    startStep,
					OnStepUpdate:   updateStep,
					OnStepComplete: completeStep,
				},
				ProjectedRules: ruleoutput.ApplicableToProject(workspaceRules, project.ID, project.Path),
			})
		}
		var generateErr error
		if loggingConfig.Enabled {
			childLogDir := filepath.Join(childCont.SeedPath, loggingConfig.LogsPath)
			generateErr = logger.WithScopedLog(childCtx, childLogDir, "generate", logger.ParseLevel(loggingConfig.Level), loggingConfig.MaxLogFiles, generateChild)
		} else {
			generateErr = generateChild(childCtx, "")
		}
		if generateErr != nil {
			return generateErr
		}
		if err := recordGenerateJournal(childCont, childOutputPath, childStartedAt, runjournal.ScopeChild); err != nil {
			logger.Warn(i18n.GetWithParams("GenerateJournalWriteFailed", map[string]interface{}{"Error": err.Error()}))
		}
		logger.Info(i18n.GetWithParams("GenerateWorkspaceChildGenerated", map[string]interface{}{"ProjectName": project.ID}))
		if multiTracker != nil {
			multiTracker.Complete(progressName, i18n.Get("GenerateWorkspaceProjectProgressComplete"))
		}
		failProgress = false
		return nil
	})
}

func outputPathForCurrentTarget(cont *container.Container) string {
	if cont == nil || cont.ConfigRepo == nil {
		return ""
	}
	return cont.ConfigRepo.GetEffectiveSkillsPath()
}

func pauseAfterFastGenerateChildStep(startedAt time.Time) {
	progress.PauseAfterFastStep(startedAt, sleepAfterGenerateChildStep)
}

func recordGenerateJournal(cont *container.Container, outputPath string, startedAt time.Time, scopeKind runjournal.ScopeKind) error {
	if cont == nil || cont.ConfigRepo == nil {
		return nil
	}
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	scope := runjournal.Scope{
		Kind:        runjournal.ScopeProject,
		Name:        projectConfig.Name,
		ProjectPath: projectConfig.RootPath,
	}
	if scopeKind != "" {
		scope.Kind = scopeKind
	} else if projectConfig.Mode == domain.ModeWorkspace {
		scope.Kind = runjournal.ScopeChild
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = outputPathForCurrentTarget(cont)
	}
	return runjournal.Append(cont.SeedPath, runjournal.Entry{
		Command:    "generate skills",
		Scope:      scope,
		Summary:    i18n.Get("ChangeLogSummaryGenerateSkills"),
		Details:    []string{i18n.GetWithParams("GenerateJournalOutputPath", map[string]interface{}{"Path": outputPath})},
		LogPath:    currentGenerateLogPath(),
		StartedAt:  startedAt,
		FinishedAt: time.Now(),
	})
}

func currentGenerateLogPath() string {
	if path := logger.CurrentScopedLogPath(); path != "" {
		return path
	}
	return logger.CurrentLogPath()
}
