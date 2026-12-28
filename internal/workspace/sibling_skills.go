package workspace

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

const (
	skillsSeedGeneratedMarker = "<!-- generated-by: skills-seed"
	maxSiblingSkillDescRunes  = 120
)

// SiblingSkill 描述工作区根技能目录同级发现的其他手写根技能。
type SiblingSkill struct {
	Name        string
	Path        string
	Description string
}

// DiscoverSiblingRootSkills 自动发现工作区根技能同级目录（如 .agents/skills/、.claude/skills/ 及自定义 skills.links）
// 下除自身外的手写根技能，通过 EvalSymlinks 规范路径去重，确保镜像软链绝不被重复发现为手写同级技能。
func DiscoverSiblingRootSkills(workspaceRoot, currentSkillOutputPath string, extraSkillDirs ...string) []SiblingSkill {
	cleanRoot := strings.TrimSpace(workspaceRoot)
	if cleanRoot == "" {
		return nil
	}
	absRoot, err := filepath.Abs(filepath.Clean(cleanRoot))
	if err != nil {
		return nil
	}
	canonRoot := canonicalSiblingPath(absRoot)

	canonSelf := ""
	if trimmedOut := strings.TrimSpace(currentSkillOutputPath); trimmedOut != "" {
		if absOut, absErr := filepath.Abs(filepath.Clean(trimmedOut)); absErr == nil {
			canonSelf = canonicalSiblingPath(absOut)
		}
	}

	searchDirs := make([]string, 0, 3+len(extraSkillDirs))
	seenSearchDirs := make(map[string]bool, 3+len(extraSkillDirs))
	addSearchDir := func(dir string) {
		trimmed := strings.TrimSpace(dir)
		if trimmed == "" {
			return
		}
		candidate := trimmed
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(canonRoot, filepath.FromSlash(trimmed))
		}
		absDir, absErr := filepath.Abs(filepath.Clean(candidate))
		if absErr != nil {
			return
		}
		canonDir := canonicalSiblingPath(absDir)
		// 仅扫描工作区根目录内的技能父目录，防止越界泄露宿主机全局目录。
		rel, relErr := filepath.Rel(canonRoot, canonDir)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return
		}
		if seenSearchDirs[canonDir] {
			return
		}
		info, statErr := os.Stat(canonDir)
		if statErr != nil || !info.IsDir() {
			return
		}
		seenSearchDirs[canonDir] = true
		searchDirs = append(searchDirs, canonDir)
	}

	if canonSelf != "" {
		addSearchDir(filepath.Dir(canonSelf))
	}
	addSearchDir(filepath.Join(canonRoot, ".agents", "skills"))
	addSearchDir(filepath.Join(canonRoot, ".claude", "skills"))
	for _, extraDir := range extraSkillDirs {
		addSearchDir(extraDir)
	}

	seenCanonSkillDirs := make(map[string]bool)
	seenNames := make(map[string]bool)
	discovered := make([]SiblingSkill, 0)

	for _, dir := range searchDirs {
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".") {
				continue
			}
			childDir := filepath.Join(dir, entry.Name())
			info, statErr := os.Stat(childDir)
			if statErr != nil || !info.IsDir() {
				continue
			}
			canonChild := canonicalSiblingPath(childDir)
			// 严禁软链指向工作区根目录之外的目标。
			childRel, childRelErr := filepath.Rel(canonRoot, canonChild)
			if childRelErr != nil || childRel == ".." || strings.HasPrefix(childRel, ".."+string(filepath.Separator)) || filepath.IsAbs(childRel) {
				continue
			}
			if canonChild == canonSelf || seenCanonSkillDirs[canonChild] {
				continue
			}

			skillFile := filepath.Join(childDir, "SKILL.md")
			fileInfo, fileErr := os.Stat(skillFile)
			if fileErr != nil || !fileInfo.Mode().IsRegular() {
				continue
			}
			data, readFileErr := os.ReadFile(skillFile)
			if readFileErr != nil {
				continue
			}
			content := string(data)
			// 排除由 skills-seed 自动生成的技能目录，仅导流人工维护的同级根技能。
			if strings.Contains(content, skillsSeedGeneratedMarker) {
				continue
			}

			name, desc := parseSiblingSkillMetadata(content, entry.Name())
			if name == "" {
				continue
			}
			relPath, relErr := filepath.Rel(canonRoot, canonicalSiblingPath(skillFile))
			if relErr != nil || relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) {
				continue
			}
			nameKey := strings.ToLower(name)
			if seenNames[nameKey] {
				continue
			}
			seenCanonSkillDirs[canonChild] = true
			seenNames[nameKey] = true
			discovered = append(discovered, SiblingSkill{
				Name:        name,
				Path:        filepath.ToSlash(relPath),
				Description: desc,
			})
		}
	}

	sort.Slice(discovered, func(i, j int) bool {
		if discovered[i].Name != discovered[j].Name {
			return discovered[i].Name < discovered[j].Name
		}
		return discovered[i].Path < discovered[j].Path
	})
	return discovered
}

var (
	siblingMdImageInlineRe = regexp.MustCompile(`!\[([^\]]*)\]\([^)\r\n]*\)`)
	siblingMdLinkInlineRe  = regexp.MustCompile(`\[([^\]]*)\]\([^)\r\n]*\)`)
	siblingMdImageRefRe    = regexp.MustCompile(`!\[([^\]]*)\]\[[^\]]*\]`)
	siblingMdLinkRefRe     = regexp.MustCompile(`\[([^\]]*)\]\[[^\]]*\]`)
	siblingHTMLTagRe       = regexp.MustCompile(`<[^>]+>`)
)

func parseSiblingSkillMetadata(content, fallbackName string) (name, description string) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if strings.HasPrefix(normalized, "---\n") {
		if end := strings.Index(normalized[4:], "\n---"); end >= 0 {
			var meta struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
			}
			if err := yaml.Unmarshal([]byte(normalized[4:4+end]), &meta); err == nil {
				name = sanitizeSiblingMarkdownInline(meta.Name)
				description = sanitizeSiblingSkillDescription(meta.Description)
			}
			normalized = normalized[4+end+4:]
		}
	}
	if name == "" {
		name = sanitizeSiblingMarkdownInline(fallbackName)
	}
	if description == "" {
		description = extractSiblingSkillFallbackDescription(normalized)
	}
	return name, description
}

func extractSiblingSkillFallbackDescription(body string) string {
	for _, rawLine := range strings.Split(body, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "<!--") {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			return sanitizeSiblingSkillDescription(strings.TrimPrefix(line, "# "))
		}
		if !strings.HasPrefix(line, "#") {
			return sanitizeSiblingSkillDescription(line)
		}
	}
	return ""
}

// sanitizeSiblingMarkdownInline 剥离同级技能 Name/Description 中的 Markdown 图片/链接、引用链接、HTML 标签、反引号与残留括号，
// 防止手写 SKILL.md 的相对路径链接注入 workspace-overview.md 后击穿 AuditReadiness。
func sanitizeSiblingMarkdownInline(raw string) string {
	s := strings.TrimSpace(raw)
	for i := 0; i < 4; i++ {
		next := siblingMdImageInlineRe.ReplaceAllString(s, " $1 ")
		next = siblingMdLinkInlineRe.ReplaceAllString(next, " $1 ")
		next = siblingMdImageRefRe.ReplaceAllString(next, " $1 ")
		next = siblingMdLinkRefRe.ReplaceAllString(next, " $1 ")
		if next == s {
			break
		}
		s = next
	}
	s = siblingHTMLTagRe.ReplaceAllString(s, " ")
	s = strings.NewReplacer("`", "", "**", "", "__", "", "~~", "").Replace(s)
	s = strings.NewReplacer("[", "", "]", "", "<", "", ">", "").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func sanitizeSiblingSkillDescription(raw string) string {
	cleaned := sanitizeSiblingMarkdownInline(raw)
	if cleaned == "" {
		return ""
	}
	if utf8.RuneCountInString(cleaned) <= maxSiblingSkillDescRunes {
		return cleaned
	}
	runes := []rune(cleaned)
	return strings.TrimRight(string(runes[:maxSiblingSkillDescRunes]), " ，,；;：:-") + "..."
}

func canonicalSiblingPath(p string) string {
	cleaned := filepath.Clean(p)
	if eval, err := filepath.EvalSymlinks(cleaned); err == nil {
		return filepath.Clean(eval)
	}
	parent := filepath.Dir(cleaned)
	if evalParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Join(filepath.Clean(evalParent), filepath.Base(cleaned))
	}
	return cleaned
}
