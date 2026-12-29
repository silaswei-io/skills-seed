package learncurrent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
)

// supplementFailure 保留每个挂起模块的失败阶段与原因，不用最后一个错误覆盖其他模块。
type supplementFailure struct {
	Stage  string `json:"stage"`
	Reason string `json:"reason"`
}

// pendingModule 记录尚未完成语义合成的模块单元，支持断点续跑与错误诊断。
type pendingModule struct {
	ID        string             `json:"id"`
	Path      string             `json:"path"`
	FileCount int                `json:"file_count"`
	Files     []string           `json:"files,omitempty"`
	Reason    string             `json:"reason,omitempty"`
	Failure   *supplementFailure `json:"failure,omitempty"`
}

type supplementStatus struct {
	IndexedFiles    int             `json:"indexed_files"`
	UnindexedFiles  int             `json:"unindexed_files"`
	ChangedFiles    int             `json:"changed_files"`
	TotalModules    int             `json:"total_modules"`
	SelectedModules int             `json:"selected_modules"`
	Batches         int             `json:"batches"`
	FilteredFiles   int             `json:"filtered_files,omitempty"`
	PendingModules  []pendingModule `json:"pending_modules"`
	LastError       string          `json:"last_error,omitempty"`
}

func (s *supplementStatus) failModules(moduleIDs []string, stage string, err error) {
	idSet := make(map[string]bool, len(moduleIDs))
	for _, id := range moduleIDs {
		idSet[id] = true
	}
	var failedPaths []string
	for i := range s.PendingModules {
		if idSet[s.PendingModules[i].ID] {
			s.PendingModules[i].Failure = &supplementFailure{Stage: stage, Reason: err.Error()}
			failedPaths = append(failedPaths, s.PendingModules[i].Path)
		}
	}
	if len(failedPaths) == 0 {
		failedPaths = moduleIDs
	}
	s.LastError = fmt.Sprintf("%s: %s", strings.Join(failedPaths, ", "), err)
}

func (s *supplementStatus) removeCompletedModules(moduleIDs []string) {
	idSet := make(map[string]bool, len(moduleIDs))
	for _, id := range moduleIDs {
		idSet[id] = true
	}
	remaining := s.PendingModules[:0]
	for _, mod := range s.PendingModules {
		if !idSet[mod.ID] {
			remaining = append(remaining, mod)
		}
	}
	s.PendingModules = remaining
	if len(s.PendingModules) == 0 {
		s.LastError = ""
	}
}

func (s *supplementStatus) pendingFileSet() map[string]bool {
	out := make(map[string]bool)
	for _, mod := range s.PendingModules {
		for _, f := range mod.Files {
			if f != "" {
				out[f] = true
			}
		}
	}
	return out
}

func supplementLocalProject(ctx context.Context, cont *container.Container, opts learnCurrentProjectOptions, root string, index *codegraph.Index, result *learnCurrentProjectResult) error {
	return supplementLocalProjectWithSteps(ctx, cont, opts, root, index, result, nil)
}

func supplementLocalProjectWithSteps(ctx context.Context, cont *container.Container, opts learnCurrentProjectOptions, root string, index *codegraph.Index, result *learnCurrentProjectResult, steps *commandutil.ConsoleStepRunner) error {
	_, err := supplementLocalProjectWithDetails(ctx, cont, opts, root, index, nil, nil, result, steps)
	return err
}

func resolveEffectiveSemanticMode(cont *container.Container, opts learnCurrentProjectOptions) config.SemanticMode {
	if opts.localOnly || opts.semanticMode == config.SemanticModeOff {
		return config.SemanticModeOff
	}
	if opts.semanticMode != "" {
		return config.NormalizeSemanticMode(string(opts.semanticMode))
	}
	if opts.semantic {
		return config.SemanticModeSignature
	}
	if cont != nil && cont.ConfigRepo != nil {
		return cont.ConfigRepo.GetSemanticConfig().EffectiveMode()
	}
	return config.SemanticModeOff
}

func runLocalStage(steps *commandutil.ConsoleStepRunner, label string, fn func() error) error {
	if steps == nil {
		return fn()
	}
	return steps.Run(label, fn)
}

func runLocalStageWithSummary(steps *commandutil.ConsoleStepRunner, label string, fn func() (string, error)) error {
	if steps == nil {
		_, err := fn()
		return err
	}
	return steps.RunWithSummary(label, fn)
}

func supplementLocalProjectWithDetails(
	ctx context.Context,
	cont *container.Container,
	opts learnCurrentProjectOptions,
	root string,
	index *codegraph.Index,
	previousIndex *codegraph.Index,
	preselected *fileanalysis.FileSelection,
	result *learnCurrentProjectResult,
	steps *commandutil.ConsoleStepRunner,
) (*fileanalysis.FileChanges, error) {
	if cont.FileTracker == nil || cont.PatternReader == nil {
		return nil, nil
	}
	ctx = agent.WithCallBudget(ctx, resolveEffectiveLLMParallelism(cont))
	ctx = runtimecontext.WithSeedPath(ctx, cont.SeedPath)
	ctx = runtimecontext.WithUserContext(ctx, opts.userContext)
	baseCtx := ctx

	semanticCfg := cont.ConfigRepo.GetSemanticConfig()
	effectiveMode := resolveEffectiveSemanticMode(cont, opts)

	var persistedBaseline *semanticBaseline
	if effectiveMode != config.SemanticModeOff {
		var err error
		persistedBaseline, err = loadSemanticBaseline(cont.SeedPath)
		if err != nil {
			return nil, fmt.Errorf("load semantic baseline: %w", err)
		}
	}

	var changes *fileanalysis.FileChanges
	var patterns []domain.Pattern
	currentHashes := make(map[string]string)

	detectChangesFn := func() error {
		var err error
		changes, err = fileanalysis.PrepareCurrentChangesWithOptions(baseCtx, cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{
			Force:       opts.force,
			Preselected: preselected,
		})
		if err != nil {
			return err
		}
		if tracked, listErr := cont.FileTracker.ListAnalyzedFiles(baseCtx, domain.FileAnalysisScope{}); listErr == nil {
			for _, rec := range tracked {
				if rec.Path != "" && rec.Hash != "" {
					currentHashes[filepath.ToSlash(rec.Path)] = rec.Hash
				}
			}
		}
		for _, rec := range changes.Records {
			if rec.Path != "" && rec.Hash != "" {
				currentHashes[rec.Path] = rec.Hash
			}
		}
		if index != nil {
			for _, file := range index.Files {
				if file.Path != "" && currentHashes[file.Path] == "" && file.Hash != "" {
					currentHashes[file.Path] = file.Hash
				}
			}
		}
		patterns, err = cont.PatternReader.GetAll(baseCtx)
		return err
	}

	if effectiveMode != config.SemanticModeOff {
		if err := runLocalStageWithSummary(steps, i18n.Get("ProgressLearnCurrentDetectChanges"), func() (string, error) {
			if err := detectChangesFn(); err != nil {
				return "", err
			}
			return i18n.GetWithParams("LearnLocalChangesSummary", map[string]interface{}{
				"Changed": len(changes.AddedOrModified),
				"Deleted": len(changes.Deleted),
			}), nil
		}); err != nil {
			return nil, err
		}
	}

	statusPath := filepath.Join(cont.SeedPath, "runtime", "local-supplement.json")
	var previous supplementStatus
	if data, err := os.ReadFile(statusPath); err == nil {
		_ = json.Unmarshal(data, &previous)
	}
	prevPendingModules := make(map[string]bool, len(previous.PendingModules)*2)
	prevPendingFiles := make(map[string]bool)
	for _, mod := range previous.PendingModules {
		if mod.ID != "" {
			prevPendingModules[mod.ID] = true
		}
		if mod.Path != "" {
			prevPendingModules[mod.Path] = true
		}
		for _, f := range mod.Files {
			if f != "" {
				prevPendingFiles[f] = true
			}
		}
	}

	var deletedSet map[string]bool
	var baselineIndex *codegraph.Index
	var unchangedBaselinePaths map[string]bool
	var sigDiff *codegraph.SignatureDiff

	prepareBaselineDiff := func() {
		deletedSet = make(map[string]bool, len(changes.Deleted))
		for _, p := range changes.Deleted {
			if norm := normalizeModuleRelPath(p); norm != "" {
				deletedSet[norm] = true
			}
		}
		if effectiveMode != config.SemanticModeOff {
			if persistedBaseline != nil {
				unchangedBaselinePaths = persistedBaseline.unchangedFileSet(root, currentHashes, deletedSet, prevPendingFiles, opts.force)
				baselineIndex = persistedBaseline.toIndexForDiff(root, unchangedBaselinePaths)
			} else if previousIndex != nil {
				// 允许单测直接注入显式 previousIndex 作为内存基线。
				baselineIndex = previousIndex
			}
		}
		sigDiff = codegraph.DiffExportedSignatures(baselineIndex, index)
		suppressUnchangedSignatureDiffs(sigDiff, unchangedBaselinePaths)
	}
	if effectiveMode != config.SemanticModeOff {
		prepareBaselineDiff()
	}

	var status supplementStatus
	var aggregation moduleAggregationResult
	var selectedModules []candidateModule
	var signatureUnchangedPaths map[string]bool
	var skippedModuleReasons map[string]string
	var focusScopePaths map[string]bool

	save := func() error {
		data, err := json.MarshalIndent(status, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(statusPath), 0700); err != nil {
			return err
		}
		return fileio.WriteFileAtomic(statusPath, data, 0600)
	}

	planFn := func() error {
		changed := make(map[string]bool)
		for _, path := range changes.AddedOrModified {
			changed[path] = true
		}
		// 非 off 模式下基于持久化语义基线补齐历次 off 模式 sync 期间变更的文件，
		// 确保默认零 Agent 同步不吞掉后续 --semantic 的导出签名变更。
		if effectiveMode != config.SemanticModeOff {
			if persistedBaseline == nil && previousIndex == nil {
				if index != nil {
					for _, file := range index.Files {
						if file.Path != "" {
							changed[file.Path] = true
						}
					}
					for _, path := range index.Unindexed {
						if path != "" {
							changed[path] = true
						}
					}
				}
			} else if persistedBaseline != nil {
				for path := range unchangedBaselinePaths {
					delete(changed, path)
				}
				candidatePaths := make(map[string]struct{}, len(currentHashes))
				for path := range currentHashes {
					candidatePaths[path] = struct{}{}
				}
				if index != nil {
					for _, file := range index.Files {
						if file.Path != "" {
							candidatePaths[file.Path] = struct{}{}
						}
					}
				}
				for path := range candidatePaths {
					if deletedSet[path] || unchangedBaselinePaths[path] {
						continue
					}
					if sigDiff.HasStructuralChange(path) {
						changed[path] = true
						continue
					}
					prevHash, existed := persistedBaseline.FileHashes[path]
					if !existed || (currentHashes[path] != "" && prevHash != currentHashes[path]) {
						changed[path] = true
					}
				}
			}
		}

		// 无论是否为 off 模式均前置校验显式 --focus 路径合法性；非 off 模式进一步构造模块聚焦集合。
		if len(opts.focusPaths) > 0 {
			focuses, err := resolveFocusPaths(root, opts.focusPaths)
			if err != nil {
				return err
			}
			if effectiveMode != config.SemanticModeOff {
				focusScopePaths = make(map[string]bool)
				var allFiles []string
				if index != nil {
					for _, f := range index.Files {
						if f.Path != "" {
							allFiles = append(allFiles, f.Path)
						}
					}
					for _, p := range index.Unindexed {
						if p != "" {
							allFiles = append(allFiles, p)
						}
					}
				}
				for _, filePath := range allFiles {
					for _, focus := range focuses {
						rel, err := filepath.Rel(focus, filepath.Join(root, filepath.FromSlash(filePath)))
						if err == nil && (rel == "." || filepath.IsLocal(rel)) {
							focusScopePaths[normalizeModuleRelPath(filePath)] = true
							break
						}
					}
				}
			}
		}

		isInitialSemantic := effectiveMode != config.SemanticModeOff && persistedBaseline == nil && previousIndex == nil

		aggregation = aggregateCodeModulesWithRoot(root, index, patterns)
		selection := selectModulesForSynthesis(moduleSelectionRequest{
			Index:            index,
			Aggregation:      aggregation,
			ChangedPaths:     changed,
			UnchangedPaths:   unchangedBaselinePaths,
			DeletedPaths:     changes.Deleted,
			PendingModules:   prevPendingModules,
			PendingFilePaths: prevPendingFiles,
			FocusScopePaths:  focusScopePaths,
			Patterns:         patterns,
			SigDiff:          sigDiff,
			Mode:             effectiveMode,
			SemanticCfg:      semanticCfg,
			Force:            opts.force,
			Initial:          isInitialSemantic,
			ExplicitSemantic: opts.semantic,
		})
		selectedModules = selection.SelectedModules
		signatureUnchangedPaths = selection.SignatureUnchangedPaths
		skippedModuleReasons = selection.SkippedModuleReasons

		indexedCount, unindexedCount := 0, 0
		if index != nil {
			indexedCount = len(index.Files)
			unindexedCount = len(index.Unindexed)
		}
		pendingMods := make([]pendingModule, 0, len(selectedModules))
		for _, mod := range selectedModules {
			pendingMods = append(pendingMods, pendingModule{
				ID:        mod.ID,
				Path:      mod.Path,
				FileCount: len(mod.Files),
				Files:     append([]string(nil), mod.Files...),
				Reason:    mod.Reason,
			})
		}

		status = supplementStatus{
			IndexedFiles:    indexedCount,
			UnindexedFiles:  unindexedCount,
			ChangedFiles:    len(changed),
			TotalModules:    len(aggregation.Modules),
			SelectedModules: len(selectedModules),
			FilteredFiles:   len(aggregation.FilteredReason),
			PendingModules:  pendingMods,
		}
		result.changedCount = len(changes.AddedOrModified)
		if effectiveMode != config.SemanticModeOff && len(changed) > result.changedCount {
			result.changedCount = len(changed)
		}
		result.deletedCount = len(changes.Deleted)
		result.filteredDeadModules, result.filteredDeadFiles = countFilteredDeadModules(aggregation.FilteredReason)

		logger.Diagnostic("module aggregation complete",
			"operation", "learncurrent.module_plan",
			"indexed_files", indexedCount,
			"total_modules", len(aggregation.Modules),
			"selected_modules", len(selectedModules),
			"filtered_files", len(aggregation.FilteredReason),
			"semantic_mode", string(effectiveMode),
		)
		return save()
	}

	commitCoverageFn := func() error {
		if len(signatureUnchangedPaths) > 0 {
			if err := markPatternsStaleForRetainedPaths(baseCtx, cont, patterns, signatureUnchangedPaths, effectiveMode); err != nil {
				return err
			}
		}
		selectedFiles := status.pendingFileSet()
		localChanges := &fileanalysis.FileChanges{Scope: changes.Scope, Deleted: changes.Deleted}
		for _, record := range changes.Records {
			if selectedFiles[record.Path] {
				continue
			}
			record.AnalysisStatus = domain.FileAnalysisStatusSelectionSkipped
			record.SelectionReason = "local module synthesis found no semantic update needed"
			if effectiveMode == config.SemanticModeOff {
				record.SelectionReason = "semantic mode off; local scan only"
			} else if signatureUnchangedPaths[record.Path] {
				record.SelectionReason = "signature unchanged; retained existing knowledge"
			} else if reason := aggregation.FilteredReason[record.Path]; reason != "" {
				record.SelectionReason = "local filter: " + reason
			} else if modPath := aggregation.FileToModule[record.Path]; skippedModuleReasons[modPath] != "" {
				record.SelectionReason = skippedModuleReasons[modPath]
			}
			localChanges.Records = append(localChanges.Records, record)
		}
		return fileanalysis.CommitCurrentChanges(ctx, cont.FileTracker, localChanges)
	}

	if effectiveMode == config.SemanticModeOff {
		// 零 LLM 模式合并扫描、校验与本地覆盖提交为一个步骤，不再空跑或渲染语义规划/补充步骤。
		if err := runLocalStageWithSummary(steps, i18n.Get("LearnLocalScanAndCommit"), func() (string, error) {
			if err := detectChangesFn(); err != nil {
				return "", err
			}
			prepareBaselineDiff()
			if err := planFn(); err != nil {
				return "", err
			}
			if err := commitCoverageFn(); err != nil {
				return "", err
			}
			return i18n.GetWithParams("LearnLocalChangesSummary", map[string]interface{}{
				"Changed": result.changedCount,
				"Deleted": result.deletedCount,
			}), nil
		}); err != nil {
			return nil, err
		}
	} else {
		// Stage 3: 纯本地模块聚合与增量门控（零 Agent 调用）。
		if err := runLocalStageWithSummary(steps, i18n.Get("LearnLocalPlan"), func() (string, error) {
			if err := planFn(); err != nil {
				return "", err
			}
			if len(selectedModules) == 0 {
				return i18n.Get("LearnLocalPlanNone"), nil
			}
			return i18n.GetWithParams("LearnLocalPlanSummary", map[string]interface{}{
				"Modules": len(selectedModules),
			}), nil
		}); err != nil {
			return nil, err
		}

		// Stage 4: 提交无需语义合成的文件覆盖基线，并对仅体修改的既有模式标记 stale。
		if err := runLocalStage(steps, i18n.Get("LearnLocalCommitCoverage"), commitCoverageFn); err != nil {
			return nil, err
		}
	}

	// Stage 5: 模块级批量语义合成（仅 --semantic 模式运行；零 LLM 模式完全跳过，不展示空步骤）。
	supplementLabel := i18n.Get("LearnLocalSupplement")
	completedModules := 0
	anyCompleted := false
	if effectiveMode != config.SemanticModeOff {
		if err := runLocalStageWithSummary(steps, supplementLabel, func() (string, error) {
			if len(selectedModules) == 0 {
				return i18n.Get("LearnLocalSupplementSkipped"), nil
			}
			if err := ctx.Err(); err != nil {
				status.LastError = err.Error()
				return "", nil
			}

			// 预构建一次全仓 CodeGraph 图索引，消除模块循环内重复遍历全仓节点与调用边。
			graphIdx := newModuleGraphIndex(index, aggregation.FileToModule)
			packs := make([]*moduleStructuralPack, 0, len(selectedModules))
			for _, mod := range selectedModules {
				if err := ctx.Err(); err != nil {
					status.LastError = err.Error()
					break
				}
				pack, err := buildModuleStructuralPackWithGraph(root, graphIdx, mod, patterns, sigDiff)
				if err != nil {
					if errors.Is(err, agent.ErrSupplementUnresolved) {
						status.failModules([]string{mod.ID}, "evidence", err)
						continue
					}
					return "", err
				}
				packs = append(packs, pack)
			}
			if len(packs) == 0 {
				return "", save()
			}

			repoDigest := buildRepoContextDigest(root, index, aggregation.FilteredReason)
			jobs, err := packModuleBatchesWithContext(packs, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize, repoDigest)
			if err != nil {
				return "", err
			}
			status.Batches = len(jobs)
			if err := save(); err != nil {
				return "", err
			}
			if len(jobs) == 0 {
				return "", nil
			}

			if err := commandutil.RequireAgentAvailable(cont); err != nil {
				for _, job := range jobs {
					status.failModules(job.moduleIDs(), "agent", err)
				}
				return "", save()
			}

			progressTracker := newBatchProgressTracker(len(jobs), status.SelectedModules, supplementLabel, steps)
			progressTracker.publish()

			batchCtx := agent.WithAdditionalRetryReporter(sourcecode.WithIndex(ctx, index), func(info agent.RetryInfo) {
				progressTracker.onRetryEvent(info)
			})
			outcomes := runModuleBatchJobsWithHooks(batchCtx, cont, opts, root, jobs, batchLifecycleHooks{
				OnBatchStart: func(job moduleBatchJob) {
					progressTracker.markStarted(job)
				},
				OnBatchHealStart: func(job moduleBatchJob) {
					progressTracker.markHealing(job)
				},
			})
			var saveErr error
			for range jobs {
				outcome := <-outcomes
				if outcome.started {
					completedModules += len(outcome.job.packs)
				}
				if outcome.qualityRetried {
					result.qualityRetries++
					if outcome.qualityRecovered {
						result.qualityRetryRecovered++
					}
				}
				if outcome.started {
					progressTracker.markFinished(outcome.job)
				}
				if outcome.err != nil {
					status.failModules(outcome.job.moduleIDs(), "learning", outcome.err)
					if err := save(); err != nil && saveErr == nil {
						saveErr = err
					}
					continue
				}

				// 串行校验源码未漂移并落盘到既有 PatternRepo 与 FileTracker，消除并发写竞争。
				if err := verifyBatchEvidenceUnchanged(root, outcome.job.input); err != nil {
					status.failModules(outcome.job.moduleIDs(), "commit", err)
					if err := save(); err != nil && saveErr == nil {
						saveErr = err
					}
					continue
				}

				saved, retired, dropped, err := commitModuleBatchPatterns(ctx, cont, opts, root, outcome)
				if err != nil {
					status.failModules(outcome.job.moduleIDs(), "store", err)
					if err := save(); err != nil && saveErr == nil {
						saveErr = err
					}
					continue
				}
				if err := commitCompletedModuleFiles(ctx, cont, changes, outcome.job.allModuleFiles()); err != nil {
					status.failModules(outcome.job.moduleIDs(), "commit", err)
					if err := save(); err != nil && saveErr == nil {
						saveErr = err
					}
					continue
				}

				anyCompleted = true
				result.patternsCount += len(outcome.patterns)
				result.savedCount += saved
				result.retiredCount += retired
				result.droppedCount += len(dropped)
				result.dropped = append(result.dropped, dropped...)
				if saved > 0 || retired > 0 {
					result.skipped = false
				}

				status.removeCompletedModules(outcome.job.moduleIDs())
				if err := save(); err != nil && saveErr == nil {
					saveErr = err
				}
			}
			if steps != nil {
				steps.ClearDetails()
			}
			summary := i18n.GetWithParams("LearnLocalSupplementSummary", map[string]interface{}{
				"Batches": progressTracker.completedCount(),
				"Total":   len(jobs),
				"Saved":   result.savedCount,
			})
			return summary, saveErr
		}); err != nil {
			return nil, err
		}
	}

	// Stage 6: 收尾状态并推进独立的持久化语义基线 semantic-baseline.json。
	if err := runLocalStage(steps, i18n.Get("LearnLocalFinalize"), func() error {
		if err := save(); err != nil {
			return err
		}
		if anyCompleted {
			if err := commandutil.MarkLearned(baseCtx, cont); err != nil {
				return err
			}
		}
		if effectiveMode != config.SemanticModeOff {
			pendingMap := status.pendingFileSet()
			prevBase := persistedBaseline
			if prevBase == nil && previousIndex != nil {
				prevBase = &semanticBaseline{
					Version:    semanticBaselineVersion,
					Files:      append([]codegraph.File(nil), previousIndex.Files...),
					Nodes:      append([]codegraph.Node(nil), previousIndex.Nodes...),
					FileHashes: map[string]string{},
				}
			}
			nextBaseline := mergeSemanticBaseline(prevBase, index, currentHashes, pendingMap, focusScopePaths, changes.Deleted)
			if err := saveSemanticBaseline(cont.SeedPath, nextBaseline); err != nil {
				return fmt.Errorf("save semantic baseline: %w", err)
			}
		}
		if errors.Is(baseCtx.Err(), context.Canceled) {
			return baseCtx.Err()
		}
		pendingFiles := status.pendingFileSet()
		result.pendingCount = len(pendingFiles)
		if len(status.PendingModules) > 0 {
			logger.Warn(i18n.GetWithParams("LearnLocalPending", map[string]interface{}{
				"Count":  len(status.PendingModules),
				"Path":   statusPath,
				"Reason": status.LastError,
			}))
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return postCommitFileChanges(changes, status.pendingFileSet()), nil
}

func verifyBatchEvidenceUnchanged(root string, input *agent.LearningSupplement) error {
	if input == nil {
		return nil
	}
	for path, expected := range input.SourceHashes {
		actual, err := sourcecode.EvidenceDigest(root, path)
		if err != nil {
			return fmt.Errorf("read source evidence %s before knowledge storage: %w", path, err)
		}
		if actual != expected {
			return fmt.Errorf("source evidence %s changed before knowledge storage: %w", path, agent.ErrSupplementUnresolved)
		}
	}
	return nil
}

func commitModuleBatchPatterns(
	ctx context.Context,
	cont *container.Container,
	opts learnCurrentProjectOptions,
	root string,
	outcome moduleBatchOutcome,
) (saved int, retired int, dropped []patternnorm.Drop, err error) {
	if len(outcome.patterns) == 0 && len(outcome.retiredPatternIDs) == 0 {
		return 0, 0, nil, nil
	}
	if cont == nil || cont.PatternNormSvc == nil {
		return 0, 0, nil, nil
	}
	projectCfg := cont.ConfigRepo.GetProjectConfig()
	projectName := projectCfg.Name
	if projectName == "" {
		projectName = filepath.Base(root)
	}
	language := opts.language
	if language == "" {
		language = projectCfg.Language
	}
	if language == "" || language == "unknown" {
		language = inferLanguageFromIndex(sourcecode.IndexFromContext(ctx), language)
	}

	storeCtx := agent.WithLearningSupplement(ctx, outcome.job.input)
	normResult, err := cont.PatternNormSvc.NormalizeAndStore(storeCtx, patternnorm.NormalizeRequest{
		Operation:         patternnorm.OperationLearnCurrent,
		ProjectName:       projectName,
		RootPath:          root,
		Language:          language,
		Candidates:        outcome.patterns,
		RetiredPatternIDs: outcome.retiredPatternIDs,
		UserContext:       opts.userContext,
	})
	if err != nil {
		return 0, 0, nil, err
	}
	return len(normResult.Written), len(normResult.RetiredPatternIDs), append([]patternnorm.Drop(nil), normResult.Dropped...), nil
}

func commitCompletedModuleFiles(
	ctx context.Context,
	cont *container.Container,
	changes *fileanalysis.FileChanges,
	moduleFiles []string,
) error {
	if cont == nil || cont.FileTracker == nil || changes == nil || len(moduleFiles) == 0 {
		return nil
	}
	targetSet := make(map[string]bool, len(moduleFiles))
	for _, f := range moduleFiles {
		targetSet[f] = true
	}
	completed := &fileanalysis.FileChanges{Scope: changes.Scope}
	found := make(map[string]bool, len(moduleFiles))
	for _, rec := range changes.Records {
		if targetSet[rec.Path] {
			rec.AnalysisStatus = domain.FileAnalysisStatusAnalyzed
			rec.SelectionReason = ""
			completed.Records = append(completed.Records, rec)
			found[rec.Path] = true
		}
	}
	if len(found) < len(targetSet) {
		if tracked, err := cont.FileTracker.ListAnalyzedFiles(ctx, changes.Scope); err == nil {
			for _, rec := range tracked {
				if targetSet[rec.Path] && !found[rec.Path] {
					rec.AnalysisStatus = domain.FileAnalysisStatusAnalyzed
					rec.SelectionReason = ""
					completed.Records = append(completed.Records, rec)
					found[rec.Path] = true
				}
			}
		}
	}
	if len(completed.Records) == 0 {
		return nil
	}
	return fileanalysis.CommitCurrentChanges(ctx, cont.FileTracker, completed)
}

// markPatternsStaleForRetainedPaths 在仅文件微调但签名未变（或 off 模式）时保留既有语义知识，
// 并将其标记为 stale，避免丢弃旧知识或触发冗余的 Agent 重跑。
func markPatternsStaleForRetainedPaths(ctx context.Context, cont *container.Container, patterns []domain.Pattern, retainedPaths map[string]bool, mode config.SemanticMode) error {
	if cont == nil || cont.PatternRepo == nil || len(retainedPaths) == 0 {
		return nil
	}
	reason := "source modified without exported signature change"
	if mode == config.SemanticModeOff {
		reason = "source modified while semantic mode is off"
	}
	for _, pattern := range domain.RetainedPatterns(patterns) {
		if pattern.AllowsHardConstraint() || !pattern.IsSemanticKnowledge() {
			continue
		}
		touched := false
		for _, evidence := range pattern.EvidenceLocations {
			if retainedPaths[normalizeModuleRelPath(evidence.Path)] {
				touched = true
				break
			}
		}
		if !touched {
			continue
		}
		if pattern.Status == domain.PatternStatusStale && pattern.StaleReason == reason {
			continue
		}
		updated := pattern
		updated.Status = domain.PatternStatusStale
		updated.StaleReason = reason
		if err := cont.PatternRepo.Save(ctx, &updated); err != nil {
			return err
		}
	}
	return nil
}

// postCommitFileChanges 根据提交结果推导生成阶段可直接复用的 FileChanges 快照，消除二次文件系统遍历。
func postCommitFileChanges(changes *fileanalysis.FileChanges, pendingPaths map[string]bool) *fileanalysis.FileChanges {
	if changes == nil {
		return nil
	}
	unchangedSet := make(map[string]struct{}, len(changes.Unchanged)+len(changes.AddedOrModified))
	for _, path := range changes.Unchanged {
		unchangedSet[path] = struct{}{}
	}
	stillChanged := make([]string, 0, len(pendingPaths))
	for _, path := range changes.AddedOrModified {
		if pendingPaths[path] {
			stillChanged = append(stillChanged, path)
			continue
		}
		unchangedSet[path] = struct{}{}
	}
	unchanged := make([]string, 0, len(unchangedSet))
	for path := range unchangedSet {
		unchanged = append(unchanged, path)
	}
	sort.Strings(unchanged)
	sort.Strings(stillChanged)
	return &fileanalysis.FileChanges{
		Scope:                      changes.Scope,
		ScannedFileCount:           changes.ScannedFileCount,
		SourceFileCount:            changes.SourceFileCount,
		PreviousAnalyzedCount:      len(unchanged) + len(stillChanged),
		AddedOrModified:            stillChanged,
		Unchanged:                  unchanged,
		Skipped:                    append([]string(nil), changes.Skipped...),
		SkippedFiles:               append([]fileanalysis.SkippedFile(nil), changes.SkippedFiles...),
		ExcludedGeneratedSkillDirs: append([]string(nil), changes.ExcludedGeneratedSkillDirs...),
	}
}
