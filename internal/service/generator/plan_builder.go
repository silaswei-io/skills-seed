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

// Build 生成扁平化主 SKILL.md 与极简按需参考页（references/reference.md 及可选 IDL/绑定摘要）的渲染计划。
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
		patternGroups      []referencePatternGroup
		remainingPatterns  int
		refData            projectReferenceTemplateData
	)

	if hasKnowledge {
		dirOverview, hasDirFileCounts = buildDirectoryOverview(opts.Navigation, profile, patterns, profile.BusinessMethods, locale)
		inlinedEntries, overflowEntries, allContracts, inlinedMethodKeys = selectReusableEntries(profile.BusinessMethods, patterns, opts.Navigation)
		inlinedConstraints, patternGroups, remainingPatterns = selectConstraintsAndPatterns(patterns, engineeringRules, inlinedMethodKeys, locale)

		refData = projectReferenceTemplateData{
			ProjectName:             templateProjectName,
			Language:                templateLanguage,
			LastUpdated:             lastUpdated,
			CodeFenceLanguage:       codeFenceLanguage(templateLanguage),
			OverflowReusableEntries: overflowEntries,
			AllEntryContracts:       allContracts,
			PatternGroups:           patternGroups,
			EngineeringRules:        engineeringRules,
			AuthorityCoverage:       profile.AuthorityCoverage,
			AuthorityPaths:          activeAuthorityPaths,
			RuleReferences:          referenceRelativeRuleLinks(opts.RuleReferences),
			ProfileOverview:         buildProfileOverviewSection(profile),
			RepoDocs:                repoDocs,
		}
	}

	hasRefDoc := hasKnowledge && refData.HasContent()
	var onDemandRefs []skills.ReferenceItem
	if hasKnowledge {
		onDemandRefs = buildOnDemandReferences(locale, hasRefDoc, idlSummary, bindingsSummary)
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
		ProgramVersion:                 opts.ProgramVersion,
		SkillsTemplatesHash:            opts.SkillsTemplatesHash,
		ProjectName:                    templateProjectName,
		SkillName:                      skillName,
		SkillDescription:               triggerDescription,
		Language:                       templateLanguage,
		LastUpdated:                    lastUpdated,
		PatternCount:                   len(patterns),
		HasKnowledge:                   hasKnowledge,
		ProjectPositioning:             positioning,
		CommandRules:                   commandPolicyRules(profile.EngineeringRules),
		RuleReferences:                 opts.RuleReferences,
		WorkflowReferences:             opts.WorkflowReferences,
		AuthorityPaths:                 activeAuthorityPaths,
		DirectoryOverview:              dirOverview,
		HasDirectoryFileCounts:         hasDirFileCounts,
		ReusableEntries:                inlinedEntries,
		RemainingReusableCount:         len(overflowEntries),
		HasReferenceReusableSection:    hasRefDoc && refData.HasReusableSection(),
		Constraints:                    inlinedConstraints,
		RemainingConstraintCount:       remainingPatterns,
		HasReferenceConstraintsSection: hasRefDoc && refData.HasConstraintsSection(),
		HasNavigation:                  hasNavigation,
		IndexedFiles:                   indexedFiles,
		UnindexedFiles:                 unindexedFiles,
		IndexedSymbols:                 indexedSymbols,
		SkippedBindingFiles:            bindingsSummary.SkippedFileCount,
		HasBindingsSummary:             !bindingsSummary.Empty(),
		References:                     onDemandRefs,
	}

	p := skillgen.NewPlan(outputPath)
	p.AddFile("SKILL.md", skillgen.CatalogTemplate, "project-skill", data)
	if hasRefDoc {
		p.AddFile("references/reference.md", skillgen.CatalogTemplate, "project-reference", refData)
	}
	if hasKnowledge && !idlSummary.Empty() {
		p.AddFile("references/idl-contracts.md", skillgen.RelativeTemplate, "project/references/idl-contracts", idlSummary)
	}
	if hasKnowledge && !bindingsSummary.Empty() {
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

func codeFenceLanguage(language string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("+#-_.", r) {
			return r
		}
		return -1
	}, strings.ToLower(strings.TrimSpace(language)))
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
