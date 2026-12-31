package generator

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// moduleRelatedPattern 描述同模块目录下其他分类活跃模式的紧凑交叉引用（不复制正文）。
type moduleRelatedPattern struct {
	ID                  string
	Name                string
	Category            string
	ReferencePath       string
	PrimaryLocation     string
	PrimarySymbol       string
	HighRiskOperational bool
	HardConstraint      bool
	Pattern             domain.Pattern
}

// DisplayPrimarySymbol 返回需额外标注的首个高区分度符号；若名称已包含该符号则返回空以避免重复打印。
func (r moduleRelatedPattern) DisplayPrimarySymbol() string {
	sym := strings.TrimSpace(r.PrimarySymbol)
	if sym == "" {
		return ""
	}
	if strings.Contains(strings.ToLower(r.Name), strings.ToLower(sym)) {
		return ""
	}
	return sym
}

// businessModuleGroup 将业务模式、同目录跨分类模式交叉引用与未覆盖 CodeGraph 目录索引
// 收口为单一稳定的模块视图，同时服务于 references/modules/<slug>.md 与外层 SKILL.md 检索表。
type businessModuleGroup struct {
	Slug            string
	Title           string
	SourcePath      string
	ReferencePath   string
	OutputPath      string
	Items           []patternRenderModel
	RelatedPatterns []moduleRelatedPattern
	UncoveredIndex  moduleCodeGraphIndex
}

// buildBusinessModuleViews 将全量已验证模式与本地 CodeGraph 索引收口为统一的模块视图列表：
// 1. 按 CategoryBusiness 分组保留既有模块页锚点与结构；
// 2. 收集同 scope_path 下全部活跃非 business 模式生成紧凑交叉引用；
// 3. 对未被上方模式覆盖的直属子包或扁平文件补齐确定性 CodeGraph 导出入口索引。
func buildBusinessModuleViews(allPatterns []domain.Pattern, nav *codegraph.Index, locale string) []businessModuleGroup {
	businessPatterns := make([]domain.Pattern, 0)
	for _, pat := range allPatterns {
		if pat.Category == domain.CategoryBusiness {
			businessPatterns = append(businessPatterns, patternForTemplate(pat))
		}
	}
	groups := groupBusinessPatternsByModule(businessPatterns)
	if len(groups) == 0 {
		return nil
	}

	groupBySource := make(map[string]*businessModuleGroup, len(groups))
	for i := range groups {
		groupBySource[groups[i].SourcePath] = &groups[i]
	}

	refPathByIdx := resolveNonBusinessPatternReferencePaths(allPatterns, locale)
	for idx, rawPat := range allPatterns {
		if rawPat.Category == domain.CategoryBusiness || strings.TrimSpace(string(rawPat.Category)) == "" {
			continue
		}
		if !rawPat.IsActive() {
			continue
		}
		pat := patternForTemplate(rawPat)
		scopePath := patternExactModulePath(pat)
		if scopePath == "" {
			continue
		}
		group := groupBySource[scopePath]
		if group == nil {
			continue
		}
		primaryLoc, primarySym := primaryRelatedPatternLocationAndSymbol(pat)
		group.RelatedPatterns = append(group.RelatedPatterns, moduleRelatedPattern{
			ID:                  pat.ID,
			Name:                strings.TrimSpace(pat.Name),
			Category:            string(pat.Category),
			ReferencePath:       refPathByIdx[idx],
			PrimaryLocation:     primaryLoc,
			PrimarySymbol:       primarySym,
			HighRiskOperational: pat.HighRiskOperational(),
			HardConstraint:      pat.AllowsHardConstraint(),
			Pattern:             pat,
		})
	}

	for i := range groups {
		if len(groups[i].RelatedPatterns) <= 1 {
			continue
		}
		sort.SliceStable(groups[i].RelatedPatterns, func(a, b int) bool {
			left, right := groups[i].RelatedPatterns[a], groups[i].RelatedPatterns[b]
			if left.Category != right.Category {
				return left.Category < right.Category
			}
			if left.Name != right.Name {
				return left.Name < right.Name
			}
			return left.ID < right.ID
		})
	}

	populateModuleCodeGraphIndexes(groups, nav)
	return groups
}

// resolveNonBusinessPatternReferencePaths 按目标分类模式页的实际模板结构计算精确相对链接与锚点，
// 保证 ../patterns/<cat>.md#<anchor> 在中英文与 utils/default 两类模板下 100% 命中真实标题。
func resolveNonBusinessPatternReferencePaths(allPatterns []domain.Pattern, locale string) map[int]string {
	result := make(map[int]string)
	if len(allPatterns) == 0 {
		return result
	}

	allCategories := categoryNamesWithPatterns(allPatterns)
	type indexedPattern struct {
		idx int
		pat domain.Pattern
	}
	byCategory := make(map[string][]indexedPattern)
	for idx, raw := range allPatterns {
		cat := strings.TrimSpace(string(raw.Category))
		if cat == "" || raw.Category == domain.CategoryBusiness {
			continue
		}
		byCategory[cat] = append(byCategory[cat], indexedPattern{
			idx: idx,
			pat: patternForTemplate(raw),
		})
	}

	zh := isChineseLocale(locale)
	for cat, items := range byCategory {
		basePath := "../patterns/" + cat + ".md"
		if cat == string(domain.CategoryUtils) {
			// 与 utils(.en-US).md.tmpl 渲染顺序严格一致，预置固定章节标题防止与模式名锚点冲突。
			usedAnchors := make(map[string]bool, len(items)+6)
			hasRelatedRefs := len(categoryReferenceLinks(cat, allCategories, locale, "./")) > 0
			if zh {
				skilloutput.AllocateGFMHeadingAnchor(cat+" 模式概览", usedAnchors)
				skilloutput.AllocateGFMHeadingAnchor("概述", usedAnchors)
				if hasRelatedRefs {
					skilloutput.AllocateGFMHeadingAnchor("相关参考", usedAnchors)
				}
				if len(items) > 5 {
					skilloutput.AllocateGFMHeadingAnchor("目录", usedAnchors)
				}
				skilloutput.AllocateGFMHeadingAnchor("可复用解决方案", usedAnchors)
			} else {
				skilloutput.AllocateGFMHeadingAnchor(cat+" Pattern Overview", usedAnchors)
				skilloutput.AllocateGFMHeadingAnchor("Overview", usedAnchors)
				if hasRelatedRefs {
					skilloutput.AllocateGFMHeadingAnchor("Related References", usedAnchors)
				}
				if len(items) > 5 {
					skilloutput.AllocateGFMHeadingAnchor("Table Of Contents", usedAnchors)
				}
				skilloutput.AllocateGFMHeadingAnchor("Reusable Solutions", usedAnchors)
			}
			for _, item := range items {
				anchor := skilloutput.AllocateGFMHeadingAnchor(item.pat.Name, usedAnchors)
				if anchor != "" {
					result[item.idx] = basePath + "#" + anchor
				} else {
					result[item.idx] = basePath
				}
			}
			continue
		}

		// default(.en-US).md.tmpl 按 ClaimGroups 渲染 ### <groupTitle> 标题。
		for _, item := range items {
			groupTitle := claimGroupHeadingTitle(item.pat, locale)
			anchor := skilloutput.GFMHeadingAnchor(groupTitle)
			if anchor != "" {
				result[item.idx] = basePath + "#" + anchor
			} else {
				result[item.idx] = basePath
			}
		}
	}
	return result
}

func claimGroupHeadingTitle(pat domain.Pattern, locale string) string {
	decision := knowledge.EvaluatePatternClaim(pat)
	switch decision.Strength {
	case knowledge.ClaimStrengthRule:
		return i18n.GetForLocale(locale, "KnowledgePolicyGroupRuleTitle")
	case knowledge.ClaimStrengthSolution:
		return i18n.GetForLocale(locale, "KnowledgePolicyGroupSolutionTitle")
	default:
		return i18n.GetForLocale(locale, "KnowledgePolicyGroupObservationTitle")
	}
}

func patternExactModulePath(pattern domain.Pattern) string {
	if scope := cleanModuleDirPath(pattern.ScopePath); scope != "" {
		return scope
	}
	for _, evidence := range pattern.EvidenceLocations {
		if path := pathx.CleanEvidenceLocationPath(evidence.Path); path != "" {
			if dir := moduleKeyFromFilePath(path); dir != "" {
				return dir
			}
		}
	}
	if pattern.BusinessMethod != nil {
		if path := pathx.CleanEvidenceLocationPath(pattern.BusinessMethod.DisplayLocation()); path != "" {
			if dir := moduleKeyFromFilePath(path); dir != "" {
				return dir
			}
		}
	}
	return ""
}

func primaryRelatedPatternLocationAndSymbol(pattern domain.Pattern) (location string, symbol string) {
	if pattern.BusinessMethod != nil {
		if loc := strings.TrimSpace(pattern.BusinessMethod.DisplayLocation()); loc != "" {
			if cleaned := pathx.CleanEvidenceLocation(loc); cleaned != "" {
				location = cleaned
			} else {
				location = loc
			}
		}
	}
	if location == "" {
		for _, ev := range pattern.EvidenceLocations {
			if loc := strings.TrimSpace(ev.DisplayLocation()); loc != "" {
				if cleaned := pathx.CleanEvidenceLocation(loc); cleaned != "" {
					location = cleaned
				} else {
					location = loc
				}
				break
			}
		}
	}

	// 优先挑选高区分度非通用符号（跳过 Handle/Run/Execute 等泛化动词），回退到首个非空符号。
	if pattern.BusinessMethod != nil {
		if sym := cleanSignalSymbol(pattern.BusinessMethod.Name); sym != "" {
			return location, sym
		}
	}
	for _, ev := range pattern.EvidenceLocations {
		if sym := cleanSignalSymbol(ev.Symbol); sym != "" {
			return location, sym
		}
	}
	if pattern.BusinessMethod != nil && strings.TrimSpace(pattern.BusinessMethod.Name) != "" {
		return location, strings.TrimSpace(pattern.BusinessMethod.Name)
	}
	for _, ev := range pattern.EvidenceLocations {
		if sym := strings.TrimSpace(ev.Symbol); sym != "" {
			return location, sym
		}
	}
	return location, ""
}

// groupBusinessPatternsByModule 按稳定模块/目录名聚合业务模式，消除单条 SHA256 与动态哈希分组碎片。
func groupBusinessPatternsByModule(patterns []domain.Pattern) []businessModuleGroup {
	items := patternsForTemplate(patterns)
	if len(items) == 0 {
		return nil
	}

	byRawKey := make(map[string]*businessModuleGroup)
	rawKeys := make([]string, 0)
	for _, item := range items {
		rawPath, title := patternModuleIdentity(item.Pattern)
		group, exists := byRawKey[rawPath]
		if !exists {
			group = &businessModuleGroup{
				Title:      title,
				SourcePath: rawPath,
			}
			byRawKey[rawPath] = group
			rawKeys = append(rawKeys, rawPath)
		}
		group.Items = append(group.Items, item)
	}

	sort.Strings(rawKeys)
	usedSlugs := make(map[string]int, len(rawKeys))
	groups := make([]businessModuleGroup, 0, len(rawKeys))
	for _, rawKey := range rawKeys {
		group := byRawKey[rawKey]
		slug := allocateStableSlug(stableModuleSlug(rawKey), usedSlugs)
		group.Slug = slug
		group.ReferencePath = "../modules/" + slug + ".md"
		group.OutputPath = filepath.ToSlash(filepath.Join("references", "modules", slug+".md"))
		sort.SliceStable(group.Items, func(i, j int) bool {
			if group.Items[i].Name != group.Items[j].Name {
				return group.Items[i].Name < group.Items[j].Name
			}
			return group.Items[i].ID < group.Items[j].ID
		})
		usedAnchors := make(map[string]bool, len(group.Items))
		for i := range group.Items {
			if anchor := skilloutput.AllocateGFMHeadingAnchor(group.Items[i].Name, usedAnchors); anchor != "" {
				group.Items[i].ReferencePath = group.ReferencePath + "#" + anchor
			} else {
				group.Items[i].ReferencePath = group.ReferencePath
			}
		}
		groups = append(groups, *group)
	}
	return groups
}

func patternModuleIdentity(pattern domain.Pattern) (rawPath string, title string) {
	if scope := cleanModuleDirPath(pattern.ScopePath); scope != "" {
		return scope, scope
	}
	for _, evidence := range pattern.EvidenceLocations {
		if path := pathx.CleanEvidenceLocationPath(evidence.Path); path != "" {
			if dir := moduleKeyFromFilePath(path); dir != "" {
				return dir, dir
			}
		}
	}
	if pattern.BusinessMethod != nil {
		if path := pathx.CleanEvidenceLocationPath(pattern.BusinessMethod.DisplayLocation()); path != "" {
			if dir := moduleKeyFromFilePath(path); dir != "" {
				return dir, dir
			}
		}
	}
	return "general", "general"
}

func cleanModuleDirPath(value string) string {
	cleaned := strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(value))), "/")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	// 若 ScopePath 指向具体文件，退回其所属目录。
	if ext := filepath.Ext(filepath.Base(cleaned)); ext != "" {
		return moduleKeyFromFilePath(cleaned)
	}
	return cleaned
}

func moduleKeyFromFilePath(filePath string) string {
	cleaned := strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(filePath))), "/")
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	dir := strings.Trim(filepath.ToSlash(filepath.Dir(cleaned)), "/")
	if dir != "" && dir != "." {
		return dir
	}
	base := filepath.Base(cleaned)
	if ext := filepath.Ext(base); ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return "root"
	}
	return base
}

// stableModuleSlug 将模块/目录路径转换为稳定可读、跨平台安全的文件名 slug（零哈希碎片）。
func stableModuleSlug(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "general"
	}
	cleaned := strings.Trim(filepath.ToSlash(filepath.Clean(trimmed)), "/")
	if cleaned == "" || cleaned == "." {
		return "root"
	}
	var b strings.Builder
	prevHyphen := false
	for _, r := range strings.ToLower(cleaned) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			prevHyphen = false
		case unicode.Is(unicode.Han, r):
			b.WriteRune(r)
			prevHyphen = false
		default:
			if !prevHyphen && b.Len() > 0 {
				b.WriteByte('-')
				prevHyphen = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "general"
	}
	const maxSlugLen = 72
	if len(slug) > maxSlugLen {
		// 保留尾部最具区分度的路径段。
		parts := strings.Split(slug, "-")
		var tail []string
		total := 0
		for i := len(parts) - 1; i >= 0; i-- {
			part := parts[i]
			if part == "" {
				continue
			}
			extra := len(part)
			if len(tail) > 0 {
				extra++
			}
			if total+extra > maxSlugLen && len(tail) > 0 {
				break
			}
			tail = append([]string{part}, tail...)
			total += extra
		}
		if len(tail) > 0 {
			slug = strings.Join(tail, "-")
		} else {
			slug = slug[:maxSlugLen]
		}
		slug = strings.Trim(slug, "-")
	}
	if slug == "" {
		return "general"
	}
	return slug
}

func allocateStableSlug(base string, used map[string]int) string {
	if base == "" {
		base = "general"
	}
	if _, exists := used[base]; !exists {
		used[base] = 1
		return base
	}
	for n := used[base] + 1; ; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if _, exists := used[candidate]; !exists {
			used[base] = n
			used[candidate] = 1
			return candidate
		}
	}
}

func stableHeadingAnchor(value string) string {
	return skilloutput.GFMHeadingAnchor(value)
}
