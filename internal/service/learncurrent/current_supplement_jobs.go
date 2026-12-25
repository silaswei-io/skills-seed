package learncurrent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	// defaultModuleBatchByteLimit 控制单批模块结构包的总字节上限（与 maxModuleBatchSize × modulePackMaxBytes 对齐为 56 KB，避免 4 模块满载被劈成 [3,1] 碎片）。
	defaultModuleBatchByteLimit = maxModuleBatchSize * modulePackMaxBytes
	// defaultModuleBatchTargetSize 控制冷启动每批打包的默认目标模块数（每批 2~4 个模块，16 模块收敛为 5~6 批）。
	defaultModuleBatchTargetSize = 3
	// maxModuleBatchSize 单批最多包含的模块数上限。
	maxModuleBatchSize = 4
)

type moduleBatchJob struct {
	number int
	mode   analyzer.FocusAnalysisMode
	packs  []*moduleStructuralPack
	input  *agent.LearningSupplement
}

func (j moduleBatchJob) moduleIDs() []string {
	ids := make([]string, 0, len(j.packs))
	for _, pack := range j.packs {
		ids = append(ids, pack.Module.ID)
	}
	return ids
}

func (j moduleBatchJob) allModuleFiles() []string {
	seen := make(map[string]struct{})
	var files []string
	for _, pack := range j.packs {
		for _, f := range pack.Module.Files {
			if _, ok := seen[f]; !ok {
				seen[f] = struct{}{}
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	return files
}

type moduleBatchOutcome struct {
	job               moduleBatchJob
	patterns          []domain.Pattern
	retiredPatternIDs []string
	err               error
	started           bool
}

// packModuleBatches 将精炼模块结构包按模式与容量均衡打包为极少批次（每批 2~4 个模块）：
// - 新模块走 FocusAnalysisModeFull（冷启动 100% 走此路径，≤ 10 次调用）；
// - 含既有模式的变更模块走 FocusAnalysisModeDelta（支持 add/update/reinforce/retire/no_change）。
func packModuleBatches(packs []*moduleStructuralPack, maxBytesPerBatch int, targetPerBatch int) ([]moduleBatchJob, error) {
	if len(packs) == 0 {
		return nil, nil
	}
	if maxBytesPerBatch <= 0 {
		maxBytesPerBatch = defaultModuleBatchByteLimit
	}
	if targetPerBatch <= 0 {
		targetPerBatch = defaultModuleBatchTargetSize
	}

	var fresh, delta []*moduleStructuralPack
	for _, pack := range packs {
		if len(pack.ExistingPatterns) > 0 {
			delta = append(delta, pack)
		} else {
			fresh = append(fresh, pack)
		}
	}

	var jobs []moduleBatchJob
	appendGroup := func(group []*moduleStructuralPack, mode analyzer.FocusAnalysisMode) error {
		if len(group) == 0 {
			return nil
		}
		sort.Slice(group, func(i, j int) bool { return group[i].Module.Path < group[j].Module.Path })

		perBatch := targetPerBatch
		// 模块数较多时自动提升单批容量至 4，确保 20 个模块仍收敛在 ≤ 6 次调用。
		if len(group) > 16 && perBatch < maxModuleBatchSize {
			perBatch = maxModuleBatchSize
		}
		if perBatch > maxModuleBatchSize {
			perBatch = maxModuleBatchSize
		}

		// 计算均衡分配方案，避免出现 [3,3,3,3,3,1] 的尾部不均衡。
		numBatches := (len(group) + perBatch - 1) / perBatch
		baseSize := len(group) / numBatches
		remainder := len(group) % numBatches

		offset := 0
		for b := 0; b < numBatches && offset < len(group); b++ {
			want := baseSize
			if b < remainder {
				want++
			}
			end := min(len(group), offset+want)
			chunk := group[offset:end]
			offset = end

			// 若该均衡块总字节超过 maxBytesPerBatch，则按字节上限做二级切分。
			subChunks := splitChunkByByteLimit(chunk, maxBytesPerBatch)
			for _, sub := range subChunks {
				input, err := buildModuleBatchSupplement(sub)
				if err != nil {
					return err
				}
				jobs = append(jobs, moduleBatchJob{
					number: len(jobs) + 1,
					mode:   mode,
					packs:  sub,
					input:  input,
				})
			}
		}
		return nil
	}

	if err := appendGroup(fresh, analyzer.FocusAnalysisModeFull); err != nil {
		return nil, err
	}
	if err := appendGroup(delta, analyzer.FocusAnalysisModeDelta); err != nil {
		return nil, err
	}
	return jobs, nil
}

func splitChunkByByteLimit(chunk []*moduleStructuralPack, maxBytes int) [][]*moduleStructuralPack {
	if len(chunk) <= 1 {
		return [][]*moduleStructuralPack{chunk}
	}
	var out [][]*moduleStructuralPack
	var current []*moduleStructuralPack
	currentBytes := 0
	for _, pack := range chunk {
		size := len(pack.Summary)
		if len(current) > 0 && currentBytes+size > maxBytes {
			out = append(out, current)
			current = nil
			currentBytes = 0
		}
		current = append(current, pack)
		currentBytes += size
	}
	if len(current) > 0 {
		out = append(out, current)
	}
	// 当自定义较小字节上限导致末尾退化为 [3, 1] 孤儿批时，在满足上限前提下平滑重平衡为 [2, 2]。
	if len(out) >= 2 {
		prev := out[len(out)-2]
		last := out[len(out)-1]
		if len(last) == 1 && len(prev) >= 3 {
			moved := prev[len(prev)-1]
			if len(moved.Summary)+len(last[0].Summary) <= maxBytes {
				out[len(out)-2] = prev[:len(prev)-1]
				out[len(out)-1] = []*moduleStructuralPack{moved, last[0]}
			}
		}
	}
	return out
}

type moduleBatchQuestion struct {
	FocusID         string `json:"focus_id"`
	ModulePath      string `json:"module_path"`
	FileCount       int    `json:"file_count"`
	ExportedSymbols int    `json:"exported_symbols"`
	Routes          int    `json:"routes,omitempty"`
	Reason          string `json:"reason"`
}

func buildModuleBatchSupplement(packs []*moduleStructuralPack) (*agent.LearningSupplement, error) {
	questions := make([]moduleBatchQuestion, 0, len(packs))
	sources := make(map[string]string, len(packs))
	hashes := make(map[string]string)
	ranges := make(map[string][]agent.SourceRange)
	symbols := make(map[string][]agent.SupplementSymbol)
	callSet := make(map[string]struct{})
	var allEntryPaths []string
	var modNames []string

	for _, pack := range packs {
		questions = append(questions, moduleBatchQuestion{
			FocusID:         pack.Focus.ID,
			ModulePath:      pack.Module.Path,
			FileCount:       len(pack.Module.Files),
			ExportedSymbols: pack.Module.ExportedCount,
			Routes:          pack.Module.RouteCount,
			Reason:          pack.Module.Reason,
		})
		sources[pack.Module.Path] = pack.Summary
		modNames = append(modNames, pack.Module.Path)
		for path, hash := range pack.SourceHashes {
			hashes[path] = hash
		}
		for path, rs := range pack.SourceRanges {
			ranges[path] = rs
		}
		for path, syms := range pack.Symbols {
			symbols[path] = append(symbols[path], syms...)
		}
		for _, c := range pack.CrossModuleCalls {
			callSet[pack.Module.Path+": "+c] = struct{}{}
		}
		allEntryPaths = append(allEntryPaths, pack.Focus.EntryPaths...)
	}

	calls := make([]string, 0, len(callSet))
	for c := range callSet {
		calls = append(calls, c)
	}
	sort.Strings(calls)
	if len(calls) > 40 {
		calls = calls[:40]
	}

	payload, err := json.Marshal(struct {
		Mode     string                `json:"mode"`
		Modules  []moduleBatchQuestion `json:"modules"`
		Sources  map[string]string     `json:"sources"`
		Calls    []string              `json:"calls,omitempty"`
		Boundary string                `json:"boundary"`
	}{
		Mode:     "module_synthesis",
		Modules:  questions,
		Sources:  sources,
		Calls:    calls,
		Boundary: "Module-level structural packs extracted locally from CodeGraph, parsed IDL contracts (.proto/.graphql/OpenAPI), file/symbol doc comments, exported signatures, struct/interface declarations, bounded full-function control-flow and call skeletons for top entrypoints, and declarative template outlines. Synthesize each module's business responsibilities, core call flows, key constraints, and canonical reusable capabilities strictly from the provided paths, line numbers, symbols, and dependency-verified call relationships.",
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(allEntryPaths)
	focus := packs[0].Focus
	if len(packs) > 1 {
		focus = domain.EvidenceFocus{
			ID:            fmt.Sprintf("batch-%s", packs[0].Focus.ID),
			Name:          strings.Join(modNames, ", "),
			EntryPaths:    allEntryPaths,
			Purpose:       domain.EvidenceFocusPurposeCoverage,
			ScopeReason:   "Synthesize module-level business responsibilities, call chains, and reusable capabilities for this module batch.",
			AnalysisDepth: domain.EvidenceFocusDepthCareful,
		}
	}

	return &agent.LearningSupplement{
		Focus:        focus,
		Evidence:     string(payload),
		SourceHashes: hashes,
		SourceRanges: ranges,
		Symbols:      symbols,
	}, nil
}

// runModuleBatchJobs 按 agent.parallelism 并发执行模块批次合成；
// 每个 worker 仅执行只读 Agent 调用与本地确定性校验，结果由主协程串行落盘。
func runModuleBatchJobs(
	ctx context.Context,
	cont *container.Container,
	opts learnCurrentProjectOptions,
	root string,
	jobs []moduleBatchJob,
) <-chan moduleBatchOutcome {
	outcomes := make(chan moduleBatchOutcome, len(jobs))
	parallelism := agent.EffectiveParallelism(cont.ConfigRepo.GetAgentConfig().Parallelism)
	queue := make(chan moduleBatchJob, len(jobs))
	for _, job := range jobs {
		queue <- job
	}
	close(queue)

	for range min(parallelism, len(jobs)) {
		go func() {
			for job := range queue {
				if err := ctx.Err(); err != nil {
					outcomes <- moduleBatchOutcome{job: job, err: err}
					continue
				}
				patterns, retiredIDs, err := executeModuleBatch(ctx, cont, opts, root, job)
				outcomes <- moduleBatchOutcome{
					job:               job,
					patterns:          patterns,
					retiredPatternIDs: retiredIDs,
					err:               err,
					started:           true,
				}
			}
		}()
	}
	return outcomes
}

func executeModuleBatch(
	ctx context.Context,
	cont *container.Container,
	opts learnCurrentProjectOptions,
	root string,
	job moduleBatchJob,
) ([]domain.Pattern, []string, error) {
	if cont == nil || cont.AnalyzerSvc == nil {
		return nil, nil, fmt.Errorf("analyzer service is not configured")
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

	batchCtx := agent.WithLearningSupplement(ctx, job.input)
	focusOpts := analyzer.AnalyzeCurrentFocusBatchOptions{
		Mode:          job.mode,
		RuntimeLabel:  fmt.Sprintf("module-batch-%03d", job.number),
		LearningMode:  cont.ConfigRepo.GetCurrentLearningConfig().Mode,
		ChangeProfile: string(currentChangeProfileInitial),
		RunContext:    &analyzer.CodebaseRunContext{},
	}

	packByID := make(map[string]*moduleStructuralPack, len(job.packs))
	packByName := make(map[string]*moduleStructuralPack, len(job.packs))
	relatedByID := make(map[string][]domain.Pattern, len(job.packs))
	analyzerFocuses := make([]analyzer.AnalyzeCurrentEvidenceFocus, 0, len(job.packs))

	for _, pack := range job.packs {
		packByID[pack.Focus.ID] = pack
		packByName[pack.Focus.Name] = pack
		relatedByID[pack.Focus.ID] = pack.ExistingPatterns
		absPaths := resolveIncrementalFocusPaths(root, pack.Focus.EntryPaths)
		af := analyzer.AnalyzeCurrentEvidenceFocus{
			EvidenceFocus: pack.Focus,
			FocusAbsPaths: absPaths,
		}
		analyzerFocuses = append(analyzerFocuses, af)
		if job.mode == analyzer.FocusAnalysisModeDelta {
			focusOpts.DeltaFocuses = append(focusOpts.DeltaFocuses, analyzer.AnalyzeCurrentDeltaFocus{
				EvidenceFocus:   pack.Focus,
				FocusAbsPaths:   absPaths,
				RelatedPatterns: pack.ExistingPatterns,
			})
		} else {
			focusOpts.FullFocuses = append(focusOpts.FullFocuses, af)
		}
	}
	if job.mode == analyzer.FocusAnalysisModeDelta {
		focusOpts.ChangeProfile = string(currentChangeProfileIncremental)
	}

	batchResult, err := cont.AnalyzerSvc.AnalyzeCurrentFocusBatch(batchCtx, root, projectName, language, focusOpts)
	if err != nil {
		return nil, nil, err
	}

	patternsByFocus := make(map[string][]domain.Pattern, len(job.packs))
	evidenceByFocus := make(map[string]domain.LearningEvidence, len(job.packs))
	var retiredIDs []string

	if job.mode == analyzer.FocusAnalysisModeDelta {
		deltaRes := batchResult.Delta
		if deltaRes == nil {
			deltaRes = &analyzer.AnalyzeCurrentDeltaBatchResult{}
		}
		resolver := newDeltaFocusResolver(root, analyzerFocuses)
		decided := make(map[string]bool, len(job.packs))
		for _, change := range deltaRes.Changes {
			focus, ok := resolver.resolve(change)
			if !ok {
				return nil, nil, fmt.Errorf("delta synthesis returned unknown module focus %q", change.FocusID)
			}
			decided[focus.ID] = true
			if change.PatternAction == domain.KnowledgePatternRetire {
				if relatedPatternCanBeRetired(relatedByID[focus.ID], change.PatternID) {
					retiredIDs = appendUniquePatternIDs(retiredIDs, change.PatternID)
				}
				continue
			}
			if change.CarriesPattern() {
				patternsByFocus[focus.ID] = append(patternsByFocus[focus.ID], *change.Proposal)
			}
		}
		for _, pack := range job.packs {
			if !decided[pack.Focus.ID] {
				return nil, nil, fmt.Errorf("delta synthesis omitted module focus %q", pack.Focus.ID)
			}
			evidenceByFocus[pack.Focus.ID] = deltaRes.Evidence[pack.Focus.ID].Clone()
		}
	} else {
		fullRes := batchResult.Full
		if fullRes == nil {
			fullRes = &analyzer.AnalyzeCurrentCodebaseBatchResult{}
		}
		for _, focusRes := range fullRes.Focuses {
			pack, ok := packByID[focusRes.EvidenceFocus.ID]
			if !ok && focusRes.EvidenceFocus.Name != "" {
				pack, ok = packByName[focusRes.EvidenceFocus.Name]
			}
			if !ok && len(job.packs) == 1 {
				pack = job.packs[0]
				ok = true
			}
			if !ok {
				return nil, nil, fmt.Errorf("module synthesis returned unknown focus %q", focusRes.EvidenceFocus.ID)
			}
			patternsByFocus[pack.Focus.ID] = append(patternsByFocus[pack.Focus.ID], focusRes.Patterns...)
			evidenceByFocus[pack.Focus.ID] = focusRes.Evidence.Clone()
		}
	}

	// 本地确定性校验，零额外 Agent 调用。
	var allVerified []domain.Pattern
	for _, pack := range job.packs {
		rawCandidates := patternsByFocus[pack.Focus.ID]
		if len(rawCandidates) == 0 {
			continue
		}
		semanticCandidates := make([]domain.Pattern, 0, len(rawCandidates))
		for _, candidate := range rawCandidates {
			candidate = alignPatternModuleScope(candidate, pack.Module.Path)
			if candidate.IsSemanticKnowledge() {
				semanticCandidates = append(semanticCandidates, candidate)
			}
		}
		if len(semanticCandidates) == 0 {
			continue
		}
		reviewed := semanticCandidates
		if cont.PatternNormSvc != nil {
			reviewed, err = cont.PatternNormSvc.ReviewCurrentKnowledge(batchCtx, patternnorm.ReviewRequest{
				ProjectName:  projectName,
				RootPath:     root,
				Language:     language,
				RuntimeLabel: fmt.Sprintf("module-batch-%03d-%s", job.number, pack.Focus.ID),
				Focus:        pack.Focus,
				Candidates:   semanticCandidates,
				Evidence:     evidenceByFocus[pack.Focus.ID],
				UserContext:  opts.userContext,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("review module %s knowledge: %w", pack.Module.Path, err)
			}
		}
		verified := verifySupplementPatterns(reviewed, job.input)
		allVerified = append(allVerified, verified...)
	}

	return allVerified, retiredIDs, nil
}

// alignPatternModuleScope 将模块合成产出的模式归属到稳定的模块路径，
// 确保 generator 生成干净稳定的 references/modules/<module>.md 而非散落叶子目录。
func alignPatternModuleScope(pattern domain.Pattern, modPath string) domain.Pattern {
	if modPath == "" || modPath == "." {
		return pattern
	}
	scope := normalizeModuleRelPath(pattern.ScopePath)
	if scope == "" || scope == modPath || strings.HasPrefix(scope, modPath+"/") {
		pattern.ScopePath = modPath
	}
	return pattern
}

// inferLanguageFromIndex 在项目配置语言为 unknown/空时，从索引文件或模板后缀推导通用项目语言（如 template）。
func inferLanguageFromIndex(index *codegraph.Index, fallback string) string {
	if index != nil {
		langCounts := make(map[string]int)
		bestLang := ""
		bestCount := 0
		for _, f := range index.Files {
			lang := strings.ToLower(strings.TrimSpace(f.Language))
			if lang == "" || lang == "yaml" || lang == "json" || lang == "toml" || lang == "xml" {
				continue
			}
			langCounts[lang]++
			if langCounts[lang] > bestCount || (langCounts[lang] == bestCount && lang < bestLang) {
				bestLang = lang
				bestCount = langCounts[lang]
			}
		}
		if bestLang != "" {
			return bestLang
		}
		tplCount := 0
		protoCount := 0
		for _, p := range index.Unindexed {
			if sourcecode.IsTemplateSource(p) {
				tplCount++
			} else if strings.EqualFold(filepath.Ext(p), ".proto") {
				protoCount++
			}
		}
		if tplCount > 0 && tplCount >= protoCount {
			return "template"
		}
		if protoCount > 0 {
			return "protobuf"
		}
	}
	if strings.TrimSpace(fallback) != "" {
		return fallback
	}
	return "unknown"
}
