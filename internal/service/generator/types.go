package generator

import (
	"context"
	"sync"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
)

const GenerateProjectStepTotal = 5

type GenerateProgressHooks struct {
	OnStepStart    func(label string)
	OnStepUpdate   func(label string)
	OnStepComplete func(label string)
}

// PrecomputedScan 保存学习阶段已经刷新的导航索引与文件变更快照，供 sync 生成阶段直接复用。
type PrecomputedScan struct {
	NavigationIndex *codegraph.Index
	NavigationHash  string
	FileChanges     *fileanalysis.FileChanges
}

// ScanCollector 在同一次 sync 的学习与生成阶段间安全传递预计算扫描结果，避免污染值语义请求结构。
type ScanCollector struct {
	mu   sync.Mutex
	scan *PrecomputedScan
}

// Record 记录最新的预计算扫描结果。
func (c *ScanCollector) Record(scan *PrecomputedScan) {
	if c == nil || scan == nil {
		return
	}
	c.mu.Lock()
	c.scan = scan
	c.mu.Unlock()
}

// Latest 返回最近记录的预计算扫描结果。
func (c *ScanCollector) Latest() *PrecomputedScan {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scan
}

type precomputedScanKey struct{}
type scanCollectorKey struct{}

// WithScanCollector 创建并注入本次运行的扫描结果收集器。
func WithScanCollector(ctx context.Context) (context.Context, *ScanCollector) {
	collector := &ScanCollector{}
	return context.WithValue(ctx, scanCollectorKey{}, collector), collector
}

// RecordPrecomputedScan 将学习阶段产出的扫描结果写入上下文收集器（若存在）。
func RecordPrecomputedScan(ctx context.Context, scan *PrecomputedScan) {
	if ctx == nil || scan == nil {
		return
	}
	if collector, ok := ctx.Value(scanCollectorKey{}).(*ScanCollector); ok && collector != nil {
		collector.Record(scan)
	}
}

// WithPrecomputedScan 将学习阶段已刷新的扫描结果注入上下文。
func WithPrecomputedScan(ctx context.Context, scan *PrecomputedScan) context.Context {
	if scan == nil {
		return ctx
	}
	return context.WithValue(ctx, precomputedScanKey{}, scan)
}

// PrecomputedScanFromContext 从上下文读取可复用的学习扫描结果。
func PrecomputedScanFromContext(ctx context.Context) *PrecomputedScan {
	if ctx == nil {
		return nil
	}
	scan, _ := ctx.Value(precomputedScanKey{}).(*PrecomputedScan)
	return scan
}

// GenerateOptions 描述单次 Skill 生成的显式输入。
type GenerateOptions struct {
	Progress                 GenerateProgressHooks
	ProjectedRules           []domain.Rule
	WorkspaceRules           []domain.Rule // 命中当前子项目作用域的工作区级权威规则（生成指回根工作区技能 rules/*.md 的相对回链）。
	WorkspaceSkillOutputPath string        // 工作区根技能输出目录绝对路径，用于计算子项目 SKILL.md 到根技能 rules/*.md 的相对链接。
	WorkspaceProjectPath     string        // 当前子项目相对于工作区根的路径，用于收敛规则路径展示。
	NavigationIndex          *codegraph.Index
	NavigationHash           string
	FileChanges              *fileanalysis.FileChanges
}

type generationSummary struct {
	CategorySummaries map[string]categorySummary
}

type categorySummary struct {
	Category string
	Summary  string
	Patterns []string
}

type skillTemplateData struct {
	ProgramVersion         string
	SkillsTemplatesHash    string
	ProjectName            string
	SkillName              string
	SkillDescription       string
	ProjectPositioning     string
	Language               string
	HasNavigation          bool
	HasKnowledge           bool
	PatternCount           int
	LastUpdated            string
	IndexedFiles           int
	UnindexedFiles         int
	IndexedSymbols         int
	SkippedBindingFiles    int
	HasBindingsSummary     bool
	References             ReferenceAvailability
	AuthorityPaths         []string
	ModuleIndex            []moduleRetrievalRow
	ShelfCoreReferences    []skills.ReferenceItem
	ShelfPatternReferences []skills.ReferenceItem
	WorkflowReferences     []WorkflowReference
	RuleReferences         []RuleReference
	CommandRules           []domain.EngineeringRule
}

type categoryPatternTemplateData struct {
	Category          string
	Summary           string
	PatternObjects    []patternRenderModel
	ClaimGroups       []knowledge.ClaimGroup
	PatternCount      int
	LastUpdated       string
	CodeFenceLanguage string
	RelatedReferences []PatternReferenceLink
}

type businessIndexTemplateData struct {
	PatternCount      int
	LastUpdated       string
	Modules           []businessModuleGroup
	RelatedReferences []PatternReferenceLink
}

type businessDetailTemplateData struct {
	Category          string
	GroupTitle        string
	PatternObjects    []patternRenderModel
	RelatedPatterns   []moduleRelatedPattern
	UncoveredIndex    moduleCodeGraphIndex
	LastUpdated       string
	RelatedReferences []PatternReferenceLink
}

type projectOverviewTemplateData struct {
	domain.ProjectProfile
	OverviewReferences  []skills.ReferenceItem
	OverviewSummary     string
	ArchitectureSummary string
}

type profileReferenceTemplateData struct {
	domain.ProjectProfile
	HasBusinessPatterns bool
	CodeFenceLanguage   string
	BusinessMethodIndex businessMethodIndex
}

type moduleReferenceTemplateData struct {
	domain.ProjectProfile
	KeyModules []domain.ModuleInfo
}

type projectSpecTemplateData struct {
	domain.ProjectSpec
	References     ReferenceAvailability
	RuleReferences []RuleReference
	AuthorityPaths []string // 必须按实际适用范围读取的权威原文，不代表已提取或复核其内容。
}

type categoryReferenceMeta struct {
	Group       string
	Title       string
	Description string
}

type PatternReferenceLink struct {
	Title  string
	Path   string
	Reason string
}

type patternRenderModel struct {
	domain.Pattern
	HardConstraint      bool
	HighRiskOperational bool
	ReferencePath       string
}

func (p patternRenderModel) AllowsHardConstraint() bool {
	return p.HardConstraint
}

type ReferenceAvailability struct {
	Enabled         bool
	ProjectSpec     bool
	ProjectOverview bool
	BusinessMethods bool
	KeyModules      bool
}

type WorkflowReference struct {
	ID          string
	Name        string
	Path        string
	Description string
	Summary     string
	RouteTerms  []string
}

// RuleReference 描述 Skill 入口可路由的用户规则。
type RuleReference struct {
	ID               string
	Name             string
	Path             string
	Summary          string
	RouteTerms       []string
	AffectedProjects []string
	Paths            []string
}
