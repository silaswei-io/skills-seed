package generator

import (
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// businessMethodDenseThreshold 定义无需继续向上层父域归并的最小模块入口数。
	businessMethodDenseThreshold = 3
	// businessMethodMaxMergedGroupSize 控制父域自适应归并后的单组最大入口数，防止合并出超大单文件。
	businessMethodMaxMergedGroupSize = 16
	// businessMethodCompactRepoMaxTotal 标识总入口极少的小型仓库阈值，当分散成大量单函数组时紧凑归并。
	businessMethodCompactRepoMaxTotal = 4
	// businessMethodCompactMinSingletons 触发顶层/单层紧凑归并所需的最少稀疏分组数。
	businessMethodCompactMinSingletons = 3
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

// businessMethodIdentityKey 返回能力入口的规范化唯一键（位置 + 符号名）。
func businessMethodIdentityKey(method domain.BusinessMethod) string {
	loc := strings.TrimSpace(method.DisplayLocation())
	if cleaned := pathx.CleanEvidenceLocation(loc); cleaned != "" {
		loc = cleaned
	}
	return strings.ToLower(loc) + "\x00" + strings.ToLower(strings.TrimSpace(method.Name))
}

// reviewedBusinessMethods 将有效模式中的能力入口并入索引，优先采用当前证据审查结果。
func reviewedBusinessMethods(profileMethods []domain.BusinessMethod, patterns []domain.Pattern) []domain.BusinessMethod {
	methods := make([]domain.BusinessMethod, 0, len(profileMethods)+len(patterns))
	seen := make(map[string]bool)
	add := func(method domain.BusinessMethod) {
		if !domain.IsRouteableBusinessMethod(method) || !domain.IsUsableBusinessMethod(&method) {
			return
		}
		key := businessMethodIdentityKey(method)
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
	knownModules := make(map[string]bool, len(keyModules))
	for _, mod := range keyModules {
		key := cleanModuleDirPath(mod.Path)
		if key == "" || key == "." {
			continue
		}
		knownModules[key] = true
		desc := strings.TrimSpace(mod.Description)
		if desc == "" || isDefaultBusinessMethodGroupSummary(desc) {
			continue
		}
		if _, exists := moduleDescriptions[key]; !exists {
			moduleDescriptions[key] = desc
		}
	}

	validMethods := make([]domain.BusinessMethod, 0, len(methods))
	rawModules := make([]string, 0, len(methods))
	for _, method := range methods {
		if strings.TrimSpace(method.Name) == "" {
			continue
		}
		validMethods = append(validMethods, method)
		rawModules = append(rawModules, businessMethodModule(method))
	}

	assignedGroupIDs := assignAdaptiveBusinessMethodGroups(rawModules, knownModules)

	groupsByID := make(map[string]*businessMethodGroup)
	order := make([]string, 0)
	for i, method := range validMethods {
		rawModule := rawModules[i]
		id := assignedGroupIDs[i]
		if id == "" {
			id = "project"
		}
		titleModule := id
		if titleModule == "project" {
			titleModule = ""
		}
		group, ok := groupsByID[id]
		if !ok {
			group = &businessMethodGroup{
				ID:    id,
				Title: businessMethodGroupTitle(titleModule, locale),
			}
			groupsByID[id] = group
			order = append(order, id)
		}
		displayModule := rawModule
		if displayModule == "" {
			displayModule = titleModule
		}
		group.Methods = append(group.Methods, businessMethodView{
			BusinessMethod: method,
			DisplayName:    strings.TrimSpace(method.Name),
			Module:         displayModule,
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

// assignAdaptiveBusinessMethodGroups 自适应归并稀疏叶子目录中的单函数微文件：
//  1. 优先将稀疏叶子目录（入口数 <3）对齐到最具体的已知模块路径（KeyModules）；
//  2. 自底向上按最近公共父域归并入口数 <3 的稀疏子目录，同时保持充实子域独立、避免跨顶层层域误合并；
//  3. 当全仓总入口极少且散落为多份单函数微文件时，紧凑归并到项目分组。
func assignAdaptiveBusinessMethodGroups(rawModules []string, knownModules map[string]bool) []string {
	n := len(rawModules)
	if n == 0 {
		return nil
	}
	assigned := make([]string, n)
	rawCounts := make(map[string]int, n)
	for i, mod := range rawModules {
		id := strings.Trim(filepath.ToSlash(strings.TrimSpace(mod)), "/")
		if id == "" || id == "." {
			id = "project"
		}
		assigned[i] = id
		rawCounts[id]++
	}

	// 阶段 1：将稀疏叶子目录对齐到最具体的已知 KeyModules 父路径。
	if len(knownModules) > 0 {
		subtreeCounts := make(map[string]int, len(knownModules))
		for modPath := range knownModules {
			for id, cnt := range rawCounts {
				if id == modPath || strings.HasPrefix(id, modPath+"/") {
					subtreeCounts[modPath] += cnt
				}
			}
		}
		for i, id := range assigned {
			if id == "project" || rawCounts[id] >= businessMethodDenseThreshold || knownModules[id] {
				continue
			}
			if anc := deepestMatchingKnownModule(id, knownModules, subtreeCounts); anc != "" {
				assigned[i] = anc
			}
		}
	}

	// 阶段 2：按所有祖先前缀自底向上（深度从深到浅）归并同一父域下的稀疏分支。
	buckets := make(map[string][]int, n)
	ancestorSet := make(map[string]struct{})
	for i, id := range assigned {
		buckets[id] = append(buckets[id], i)
		if id == "project" {
			continue
		}
		for anc := parentModulePath(id); anc != ""; anc = parentModulePath(anc) {
			ancestorSet[anc] = struct{}{}
		}
	}

	ancestors := make([]string, 0, len(ancestorSet))
	for anc := range ancestorSet {
		ancestors = append(ancestors, anc)
	}
	sort.Slice(ancestors, func(i, j int) bool {
		di, dj := moduleSegmentDepth(ancestors[i]), moduleSegmentDepth(ancestors[j])
		if di != dj {
			return di > dj
		}
		return ancestors[i] < ancestors[j]
	})

	for _, parent := range ancestors {
		depth := moduleSegmentDepth(parent)
		directIndices := buckets[parent]
		directCount := len(directIndices)

		sparseBuckets := make([]string, 0)
		sparseMethodCount := 0
		hasDirectLeafChildren := true
		for bucketID, idxs := range buckets {
			if bucketID == "project" || bucketID == parent || !strings.HasPrefix(bucketID, parent+"/") {
				continue
			}
			if len(idxs) >= businessMethodDenseThreshold || knownModules[bucketID] {
				continue
			}
			sparseBuckets = append(sparseBuckets, bucketID)
			sparseMethodCount += len(idxs)
			if parentModulePath(bucketID) != parent {
				hasDirectLeafChildren = false
			}
		}
		if len(sparseBuckets) == 0 {
			continue
		}
		// 仅当真正合并至少两个桶时才上卷，避免单链孤立目录无意义截短路径。
		if directCount == 0 && len(sparseBuckets) < 2 {
			continue
		}
		// 顶层单段目录（如 internal/、src/、pkg/）无直接方法时，仅在存在 >=3 个零散稀疏分支或显式属于 KeyModules 时合并，
		// 从而保护 internal/handler 与 internal/service 等双层结构不发生跨层混淆。
		if depth == 1 && directCount == 0 && !knownModules[parent] && len(sparseBuckets) < businessMethodCompactMinSingletons {
			continue
		}
		mergedTotal := directCount + sparseMethodCount
		if mergedTotal > businessMethodMaxMergedGroupSize && !hasDirectLeafChildren {
			continue
		}

		sort.Strings(sparseBuckets)
		combined := append([]int(nil), directIndices...)
		for _, sb := range sparseBuckets {
			for _, methodIdx := range buckets[sb] {
				assigned[methodIdx] = parent
				combined = append(combined, methodIdx)
			}
			delete(buckets, sb)
		}
		buckets[parent] = combined
	}

	// 阶段 3：极小规模仓库（总入口 <=4）散落为 >=3 个顶层单函数微文件时，紧凑合并为 project 分组。
	if n <= businessMethodCompactRepoMaxTotal && len(buckets) >= businessMethodCompactMinSingletons {
		singletonBuckets := make([]string, 0, len(buckets))
		for bucketID, idxs := range buckets {
			if bucketID == "project" || knownModules[bucketID] {
				continue
			}
			if len(idxs) == 1 {
				singletonBuckets = append(singletonBuckets, bucketID)
			}
		}
		if len(singletonBuckets) >= businessMethodCompactMinSingletons {
			for _, sb := range singletonBuckets {
				for _, methodIdx := range buckets[sb] {
					assigned[methodIdx] = "project"
				}
			}
		}
	}

	return assigned
}

func deepestMatchingKnownModule(dir string, knownModules map[string]bool, subtreeCounts map[string]int) string {
	for anc := parentModulePath(dir); anc != ""; anc = parentModulePath(anc) {
		if !knownModules[anc] {
			continue
		}
		total := subtreeCounts[anc]
		if total > businessMethodMaxMergedGroupSize {
			continue
		}
		if moduleSegmentDepth(anc) >= 2 || total >= 2 {
			return anc
		}
	}
	return ""
}

func parentModulePath(mod string) string {
	cleaned := strings.Trim(filepath.ToSlash(strings.TrimSpace(mod)), "/")
	if cleaned == "" || cleaned == "." || !strings.Contains(cleaned, "/") {
		return ""
	}
	parent := strings.Trim(filepath.ToSlash(filepath.Dir(cleaned)), "/")
	if parent == "" || parent == "." {
		return ""
	}
	return parent
}

func moduleSegmentDepth(mod string) int {
	cleaned := strings.Trim(filepath.ToSlash(strings.TrimSpace(mod)), "/")
	if cleaned == "" || cleaned == "." {
		return 0
	}
	return strings.Count(cleaned, "/") + 1
}

// businessMethodModule 返回稳定相对模块路径（而非仅叶子目录名），避免多处 handler/service 跨模块错误合并。
func businessMethodModule(method domain.BusinessMethod) string {
	path := pathx.CleanEvidenceLocationPath(method.DisplayLocation())
	if path == "" || path == "." {
		return ""
	}
	return moduleKeyFromFilePath(path)
}
