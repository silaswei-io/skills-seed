package generator

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// businessModuleGroup 将业务模式按稳定可读的模块/目录名聚合到单一参考文件（references/modules/<slug>.md）。
type businessModuleGroup struct {
	Slug          string
	Title         string
	SourcePath    string
	ReferencePath string
	OutputPath    string
	Items         []patternRenderModel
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
		usedAnchors := make(map[string]int, len(group.Items))
		for i := range group.Items {
			anchor := stableHeadingAnchor(group.Items[i].Name)
			if anchor != "" {
				count := usedAnchors[anchor]
				usedAnchors[anchor] = count + 1
				if count > 0 {
					anchor = anchor + "-" + strconv.Itoa(count)
				}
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
	text := strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	previousHyphen := false
	for _, r := range text {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			previousHyphen = false
		case r == ' ' || r == '-' || r == '_' || r == '.':
			if !previousHyphen && b.Len() > 0 {
				b.WriteRune('-')
				previousHyphen = true
			}
		case r >= 0x4e00 && r <= 0x9fff:
			b.WriteRune(r)
			previousHyphen = false
		}
	}
	return strings.Trim(b.String(), "-")
}
