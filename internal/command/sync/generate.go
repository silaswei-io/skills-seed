package sync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
)

type generateOptions struct {
	ctx                      context.Context
	quiet                    bool
	progress                 generator.GenerateProgressHooks
	navIndex                 *codegraph.Index
	navHash                  string
	fileChanges              *fileanalysis.FileChanges
	projectedRules           []domain.Rule
	workspaceRules           []domain.Rule
	workspaceSkillOutputPath string
	workspaceProjectPath     string
}

// RunGenerate 生成当前项目或工作区的 skills。
func RunGenerate(cont *container.Container) error {
	return runGenerate(cont, generateOptions{})
}

// RunGenerateWithContext 使用调用方上下文生成 skills（可复用学习阶段预计算扫描结果）。
func RunGenerateWithContext(ctx context.Context, cont *container.Container) error {
	return runGenerate(cont, generateOptions{ctx: ctx})
}

// RunGenerateChild 使用显式生成选项（含可复用的导航索引与文件变更）静默生成工作区子项目 skills。
func RunGenerateChild(cont *container.Container, opts GenerateChildOptions) error {
	loggingConfig := cont.ConfigRepo.GetLoggingConfig()
	generateChild := func(context.Context, string) error {
		return runGenerate(cont, generateOptions{
			quiet: true,
			progress: generator.GenerateProgressHooks{
				OnStepStart:    opts.OnStepStart,
				OnStepUpdate:   opts.OnStepUpdate,
				OnStepComplete: opts.OnStepComplete,
			},
			navIndex:                 opts.NavigationIndex,
			navHash:                  opts.NavigationHash,
			fileChanges:              opts.FileChanges,
			projectedRules:           opts.ProjectedRules,
			workspaceRules:           opts.WorkspaceRules,
			workspaceSkillOutputPath: opts.WorkspaceSkillOutputPath,
			workspaceProjectPath:     opts.WorkspaceProjectPath,
		})
	}
	if !loggingConfig.Enabled {
		return generateChild(context.Background(), "")
	}
	logDir := filepath.Join(cont.SeedPath, loggingConfig.LogsPath)
	return logger.WithScopedLog(context.Background(), logDir, "sync", logger.ParseLevel(loggingConfig.Level), loggingConfig.MaxLogFiles, generateChild)
}

// RunGenerateWorkspaceRoot 只生成工作区根 skill。
func RunGenerateWorkspaceRoot(cont *container.Container) error {
	if cont == nil {
		return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	ctx := runtimecontext.WithSeedPath(context.Background(), cont.SeedPath)
	if err := commandutil.LockConfiguredMode(ctx, cont); err != nil {
		return err
	}
	if err := cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkillsWithOptions(ctx, ws.WorkspaceGenerateOptions{}); err != nil {
		return err
	}
	return commandutil.MarkSkillsGenerated(ctx, cont)
}

func runGenerate(cont *container.Container, opts generateOptions) error {
	if cont == nil {
		return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	baseCtx := opts.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx := runtimecontext.WithSeedPath(baseCtx, cont.SeedPath)

	if !opts.quiet {
		logger.Info(i18n.Get("GenerateStarting"))
	}
	if err := commandutil.LockConfiguredMode(ctx, cont); err != nil {
		return err
	}

	isWorkspaceMode := cont.ConfigRepo.GetProjectConfig().Mode == domain.ModeWorkspace
	count, err := cont.PatternRepo.Count(ctx)
	if err != nil {
		logger.Error(i18n.GetWithParams("GenerateCountFailed", map[string]interface{}{"Error": err.Error()}))
		return err
	}
	if !opts.quiet {
		logger.Debug(i18n.GetWithParams("GenerateFoundPatterns", map[string]interface{}{"Count": count}) + "\n")
	}

	effectiveOutputPath := outputPathForCurrentTarget(cont)
	if isWorkspaceMode {
		rootOutputPath, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(ws.WorkspaceGenerateOptions{})
		if err != nil {
			return err
		}
		if err := cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkillsWithOptions(ctx, ws.WorkspaceGenerateOptions{}); err != nil {
			logger.Error(i18n.GetWithParams("GenerateFailed", map[string]interface{}{"Error": err.Error()}))
			return err
		}
		effectiveOutputPath = rootOutputPath
	} else {
		var tracker *progress.Tracker
		if !opts.quiet {
			tracker = progress.New(generator.GenerateProjectStepTotal)
		}
		lastStage := i18n.Get("ProgressGenerateWriteSkills")
		if err := cont.GeneratorSvc.GenerateSkillsWithOptions(ctx, effectiveOutputPath, generator.GenerateOptions{
			Progress:                 generateProjectProgressHooks(tracker, opts, &lastStage),
			NavigationIndex:          opts.navIndex,
			NavigationHash:           opts.navHash,
			FileChanges:              opts.fileChanges,
			ProjectedRules:           opts.projectedRules,
			WorkspaceRules:           opts.workspaceRules,
			WorkspaceSkillOutputPath: opts.workspaceSkillOutputPath,
			WorkspaceProjectPath:     opts.workspaceProjectPath,
		}); err != nil {
			if tracker != nil {
				tracker.FailStep(lastStage)
			}
			logger.Error(i18n.GetWithParams("GenerateFailed", map[string]interface{}{"Error": err.Error()}))
			return err
		}
	}

	if !opts.quiet {
		logger.Info(i18n.Get("GenerateSuccessMsg"))
		logger.Info(i18n.GetWithParams("GenerateOutputPath", map[string]interface{}{"Path": effectiveOutputPath}))
	}
	return commandutil.MarkSkillsGenerated(ctx, cont)
}

func generateProjectProgressHooks(tracker *progress.Tracker, opts generateOptions, lastStage *string) generator.GenerateProgressHooks {
	if opts.quiet || tracker == nil {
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

func outputPathForCurrentTarget(cont *container.Container) string {
	if cont == nil || cont.ConfigRepo == nil {
		return ""
	}
	return cont.ConfigRepo.GetEffectiveSkillsPath()
}

func resolveProjectRoot(cont *container.Container) (string, error) {
	if cont != nil && cont.ConfigRepo != nil {
		if root := cont.ConfigRepo.GetProjectConfig().RootPath; root != "" {
			return root, nil
		}
	}
	if cont != nil && cont.SeedPath != "" {
		return filepath.Dir(cont.SeedPath), nil
	}
	return os.Getwd()
}
