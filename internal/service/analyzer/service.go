// Package analyzer 提供代码分析服务
//
// 本包实现项目结构分析和当前代码学习上下文分析功能
//   - AnalyzeProject: 分析项目结构和特点
//   - AnalyzeCurrentCodebaseBatch: 用独立 runtime 调用提取模式
//   - AnalyzeCurrentDeltaBatch: 基于当前源码和既有知识判断变化
//
// 服务职责
//   - 调用 AI Agent 进行代码分析
//   - 转换领域模型和 Agent 模型
//   - 包装错误为领域错误
package analyzer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// AnalyzerService 代码分析服务
// 职责：分析代码、提取模式、分析项目结构
type AnalyzerService struct {
	agent              agent.Agent
	configRepo         config.Reader
	symbolResolver     sourcecode.Resolver
	maintainedGuidance maintained.Provider
}

// NewAnalyzerService 创建分析服务
func NewAnalyzerService(ag agent.Agent, configRepo config.Reader, guidance ...maintained.Provider) *AnalyzerService {
	runtime := codegraph.DefaultRuntime
	if configRepo != nil {
		runtime = configRepo.GetCodeGraphConfig().EffectiveRuntime()
	}
	svc := &AnalyzerService{
		agent:          ag,
		configRepo:     configRepo,
		symbolResolver: sourcecode.NewResolver(runtime),
	}
	if len(guidance) > 0 {
		svc.maintainedGuidance = guidance[0]
	}
	return svc
}

func (s *AnalyzerService) loadMaintainedGuidance(ctx context.Context) (maintained.Snapshot, error) {
	return s.maintainedGuidance.LoadWithContext(ctx)
}

type AnalyzeCurrentEvidenceFocus struct {
	EvidenceFocus domain.EvidenceFocus
	FocusAbsPaths []string
}

type AnalyzeCurrentCodebaseBatchOptions struct {
	RuntimeLabel      string
	SharedContextPath string
	LearningMode      config.LearningMode
	ChangeProfile     string
	RunContext        *CodebaseRunContext
	Focuses           []AnalyzeCurrentEvidenceFocus
}

type AnalyzeCurrentEvidenceResult struct {
	Evidence                  domain.LearningEvidence
	EvidenceFocus             domain.EvidenceFocus
	Patterns                  []domain.Pattern
	ProfileRefreshRecommended agent.ProfileRefreshRecommendation
}

type AnalyzeCurrentCodebaseBatchResult struct {
	Focuses      []AnalyzeCurrentEvidenceResult
	Conversation agent.Conversation
}

type AnalyzeCurrentDeltaFocus struct {
	EvidenceFocus   domain.EvidenceFocus
	FocusAbsPaths   []string
	RelatedPatterns []domain.Pattern
}

type AnalyzeCurrentDeltaBatchOptions struct {
	RuntimeLabel      string
	SharedContextPath string
	LearningMode      config.LearningMode
	ChangeProfile     string
	RunContext        *CodebaseRunContext
	Focuses           []AnalyzeCurrentDeltaFocus
}

type AnalyzeCurrentDeltaBatchResult struct {
	Evidence                  map[string]domain.LearningEvidence
	Changes                   []domain.KnowledgeChange
	ProfileRefreshRecommended agent.ProfileRefreshRecommendation
}

func (s *AnalyzerService) AnalyzeCurrentCodebaseBatch(ctx context.Context, projectRoot, projectName, language string, opts AnalyzeCurrentCodebaseBatchOptions) (*AnalyzeCurrentCodebaseBatchResult, error) {
	startedAt := time.Now()
	runContext := opts.RunContext
	if runContext == nil {
		var err error
		runContext, err = s.BuildCodebaseRunContext(ctx, projectRoot, language, AnalyzeCodebaseOptions{})
		if err != nil {
			return nil, err
		}
	}

	focuses := make([]agent.AnalyzeCurrentEvidenceFocus, 0, len(opts.Focuses))
	focusByID := make(map[string]domain.EvidenceFocus, len(opts.Focuses))
	focusByName := make(map[string]domain.EvidenceFocus, len(opts.Focuses))
	for _, focus := range opts.Focuses {
		focusPaths := projectpath.Relative(projectRoot, focus.FocusAbsPaths)
		evidencePaths := append(append([]string(nil), focusPaths...), focus.EvidenceFocus.RelatedPaths...)
		focuses = append(focuses, agent.AnalyzeCurrentEvidenceFocus{
			EvidenceFocus: focus.EvidenceFocus,
			FocusPaths:    focusPaths,
			SampleFiles:   filterSampleFilesByFocus(runContext.SampleFiles, evidencePaths),
		})
		focusByID[focus.EvidenceFocus.ID] = focus.EvidenceFocus
		focusByName[focus.EvidenceFocus.Name] = focus.EvidenceFocus
	}
	guidance, err := s.loadMaintainedGuidance(ctx)
	if err != nil {
		return nil, fmt.Errorf("load user-maintained learning guidance: %w", err)
	}

	agentReq := &agent.AnalyzeCurrentCodebaseBatchRequest{
		ProjectName:        projectName,
		RootPath:           projectRoot,
		Language:           language,
		LearningMode:       opts.LearningMode,
		RuntimeLabel:       opts.RuntimeLabel,
		SharedContextPath:  opts.SharedContextPath,
		Focuses:            focuses,
		Structure:          runContext.ProjectStructure,
		MainFiles:          append([]string(nil), runContext.MainFiles...),
		UserContext:        runtimecontext.UserContext(ctx),
		MaintainedGuidance: guidance,
		ChangeProfile:      opts.ChangeProfile,
		StructuralContext:  "",
	}

	structuralContext, err := s.collectStructuralContext(ctx, projectRoot, structuralContextRequest{
		SeedPaths: batchSeedPaths(focuses, runContext.MainFiles),
	})
	if err != nil {
		return nil, err
	}
	agentReq.StructuralContext = structuralContext

	result, err := s.agent.AnalyzeCurrentCodebaseBatch(ctx, agentReq)
	if err != nil {
		logger.DiagnosticError(i18n.Get("LoggerDiagnosticOperationFailed"),
			"operation", "analyzer.analyze_current_codebase_batch",
			"duration", time.Since(startedAt),
			"error", err,
		)
		return nil, domain.NewDomainError(domain.ErrAIService, i18n.Get("AnalyzerAnalyzeCodebaseFailed"), err)
	}
	if agent.CurrentLearningSupplement(ctx) != nil && result != nil && strings.EqualFold(strings.TrimSpace(result.Assessment), "unresolved") {
		return nil, fmt.Errorf("source analysis returned assessment %q: %w", result.Assessment, agent.ErrSupplementUnresolved)
	}
	if err := agent.RequireResult(result, "AnalyzeCurrentCodebaseBatch"); err != nil {
		return nil, domain.NewDomainError(domain.ErrAIService, i18n.Get("AnalyzerAnalyzeCodebaseFailed"), err)
	}

	mergedResults := make(map[string]agent.AnalyzeCurrentEvidenceResult, len(opts.Focuses))
	for _, focusResult := range result.Focuses {
		focus, ok := resolveBatchResultFocus(focusResult, focusByID, focusByName)
		if !ok && len(opts.Focuses) == 1 {
			focus = opts.Focuses[0].EvidenceFocus
			ok = true
		}
		if !ok {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("AnalyzerAnalyzeBatchUnknownFocus", map[string]interface{}{"Focus": focusResult.FocusID}))
		}
		existing := mergedResults[focus.ID]
		if existing.FocusID == "" {
			existing.FocusID = focus.ID
			existing.FocusName = focus.Name
		}
		existing.Patterns = append(existing.Patterns, focusResult.Patterns...)
		if focusResult.ProfileRefreshRecommended.Needed {
			existing.ProfileRefreshRecommended = focusResult.ProfileRefreshRecommended
		}
		mergedResults[focus.ID] = existing
	}
	for _, requested := range opts.Focuses {
		if _, ok := mergedResults[requested.EvidenceFocus.ID]; !ok {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("AnalyzerAnalyzeBatchOmittedFocus", map[string]interface{}{"Focus": requested.EvidenceFocus.ID}))
		}
	}
	allPatterns := make([]domain.Pattern, 0)
	for _, result := range mergedResults {
		allPatterns = append(allPatterns, result.Patterns...)
	}
	validator, err := newCurrentPatternValidator(ctx, projectRoot, allPatterns, s.symbolResolver)
	if err != nil {
		return nil, err
	}
	out := make([]AnalyzeCurrentEvidenceResult, 0, len(opts.Focuses))
	for index, requested := range opts.Focuses {
		focusResult := mergedResults[requested.EvidenceFocus.ID]
		patterns := validator.validatePatterns(focusResult.Patterns)
		out = append(out, AnalyzeCurrentEvidenceResult{
			Evidence:                  learningEvidence(focuses[index].SampleFiles, structuralContext),
			EvidenceFocus:             requested.EvidenceFocus,
			Patterns:                  patterns,
			ProfileRefreshRecommended: focusResult.ProfileRefreshRecommended,
		})
	}
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "analyzer.analyze_current_codebase_batch",
		"duration", time.Since(startedAt),
		"focuses_count", len(out),
	)
	return &AnalyzeCurrentCodebaseBatchResult{Focuses: out, Conversation: result.Conversation}, nil
}

func learningEvidence(files []agent.SampleFile, structuralContext string) domain.LearningEvidence {
	evidence := domain.LearningEvidence{StructuralContext: structuralContext}
	for _, file := range files {
		evidence.SourcePaths = append(evidence.SourcePaths, file.Path)
	}
	return evidence
}

func resolveBatchResultFocus(result agent.AnalyzeCurrentEvidenceResult, byID, byName map[string]domain.EvidenceFocus) (domain.EvidenceFocus, bool) {
	if focus, ok := byID[result.FocusID]; ok {
		return focus, true
	}
	if result.FocusName != "" {
		if focus, ok := byName[result.FocusName]; ok {
			return focus, true
		}
	}
	return domain.EvidenceFocus{}, false
}

// GetProjectStructure 获取项目目录结构
func (s *AnalyzerService) GetProjectStructure(projectRoot string) (string, error) {
	startedAt := time.Now()
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationStart"),
		"operation", "analyzer.get_project_structure",
		"project_root", projectRoot,
	)

	var structure strings.Builder
	selectionPolicy := fileanalysis.NewConfiguredSelectionPolicy(s.configRepo, projectRoot)
	err := filepath.Walk(projectRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// 获取相对路径
		relPath, err := filepath.Rel(projectRoot, path)
		if err != nil {
			return nil
		}
		relPath = filepath.ToSlash(relPath)
		if relPath == "." {
			structure.WriteString(".\n")
			return nil
		}
		if selectionPolicy.IsExcluded(relPath) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// 只显示前3层
		depth := strings.Count(relPath, "/")
		if depth > 3 {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// 添加缩进
		indent := strings.Repeat("  ", depth)
		structure.WriteString(indent)
		if info.IsDir() {
			structure.WriteString("[dir] ")
		} else {
			structure.WriteString("[file] ")
		}
		structure.WriteString(info.Name())
		structure.WriteString("\n")

		return nil
	})

	if err != nil {
		logger.DiagnosticError(i18n.Get("LoggerDiagnosticOperationFailed"),
			"operation", "analyzer.get_project_structure.walk",
			"duration", time.Since(startedAt),
			"error", err,
		)
		return "", err
	}

	result := structure.String()
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "analyzer.get_project_structure",
		"method", "walk",
		"duration", time.Since(startedAt),
		"output_length", len(result),
	)

	return result, nil
}

// FindMainFiles 查找主要入口文件
func (s *AnalyzerService) FindMainFiles(projectRoot string) []string {
	startedAt := time.Now()
	var mainFiles []string

	// 常见的主入口文件模式
	patterns := []string{
		"main.go",
		"cmd/*/main.go",
		"cmd/*/*/main.go",
		"command/*/main.go",
		"command/*/*/main.go",
		"index.js",
		"index.ts",
		"app.js",
		"app.py",
		"main.py",
	}

	for _, pattern := range patterns {
		matches, err := filepath.Glob(filepath.Join(projectRoot, pattern))
		if err == nil {
			for _, match := range matches {
				relPath, _ := filepath.Rel(projectRoot, match)
				mainFiles = append(mainFiles, relPath)
			}
		}
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "analyzer.find_main_files",
		"project_root", projectRoot,
		"duration", time.Since(startedAt),
		"main_files_count", len(mainFiles),
	)

	return mainFiles
}

// AnalyzeCodebaseOptions 控制当前代码学习如何收集上下文。
type AnalyzeCodebaseOptions struct {
	FocusPaths         []string
	RuntimeLabel       string
	EvidenceFocus      domain.EvidenceFocus
	LearningMode       config.LearningMode
	SelectedFiles      []domain.FileInfo
	SelectedFilesSet   bool
	KnownPatternsJSON  string
	KnownPatternsCount int
	RunContext         *CodebaseRunContext
}

// CodebaseRunContext 保存一次 learn current 运行内可复用的代码库上下文。
type CodebaseRunContext struct {
	ProjectStructure string
	MainFiles        []string
	SampleFiles      []agent.SampleFile
}

// BuildCodebaseRunContext 预收集 learn current 中多个证据焦点可复用的上下文。
func (s *AnalyzerService) BuildCodebaseRunContext(ctx context.Context, projectRoot, language string, opts AnalyzeCodebaseOptions) (*CodebaseRunContext, error) {
	var structure string
	var mainFiles []string
	var sampleFiles []agent.SampleFile
	if agent.CurrentLearningSupplement(ctx) == nil {
		structure, _ = s.GetProjectStructure(projectRoot)
		mainFiles = s.FindMainFiles(projectRoot)
		sampleFiles = s.collectSampleFilesFromRoots(projectRoot, opts.FocusPaths, language)
	}
	focusPaths := projectpath.Relative(projectRoot, opts.FocusPaths)
	if opts.SelectedFilesSet || len(opts.SelectedFiles) > 0 || len(focusPaths) == 0 {
		selectedFiles := append([]domain.FileInfo(nil), opts.SelectedFiles...)
		if len(selectedFiles) == 0 && !opts.SelectedFilesSet {
			selection, selectErr := fileanalysis.SelectFiles(fileanalysis.SelectOptions{
				Root:          projectRoot,
				Policy:        fileanalysis.NewConfiguredSelectionPolicy(s.configRepo, projectRoot),
				FocusAbsPaths: opts.FocusPaths,
			})
			if selectErr != nil {
				return nil, selectErr
			}
			selectedFiles = selection.Files
		}
		sampleFiles = sampleFilesFromFileInfos(selectedFiles)
	}
	return &CodebaseRunContext{
		ProjectStructure: structure,
		MainFiles:        append([]string(nil), mainFiles...),
		SampleFiles:      append([]agent.SampleFile(nil), sampleFiles...),
	}, nil
}

func sampleFilesFromFileInfos(files []domain.FileInfo) []agent.SampleFile {
	samples := make([]agent.SampleFile, 0, len(files))
	for _, file := range files {
		samples = append(samples, agent.SampleFile{Path: file.Path})
	}
	return samples
}

func batchSeedPaths(focuses []agent.AnalyzeCurrentEvidenceFocus, mainFiles []string) []string {
	seen := make(map[string]bool)
	var paths []string
	add := func(path string) {
		path = normalizeRelPath(path)
		if path == "" || seen[path] {
			return
		}
		seen[path] = true
		paths = append(paths, path)
	}
	for _, path := range mainFiles {
		add(path)
	}
	for _, focus := range focuses {
		for _, path := range focus.FocusPaths {
			add(path)
		}
		for _, file := range focus.SampleFiles {
			add(file.Path)
		}
	}
	sort.Strings(paths)
	return paths
}

func filterSampleFilesByFocus(files []agent.SampleFile, focusPaths []string) []agent.SampleFile {
	out := make([]agent.SampleFile, 0, len(files))
	for _, file := range files {
		if pathInFocus(file.Path, focusPaths) {
			out = append(out, file)
		}
	}
	return out
}

func pathInFocus(path string, focusPaths []string) bool {
	path = normalizeRelPath(path)
	if path == "" {
		return false
	}
	if len(focusPaths) == 0 {
		return true
	}
	for _, focus := range focusPaths {
		focus = normalizeRelPath(focus)
		if focus == "" {
			continue
		}
		if path == focus || strings.HasPrefix(path, focus+"/") {
			return true
		}
	}
	return false
}

func normalizeRelPath(path string) string {
	return pathx.CleanRelative(path)
}

func (s *AnalyzerService) collectSampleFilesFromRoots(projectRoot string, scanRoots []string, language string) []agent.SampleFile {
	startedAt := time.Now()
	extensions := sampleFileExtensions(language)

	var files []agent.SampleFile
	seenFiles := make(map[string]bool)
	selectionPolicy := fileanalysis.NewConfiguredSelectionPolicy(s.configRepo, projectRoot)
	if len(scanRoots) == 0 {
		scanRoots = []string{projectRoot}
	}

	for _, scanRoot := range scanRoots {
		if scanRoot == "" {
			continue
		}

		selection, err := fileanalysis.SelectFiles(fileanalysis.SelectOptions{
			Root:          projectRoot,
			Policy:        selectionPolicy,
			FocusAbsPaths: []string{scanRoot},
		})
		if err != nil {
			logger.DiagnosticError(i18n.Get("LoggerDiagnosticOperationFailed"),
				"operation", "analyzer.collect_sample_files",
				"duration", time.Since(startedAt),
				"scan_root", scanRoot,
				"error", err,
			)
			continue
		}

		for _, selected := range selection.Files {
			relPath := filepath.ToSlash(selected.Path)
			if seenFiles[relPath] || !matchesAnySuffix(relPath, extensions) {
				continue
			}
			absPath := filepath.Join(projectRoot, filepath.FromSlash(relPath))
			info, err := os.Stat(absPath)
			if err != nil || info.Size() == 0 {
				continue
			}
			files = append(files, agent.SampleFile{
				Path: relPath,
			})
			seenFiles[relPath] = true

			logger.Diagnostic(i18n.Get("LoggerAnalyzerSampleFileCollected"), "file", relPath, "size", info.Size())
		}
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "analyzer.collect_sample_files",
		"project_root", projectRoot,
		"language", language,
		"extensions", strings.Join(extensions, ","),
		"scan_roots_count", len(scanRoots),
		"duration", time.Since(startedAt),
		"sample_files_count", len(files),
	)

	return files
}

func sampleFileExtensions(language string) []string {
	switch language {
	case "go":
		return []string{".go"}
	case "typescript":
		return []string{".ts", ".tsx"}
	case "javascript":
		return []string{".js", ".jsx"}
	case "python":
		return []string{".py"}
	case "java":
		return []string{".java"}
	default:
		return nil
	}
}

func matchesAnySuffix(path string, suffixes []string) bool {
	if len(suffixes) == 0 {
		return true
	}
	for _, suffix := range suffixes {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

func focusedStructure(focusPaths []string) string {
	var b strings.Builder
	b.WriteString("Focused scan paths:\n")
	for _, path := range focusPaths {
		b.WriteString("- ")
		b.WriteString(path)
		b.WriteByte('\n')
	}

	parentPaths := focusedParentPaths(focusPaths)
	if len(parentPaths) > 0 {
		b.WriteString("\nFocused path parents:\n")
		for _, path := range parentPaths {
			b.WriteString("- ")
			b.WriteString(path)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func focusedParentPaths(focusPaths []string) []string {
	seen := make(map[string]bool)
	var parents []string
	for _, path := range focusPaths {
		path = strings.TrimSpace(filepath.ToSlash(path))
		path = strings.Trim(path, "/")
		if path == "" || path == "." {
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(path))
		for dir != "." && dir != "/" && dir != "" {
			if !seen[dir] {
				seen[dir] = true
				parents = append(parents, dir)
			}
			next := filepath.ToSlash(filepath.Dir(dir))
			if next == dir {
				break
			}
			dir = next
		}
	}
	sort.Strings(parents)
	return parents
}
