package agent

import (
	"context"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
)

// SampleFile 示例文件路径
type SampleFile struct {
	Path string // 文件路径
}

// AnalyzeCurrentCodebaseRequest 描述单个证据焦点的当前代码分析输入。
// 真实 agent provider 不再直接消费该请求；它只作为服务层和测试适配器的内部 DTO。
type AnalyzeCurrentCodebaseRequest struct {
	ProjectName           string
	RootPath              string
	Language              string
	RuntimeLabel          string
	EvidenceFocus         domain.EvidenceFocus
	FocusPaths            []string
	Structure             string
	StructurePath         string
	StructuralContext     string
	StructuralContextPath string
	MainFiles             []string
	SampleFiles           []SampleFile
	KnownPatternsJSON     string
	KnownPatternsPath     string
	KnownPatternsCount    int
	FileCount             int
	DirCount              int
	UserContext           string
	UserContextPath       string
	MaintainedGuidance    maintained.Snapshot
	LearningMode          config.LearningMode
	ChangeProfile         string
}

// AnalyzeCurrentCodebaseResult 描述单个证据焦点的当前代码分析结果。
type AnalyzeCurrentCodebaseResult struct {
	Patterns                  []domain.Pattern
	ProfileRefreshRecommended ProfileRefreshRecommendation
}

// AnalyzeCurrentEvidenceFocus 描述批量当前代码学习中的单个证据焦点输入。
type AnalyzeCurrentEvidenceFocus struct {
	EvidenceFocus domain.EvidenceFocus
	FocusPaths    []string
	SampleFiles   []SampleFile
}

// AnalyzeCurrentCodebaseBatchRequest 请求在一次 Agent 调用中分析多个证据焦点。
type AnalyzeCurrentCodebaseBatchRequest struct {
	ProjectName           string
	RootPath              string
	Language              string
	RuntimeLabel          string
	SharedContextPath     string
	Focuses               []AnalyzeCurrentEvidenceFocus
	Structure             string
	StructurePath         string
	StructuralContext     string
	StructuralContextPath string
	MainFiles             []string
	UserContext           string
	UserContextPath       string
	MaintainedGuidance    maintained.Snapshot
	LearningMode          config.LearningMode
	ChangeProfile         string
}

// AllowedCategories 返回提示词可展示的合法模式分类列表。
func (r *AnalyzeCurrentCodebaseBatchRequest) AllowedCategories() string {
	return domain.AllowedPatternCategoriesText()
}

// FocusIDs 返回本次源码分析必须逐一回执的证据焦点 ID。
func (r *AnalyzeCurrentCodebaseBatchRequest) FocusIDs() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, 0, len(r.Focuses))
	for _, focus := range r.Focuses {
		if id := strings.TrimSpace(focus.EvidenceFocus.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// AnalyzeCurrentEvidenceResult 是批量当前代码学习返回的单个证据焦点结果。
type AnalyzeCurrentEvidenceResult struct {
	FocusID                   string
	FocusName                 string
	Patterns                  []domain.Pattern
	ProfileRefreshRecommended ProfileRefreshRecommendation
}

// AnalyzeCurrentCodebaseBatchResult 是批量当前代码学习的结果。
type AnalyzeCurrentCodebaseBatchResult struct {
	// Assessment 区分证据已充分判断与仍有缺口；旧深度学习结果可省略。
	Assessment   string
	Focuses      []AnalyzeCurrentEvidenceResult
	Conversation Conversation
}

// AnalyzeCurrentDeltaFocus 描述增量学习中的当前源码证据和已有知识。
type AnalyzeCurrentDeltaFocus struct {
	EvidenceFocus   domain.EvidenceFocus
	FocusPaths      []string
	ContextFiles    []SampleFile
	RelatedPatterns []domain.Pattern
}

// AnalyzeCurrentDeltaBatchRequest 请求基于当前源码证据判断知识变化。
type AnalyzeCurrentDeltaBatchRequest struct {
	ProjectName           string
	RootPath              string
	Language              string
	RuntimeLabel          string
	SharedContextPath     string
	Focuses               []AnalyzeCurrentDeltaFocus
	Structure             string
	StructurePath         string
	StructuralContext     string
	StructuralContextPath string
	UserContext           string
	UserContextPath       string
	MaintainedGuidance    maintained.Snapshot
	LearningMode          config.LearningMode
	ChangeProfile         string
}

// AllowedCategories 返回提示词可展示的合法模式分类列表。
func (r *AnalyzeCurrentDeltaBatchRequest) AllowedCategories() string {
	return domain.AllowedPatternCategoriesText()
}

// FocusIDs 返回本次增量分析必须逐一回执的证据焦点 ID。
func (r *AnalyzeCurrentDeltaBatchRequest) FocusIDs() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, 0, len(r.Focuses))
	for _, focus := range r.Focuses {
		if id := strings.TrimSpace(focus.EvidenceFocus.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// AnalyzeCurrentDeltaBatchResult 是增量学习的结构化结果。
type AnalyzeCurrentDeltaBatchResult struct {
	// Assessment 区分证据已充分判断与仍有缺口；旧深度学习结果可省略。
	Assessment                string
	Changes                   []domain.KnowledgeChange
	ProfileRefreshRecommended ProfileRefreshRecommendation
}

// FocusAnalysisMode 表示当前焦点分析使用的材料模式。
type FocusAnalysisMode string

const (
	// FocusAnalysisModeFull 使用完整源码样本与结构上下文分析。
	FocusAnalysisModeFull FocusAnalysisMode = "full"
	// FocusAnalysisModeDelta 使用当前源码与相关既有知识分析。
	FocusAnalysisModeDelta FocusAnalysisMode = "delta"
)

// AnalyzeCurrentFocusInput 是 full/delta 共享的单个焦点输入。
type AnalyzeCurrentFocusInput struct {
	EvidenceFocus   domain.EvidenceFocus
	FocusPaths      []string
	SampleFiles     []SampleFile
	RelatedPatterns []domain.Pattern // 仅 delta 模式使用
}

// AnalyzeCurrentFocusBatchRequest 是统一的焦点分析请求；Mode 决定材料与契约。
type AnalyzeCurrentFocusBatchRequest struct {
	Mode                  FocusAnalysisMode
	ProjectName           string
	RootPath              string
	Language              string
	RuntimeLabel          string
	SharedContextPath     string
	Focuses               []AnalyzeCurrentFocusInput
	Structure             string
	StructurePath         string
	StructuralContext     string
	StructuralContextPath string
	MainFiles             []string
	UserContext           string
	UserContextPath       string
	MaintainedGuidance    maintained.Snapshot
	LearningMode          config.LearningMode
	ChangeProfile         string
}

// AllowedCategories 返回提示词可展示的合法模式分类列表。
func (r *AnalyzeCurrentFocusBatchRequest) AllowedCategories() string {
	return domain.AllowedPatternCategoriesText()
}

// FocusIDs 返回本次分析必须逐一回执的证据焦点 ID。
func (r *AnalyzeCurrentFocusBatchRequest) FocusIDs() []string {
	if r == nil {
		return nil
	}
	ids := make([]string, 0, len(r.Focuses))
	for _, focus := range r.Focuses {
		if id := strings.TrimSpace(focus.EvidenceFocus.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// AnalyzeCurrentFocusBatchResult 是统一焦点分析的结果信封。
// full 填充 Focuses；delta 填充 Changes；调用方按 Mode 读取对应字段。
type AnalyzeCurrentFocusBatchResult struct {
	Mode                      FocusAnalysisMode
	Focuses                   []AnalyzeCurrentEvidenceResult
	Changes                   []domain.KnowledgeChange
	Conversation              Conversation
	ProfileRefreshRecommended ProfileRefreshRecommendation
}

// NormalizePatternsRequest 请求把当前学习得到的候选模式合并为稳定的入库决策。
type NormalizePatternsRequest struct {
	ProjectName        string
	RootPath           string
	Language           string
	Candidates         []domain.Pattern
	RelatedPatterns    []domain.Pattern
	UserContext        string
	UserContextPath    string
	MaintainedGuidance maintained.Snapshot
}

// PatternNormalization 描述一个规范化后的模式及其来源归属。
type PatternNormalization struct {
	ID          string
	Name        string
	Category    string
	Description string
	Rule        string
	Confidence  float64
	SourceIDs   []string
}

// PatternDrop 描述一个不应入库的候选模式。
type PatternDrop struct {
	ID         string
	ReasonCode string
	Reason     string
}

// NormalizePatternsResult 是 AI 合并候选模式后的所有权决策。
type NormalizePatternsResult struct {
	Patterns []PatternNormalization
	Dropped  []PatternDrop
}

// ProfileRefreshRecommendation 描述是否需要额外刷新完整项目画像。
type ProfileRefreshRecommendation struct {
	Needed bool   `json:"needed"`
	Reason string `json:"reason,omitempty"`
}

// ProjectContext 描述资源优化时可读取的当前项目边界。
type ProjectContext struct {
	Name     string
	RootPath string
	Language string
	Mode     string
}

// InlinedContextFile 描述在纯 API 模式下随提示词内联的只读项目文件摘录。
type InlinedContextFile struct {
	Path      string
	Content   string
	Truncated bool
}

// OptimizeWorkflowRequest 请求把用户提供的内容整理为可执行工作流。
type OptimizeWorkflowRequest struct {
	Project         ProjectContext
	Name            string
	ExistingContent string
	Content         string
	Overwrite       bool
	SupportingFiles []InlinedContextFile
}

// OptimizeRuleRequest 请求在项目边界内润色用户提供的权威规则。
type OptimizeRuleRequest struct {
	Project          ProjectContext
	Name             string
	ExistingContent  string
	Content          string
	AffectedProjects []string
	Paths            []string
	Overwrite        bool
	SupportingFiles  []InlinedContextFile
}

// OptimizeContentResult 是资源优化后的正文和导航元数据。
type OptimizeContentResult struct {
	Content    string
	Summary    string
	RouteTerms []string
}

// ProjectAnalyzer 项目分析接口
type ProjectAnalyzer interface {
	// AnalyzeCurrentFocusBatch 是焦点分析的统一入口；Mode 选择 full 或 delta 材料与契约。
	AnalyzeCurrentFocusBatch(ctx context.Context, req *AnalyzeCurrentFocusBatchRequest) (*AnalyzeCurrentFocusBatchResult, error)
	AnalyzeCurrentCodebaseBatch(ctx context.Context, req *AnalyzeCurrentCodebaseBatchRequest) (*AnalyzeCurrentCodebaseBatchResult, error)
	AnalyzeCurrentDeltaBatch(ctx context.Context, req *AnalyzeCurrentDeltaBatchRequest) (*AnalyzeCurrentDeltaBatchResult, error)
	NormalizePatterns(ctx context.Context, req *NormalizePatternsRequest) (*NormalizePatternsResult, error)
}

// PatternNormalizer 优化当前学习候选模式归并。
type PatternNormalizer interface {
	NormalizePatterns(ctx context.Context, req *NormalizePatternsRequest) (*NormalizePatternsResult, error)
}

// ResourceOptimizer 整理用户维护的工作流和权威规则。
type ResourceOptimizer interface {
	OptimizeWorkflow(ctx context.Context, req *OptimizeWorkflowRequest) (*OptimizeContentResult, error)
	OptimizeRule(ctx context.Context, req *OptimizeRuleRequest) (*OptimizeContentResult, error)
}

// Agent AI Agent 接口（组合所有子接口）
type Agent interface {
	Name() string
	IsAvailable() bool
	ProjectAnalyzer
	ResourceOptimizer
}
