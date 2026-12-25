package generator

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

type businessMethodIndex struct {
	Groups []businessMethodGroup
	Total  int
}

type businessMethodGroup struct {
	ID            string
	Slug          string
	Title         string
	Summary       string
	ReferencePath string
	OutputPath    string
	Methods       []businessMethodView
}

type businessMethodView struct {
	domain.BusinessMethod
	DisplayName   string
	Module        string
	ReferencePath string
}

// reviewedBusinessMethods 将有效模式中的能力入口并入索引，优先采用当前证据审查结果。
func reviewedBusinessMethods(profileMethods []domain.BusinessMethod, patterns []domain.Pattern) []domain.BusinessMethod {
	methods := make([]domain.BusinessMethod, 0, len(profileMethods)+len(patterns))
	seen := make(map[string]bool)
	add := func(method domain.BusinessMethod) {
		if !domain.IsRouteableBusinessMethod(method) || !domain.IsUsableBusinessMethod(&method) {
			return
		}
		key := strings.ToLower(strings.TrimSpace(method.DisplayLocation()) + "\x00" + strings.TrimSpace(method.Name))
		if seen[key] {
			return
		}
		seen[key] = true
		methods = append(methods, method)
	}
	for _, pattern := range patterns {
		if pattern.BusinessMethod != nil {
			add(*pattern.BusinessMethod)
		}
	}
	for _, method := range profileMethods {
		add(method)
	}
	return methods
}

func buildBusinessMethodIndex(methods []domain.BusinessMethod, locale string, keyModules ...domain.ModuleInfo) businessMethodIndex {
	moduleDescriptions := make(map[string]string, len(keyModules))
	for _, mod := range keyModules {
		desc := strings.TrimSpace(mod.Description)
		if desc == "" || isDefaultBusinessMethodGroupSummary(desc) {
			continue
		}
		key := strings.Trim(filepath.ToSlash(strings.TrimSpace(mod.Path)), "/")
		if key == "" || key == "." {
			continue
		}
		if _, exists := moduleDescriptions[key]; !exists {
			moduleDescriptions[key] = desc
		}
	}

	groupsByID := make(map[string]*businessMethodGroup)
	order := make([]string, 0)
	for _, method := range methods {
		if strings.TrimSpace(method.Name) == "" {
			continue
		}
		module := businessMethodModule(method)
		id := module
		if id == "" {
			id = "project"
		}
		group, ok := groupsByID[id]
		if !ok {
			group = &businessMethodGroup{
				ID:    id,
				Title: businessMethodGroupTitle(module, locale),
			}
			groupsByID[id] = group
			order = append(order, id)
		}
		group.Methods = append(group.Methods, businessMethodView{
			BusinessMethod: method,
			DisplayName:    strings.TrimSpace(method.Name),
			Module:         module,
		})
	}

	index := businessMethodIndex{}
	sort.SliceStable(order, func(i, j int) bool {
		left := groupsByID[order[i]]
		right := groupsByID[order[j]]
		if len(left.Methods) != len(right.Methods) {
			return len(left.Methods) > len(right.Methods)
		}
		return left.Title < right.Title
	})
	// 按稳定排序顺序分配模块文件名 slug，避免同一模块下的方法拆成哈希碎片文件。
	slugOrder := append([]string(nil), order...)
	sort.Strings(slugOrder)
	usedSlugs := make(map[string]int, len(slugOrder))
	slugByID := make(map[string]string, len(slugOrder))
	for _, id := range slugOrder {
		slugByID[id] = allocateStableSlug(stableModuleSlug(id), usedSlugs)
	}
	for _, id := range order {
		group := groupsByID[id]
		group.Slug = slugByID[id]
		group.ReferencePath = "./business-methods/" + group.Slug + ".md"
		group.OutputPath = filepath.ToSlash(filepath.Join("references", "business-methods", group.Slug+".md"))
		sort.SliceStable(group.Methods, func(i, j int) bool {
			if group.Methods[i].DisplayName != group.Methods[j].DisplayName {
				return group.Methods[i].DisplayName < group.Methods[j].DisplayName
			}
			return group.Methods[i].DisplayLocation() < group.Methods[j].DisplayLocation()
		})
		for i := range group.Methods {
			if anchor := stableHeadingAnchor(group.Methods[i].DisplayName); anchor != "" {
				group.Methods[i].ReferencePath = group.ReferencePath + "#" + anchor
			} else {
				group.Methods[i].ReferencePath = group.ReferencePath
			}
		}
		group.Summary = businessMethodGroupSummary(*group, moduleDescriptions)
		index.Total += len(group.Methods)
		index.Groups = append(index.Groups, *group)
	}
	return index
}

func businessMethodModuleFileName(method domain.BusinessMethod) string {
	module := businessMethodModule(method)
	if module == "" {
		module = "project"
	}
	return stableModuleSlug(module) + ".md"
}

func businessMethodGroupTitle(module, locale string) string {
	if module == "" || module == "project" {
		return generatorText(locale, "GeneratorBusinessMethodProjectGroupTitle")
	}
	segments := strings.Split(strings.Trim(filepath.ToSlash(module), "/"), "/")
	parts := make([]string, 0, len(segments))
	for _, seg := range segments {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		words := knowledge.SplitIdentifierWords(seg)
		if len(words) == 0 {
			parts = append(parts, seg)
		} else {
			parts = append(parts, knowledge.TitleFromWords(words))
		}
	}
	if len(parts) == 0 {
		return module
	}
	return strings.Join(parts, " / ")
}

func businessMethodGroupSummary(group businessMethodGroup, moduleDescriptions map[string]string) string {
	desc := strings.TrimSpace(moduleDescriptions[group.ID])
	if desc == "" || isDefaultBusinessMethodGroupSummary(desc) {
		return ""
	}
	return desc
}

func isDefaultBusinessMethodGroupSummary(summary string) bool {
	trimmed := strings.TrimSpace(summary)
	if trimmed == "" {
		return true
	}
	for _, locale := range []string{"zh-CN", "en-US"} {
		if trimmed == strings.TrimSpace(generatorText(locale, "GeneratorBusinessMethodModuleGroupSummary")) ||
			trimmed == strings.TrimSpace(generatorText(locale, "GeneratorBusinessMethodProjectGroupSummary")) {
			return true
		}
	}
	return false
}

// businessMethodModule 返回稳定相对模块路径（而非仅叶子目录名），避免多处 handler/service 跨模块错误合并。
func businessMethodModule(method domain.BusinessMethod) string {
	path := pathx.CleanEvidenceLocationPath(method.DisplayLocation())
	if path == "" || path == "." {
		return ""
	}
	return moduleKeyFromFilePath(path)
}
