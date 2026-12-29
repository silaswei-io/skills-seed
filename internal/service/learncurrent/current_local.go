package learncurrent

import (
	"context"
	"fmt"
	"path/filepath"
	"time"

	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
)

func runLearnCurrentProjectWithOptions(ctx context.Context, cont *container.Container, opts learnCurrentProjectOptions) (*learnCurrentProjectResult, error) {
	if opts.localOnly && opts.semantic {
		return nil, fmt.Errorf("%s", i18n.Get("SemanticModeFlagsConflict"))
	}
	started := time.Now()
	project := cont.ConfigRepo.GetProjectConfig()
	root := project.RootPath
	if root == "" {
		root = filepath.Dir(cont.SeedPath)
	}
	effectiveMode := resolveEffectiveSemanticMode(cont, opts)
	totalSteps := 1
	if cont.FileTracker != nil && cont.PatternReader != nil {
		if effectiveMode == config.SemanticModeOff {
			totalSteps = learnCurrentLocalOnlyStepTotal
		} else {
			totalSteps = learnCurrentSemanticStepTotal
		}
	}
	steps := commandutil.NewConsoleStepRunner(commandutil.ConsoleStepRunnerOptions{
		TotalSteps:     totalSteps,
		ShowProgress:   opts.showProgress,
		OnStepStart:    opts.onStepStart,
		OnStepComplete: opts.onStepComplete,
		OnStepUpdate:   opts.onStepUpdate,
	})
	ctx = steps.WithContext(ctx)
	result := &learnCurrentProjectResult{projectName: project.Name}
	var refresh *navigation.RefreshResult
	err := steps.RunWithSummary(i18n.Get("LearnLocalIndex"), func() (string, error) {
		var err error
		refresh, err = navigation.RefreshWithDetails(ctx, cont.ConfigRepo, root)
		if err != nil {
			return "", err
		}
		result.navigationUpdated = refresh.Changed || opts.force
		result.skipped = !result.navigationUpdated
		result.skippedCount = len(refresh.Index.Unindexed)
		logger.Diagnostic("local codegraph index refreshed",
			"operation", "learncurrent.index",
			"files", len(refresh.Index.Files),
			"symbols", len(refresh.Index.Nodes),
			"unindexed", len(refresh.Index.Unindexed),
			"changed", refresh.Changed,
		)
		if lockErr := commandutil.LockConfiguredMode(ctx, cont); lockErr != nil {
			return "", lockErr
		}
		summary := i18n.GetWithParams("LearnLocalIndexSummary", map[string]interface{}{
			"Files":     len(refresh.Index.Files),
			"Symbols":   len(refresh.Index.Nodes),
			"Unindexed": len(refresh.Index.Unindexed),
		})
		return summary, nil
	})
	var postChanges *fileanalysis.FileChanges
	if err == nil {
		// 语义基线由持久化 store/documents/semantic-baseline.json 独立维护，不传递静态 navigation.json 的旧快照，
		// 避免默认 off 模式 sync 覆盖后续 --semantic 的签名 diff 基线。
		postChanges, err = supplementLocalProjectWithDetails(ctx, cont, opts, root, refresh.Index, nil, refresh.Selection, result, steps)
	}
	if err == nil && refresh != nil {
		generator.RecordPrecomputedScan(ctx, &generator.PrecomputedScan{
			NavigationIndex: refresh.Index,
			NavigationHash:  refresh.Hash,
			FileChanges:     postChanges,
		})
	}
	result.duration = time.Since(started)
	return result, err
}
