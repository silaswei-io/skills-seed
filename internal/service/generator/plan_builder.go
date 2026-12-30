package generator

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/skillgen"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

// planBuilder 负责把已学习知识转换成可渲染的 Skills 生成计划。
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

// Build 生成主 SKILL.md、agent 元数据和 references 的渲染计划。
func (b *planBuilder) Build(outputPath string, snapshot verifiedKnowledgeSnapshot, summaryResult generationSummary, opts PlanOptions) (*skillgen.Plan, error) {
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
	references := referenceAvailability(profile, patterns, hasKnowledge)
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
	hasNavigation := (opts.Navigation != nil && len(opts.Navigation.Files)+len(opts.Navigation.Unindexed)+len(activeAuthorityPaths) > 0) || bindingsSummary.SkippedFileCount > 0
	guidanceCtx := skillGuidanceContext{
		ProjectName:        templateProjectName,
		Language:           templateLanguage,
		Profile:            profile,
		Patterns:           patterns,
		Navigation:         opts.Navigation,
		ResourceOnly:       opts.ResourceOnly && bindingsSummary.Empty(),
		RuleReferences:     opts.RuleReferences,
		WorkflowReferences: opts.WorkflowReferences,
	}
	triggerDescription := buildSkillTriggerDescription(locale, guidanceCtx)
	overviewRefs := conditionalProfileReferenceItems(profile, locale, "./references/", references.Enabled)
	if references.Enabled {
		overviewRefs = append(overviewRefs, deterministicOverviewReferenceItems(locale, "./references/", idlSummary, repoDocs, bindingsSummary)...)
	}

	var businessModules []businessModuleGroup
	if hasKnowledge {
		businessPatterns := make([]domain.Pattern, 0)
		for _, pat := range patterns {
			if pat.Category == domain.CategoryBusiness {
				businessPatterns = append(businessPatterns, patternForTemplate(pat))
			}
		}
		businessModules = groupBusinessPatternsByModule(businessPatterns)
	}

	indexedFiles := 0
	unindexedFiles := 0
	indexedSymbols := indexedSymbolCount(opts.Navigation)
	if opts.Navigation != nil {
		indexedFiles = len(opts.Navigation.Files)
		unindexedFiles = len(opts.Navigation.Unindexed)
	}

	// 准备模板数据
	data := skillTemplateData{
		ProgramVersion:         opts.ProgramVersion,
		SkillsTemplatesHash:    opts.SkillsTemplatesHash,
		ProjectName:            templateProjectName,
		SkillName:              skillName,
		SkillDescription:       triggerDescription,
		ProjectPositioning:     buildProjectPositioning(locale, templateProjectName, templateLanguage, profile, hasKnowledge),
		Language:               templateLanguage,
		HasKnowledge:           hasKnowledge,
		HasNavigation:          hasNavigation,
		HasPatterns:            len(patterns) > 0,
		PatternCount:           len(patterns),
		LastUpdated:            knowledgeUpdatedAt(profile, patterns),
		IndexedFiles:           indexedFiles,
		UnindexedFiles:         unindexedFiles,
		IndexedSymbols:         indexedSymbols,
		SkippedBindingFiles:    bindingsSummary.SkippedFileCount,
		HasBindingsSummary:     !bindingsSummary.Empty(),
		References:             references,
		AuthorityPaths:         activeAuthorityPaths,
		ModuleIndex:            buildModuleRetrievalRows(businessModules, locale),
		ShelfCoreReferences:    buildShelfCoreReferences(locale, references, overviewRefs, hasNavigation),
		ShelfPatternReferences: buildShelfPatternReferences(patterns, locale, references.Enabled),
		WorkflowReferences:     opts.WorkflowReferences,
		RuleReferences:         opts.RuleReferences,
		CommandRules:           commandPolicyRules(profile.EngineeringRules),
	}

	p := skillgen.NewPlan(outputPath)
	p.AddFile("SKILL.md", skillgen.CatalogTemplate, "project-skill", data)
	if hasNavigation {
		var methods []domain.BusinessMethod
		if hasKnowledge {
			methods = profile.BusinessMethods
		}
		appendNavigation(p, opts.Navigation, methods, activeAuthorityPaths, bindingsSummary.SkippedFileCount, !bindingsSummary.Empty())
	}

	if hasKnowledge {
		if err := b.appendReferenceFiles(p, summaryResult.CategorySummaries, snapshot, references, opts.RuleReferences, activeAuthorityPaths, idlSummary, repoDocs, bindingsSummary, businessModules); err != nil {
			logger.DiagnosticError(i18n.Get("LoggerDiagnosticOperationFailed"),
				"operation", "generator.append_reference_files",
				"duration", time.Since(startedAt),
				"output_path", outputPath,
				"error", err,
			)
			return nil, err
		}
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.build_skills_plan",
		"duration", time.Since(startedAt),
		"patterns_count", len(patterns),
		"categories_count", len(summaryResult.CategorySummaries),
	)
	return p, nil
}

func (b *planBuilder) appendReferenceFiles(p *skillgen.Plan, summaries map[string]categorySummary, snapshot verifiedKnowledgeSnapshot, references ReferenceAvailability, ruleReferences []RuleReference, authorityPaths []string, idlSummary idlContractSummary, repoDocs repoDocsIndex, bindingsSummary bindingsSummary, businessModules []businessModuleGroup) error {
	patterns := snapshot.Patterns
	profile := snapshot.RenderProfile
	startedAt := time.Now()
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationStart"),
		"operation", "generator.generate_reference_files",
		"summaries_count", len(summaries),
		"patterns_count", len(patterns),
	)

	if references.ProjectOverview {
		if err := b.appendProjectOverview(p, profile, idlSummary, repoDocs, bindingsSummary); err != nil {
			return err
		}
	}

	categoriesWithPatterns := categoryNamesWithPatterns(patterns)
	if err := b.appendProfileReferenceFiles(p, profile, categoriesWithPatterns); err != nil {
		return err
	}
	if !idlSummary.Empty() {
		p.AddFile("references/idl-contracts.md", skillgen.RelativeTemplate, "project/references/idl-contracts", idlSummary)
	}
	if !bindingsSummary.Empty() {
		p.AddFile("references/bindings-summary.md", skillgen.RelativeTemplate, "project/references/bindings-summary", bindingsSummary)
	}
	if !repoDocs.Empty() {
		p.AddFile("references/project-docs.md", skillgen.RelativeTemplate, "project/references/project-docs", repoDocs)
	}
	if snapshot.Spec != nil && references.ProjectSpec {
		if err := b.appendProjectSpec(p, snapshot.Spec, references, ruleReferences, authorityPaths); err != nil {
			return err
		}
	}
	projectedMethods := make(map[string]bool, len(profile.BusinessMethods)*2)
	for _, method := range profile.BusinessMethods {
		projectedMethods[businessMethodIdentityKey(method)] = true
		if _, cleanFile, _ := normalizeBusinessMethodLocation(method.DisplayLocation()); cleanFile != "" {
			projectedMethods[strings.ToLower(cleanFile)+"\x00"+strings.ToLower(strings.TrimSpace(method.Name))] = true
		}
	}
	for _, categoryName := range categoriesWithPatterns {
		summary := summaries[categoryName]
		if err := b.appendCategoryPattern(p, categoryName, summary, patterns, categoriesWithPatterns, profile.Language, projectedMethods, businessModules); err != nil {
			return err
		}
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.generate_reference_files",
		"duration", time.Since(startedAt),
		"summaries_count", len(summaries),
	)
	return nil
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

func (b *planBuilder) appendProjectSpec(p *skillgen.Plan, spec *domain.ProjectSpec, references ReferenceAvailability, ruleReferences []RuleReference, authorityPaths []string) error {
	filtered := *spec
	filtered.EngineeringRules = nonResourceEngineeringRules(spec.EngineeringRules)
	p.AddFile("references/project-spec.md", skillgen.ReferenceTemplate, "project-spec", projectSpecTemplateData{
		ProjectSpec:    filtered,
		References:     references,
		RuleReferences: projectSpecRuleReferences(ruleReferences),
		AuthorityPaths: authorityPaths,
	})
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.append_project_spec",
	)
	return nil
}

func projectSpecRuleReferences(refs []RuleReference) []RuleReference {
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

func (b *planBuilder) appendProjectOverview(p *skillgen.Plan, profile *domain.ProjectProfile, idlSummary idlContractSummary, repoDocs repoDocsIndex, bindingsSummary bindingsSummary) error {
	locale := b.skillsLoader.GetLocale()
	refs := profileReferenceItems(profile, locale, "./")
	refs = append(refs, deterministicOverviewReferenceItems(locale, "./", idlSummary, repoDocs, bindingsSummary)...)
	data := projectOverviewTemplateData{
		ProjectProfile:      *profile,
		OverviewReferences:  refs,
		OverviewSummary:     projectOverviewSummary(profile, locale),
		ArchitectureSummary: projectArchitectureSummary(profile, locale),
	}
	p.AddFile("references/project-overview.md", skillgen.ProjectOverviewTemplate, "project-overview", data)
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.append_project_overview",
	)
	return nil
}

func deterministicOverviewReferenceItems(locale, prefix string, idlSummary idlContractSummary, repoDocs repoDocsIndex, bindingsSummary bindingsSummary) []skills.ReferenceItem {
	items := make([]skills.ReferenceItem, 0, 3)
	if !idlSummary.Empty() {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceIDLContractsTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceIDLContractsDescription"),
			Path:        prefix + "idl-contracts.md",
		})
	}
	if !bindingsSummary.Empty() {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceBindingsSummaryTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceBindingsSummaryDescription"),
			Path:        prefix + "bindings-summary.md",
		})
	}
	if !repoDocs.Empty() {
		descKey := "GeneratorProfileReferenceProjectDocsDescription"
		if repoDocs.HasTestingDocs() {
			descKey = "GeneratorProfileReferenceProjectDocsWithTestsDescription"
		}
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceProjectDocsTitle"),
			Description: generatorText(locale, descKey),
			Path:        prefix + "project-docs.md",
		})
	}
	return items
}

func (b *planBuilder) appendProfileReferenceFiles(p *skillgen.Plan, profile *domain.ProjectProfile, categoriesWithPatterns []string) error {
	categorySet := make(map[string]bool, len(categoriesWithPatterns))
	for _, category := range categoriesWithPatterns {
		categorySet[category] = true
	}
	data := profileReferenceTemplateData{
		ProjectProfile:      *profile,
		HasBusinessPatterns: categorySet[string(domain.CategoryBusiness)],
		CodeFenceLanguage:   codeFenceLanguage(profile.Language),
		BusinessMethodIndex: buildBusinessMethodIndex(profile.BusinessMethods, b.skillsLoader.GetLocale(), profile.KeyModules...),
	}
	files := []struct {
		templateName string
		outputName   string
		enabled      bool
		data         any
	}{
		{templateName: "business-methods", outputName: "business-methods.md", enabled: len(profile.BusinessMethods) > 0, data: data},
		{templateName: "modules", outputName: "modules.md", enabled: len(profile.KeyModules) > 0, data: moduleReferenceData(profile)},
	}

	for _, file := range files {
		if !file.enabled {
			continue
		}
		outputPath := filepath.Join("references", file.outputName)
		p.AddFile(outputPath, skillgen.ReferenceTemplate, file.templateName, file.data)
		logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
			"operation", "generator.append_profile_reference",
			"reference", file.templateName,
			"path", outputPath,
		)
	}
	if len(data.BusinessMethodIndex.Groups) > 0 {
		for _, group := range data.BusinessMethodIndex.Groups {
			p.AddFile(group.OutputPath, skillgen.RelativeTemplate, "project/references/business-method-detail", struct {
				Group             businessMethodGroup
				CodeFenceLanguage string
			}{Group: group, CodeFenceLanguage: data.CodeFenceLanguage})
		}
	}
	return nil
}

func moduleReferenceData(profile *domain.ProjectProfile) moduleReferenceTemplateData {
	data := moduleReferenceTemplateData{ProjectProfile: *profile}
	nameCounts := make(map[string]int, len(profile.KeyModules))
	for _, module := range profile.KeyModules {
		name := strings.TrimSpace(module.Name)
		if name == "" {
			name = strings.TrimSpace(module.Path)
		}
		nameCounts[strings.ToLower(name)]++
	}
	for _, module := range profile.KeyModules {
		displayName := strings.TrimSpace(module.Name)
		if displayName == "" {
			displayName = strings.TrimSpace(module.Path)
		}
		if nameCounts[strings.ToLower(displayName)] > 1 {
			displayName = disambiguatedModuleName(displayName, module.Path)
		}
		module.DisplayName = displayName
		data.KeyModules = append(data.KeyModules, module)
	}
	return data
}

func disambiguatedModuleName(name, path string) string {
	path = strings.Trim(strings.TrimSpace(filepath.ToSlash(path)), "/")
	if path == "" {
		return name
	}
	parts := strings.Split(path, "/")
	if len(parts) >= 2 {
		return name + " (" + strings.Join(parts[len(parts)-2:], "/") + ")"
	}
	return name + " (" + path + ")"
}

func (b *planBuilder) appendCategoryPattern(p *skillgen.Plan, categoryName string, summary categorySummary, allPatterns []domain.Pattern, allCategories []string, language string, projectedMethods map[string]bool, businessModules []businessModuleGroup) error {
	var categoryPatterns []domain.Pattern
	for _, pattern := range allPatterns {
		if string(pattern.Category) == categoryName {
			categoryPatterns = append(categoryPatterns, patternForTemplate(pattern))
		}
	}

	if len(categoryPatterns) == 0 {
		logger.Warn(i18n.Get("LoggerGeneratorSkipEmptyCategoryPattern"), "category", categoryName)
		return nil
	}

	if categoryName == string(domain.CategoryBusiness) {
		return b.appendSplitBusinessPatterns(p, categoryPatterns, allCategories, businessModules)
	}

	logger.Diagnostic(i18n.Get("LoggerGeneratorGeneratingPatternFile"),
		"category", categoryName,
		"patternObjects", len(categoryPatterns),
		"summaryPatterns", len(summary.Patterns),
		"firstPatternGoodExample", len(categoryPatterns[0].GoodExample),
	)

	locale := b.skillsLoader.GetLocale()
	claimPatterns, hasProjectedEntry := trimProjectedMethodDescriptionsForClaims(categoryPatterns, projectedMethods)
	relatedRefs := categoryReferenceLinks(categoryName, allCategories, locale, "./")
	if hasProjectedEntry {
		relatedRefs = append(relatedRefs, PatternReferenceLink{
			Title:  generatorText(locale, "GeneratorProfileReferenceBusinessMethodsTitle"),
			Path:   "../business-methods.md",
			Reason: generatorText(locale, "GeneratorProfileReferenceBusinessMethodsDescription"),
		})
	}

	data := categoryPatternTemplateData{
		Category:          summary.Category,
		Summary:           summary.Summary,
		PatternObjects:    patternsForTemplate(categoryPatterns),
		ClaimGroups:       knowledge.ClaimGroups(claimPatterns, locale),
		PatternCount:      len(categoryPatterns),
		LastUpdated:       knowledgeUpdatedAt(nil, categoryPatterns),
		CodeFenceLanguage: codeFenceLanguage(language),
		RelatedReferences: relatedRefs,
	}

	outputPath := filepath.Join("references", "patterns", categoryName+".md")
	p.AddFile(outputPath, skillgen.PatternTemplate, templateCategoryName(categoryName), data)
	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.append_category_pattern",
		"category", categoryName,
		"path", outputPath,
		"patterns_count", len(categoryPatterns),
	)
	return nil
}

// trimProjectedMethodDescriptionsForClaims 对已在 business-methods 详情页完整落盘的能力入口，
// 在非业务分类概览页仅保留位置与符号锚点，消除跨文件重复拷贝同一段功能描述。
func trimProjectedMethodDescriptionsForClaims(patterns []domain.Pattern, projectedMethods map[string]bool) ([]domain.Pattern, bool) {
	if len(patterns) == 0 || len(projectedMethods) == 0 {
		return patterns, false
	}
	isProjected := func(method domain.BusinessMethod) bool {
		if projectedMethods[businessMethodIdentityKey(method)] {
			return true
		}
		_, cleanFile, _ := normalizeBusinessMethodLocation(method.DisplayLocation())
		return cleanFile != "" && projectedMethods[strings.ToLower(cleanFile)+"\x00"+strings.ToLower(strings.TrimSpace(method.Name))]
	}
	out := make([]domain.Pattern, len(patterns))
	hasProjected := false
	for i, pattern := range patterns {
		if pattern.BusinessMethod != nil && isProjected(*pattern.BusinessMethod) {
			methodCopy := *pattern.BusinessMethod
			methodCopy.Description = ""
			pattern.BusinessMethod = &methodCopy
			hasProjected = true
		}
		out[i] = pattern
	}
	return out, hasProjected
}

func (b *planBuilder) appendSplitBusinessPatterns(p *skillgen.Plan, categoryPatterns []domain.Pattern, allCategories []string, modules []businessModuleGroup) error {
	if len(modules) == 0 {
		modules = groupBusinessPatternsByModule(categoryPatterns)
	}
	indexData := businessIndexTemplateData{
		PatternCount:      len(categoryPatterns),
		LastUpdated:       knowledgeUpdatedAt(nil, categoryPatterns),
		Modules:           modules,
		RelatedReferences: businessPatternReferenceLinks(allCategories, b.skillsLoader.GetLocale(), "./"),
	}

	p.AddFile(
		filepath.Join("references", "patterns", "business.md"),
		skillgen.RelativeTemplate,
		"project/references/patterns/business-index",
		indexData,
	)

	for _, module := range modules {
		data := businessDetailTemplateData{
			Category:          string(domain.CategoryBusiness),
			GroupTitle:        module.Title,
			PatternObjects:    module.Items,
			LastUpdated:       renderedKnowledgeUpdatedAt(module.Items),
			RelatedReferences: businessPatternReferenceLinks(allCategories, b.skillsLoader.GetLocale(), "../patterns/"),
		}
		p.AddFile(module.OutputPath, skillgen.RelativeTemplate, "project/references/patterns/business-detail", data)
	}

	logger.Diagnostic(i18n.Get("LoggerDiagnosticOperationComplete"),
		"operation", "generator.append_split_business_patterns",
		"patterns_count", len(categoryPatterns),
		"modules_count", len(modules),
	)
	return nil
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

func renderedKnowledgeUpdatedAt(patterns []patternRenderModel) string {
	values := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		values = append(values, pattern.Pattern)
	}
	return knowledgeUpdatedAt(nil, values)
}
