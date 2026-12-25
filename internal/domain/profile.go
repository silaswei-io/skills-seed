package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// ProjectProfile 是学习阶段沉淀的持久化项目级知识。
// 生成的参考文档会基于该画像渲染。
type ProjectProfile struct {
	ProjectName       string              `json:"project_name"`
	Language          string              `json:"language"`
	Frameworks        []string            `json:"frameworks"`
	Architecture      string              `json:"architecture"`
	Structure         string              `json:"structure"`
	CommonUtils       []UtilityFunction   `json:"common_utils"`
	KeyModules        []ModuleInfo        `json:"key_modules"`
	ConfigPatterns    []string            `json:"config_patterns"`
	Dependencies      []string            `json:"dependencies"`
	Layers            []ArchitectureLayer `json:"layers"`
	DependencyGraph   string              `json:"dependency_graph"`
	DataFlow          string              `json:"data_flow"`
	FrameworkPatterns []string            `json:"framework_patterns"`
	BusinessMethods   []BusinessMethod    `json:"business_methods"`
	EngineeringRules  []EngineeringRule   `json:"engineering_rules,omitempty"`
	AuthorityCoverage []AuthorityCoverage `json:"authority_coverage,omitempty"`
	AuthorityRevision string              `json:"authority_revision,omitempty"`
	Summary           string              `json:"summary"`
	GeneratedAt       string              `json:"generated_at"`
}

// EngineeringRule 描述来自权威工程知识文件或用户上下文的显式约束。
type EngineeringRule struct {
	Title         string   `json:"title"`
	Rule          string   `json:"rule"`
	Source        string   `json:"source"`
	Section       string   `json:"section,omitempty"`
	AppliesTo     []string `json:"applies_to,omitempty"`
	CommandPolicy string   `json:"command_policy,omitempty"`
	Evidence      []string `json:"evidence,omitempty"`
}

const (
	// CommandPolicyForbidden 表示权威规则禁止执行匹配命令。
	CommandPolicyForbidden = "forbidden"
	// CommandPolicyDescribeOnly 表示只能说明命令，不得执行。
	CommandPolicyDescribeOnly = "describe_only"
	// CommandPolicyRequiresAuthorization 表示必须取得用户当轮明确授权后才能执行。
	CommandPolicyRequiresAuthorization = "requires_authorization"
	// CommandPolicyAllowed 表示权威规则明确允许执行；仍受当前用户指令和运行环境约束。
	CommandPolicyAllowed = "allowed"
)

// AuthorityCoverage 记录一次画像同步纳入的权威输入文件及 Markdown 章节。
type AuthorityCoverage struct {
	Source   string   `json:"source"`
	Sections []string `json:"sections,omitempty"`
}

// IsRouteableBusinessMethod 判断能力入口是否具备未来 Agent 自主复用所需的完整契约，
// 并拦截包含“结构证据未给出/函数体未提供/语义未知”自白或纯重复 NewXxx 构造套话的低质卡片。
func IsRouteableBusinessMethod(method BusinessMethod) bool {
	if strings.TrimSpace(method.Name) == "" ||
		strings.TrimSpace(method.DisplayLocation()) == "" ||
		strings.TrimSpace(method.Function) == "" ||
		strings.TrimSpace(method.Description) == "" ||
		strings.TrimSpace(method.Usage) == "" ||
		strings.TrimSpace(method.Prerequisites) == "" ||
		strings.TrimSpace(method.Returns) == "" {
		return false
	}
	if hasMissingEvidenceAdmission(method) {
		return false
	}
	if isPureConstructorPrerequisiteTautology(method.Prerequisites) {
		return false
	}
	return true
}

// missingEvidenceMarkers 是合成阶段因缺失证据而产出的低价值占位自白片段（跨语言通用）。
var missingEvidenceMarkers = []string{
	"未在结构证据",
	"结构证据中未",
	"证据包未",
	"证据包中未",
	"本次证据包",
	"证据未给出",
	"证据中未给出",
	"证据中未说明",
	"函数体未提供",
	"未提供函数体",
	"实现体未提供",
	"包内未给出",
	"未给出细节",
	"未给出具体",
	"具体语义未",
	"具体含义未",
	"具体校验未知",
	"失败行为未知",
	"错误语义未知",
	"结构包未提供",
	"无返回值证据",
	"以源码为准",
	"以函数体为准",
	"function body not provided",
	"function body is not provided",
	"body is not provided",
	"not provided in the structural",
	"not shown in structural evidence",
	"not specified in structural evidence",
	"no return value evidence",
	"failure behavior is unknown",
}

func hasMissingEvidenceAdmission(method BusinessMethod) bool {
	for _, field := range []string{method.Description, method.Usage, method.Prerequisites, method.Returns} {
		lower := strings.ToLower(strings.TrimSpace(field))
		for _, marker := range missingEvidenceMarkers {
			if strings.Contains(lower, marker) {
				return true
			}
		}
	}
	return false
}

// isPureConstructorPrerequisiteTautology 拦截前置条件仅重复“通过 NewXxx 构造实例”而无任何实质业务前置约束的套话卡。
func isPureConstructorPrerequisiteTautology(prerequisites string) bool {
	trimmed := strings.TrimSpace(prerequisites)
	if trimmed == "" || !containsNewConstructorReference(trimmed) || !containsConstructorVerb(trimmed) {
		return false
	}
	clauses := splitPrerequisiteClauses(trimmed)
	if len(clauses) == 0 {
		return false
	}
	for _, clause := range clauses {
		c := strings.TrimSpace(clause)
		if c == "" {
			continue
		}
		if containsNewConstructorReference(c) || containsConstructorVerb(c) || isReceiverHolderFiller(c) {
			continue
		}
		if utf8.RuneCountInString(c) >= 5 {
			return false
		}
	}
	return true
}

func containsNewConstructorReference(text string) bool {
	for idx := 0; idx < len(text); {
		pos := strings.Index(text[idx:], "New")
		if pos < 0 {
			return false
		}
		abs := idx + pos
		if abs > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:abs])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
				idx = abs + 3
				continue
			}
		}
		after := abs + 3
		if after < len(text) {
			next, _ := utf8.DecodeRuneInString(text[after:])
			if next == '(' || unicode.IsUpper(next) {
				return true
			}
		}
		idx = after
	}
	return false
}

func containsConstructorVerb(text string) bool {
	lower := strings.ToLower(text)
	for _, verb := range []string{"构造", "初始化", "实例化", "constructed", "initialized", "instantiated"} {
		if strings.Contains(lower, verb) {
			return true
		}
	}
	return false
}

func isReceiverHolderFiller(clause string) bool {
	lower := strings.ToLower(strings.TrimSpace(clause))
	for _, filler := range []string{"持有", "实例", "对象", "receiver", "instance"} {
		if strings.Contains(lower, filler) && utf8.RuneCountInString(lower) <= 18 {
			return true
		}
	}
	return false
}

func splitPrerequisiteClauses(text string) []string {
	replacer := strings.NewReplacer(
		"；", "\n",
		";", "\n",
		"。", "\n",
		"，", "\n",
		",", "\n",
	)
	return strings.Split(replacer.Replace(text), "\n")
}

// ProjectSpec 是由项目画像和已学习模式生成的项目级开发规范
type ProjectSpec struct {
	ProjectID         string              `json:"project_id,omitempty"`
	ProjectName       string              `json:"project_name"`
	ScopePath         string              `json:"scope_path,omitempty"`
	WorkspaceRole     string              `json:"workspace_role,omitempty"`
	Language          string              `json:"language"`
	EngineeringRules  []EngineeringRule   `json:"engineering_rules,omitempty"`
	AuthorityCoverage []AuthorityCoverage `json:"authority_coverage,omitempty"`
	GeneratedAt       string              `json:"generated_at"`
}

// ArchitectureLayer 描述项目中的一个逻辑分层
type ArchitectureLayer struct {
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Responsibilities []string `json:"responsibilities"`
	Files            []string `json:"files"`
}

// UtilityFunction 描述项目中常用的工具函数
type UtilityFunction struct {
	Name        string `json:"name"`
	File        string `json:"file"`
	Signature   string `json:"signature"`
	Description string `json:"description"`
	Usage       string `json:"usage"`
}

// ModuleInfo 描述项目中的关键模块
type ModuleInfo struct {
	Name             string   `json:"name"`
	DisplayName      string   `json:"display_name,omitempty"`
	Path             string   `json:"path"`
	Description      string   `json:"description"`
	Responsibilities []string `json:"responsibilities"`
	Dependencies     []string `json:"dependencies"`
	Dependents       []string `json:"dependents"`
	KeyMethods       []string `json:"key_methods"`
}
