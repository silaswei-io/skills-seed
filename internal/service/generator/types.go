package generator

import (
	"context"
	"sync"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
)

// GenerateProjectStepTotal 定义单项目 Skill 生成流程的进度步骤总数。
const GenerateProjectStepTotal = 4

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

// directoryOverviewRow 描述 SKILL.md 核心目录速览表中的单行记录。
type directoryOverviewRow struct {
	Path      string
	FileCount int
	Summary   string
}

// inlineReusableEntry 描述核心可复用能力入口（用于 SKILL.md 内联表及 references/entries.md 完整契约）。
type inlineReusableEntry struct {
	Name          string
	Location      string
	Guidance      string // 表格列精简复用指引（<=140 字符）
	Description   string // 完整功能说明（BusinessMethod.Description），零丢失呈现于契约详情
	Usage         string // 完整使用场景（BusinessMethod.Usage），超长截断时完整呈现于契约详情
	Function      string
	Prerequisites string
	Returns       string
	Module        string
	Type          string
}

// HasExtraUsage 判断完整使用场景是否因长度截断而未在精简 Guidance 列中完整展示。
func (e inlineReusableEntry) HasExtraUsage() bool {
	return e.Usage != "" && e.Usage != e.Guidance
}

// HasContractDetail 判断该能力入口是否包含需要在契约详情中无损呈现的信息。
func (e inlineReusableEntry) HasContractDetail() bool {
	return e.Function != "" ||
		e.Description != "" ||
		e.HasExtraUsage() ||
		e.Prerequisites != "" ||
		e.Returns != ""
}

// patternAnchor 描述模式与约束关联的源码锚点（保留完整位置、符号名与类型元数据）。
type patternAnchor struct {
	Location string
	Symbol   string
	Kind     string
}

// inlineConstraintItem 描述 SKILL.md 中内联的高风险边界或关键业务约束。
// 当 references/constraints.md 因体量过小合并回 SKILL.md 时，保留全部模式与完整描述、锚点、范围、规则与反例。
type inlineConstraintItem struct {
	Title               string
	Badge               string
	Summary             string
	Description         string // 硬约束同时具备 Rule 与 Description 时保留的完整上下文说明
	Scope               string
	Anchors             []patternAnchor
	Rule                string
	BadExample          string
	HardConstraint      bool
	HighRiskOperational bool
}

// referencePatternGroup 描述 references/constraints.md 中按分类组织的模式与约束分组。
type referencePatternGroup struct {
	Title string
	Items []referencePatternItem
}

// referencePatternItem 描述 references/constraints.md 中的单条完整约束/模式记录。
type referencePatternItem struct {
	Title               string
	Badge               string
	Statement           string
	Description         string // 硬约束同时具备 Rule 与 Description 时保留的完整上下文说明
	Rule                string
	BadExample          string
	Scope               string
	Locations           []patternAnchor
	HardConstraint      bool
	HighRiskOperational bool
}

// profileOverviewSection 保留已持久化 ProjectProfile 中的架构与依赖摘要（仅当非空时渲染）。
type profileOverviewSection struct {
	Architecture      string
	Frameworks        []string
	Dependencies      []string
	ConfigPatterns    []string
	FrameworkPatterns []string
	DataFlow          string
	DependencyGraph   string
	Layers            []domain.ArchitectureLayer
	KeyModules        []domain.ModuleInfo
}

// skillTemplateData 是单仓扁平化 SKILL.md 的模板视图模型。
type skillTemplateData struct {
	ProgramVersion           string
	SkillsTemplatesHash      string
	ProjectName              string
	SkillName                string
	SkillDescription         string
	Language                 string
	LastUpdated              string
	PatternCount             int
	HasKnowledge             bool
	ProjectPositioning       string
	CommandRules             []domain.EngineeringRule
	RuleReferences           []RuleReference
	WorkflowReferences       []WorkflowReference
	AuthorityPaths           []string
	DirectoryOverview        []directoryOverviewRow
	HasDirectoryFileCounts   bool
	ReusableEntries          []inlineReusableEntry
	RemainingReusableCount   int
	HasEntriesDoc            bool
	InlineEntriesBody        string // entries.md 落入微文件阈值时由同源 entries 模板无损渲染的契约正文
	Constraints              []inlineConstraintItem
	RemainingConstraintCount int
	HasConstraintsDoc        bool
	InlineArchitectureBody   string // architecture.md 落入微文件阈值时由同源 architecture 模板无损渲染的正文
	InlineIDLContracts       string // idl-contracts.md 落入微文件阈值时同源无损内联正文
	InlineBindingsSummary    string // bindings-summary.md 落入微文件阈值时同源无损内联正文
	HasNavigation            bool
	IndexedFiles             int
	UnindexedFiles           int
	IndexedSymbols           int
	SkippedBindingFiles      int
	HasBindingsSummary       bool // 仅当 references/bindings-summary.md 实际独立落盘时为 true
	References               []skills.ReferenceItem
}

// projectEntriesTemplateData 是单仓能力入口完整清单 references/entries.md 的模板视图模型。
type projectEntriesTemplateData struct {
	ProjectName             string
	Language                string
	LastUpdated             string
	Inlined                 bool // true 时作为同源内联正文嵌入 SKILL.md（仅输出契约详情，复用同一模板）
	OverflowReusableEntries []inlineReusableEntry
	AllEntryContracts       []inlineReusableEntry
}

// HasContent 判断 references/entries.md 是否存在值得落盘的实质内容，避免生成空壳文件。
func (d projectEntriesTemplateData) HasContent() bool {
	return len(d.OverflowReusableEntries) > 0 || len(d.AllEntryContracts) > 0
}

// projectConstraintsTemplateData 是单仓业务约束与模式详情 references/constraints.md 的模板视图模型。
type projectConstraintsTemplateData struct {
	ProjectName   string
	Language      string
	LastUpdated   string
	PatternGroups []referencePatternGroup
}

// HasContent 判断 references/constraints.md 是否存在值得落盘的实质内容，避免生成空壳文件。
func (d projectConstraintsTemplateData) HasContent() bool {
	return len(d.PatternGroups) > 0
}

// projectArchitectureTemplateData 是单仓架构、权威规范与工程文档 references/architecture.md 的模板视图模型。
type projectArchitectureTemplateData struct {
	ProjectName       string
	Language          string
	LastUpdated       string
	Inlined           bool // true 时作为同源内联章节嵌入 SKILL.md，完整保留全部 Layer/Module/RepoDocs 字段
	EngineeringRules  []domain.EngineeringRule
	AuthorityCoverage []domain.AuthorityCoverage
	AuthorityPaths    []string
	RuleReferences    []RuleReference
	ProfileOverview   *profileOverviewSection
	RepoDocs          repoDocsIndex
}

// HasContent 判断 references/architecture.md 是否存在值得落盘的实质内容，避免生成空壳文件。
func (d projectArchitectureTemplateData) HasContent() bool {
	return len(d.EngineeringRules) > 0 ||
		len(d.AuthorityCoverage) > 0 ||
		d.ProfileOverview != nil ||
		!d.RepoDocs.Empty()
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
