package workspace

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

const (
	workspaceRuleSourceSystem  = "system"
	workspaceRuleSourceProfile = "workspace_profile"
	workspaceRuleSourceUser    = "user_context"
)

// ReconcileProfile 校验已持久化画像仍与当前配置身份完全一致。
func ReconcileProfile(base, stored *domain.WorkspaceProfile) (*domain.WorkspaceProfile, error) {
	if base == nil {
		return nil, fmt.Errorf("workspace base profile is required")
	}
	if stored == nil {
		stored = &domain.WorkspaceProfile{}
	}

	issues := &validationIssues{}
	projects, projectSet := reconcileProjects(base.Projects, stored.Projects, issues)
	if stored.Name != base.Name {
		issues.add("name", "stored value %q does not match configured workspace %q", stored.Name, base.Name)
	}
	if filepath.Clean(stored.RootPath) != filepath.Clean(base.RootPath) {
		issues.add("root_path", "stored value %q does not match configured root %q", stored.RootPath, base.RootPath)
	}

	storedManualDeps := filterManualWorkspaceDependencies(stored.Dependencies)
	mergedDeps := mergeWorkspaceDependencies(storedManualDeps, base.Dependencies)
	multiShared := deriveMultiConsumerSharedPaths(base.RootPath, projects, mergedDeps, "")
	storedManualShared := filterManualWorkspaceSharedPaths(stored.Shared, projects, "")
	profile := &domain.WorkspaceProfile{
		Name:         base.Name,
		RootPath:     base.RootPath,
		Summary:      stringx.FirstNonEmpty(strings.TrimSpace(stored.Summary), strings.TrimSpace(base.Summary)),
		Projects:     projects,
		Shared:       cleanWorkspacePaths(append(append(append([]domain.WorkspacePath(nil), storedManualShared...), base.Shared...), multiShared...)),
		Contracts:    cleanWorkspacePaths(append(append([]domain.WorkspacePath(nil), stored.Contracts...), base.Contracts...)),
		Infra:        cleanWorkspacePaths(append(append([]domain.WorkspacePath(nil), stored.Infra...), base.Infra...)),
		Dependencies: mergedDeps,
		ImpactRoutes: mergeRoutes(base.ImpactRoutes, stored.ImpactRoutes),
		GeneratedAt:  stringx.FirstNonEmpty(stored.GeneratedAt, base.GeneratedAt),
	}
	validateProfile(profile, projectSet, issues)
	if err := issues.err(); err != nil {
		return nil, err
	}
	return profile, nil
}

func reconcileProjects(base, stored []domain.WorkspaceProject, issues *validationIssues) ([]domain.WorkspaceProject, map[string]domain.WorkspaceProject) {
	known := make(map[string]domain.WorkspaceProject, len(base))
	result := make([]domain.WorkspaceProject, 0, len(base))
	for i, project := range base {
		project.ID = strings.TrimSpace(project.ID)
		project.Path = cleanRelativePath(project.Path)
		project.Type = strings.TrimSpace(project.Type)
		project.Language = strings.TrimSpace(project.Language)
		if project.ID == "" {
			issues.add(fmt.Sprintf("projects[%d].id", i), "configured project id is empty")
			continue
		}
		if _, exists := known[project.ID]; exists {
			issues.add(fmt.Sprintf("projects[%d].id", i), "duplicate configured project %q", project.ID)
			continue
		}
		known[project.ID] = project
		result = append(result, project)
	}

	if len(stored) != len(result) {
		issues.add("projects", "stored project count %d does not match configured count %d", len(stored), len(result))
	}
	seen := make(map[string]bool, len(stored))
	for i, candidate := range stored {
		id := strings.TrimSpace(candidate.ID)
		configured, ok := known[id]
		if !ok {
			issues.add(fmt.Sprintf("projects[%d].id", i), "unknown project %q", id)
			continue
		}
		if seen[id] {
			issues.add(fmt.Sprintf("projects[%d].id", i), "duplicate project analysis %q", id)
			continue
		}
		seen[id] = true
		if i >= len(result) || result[i].ID != id {
			issues.add(fmt.Sprintf("projects[%d].id", i), "stored project order does not match configuration")
		}
		storedLang := strings.TrimSpace(candidate.Language)
		langMatches := storedLang == configured.Language || (IsUnknownLanguage(storedLang) && !IsUnknownLanguage(configured.Language))
		if cleanRelativePath(candidate.Path) != configured.Path || strings.TrimSpace(candidate.Type) != configured.Type || !langMatches {
			issues.add(fmt.Sprintf("projects[%d]", i), "stored identity for %q does not match configuration", id)
		}
		for j := range result {
			if result[j].ID != id {
				continue
			}
			result[j].Responsibility = strings.TrimSpace(candidate.Responsibility)
			result[j].Frameworks = cleanStrings(candidate.Frameworks)
			known[id] = result[j]
			break
		}
	}
	return result, known
}

// ReconcileSpec 重新校验持久化规范，不信任其中保存的 authority 字段。
func ReconcileSpec(base, stored *domain.WorkspaceSpec, profile *domain.WorkspaceProfile, opts ValidationOptions) (*domain.WorkspaceSpec, error) {
	if base == nil {
		base = &domain.WorkspaceSpec{}
	}
	if stored == nil {
		stored = &domain.WorkspaceSpec{}
	}
	spec := &domain.WorkspaceSpec{
		Routing:                mergeRoutes(base.Routing, stored.Routing),
		Rules:                  mergeRules(base.Rules, stored.Rules),
		ChangeOrder:            cleanStrings(stored.ChangeOrder),
		ParallelAgentGuidance:  cleanParallelGuidance(stored.ParallelAgentGuidance),
		LoadMultipleSkillsWhen: cleanLoadMultiple(stored.LoadMultipleSkillsWhen),
		GeneratedAt:            stored.GeneratedAt,
	}
	if spec.GeneratedAt == "" {
		spec.GeneratedAt = base.GeneratedAt
	}

	issues := &validationIssues{}
	validateSpec(spec, profile, opts, true, issues)
	if err := issues.err(); err != nil {
		return nil, err
	}
	return spec, nil
}

// SpecFromProfile 根据工作区画像生成指定语言的保守路由规则和跨项目规则。
func SpecFromProfile(profile *domain.WorkspaceProfile, locale string) *domain.WorkspaceSpec {
	if profile == nil {
		return &domain.WorkspaceSpec{}
	}
	routing := make([]domain.WorkspaceRoute, 0, len(profile.Projects)+len(profile.Shared)+len(profile.Contracts)+len(profile.Infra)+len(profile.ImpactRoutes))
	for _, project := range profile.Projects {
		routing = append(routing, domain.WorkspaceRoute{
			PathPattern: filepath.ToSlash(filepath.Join(project.Path, "**")),
			ProjectIDs:  []string{project.ID},
			Reason:      i18n.GetForLocale(locale, "WorkspaceRouteProjectReason"),
		})
	}
	routing = append(routing, profile.ImpactRoutes...)
	projectIDs := ProjectIDs(profile.Projects)
	for _, path := range profile.Contracts {
		routing = append(routing, domain.WorkspaceRoute{
			PathPattern: routePatternForPath(path.Path),
			ProjectIDs:  nonEmptyStrings(append(append([]string{}, path.Producers...), path.Consumers...), projectIDs),
			Reason:      stringx.FirstNonEmpty(path.Description, i18n.GetForLocale(locale, "WorkspaceRouteContractReason")),
		})
	}
	for _, path := range profile.Shared {
		routing = append(routing, domain.WorkspaceRoute{
			PathPattern: routePatternForPath(path.Path),
			ProjectIDs:  nonEmptyStrings(append(append([]string{}, path.Producers...), path.Consumers...), projectIDs),
			Reason:      stringx.FirstNonEmpty(path.Description, i18n.GetForLocale(locale, "WorkspaceRouteSharedReason")),
		})
	}
	for _, path := range profile.Infra {
		routing = append(routing, domain.WorkspaceRoute{
			PathPattern: routePatternForPath(path.Path),
			ProjectIDs:  nonEmptyStrings(path.AffectedProjects, projectIDs),
			Reason:      stringx.FirstNonEmpty(path.Description, i18n.GetForLocale(locale, "WorkspaceRouteInfraReason")),
		})
	}
	refs := make([]domain.WorkspaceReference, 0, len(projectIDs))
	for _, id := range projectIDs {
		refs = append(refs, domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: id})
	}
	return &domain.WorkspaceSpec{
		Routing: mergeRoutes(nil, routing),
		Rules: []domain.WorkspaceRule{{
			Title:       i18n.GetForLocale(locale, "WorkspaceRuleBoundaryTitle"),
			Description: i18n.GetForLocale(locale, "WorkspaceRuleBoundaryDescription"),
			AppliesTo:   refs,
			Source:      workspaceRuleSourceSystem,
			Authority:   domain.WorkspaceRuleAuthoritySystem,
		}},
	}
}

func routePatternForPath(path string) string {
	return filepath.ToSlash(filepath.Join(path, "**"))
}

// ProjectIDs 按原顺序返回非空的工作区子项目 ID。
func ProjectIDs(projects []domain.WorkspaceProject) []string {
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		if project.ID != "" {
			ids = append(ids, project.ID)
		}
	}
	return ids
}

func nonEmptyStrings(values, fallback []string) []string {
	result := cleanStrings(values)
	if len(result) > 0 {
		return result
	}
	return fallback
}
