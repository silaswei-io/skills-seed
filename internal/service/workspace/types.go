package workspace

import (
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

// WorkspaceGenerateOptions 控制工作区根 skill 的生成行为。
type WorkspaceGenerateOptions struct {
	RootOutputPath string // 覆盖工作区根 skill 输出目录；为空时使用配置推导路径。
}

type workspaceSkillTemplateData struct {
	ProgramVersion          string
	SkillsTemplatesHash     string
	SkillName               string
	ProjectName             string
	WorkspaceName           string
	WorkspaceFacts          string
	ProjectCount            int
	Projects                []workspaceProjectTemplateData
	ProjectsWithNotes       []workspaceProjectTemplateData
	Shared                  []domain.WorkspacePath
	Contracts               []domain.WorkspacePath
	Infra                   []domain.WorkspacePath
	Dependencies            []domain.WorkspaceDependency
	ImpactRoutes            []domain.WorkspaceRoute
	Routing                 []domain.WorkspaceRoute
	Rules                   []domain.WorkspaceRule
	Guidance                []domain.WorkspaceRule
	ChangeOrder             []string
	ParallelGuidance        []domain.WorkspaceParallelGuidance
	LoadMultipleWhen        []domain.WorkspaceLoadMultipleSkill
	WorkflowReferences      []generator.WorkflowReference
	RuleReferences          []generator.RuleReference
	SiblingSkills           []workspacediscovery.SiblingSkill
	HasWorkspaceFacts       bool
	HasProjectNotes         bool
	HasCrossProjectRules    bool
	InlineCrossProjectRules string // cross-project-rules.md 落入微文件阈值时同源无损内联的正文
	HasShared               bool
	HasContracts            bool
	HasInfra                bool
	HasDependencies         bool
	HasImpactRoutes         bool
	HasRouting              bool
	HasRules                bool
	HasGuidance             bool
	HasChangeOrder          bool
	HasParallelGuidance     bool
	HasLoadMultipleWhen     bool
	HasWorkflowRefs         bool
	HasRuleRefs             bool
	HasSiblingSkills        bool
}

type workspaceProjectTemplateData struct {
	config.WorkspaceProjectConfig
	SkillName             string
	SkillPath             string
	ReferencePaths        []string
	HasReferences         bool
	SkillSummary          string
	Responsibility        string
	Frameworks            []string
	SelfManaged           bool
	SelfManagedConfigPath string
	UsesChildConfig       bool
	HasFrameworks         bool
}
