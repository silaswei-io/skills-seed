package generator

import (
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/knowledge/patternview"
)

func patternsForSkillTemplates(patterns []domain.Pattern) []domain.Pattern {
	return patternview.Render(patterns)
}

func categoryDisplayTitle(category, locale string) string {
	keyByCategory := map[string]string{
		string(domain.CategoryStructure):   "GeneratorCategoryStructureTitle",
		string(domain.CategoryNaming):      "GeneratorCategoryNamingTitle",
		string(domain.CategoryBusiness):    "GeneratorCategoryBusinessTitle",
		string(domain.CategoryDatabase):    "GeneratorCategoryDatabaseTitle",
		string(domain.CategoryAPI):         "GeneratorCategoryAPITitle",
		string(domain.CategoryError):       "GeneratorCategoryErrorTitle",
		string(domain.CategoryMiddleware):  "GeneratorCategoryMiddlewareTitle",
		string(domain.CategoryConfig):      "GeneratorCategoryConfigTitle",
		string(domain.CategoryUtils):       "GeneratorCategoryUtilsTitle",
		string(domain.CategoryConcurrency): "GeneratorCategoryConcurrencyTitle",
	}
	if key, ok := keyByCategory[category]; ok {
		return generatorText(locale, key)
	}
	return category
}

func patternForTemplate(pattern domain.Pattern) domain.Pattern {
	if !domain.IsUsableBusinessMethod(pattern.BusinessMethod) {
		pattern.BusinessMethod = nil
	}
	return pattern
}

func cleanProjectProfile(profile *domain.ProjectProfile) *domain.ProjectProfile {
	return domain.CleanProjectProfile(profile)
}

func profileForSkillTemplates(profile *domain.ProjectProfile, _ []domain.Pattern) *domain.ProjectProfile {
	if profile == nil {
		return nil
	}
	filtered := *profile
	filtered.BusinessMethods = routeableBusinessMethods(profile.BusinessMethods)
	filtered.CommonUtils = nil
	return &filtered
}

func routeableBusinessMethods(methods []domain.BusinessMethod) []domain.BusinessMethod {
	out := make([]domain.BusinessMethod, 0, len(methods))
	for _, method := range methods {
		if domain.IsRouteableBusinessMethod(method) {
			out = append(out, method)
		}
	}
	return out
}

func generatorText(locale, key string) string {
	return i18n.GetForLocale(locale, key)
}

func generatorTextWithParams(locale, key string, params map[string]interface{}) string {
	return i18n.GetForLocaleWithParams(locale, key, params)
}

func generatorListJoin(locale string, values []string) string {
	return strings.Join(values, generatorText(locale, "GeneratorListSeparator"))
}
