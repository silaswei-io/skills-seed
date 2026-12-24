package learncurrent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/runjournal"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

func logLearnWorkspaceProjectSummary(projectName string, result *learnCurrentProjectResult) {
	if result == nil {
		return
	}
	if result.projectName != "" {
		projectName = result.projectName
	}
	if result.skipped {
		logger.Info(i18n.GetWithParams("LearnWorkspaceProjectNoFileChanges", map[string]interface{}{
			"ProjectName": projectName,
			"Duration":    result.duration.Truncate(time.Second).String(),
		}))
		return
	}
	logger.Info(i18n.GetWithParams("LearnWorkspaceProjectSummary", map[string]interface{}{
		"ProjectName": projectName,
		"Changed":     result.changedCount,
		"Deleted":     result.deletedCount,
		"Skipped":     result.skippedCount,
		"Patterns":    result.patternsCount,
		"Saved":       result.savedCount,
		"Retired":     result.retiredCount,
		"Duration":    result.duration.Truncate(time.Second).String(),
	}))
}

type learnWorkspaceCurrentRun struct {
	cont *container.Container
	opts learnCurrentOptions
	ctx  context.Context

	startedAt        time.Time
	workspaceConfig  config.WorkspaceConfig
	projectRoot      string
	workspaceName    string
	parallelism      int
	agentParallelism int
	showDetails      bool
	tracker          *progress.MultiTracker

	consoleMu       sync.Mutex
	resultMu        sync.Mutex
	changedProjects []string
	pendingFiles    int
}

type workspaceProjectProgress struct {
	tracker   *progress.MultiTracker
	name      string
	startedAt time.Time
}

func runLearnWorkspaceCurrent(ctx context.Context, cont *container.Container, opts learnCurrentOptions) (domain.LearnCurrentResult, error) {
	run := &learnWorkspaceCurrentRun{
		cont:      cont,
		opts:      opts,
		ctx:       runtimecontext.WithUserContext(runtimecontext.WithSeedPath(ctx, cont.SeedPath), opts.userContext),
		startedAt: time.Now(),
	}
	return run.execute()
}

// RunWorkspaceRelationships 保存工作区关系产物，用于工作区 sync 在子项目闭环完成后收尾。
func RunWorkspaceRelationships(cont *container.Container, userContext string) (bool, error) {
	if cont == nil {
		return false, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	run := &learnWorkspaceCurrentRun{
		cont: cont,
		opts: learnCurrentOptions{userContext: userContext},
		ctx:  runtimecontext.WithUserContext(runtimecontext.WithSeedPath(context.Background(), cont.SeedPath), userContext),
	}
	if err := run.prepareWorkspaceContext(); err != nil {
		return false, err
	}
	relationshipsChanged, err := saveWorkspaceRelationshipArtifacts(run.ctx, run.cont, run.workspaceName, run.projectRoot, run.workspaceConfig)
	if err != nil {
		return false, err
	}
	if err := markWorkspaceLearning(run.ctx, run.cont); err != nil {
		return false, err
	}
	return relationshipsChanged, nil
}

func (r *learnWorkspaceCurrentRun) execute() (domain.LearnCurrentResult, error) {
	if err := r.prepare(); err != nil {
		return domain.LearnCurrentResult{}, err
	}
	if r.tracker != nil {
		defer r.tracker.Stop()
	}
	r.logStart()
	r.ctx = agent.WithCallBudget(r.ctx, r.agentParallelism)
	if err := workspacediscovery.RunProjectTasks(r.ctx, r.workspaceConfig.Projects, r.parallelism, r.runProject); err != nil {
		return domain.LearnCurrentResult{}, err
	}

	relationshipsChanged, err := saveWorkspaceRelationshipArtifacts(r.ctx, r.cont, r.workspaceName, r.projectRoot, r.workspaceConfig)
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}
	if err := markWorkspaceLearning(r.ctx, r.cont); err != nil {
		return domain.LearnCurrentResult{}, err
	}

	logger.Info(i18n.Get("LearnWorkspaceComplete"))
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "command.learn_workspace_current",
		"duration", time.Since(r.startedAt),
		"projects_count", len(r.workspaceConfig.Projects),
	)
	result := domain.LearnCurrentResult{Summary: domain.LearnCurrentSummary{
		PendingFiles:     r.pendingFiles,
		Projects:         len(r.workspaceConfig.Projects),
		ChangedProjects:  len(r.changedProjects),
		WorkspaceChanged: relationshipsChanged,
		NoFileChanges:    !relationshipsChanged && len(r.changedProjects) == 0,
	}}
	if err := recordWorkspaceLearnJournal(r.cont, result, r.startedAt); err != nil {
		logger.Warn(i18n.GetWithParams("LearnJournalWriteFailed", map[string]interface{}{"Error": err.Error()}))
	}
	return result, nil
}

func (r *learnWorkspaceCurrentRun) prepare() error {
	if err := r.prepareWorkspaceContext(); err != nil {
		return err
	}
	r.parallelism = workspacediscovery.EffectiveLocalParallelism(domain.ModeWorkspace, len(r.workspaceConfig.Projects))
	r.agentParallelism = agent.EffectiveParallelism(r.cont.ConfigRepo.GetAgentConfig().Parallelism)
	r.showDetails = r.parallelism == 1
	if !r.showDetails {
		r.tracker = progress.NewMulti(commandutil.WorkspaceProjectProgressNames(r.workspaceConfig.Projects))
		r.tracker.SetLabel(i18n.Get("ProgressLearnWorkspaceProjects"))
		r.tracker.SetTaskTotal(learnCurrentProjectStepTotal)
	}
	return nil
}

func (r *learnWorkspaceCurrentRun) prepareWorkspaceContext() error {
	r.workspaceConfig = r.cont.ConfigRepo.GetWorkspaceConfig()
	if len(r.workspaceConfig.Projects) == 0 {
		return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	projectConfig := r.cont.ConfigRepo.GetProjectConfig()
	r.projectRoot = projectConfig.RootPath
	if r.projectRoot == "" {
		var err error
		r.projectRoot, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	r.workspaceName = projectConfig.Name
	if r.workspaceName == "" {
		r.workspaceName = filepath.Base(r.projectRoot)
	}
	if err := commandutil.LockConfiguredMode(r.ctx, r.cont); err != nil {
		return err
	}
	return nil
}

func (r *learnWorkspaceCurrentRun) logStart() {
	logger.Info(i18n.GetWithParams("LearnWorkspaceStart", map[string]interface{}{
		"Projects":    len(r.workspaceConfig.Projects),
		"Parallelism": r.parallelism,
	}), "projects", len(r.workspaceConfig.Projects), "parallelism", r.parallelism)
}

func (r *learnWorkspaceCurrentRun) runProject(ctx context.Context, project config.WorkspaceProjectConfig) error {
	projectRoot, err := workspacediscovery.ResolveProjectRoot(r.projectRoot, project)
	if err != nil {
		return err
	}
	childCont, err := commandutil.OpenWorkspaceChildContainer(ctx, projectRoot, project, commandutil.WorkspaceChildErrorKeys{
		NotInitialized: "LearnWorkspaceChildNotInitialized",
		NotGitRepo:     "LearnWorkspaceChildNotGitRepo",
		ModeInvalid:    "LearnWorkspaceChildModeInvalid",
	})
	if err != nil {
		return err
	}
	defer childCont.Close()
	r.logProjectStarted(project)

	scope := project.ID
	if scope == "" {
		scope = project.Path
	}
	projectProgress := &workspaceProjectProgress{
		tracker: r.tracker,
		name:    commandutil.WorkspaceProjectProgressName(project),
	}
	result, logPath, err := r.runChild(ctx, childCont, scope, projectProgress)
	if err != nil {
		projectProgress.fail()
		return err
	}
	projectProgress.finish(result)
	r.recordProjectResult(project, scope, logPath, result)
	return nil
}

func (r *learnWorkspaceCurrentRun) runChild(ctx context.Context, childCont *container.Container, scope string, projectProgress *workspaceProjectProgress) (*learnCurrentProjectResult, string, error) {
	loggingConfig := childCont.ConfigRepo.GetLoggingConfig()
	var result *learnCurrentProjectResult
	var logPath string
	runChild := func(scopedCtx context.Context, scopedLogPath string) error {
		logPath = scopedLogPath
		var err error
		result, err = runLearnCurrentProjectWithOptions(scopedCtx, childCont, learnCurrentProjectOptions{
			semantic:           r.opts.semantic,
			localOnly:          r.opts.localOnly,
			semanticMode:       r.opts.semanticMode,
			showProgress:       r.showDetails,
			showDetailedLogs:   r.showDetails,
			onStepStart:        projectProgress.start,
			onStepUpdate:       projectProgress.update,
			onStepComplete:     projectProgress.completeStep,
			userContext:        r.opts.userContext,
			skipRuntimeCleanup: true,
			language:           r.opts.language,
			focusPaths:         r.opts.focusPaths,
			stateScope:         r.opts.stateScope,
			scopeKind:          runjournal.ScopeChild,
			force:              r.opts.force,
		})
		return err
	}
	var err error
	if loggingConfig.Enabled {
		logDir := filepath.Join(childCont.SeedPath, loggingConfig.LogsPath)
		err = logger.WithScopedLog(ctx, logDir, "learn", logger.ParseLevel(loggingConfig.Level), loggingConfig.MaxLogFiles, runChild)
	} else {
		err = runChild(ctx, "")
	}
	return result, logPath, err
}

func (r *learnWorkspaceCurrentRun) logProjectStarted(project config.WorkspaceProjectConfig) {
	if !r.showDetails {
		return
	}
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	logger.Info(i18n.GetWithParams("LearnWorkspaceProjectStarted", map[string]interface{}{
		"ProjectName": project.ID,
	}))
}

func (r *learnWorkspaceCurrentRun) recordProjectResult(project config.WorkspaceProjectConfig, scope, logPath string, result *learnCurrentProjectResult) {
	r.resultMu.Lock()
	r.pendingFiles += result.pendingCount
	if result.navigationUpdated || result.savedCount > 0 || result.retiredCount > 0 {
		r.changedProjects = append(r.changedProjects, scope)
	}
	r.resultMu.Unlock()

	if !r.showDetails {
		return
	}
	r.consoleMu.Lock()
	defer r.consoleMu.Unlock()
	logLearnWorkspaceProjectSummary(project.ID, result)
	logger.Info(i18n.GetWithParams("LearnWorkspaceProjectDelegated", map[string]interface{}{
		"ProjectName": project.ID,
		"LogPath":     logPath,
	}))
}

func (p *workspaceProjectProgress) start(label string) {
	if p.tracker == nil {
		return
	}
	p.startedAt = time.Now()
	p.tracker.Start(p.name, label)
}

func (p *workspaceProjectProgress) update(label string) {
	if p.tracker != nil {
		p.tracker.Update(p.name, label)
	}
}

func (p *workspaceProjectProgress) completeStep(label string) {
	if p.tracker == nil {
		return
	}
	p.tracker.CompleteStep(p.name, label)
	pauseAfterFastWorkspaceChildStep(p.startedAt)
}

func (p *workspaceProjectProgress) finish(result *learnCurrentProjectResult) {
	if p.tracker != nil {
		p.tracker.Complete(p.name, i18n.GetWithParams("LearnWorkspaceProjectProgressComplete", map[string]interface{}{
			"Patterns": result.patternsCount,
			"Saved":    result.savedCount,
			"Retired":  result.retiredCount,
		}))
	}
}

func (p *workspaceProjectProgress) fail() {
	if p.tracker != nil {
		p.tracker.Fail(p.name, i18n.Get("LearnWorkspaceProjectProgressFailed"))
	}
}

func recordWorkspaceLearnJournal(cont *container.Container, result domain.LearnCurrentResult, startedAt time.Time) error {
	if cont == nil || cont.ConfigRepo == nil {
		return nil
	}
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	scope := runjournal.Scope{
		Kind:        runjournal.ScopeWorkspace,
		Name:        projectConfig.Name,
		ProjectPath: projectConfig.RootPath,
	}
	return runjournal.Append(cont.SeedPath, runjournal.Entry{
		Command:    "learn current",
		Scope:      scope,
		Summary:    i18n.Get("ChangeLogSummaryLearnCurrent"),
		Details:    []string{i18n.GetWithParams("LearnJournalWorkspaceSummary", map[string]interface{}{"Projects": result.Summary.Projects, "ChangedProjects": result.Summary.ChangedProjects})},
		LogPath:    logger.CurrentLogPath(),
		StartedAt:  startedAt,
		FinishedAt: time.Now(),
	})
}

func pauseAfterFastWorkspaceChildStep(startedAt time.Time) {
	progress.PauseAfterFastStep(startedAt, sleepAfterWorkspaceChildStep)
}

func markWorkspaceLearning(ctx context.Context, cont *container.Container) error {
	return commandutil.LockConfiguredMode(ctx, cont)
}
