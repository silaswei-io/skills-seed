package learncurrent

import (
	"context"
	"time"

	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
)

var sleepAfterWorkspaceChildStep = time.Sleep

const (
	// learnCurrentLocalOnlyStepTotal 是零 LLM 本地模式的顶层阶段数：索引 → 扫描与覆盖提交 → 状态收尾。
	learnCurrentLocalOnlyStepTotal = 3
	// learnCurrentSemanticStepTotal 是 --semantic 模式的顶层阶段数：索引 → 过滤 → 语义规划 → 结构提交 → 语义补充 → 状态收尾。
	learnCurrentSemanticStepTotal = 6
)

// EffectiveSemanticMode 解析当前项目在给定标志下的最终生效语义模式。
func EffectiveSemanticMode(cont *container.Container, semanticMode config.SemanticMode, explicitSemantic bool) config.SemanticMode {
	return resolveEffectiveSemanticMode(cont, learnCurrentProjectOptions{
		semantic:     explicitSemantic || semanticMode == config.SemanticModeSignature,
		localOnly:    semanticMode == config.SemanticModeOff,
		semanticMode: semanticMode,
	})
}

// ExpectedProjectStepTotal 返回项目级学习在当前语义模式下的顶层步骤数（供工作区多仓进度分母对齐）。
func ExpectedProjectStepTotal(cont *container.Container, semanticMode config.SemanticMode, explicitSemantic bool) int {
	if EffectiveSemanticMode(cont, semanticMode, explicitSemantic) == config.SemanticModeOff {
		return learnCurrentLocalOnlyStepTotal
	}
	return learnCurrentSemanticStepTotal
}

type learnCurrentOptions struct {
	semantic       bool
	localOnly      bool
	semanticMode   config.SemanticMode
	language       string
	focusPaths     []string
	contextText    string
	contextPath    []string
	userContext    string
	stateScope     string
	force          bool
	quiet          bool
	onStepStart    func(label string)
	onStepUpdate   func(label string)
	onStepComplete func(label string)
}

// CurrentRunOptions 描述外部命令调用 learn current 时允许覆盖的执行选项。
type CurrentRunOptions struct {
	// FocusPaths 限制本次分析的子路径范围。
	FocusPaths []string
	// Force 表示忽略已保存的文件指纹，重新学习当前扫描范围。
	Force bool
	// Quiet 表示作为上层工作区流程的子步骤运行，不直接输出项目级进度和详细日志。
	Quiet            bool
	SemanticMode     config.SemanticMode
	ExplicitSemantic bool
	OnStepStart      func(label string)
	OnStepUpdate     func(label string)
	OnStepComplete   func(label string)
}

// RunWithStateScopeOptions 从当前代码库学习，并允许调用方指定运行选项。
func RunWithStateScopeOptions(ctx context.Context, cont *container.Container, stateScope string, userContext string, opts CurrentRunOptions) (domain.LearnCurrentResult, error) {
	return runLearnCurrent(ctx, cont, currentRunOptionsToLearnOptions(stateScope, userContext, opts))
}

func currentRunOptionsToLearnOptions(stateScope string, userContext string, opts CurrentRunOptions) learnCurrentOptions {
	explicitSemantic := opts.ExplicitSemantic || opts.SemanticMode == config.SemanticModeSignature
	return learnCurrentOptions{
		userContext:    userContext,
		stateScope:     stateScope,
		focusPaths:     opts.FocusPaths,
		semantic:       explicitSemantic,
		semanticMode:   opts.SemanticMode,
		localOnly:      opts.SemanticMode == config.SemanticModeOff,
		force:          opts.Force,
		quiet:          opts.Quiet,
		onStepStart:    opts.OnStepStart,
		onStepUpdate:   opts.OnStepUpdate,
		onStepComplete: opts.OnStepComplete,
	}
}

func runLearnCurrent(ctx context.Context, cont *container.Container, opts learnCurrentOptions) (domain.LearnCurrentResult, error) {
	if opts.userContext == "" {
		userContext, err := commandutil.ResolveRuntimeContext(opts.contextText, opts.contextPath...)
		if err != nil {
			return domain.LearnCurrentResult{}, err
		}
		opts.userContext = userContext
	}
	if cont.ConfigRepo.GetProjectConfig().Mode == domain.ModeWorkspace {
		return runLearnWorkspaceCurrent(ctx, cont, opts)
	}
	return runLearnCurrentProject(ctx, cont, opts)
}

func runLearnCurrentProject(ctx context.Context, cont *container.Container, opts learnCurrentOptions) (domain.LearnCurrentResult, error) {
	result, err := runLearnCurrentProjectWithOptions(ctx, cont, learnCurrentProjectOptions{
		semantic:         opts.semantic,
		localOnly:        opts.localOnly,
		semanticMode:     opts.semanticMode,
		showProgress:     !opts.quiet,
		showDetailedLogs: !opts.quiet,
		onStepStart:      opts.onStepStart,
		onStepUpdate:     opts.onStepUpdate,
		onStepComplete:   opts.onStepComplete,
		userContext:      opts.userContext,
		language:         opts.language,
		focusPaths:       opts.focusPaths,
		stateScope:       opts.stateScope,
		force:            opts.force,
	})
	if err != nil {
		return domain.LearnCurrentResult{}, err
	}
	summary := domain.LearnCurrentSummary{
		NavigationUpdated:     result.navigationUpdated,
		PendingFiles:          result.pendingCount,
		ChangedFiles:          result.changedCount,
		DeletedFiles:          result.deletedCount,
		SkippedFiles:          result.skippedCount,
		PatternsFound:         result.patternsCount,
		PatternsSaved:         result.savedCount,
		PatternsRetired:       result.retiredCount,
		PatternsDropped:       result.droppedCount,
		DropReasons:           dropReasonSummaries(result.dropped),
		FilteredDeadModules:   result.filteredDeadModules,
		FilteredDeadFiles:     result.filteredDeadFiles,
		QualityRetries:        result.qualityRetries,
		QualityRetryRecovered: result.qualityRetryRecovered,
		NoFileChanges:         result.skipped,
	}
	return domain.LearnCurrentResult{Summary: summary}, nil
}

func dropReasonSummaries(dropped []patternnorm.Drop) []string {
	if len(dropped) == 0 {
		return nil
	}
	out := make([]string, 0, len(dropped))
	for _, item := range dropped {
		reason := string(item.ReasonCode)
		if item.Reason != "" {
			if reason != "" {
				reason = reason + ": " + item.Reason
			} else {
				reason = item.Reason
			}
		}
		if item.ID != "" && reason != "" {
			out = append(out, item.ID+" ("+reason+")")
			continue
		}
		if item.ID != "" {
			out = append(out, item.ID)
			continue
		}
		if reason != "" {
			out = append(out, reason)
		}
	}
	return out
}

type learnCurrentProjectOptions struct {
	semantic         bool
	localOnly        bool
	semanticMode     config.SemanticMode
	showProgress     bool
	showDetailedLogs bool
	userContext      string
	onStepStart      func(label string)
	onStepComplete   func(label string)
	onStepUpdate     func(label string)
	language         string
	focusPaths       []string
	stateScope       string
	force            bool
}

type learnCurrentProjectResult struct {
	navigationUpdated     bool
	pendingCount          int
	projectName           string
	changedCount          int
	deletedCount          int
	skippedCount          int
	patternsCount         int
	savedCount            int
	retiredCount          int
	droppedCount          int
	dropped               []patternnorm.Drop
	filteredDeadModules   int
	filteredDeadFiles     int
	qualityRetries        int
	qualityRetryRecovered int
	skipped               bool
	duration              time.Duration
}
