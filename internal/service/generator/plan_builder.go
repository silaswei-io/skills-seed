package generator

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

// planBuilder 负责把已学习知识转换成扁平、高密度的 Skills 生成计划。
type planBuilder struct {
	skillsLoader *skills.Loader
}

func newPlanBuilder(loader *skills.Loader) *planBuilder {
	return &planBuilder{skillsLoader: loader}
}

func inferTemplateLanguageFromNavigation(index *codegraph.Index, fallback string) string {
	if lang := workspacediscovery.InferLanguageFromNavigation(index); lang != "" {
		return lang
	}
	return fallback
}

// Build 生成扁平化主 SKILL.md 与按单一主题拆分的多页按需参考（entries.md / constraints.md / architecture.md 及可选 IDL/绑定摘要）的渲染计划。
// 当某主题页渲染后体量落入微文件阈值时，自动将其内容无损内联回 SKILL.md，避免生成微文件并保持零信息丢失。
func (b *planBuilder) Build(outputPath string, snapshot verifiedKnowledgeSnapshot, opts PlanOptions) (*skillgen.Plan, error) {
	startedAt := time.Now()
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationStart"),
		"operation", "generator.build_skills_plan",
		"output_path", outputPath,
		"patterns_count", len(snapshot.Patterns),
	)

	skillName := opts.SkillName
	templateProjectName := opts.ProjectName
	templateLanguage := opts.Language

	if snapshot.RenderProfile == nil {
		return nil, fmt.Errorf("%s", i18n.Get("GenerateProjectProfileMissing"))
	}
	profileCopy := *snapshot.RenderProfile
	profileCopy.BusinessMethods = reviewedBusinessMethods(profileCopy.BusinessMethods, snapshot.Patterns)
	profile := &profileCopy
	snapshot.RenderProfile = profile
	patterns := snapshot.Patterns

	if skillName == "" {
		skillName = skillgen.GeneratedSkillName(opts.ProjectName)
	}
	if profile.ProjectName != "" {
		templateProjectName = profile.ProjectName
	}
	if profile.Language != "" {
		templateLanguage = profile.Language
	}
	if (templateLanguage == "" || templateLanguage == "unknown") && opts.Navigation != nil {
		templateLanguage = inferTemplateLanguageFromNavigation(opts.Navigation, templateLanguage)
	}

	locale := b.skillsLoader.GetLocale()
	bindingsSummary := buildBindingsSummary(opts.ProjectRoot, opts.ExcludeDirs, locale)
	if (templateLanguage == "" || templateLanguage == "unknown") && !bindingsSummary.Empty() {
		templateLanguage = "go"
	}
	hasKnowledge := !opts.ResourceOnly || !bindingsSummary.Empty()
	idlSummary := buildIDLContractSummary(opts.Navigation)
	repoDocs := discoverRepoDocs(opts.ProjectRoot, opts.ExcludeDirs)
	repoDocs.populateOmittedNotes(locale)

	var rawAuthorityPaths []string
	if opts.Navigation != nil {
		rawAuthorityPaths = opts.Navigation.AuthorityPaths
	}
	activeAuthorityPaths, staleRootDocs := classifyAuthorityPaths(opts.ProjectRoot, rawAuthorityPaths)
	repoDocs.mergeStaleNotes(staleRootDocs)
	activeAuthorityPaths = filterStaleAuthorityPaths(activeAuthorityPaths, repoDocs.StaleNotes)

	indexedFiles := 0
	unindexedFiles := 0
	if opts.Navigation != nil {
		indexedFiles = len(opts.Navigation.Files)
		unindexedFiles = len(opts.Navigation.Unindexed)
	}
	indexedSymbols := indexedSymbolCount(opts.Navigation)
	hasNavigation := (indexedFiles+unindexedFiles+len(activeAuthorityPaths) > 0) || bindingsSummary.SkippedFileCount > 0

	guidanceCtx := skillGuidanceContext{
		ProjectName:        templateProjectName,
		Language:           templateLanguage,
		Profile:            profile,
		Patterns:           patterns,
		Navigation:         opts.Navigation,
		ResourceOnly:       !hasKnowledge,
		RuleReferences:     opts.RuleReferences,
		WorkflowReferences: opts.WorkflowReferences,
	}
	triggerDescription := buildSkillTriggerDescription(locale, guidanceCtx)
	lastUpdated := knowledgeUpdatedAt(profile, patterns)
	engineeringRules := nonResourceEngineeringRules(profile.EngineeringRules)

	var (
		dirOverview        []directoryOverviewRow
		hasDirFileCounts   bool
		inlinedEntries     []inlineReusableEntry
		overflowEntries    []inlineReusableEntry
		allContracts       []inlineReusableEntry
		inlinedMethodKeys  map[string]bool
		inlinedConstraints []inlineConstraintItem
		expandedConst      []inlineConstraintItem
		patternGroups      []referencePatternGroup
		remainingPatterns  int
		entriesData        projectEntriesTemplateData
		constraintsData    projectConstraintsTemplateData
		archData           projectArchitectureTemplateData
	)

	var (
		hasEntriesDoc          bool
		hasConstraintsDoc      bool
		hasArchitectureDoc     bool
		hasIDLDoc              bool
		hasBindingsDoc         bool
		remainingReusableCount int
		inlineEntriesBody      string
		inlineArchBody         string
		inlineIDLBody          string
		inlineBindingsBody     string
	)

	if hasKnowledge {
		dirOverview, hasDirFileCounts = buildDirectoryOverview(opts.Navigation, profile, patterns, profile.BusinessMethods, locale)
		inlinedEntries, overflowEntries, allContracts, inlinedMethodKeys = selectReusableEntries(profile.BusinessMethods, patterns, opts.Navigation)

		// 1. 先评估架构/工程规范参考页，确定其独立落盘或同源无损内联，
		//    以便约束节准确决定是否需要补充非命令类工程规则，避免在 SKILL.md 中重复渲染。
		archData = projectArchitectureTemplateData{
			ProjectName:       templateProjectName,
			Language:          templateLanguage,
			LastUpdated:       lastUpdated,
			EngineeringRules:  engineeringRules,
			AuthorityCoverage: profile.AuthorityCoverage,
			AuthorityPaths:    activeAuthorityPaths,
			RuleReferences:    referenceRelativeRuleLinks(opts.RuleReferences),
			ProfileOverview:   buildProfileOverviewSection(profile),
			RepoDocs:          repoDocs,
		}
		if archData.HasContent() {
			archDecision, err := b.evaluateReferenceDoc(referenceDocSpec{
				OutputPath:     "references/architecture.md",
				TemplateSource: skillgen.CatalogTemplate,
				TemplateName:   "project-reference-architecture",
				Data:           archData,
			})
			if err != nil {
				return nil, err
			}
			hasArchitectureDoc = archDecision.Standalone
			if !hasArchitectureDoc {
				inlineArchData := archData
				inlineArchData.Inlined = true
				renderedInline, err := b.skillsLoader.Render("project-reference-architecture", inlineArchData)
				if err != nil {
					return nil, err
				}
				inlineArchBody = strings.TrimSpace(renderedInline)
			}
		}

		// 2. 评估能力入口清单参考页（独立落盘或同源无损内联契约详情）。
		entriesData = projectEntriesTemplateData{
			ProjectName:             templateProjectName,
			Language:                templateLanguage,
			LastUpdated:             lastUpdated,
			OverflowReusableEntries: overflowEntries,
			AllEntryContracts:       allContracts,
		}
		if entriesData.HasContent() {
			entriesDecision, err := b.evaluateReferenceDoc(referenceDocSpec{
				OutputPath:     "references/entries.md",
				TemplateSource: skillgen.CatalogTemplate,
				TemplateName:   "project-reference-entries",
				Data:           entriesData,
			})
			if err != nil {
				return nil, err
			}
			hasEntriesDoc = entriesDecision.Standalone
			if hasEntriesDoc {
				remainingReusableCount = len(overflowEntries)
			} else {
				// 主题内容过短不足独立成页时无损内联至 SKILL.md，保证 0 微文件与零契约丢失。
				if len(overflowEntries) > 0 {
					inlinedEntries = append(inlinedEntries, overflowEntries...)
				}
				if len(allContracts) > 0 {
					inlineEntriesData := entriesData
					inlineEntriesData.Inlined = true
					renderedInline, err := b.skillsLoader.Render("project-reference-entries", inlineEntriesData)
					if err != nil {
						return nil, err
					}
					inlineEntriesBody = strings.TrimSpace(renderedInline)
				}
			}
		}

		// 3. 评估业务约束与模式详情参考页（当 architecture.md 已同页内联时跳过工程规则重复追加）。
		inlinedConstraints, expandedConst, patternGroups, remainingPatterns = selectConstraintsAndPatterns(
			patterns,
			engineeringRules,
			inlinedMethodKeys,
			locale,
			hasArchitectureDoc,
		)
		constraintsData = projectConstraintsTemplateData{
			ProjectName:   templateProjectName,
			Language:      templateLanguage,
			LastUpdated:   lastUpdated,
			PatternGroups: patternGroups,
		}
		if constraintsData.HasContent() {
			constraintsDecision, err := b.evaluateReferenceDoc(referenceDocSpec{
				OutputPath:     "references/constraints.md",
				TemplateSource: skillgen.CatalogTemplate,
				TemplateName:   "project-reference-constraints",
				Data:           constraintsData,
			})
			if err != nil {
				return nil, err
			}
			hasConstraintsDoc = constraintsDecision.Standalone
			if !hasConstraintsDoc {
				// 模式数量少不足独立成页时无损保留全量模式（含完整锚点、描述、范围、硬约束规则与反例）。
				inlinedConstraints = expandedConst
				remainingPatterns = 0
			}
		}

		// 4. 评估 IDL 接口契约摘要（纳入统一微文件护栏，不足独立成页时同源无损内联）。
		if !idlSummary.Empty() {
			idlDecision, err := b.evaluateReferenceDoc(referenceDocSpec{
				OutputPath:     "references/idl-contracts.md",
				TemplateSource: skillgen.RelativeTemplate,
				TemplateName:   "project/references/idl-contracts",
				Data:           idlSummary,
			})
			if err != nil {
				return nil, err
			}
			hasIDLDoc = idlDecision.Standalone
			if !hasIDLDoc {
				inlineIDLBody = idlDecision.InlineBody
			}
		}

		// 5. 评估生成绑定 API 摘要（纳入统一微文件护栏，不足独立成页时同源无损内联并隐藏外链）。
		if !bindingsSummary.Empty() {
			bindingsDecision, err := b.evaluateReferenceDoc(referenceDocSpec{
				OutputPath:     "references/bindings-summary.md",
				TemplateSource: skillgen.RelativeTemplate,
				TemplateName:   "project/references/bindings-summary",
				Data:           bindingsSummary,
			})
			if err != nil {
				return nil, err
			}
			hasBindingsDoc = bindingsDecision.Standalone
			if !hasBindingsDoc {
				inlineBindingsBody = bindingsDecision.InlineBody
			}
		}
	}

	var onDemandRefs []skills.ReferenceItem
	if hasKnowledge {
		onDemandRefs = buildOnDemandReferences(locale, hasEntriesDoc, hasConstraintsDoc, hasArchitectureDoc, hasIDLDoc, hasBindingsDoc)
	}

	positioning := buildProjectPositioning(
		locale,
		templateProjectName,
		templateLanguage,
		profile,
		patterns,
		profile.BusinessMethods,
		opts.Navigation,
		idlSummary,
		bindingsSummary,
		dirOverview,
		!hasKnowledge,
	)

	data := skillTemplateData{
		ProgramVersion:           opts.ProgramVersion,
		SkillsTemplatesHash:      opts.SkillsTemplatesHash,
		ProjectName:              templateProjectName,
		SkillName:                skillName,
		SkillDescription:         triggerDescription,
		Language:                 templateLanguage,
		LastUpdated:              lastUpdated,
		PatternCount:             len(patterns),
		HasKnowledge:             hasKnowledge,
		ProjectPositioning:       positioning,
		CommandRules:             commandPolicyRules(profile.EngineeringRules),
		RuleReferences:           opts.RuleReferences,
		WorkflowReferences:       opts.WorkflowReferences,
		AuthorityPaths:           activeAuthorityPaths,
		DirectoryOverview:        dirOverview,
		HasDirectoryFileCounts:   hasDirFileCounts,
		ReusableEntries:          inlinedEntries,
		RemainingReusableCount:   remainingReusableCount,
		HasEntriesDoc:            hasEntriesDoc,
		InlineEntriesBody:        inlineEntriesBody,
		Constraints:              inlinedConstraints,
		RemainingConstraintCount: remainingPatterns,
		HasConstraintsDoc:        hasConstraintsDoc,
		InlineArchitectureBody:   inlineArchBody,
		InlineIDLContracts:       inlineIDLBody,
		InlineBindingsSummary:    inlineBindingsBody,
		HasNavigation:            hasNavigation,
		IndexedFiles:             indexedFiles,
		UnindexedFiles:           unindexedFiles,
		IndexedSymbols:           indexedSymbols,
		SkippedBindingFiles:      bindingsSummary.SkippedFileCount,
		HasBindingsSummary:       hasBindingsDoc,
		References:               onDemandRefs,
	}

	p := skillgen.NewPlan(outputPath)
	p.AddFile("SKILL.md", skillgen.CatalogTemplate, "project-skill", data)
	if hasEntriesDoc {
		p.AddFile("references/entries.md", skillgen.CatalogTemplate, "project-reference-entries", entriesData)
	}
	if hasConstraintsDoc {
		p.AddFile("references/constraints.md", skillgen.CatalogTemplate, "project-reference-constraints", constraintsData)
	}
	if hasArchitectureDoc {
		p.AddFile("references/architecture.md", skillgen.CatalogTemplate, "project-reference-architecture", archData)
	}
	if hasKnowledge && hasIDLDoc {
		p.AddFile("references/idl-contracts.md", skillgen.RelativeTemplate, "project/references/idl-contracts", idlSummary)
	}
	if hasKnowledge && hasBindingsDoc {
		p.AddFile("references/bindings-summary.md", skillgen.RelativeTemplate, "project/references/bindings-summary", bindingsSummary)
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.build_skills_plan",
		"duration", time.Since(startedAt),
		"patterns_count", len(patterns),
		"files_count", len(p.Files),
	)
	return p, nil
}

func commandPolicyRules(rules []domain.EngineeringRule) []domain.EngineeringRule {
	out := make([]domain.EngineeringRule, 0, len(rules))
	for _, rule := range rules {
		if rule.CommandPolicy != "" {
			out = append(out, rule)
		}
	}
	return out
}

func referenceRelativeRuleLinks(refs []RuleReference) []RuleReference {
	out := make([]RuleReference, 0, len(refs))
	for _, ref := range refs {
		ref.Path = filepath.ToSlash(filepath.Join("..", strings.TrimPrefix(filepath.ToSlash(ref.Path), "./")))
		out = append(out, ref)
	}
	return out
}

func nonResourceEngineeringRules(rules []domain.EngineeringRule) []domain.EngineeringRule {
	out := make([]domain.EngineeringRule, 0, len(rules))
	for _, rule := range rules {
		if strings.HasPrefix(filepath.ToSlash(rule.Source), ".skills-seed/rules/") {
			continue
		}
		out = append(out, rule)
	}
	return out
}

// PlanOptions 封装生成计划所需的项目级参数。
type PlanOptions struct {
	Navigation          *codegraph.Index // 仅用于结构导航，不解释业务含义。
	ProjectRoot         string
	ExcludeDirs         []string
	SkillName           string
	ProjectName         string
	Language            string
	ProgramVersion      string
	SkillsTemplatesHash string
	ResourceOnly        bool
	WorkflowReferences  []WorkflowReference
	RuleReferences      []RuleReference
}

func knowledgeUpdatedAt(profile *domain.ProjectProfile, patterns []domain.Pattern) string {
	if profile != nil && profile.GeneratedAt != "" {
		return profile.GeneratedAt
	}
	latest := time.Time{}
	for _, pattern := range patterns {
		if pattern.UpdatedAt.After(latest) {
			latest = pattern.UpdatedAt
		}
	}
	if latest.IsZero() {
		return time.Now().Format("2006-01-02 15:04:05")
	}
	return latest.Format("2006-01-02 15:04:05")
}
