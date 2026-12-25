package skilloutput

import (
	"fmt"
	"go/parser"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/yuin/goldmark"
	markdownast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"
)

// ReadinessRequirements 描述生成结果必须满足的确定性交付条件。
type ReadinessRequirements struct {
	ExpectedFiles        []string
	RequiredContent      map[string][]string
	AllowedExternalRoots []string // 允许跨出当前 skill 根目录回链的受控外部目录（如工作区根 skill 的 rules 目录）。
}

// AuditReadiness 在 staging 发布前校验 Skill 入口、计划文件、本地链接和关键知识投影。
func AuditReadiness(root string, requirements ReadinessRequirements) error {
	if err := auditSkillFrontmatter(filepath.Join(root, "SKILL.md")); err != nil {
		return err
	}
	for _, path := range cleanAuditPaths(requirements.ExpectedFiles) {
		if err := requireRegularFile(root, path); err != nil {
			return err
		}
	}
	if err := auditRequiredContent(root, requirements.RequiredContent); err != nil {
		return err
	}
	return auditMarkdownLinks(root, requirements.AllowedExternalRoots...)
}

func auditSkillFrontmatter(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("skill readiness: read SKILL.md: %w", err)
	}
	text := string(content)
	if !strings.HasPrefix(text, "---\n") {
		return fmt.Errorf("skill readiness: SKILL.md must start with YAML frontmatter")
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return fmt.Errorf("skill readiness: SKILL.md frontmatter is not closed")
	}
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(text[4:4+end]), &metadata); err != nil {
		return fmt.Errorf("skill readiness: invalid SKILL.md frontmatter: %w", err)
	}
	for _, field := range []string{"name", "description"} {
		value, ok := metadata[field].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return fmt.Errorf("skill readiness: SKILL.md frontmatter requires non-empty %s", field)
		}
	}
	return nil
}

func auditRequiredContent(root string, required map[string][]string) error {
	paths := make([]string, 0, len(required))
	for path := range required {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if err != nil {
			return fmt.Errorf("skill readiness: read required projection %q: %w", path, err)
		}
		for _, value := range required[path] {
			value = strings.TrimSpace(value)
			if value != "" && !strings.Contains(string(content), value) {
				return fmt.Errorf("skill readiness: %q is missing required projection %q", path, value)
			}
		}
	}
	return nil
}

func auditMarkdownLinks(root string, allowedExternalRoots ...string) error {
	anchorCache := make(map[string]map[string]bool)
	loadAnchors := func(mdFilePath string) (map[string]bool, error) {
		cleanFile := filepath.Clean(mdFilePath)
		if cached, ok := anchorCache[cleanFile]; ok {
			return cached, nil
		}
		data, err := os.ReadFile(cleanFile)
		if err != nil {
			return nil, err
		}
		anchors := extractMarkdownHeadingAnchors(data)
		anchorCache[cleanFile] = anchors
		return anchors, nil
	}

	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || strings.ToLower(filepath.Ext(path)) != ".md" {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		anchorCache[filepath.Clean(path)] = extractMarkdownHeadingAnchors(content)

		for _, rawTarget := range markdownLinkTargets(string(content)) {
			target, fragment, isLocal := parseLocalMarkdownTarget(rawTarget)
			if !isLocal {
				continue
			}
			if target == "" {
				if fragment != "" {
					anchors, anchorErr := loadAnchors(path)
					if anchorErr != nil {
						return anchorErr
					}
					if !hasMarkdownHeadingAnchor(anchors, fragment) {
						return fmt.Errorf("skill readiness: broken anchor %q in %q (link %q)", fragment, filepath.ToSlash(path), rawTarget)
					}
				}
				continue
			}
			resolved := filepath.Clean(filepath.Join(filepath.Dir(path), filepath.FromSlash(target)))
			rel, err := filepath.Rel(root, resolved)
			escapesRoot := err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
			if escapesRoot {
				allowedRoot := matchingAllowedExternalRoot(resolved, allowedExternalRoots)
				if allowedRoot == "" {
					return fmt.Errorf("skill readiness: link %q in %q escapes skill root", rawTarget, filepath.ToSlash(path))
				}
				info, statErr := os.Stat(resolved)
				if statErr != nil || !info.Mode().IsRegular() {
					return fmt.Errorf("skill readiness: broken link %q in %q", rawTarget, filepath.ToSlash(path))
				}
				if _, canonErr := projectpath.CanonicalWithinRoot(allowedRoot, resolved); canonErr != nil {
					return fmt.Errorf("skill readiness: link %q in %q escapes skill root", rawTarget, filepath.ToSlash(path))
				}
			} else {
				info, err := os.Stat(resolved)
				if err != nil || !info.Mode().IsRegular() {
					return fmt.Errorf("skill readiness: broken link %q in %q", rawTarget, filepath.ToSlash(path))
				}
				if _, err := projectpath.CanonicalWithinRoot(root, resolved); err != nil {
					return fmt.Errorf("skill readiness: link %q in %q escapes skill root", rawTarget, filepath.ToSlash(path))
				}
			}
			if fragment != "" && strings.EqualFold(filepath.Ext(resolved), ".md") {
				anchors, anchorErr := loadAnchors(resolved)
				if anchorErr != nil {
					return anchorErr
				}
				if !hasMarkdownHeadingAnchor(anchors, fragment) {
					return fmt.Errorf("skill readiness: broken anchor %q in %q (link %q)", fragment, filepath.ToSlash(path), rawTarget)
				}
			}
		}
		return nil
	})
}

func matchingAllowedExternalRoot(resolved string, allowedRoots []string) string {
	canonResolved := canonicalizeExistingPath(resolved)
	for _, rawRoot := range allowedRoots {
		cleanedRoot := strings.TrimSpace(rawRoot)
		if cleanedRoot == "" {
			continue
		}
		absRoot, err := filepath.Abs(filepath.Clean(cleanedRoot))
		if err != nil {
			continue
		}
		canonRoot := canonicalizeExistingPath(absRoot)
		rel, err := filepath.Rel(canonRoot, canonResolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return canonRoot
	}
	return ""
}

func canonicalizeExistingPath(path string) string {
	if eval, err := filepath.EvalSymlinks(path); err == nil {
		return filepath.Clean(eval)
	}
	parent := filepath.Dir(path)
	if evalParent, err := filepath.EvalSymlinks(parent); err == nil {
		return filepath.Join(filepath.Clean(evalParent), filepath.Base(path))
	}
	return filepath.Clean(path)
}

// LocalMarkdownLinkTargets 从 Markdown 正文 AST 提取全部本地文件链接路径（剥离 #fragment，排除外部 URL 与纯页内锚点）。
func LocalMarkdownLinkTargets(content string) []string {
	rawTargets := markdownLinkTargets(content)
	out := make([]string, 0, len(rawTargets))
	for _, raw := range rawTargets {
		filePart, _, isLocal := parseLocalMarkdownTarget(raw)
		if isLocal && filePart != "" {
			out = append(out, filePart)
		}
	}
	return out
}

// markdownLinkTargets 从 Markdown AST 提取链接目标。
// 标准解析器负责区分链接与代码、普通括号等语法，避免把源码调用参数误当成本地路径。
func markdownLinkTargets(content string) []string {
	source := []byte(content)
	document := goldmark.DefaultParser().Parse(text.NewReader(source))
	targets := make([]string, 0)
	collectMarkdownLinkTargets(document, source, &targets)
	return targets
}

func collectMarkdownLinkTargets(node markdownast.Node, source []byte, targets *[]string) {
	for child := node.FirstChild(); child != nil; child = child.NextSibling() {
		if target, ok := markdownNodeLinkTarget(child); ok && !isEmbeddedSourceExpressionLink(child, source) {
			*targets = append(*targets, string(target))
		}
		collectMarkdownLinkTargets(child, source, targets)
	}
}

func markdownNodeLinkTarget(node markdownast.Node) ([]byte, bool) {
	switch link := node.(type) {
	case *markdownast.Link:
		return link.Destination, true
	case *markdownast.Image:
		return link.Destination, true
	default:
		return nil, false
	}
}

// isEmbeddedSourceExpressionLink 识别被 CommonMark 解释为链接的索引、泛型和调用表达式。
// 只有完整结构能被 Go 语法接受时才豁免；单引号下标先规范化，以兼容常见的 JS/Python 源码。
func isEmbeddedSourceExpressionLink(node markdownast.Node, source []byte) bool {
	link, ok := node.(*markdownast.Link)
	if !ok {
		return false
	}
	label, ok := link.FirstChild().(*markdownast.Text)
	if !ok || label != link.LastChild() || label.Segment.Start == 0 {
		return false
	}
	open := label.Segment.Start - 1
	if open == 0 || source[open] != '[' || !isMarkdownLinkEmbeddedChar(source[open-1]) {
		return false
	}
	index := strings.TrimSpace(string(label.Segment.Value(source)))
	if len(index) >= 2 && index[0] == '\'' && index[len(index)-1] == '\'' {
		index = strconv.Quote(index[1 : len(index)-1])
	}
	argument := string(link.Destination)
	if argument == "..." {
		argument = "placeholder"
	}
	candidate := "value[" + index + "](" + argument + ")"
	_, err := parser.ParseExpr(candidate)
	return err == nil
}

func isMarkdownLinkEmbeddedChar(char byte) bool {
	return char == '_' || char == ')' || (char >= '0' && char <= '9') || (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z')
}

func parseLocalMarkdownTarget(raw string) (filePart string, fragment string, isLocal bool) {
	target := strings.TrimSpace(raw)
	if target == "" || strings.HasPrefix(target, "mailto:") || strings.Contains(target, "://") {
		return "", "", false
	}
	if strings.HasPrefix(target, "#") {
		return "", strings.TrimSpace(target[1:]), true
	}
	if index := strings.Index(target, "#"); index >= 0 {
		return strings.TrimSpace(target[:index]), strings.TrimSpace(target[index+1:]), true
	}
	return target, "", true
}

func hasMarkdownHeadingAnchor(anchors map[string]bool, rawFragment string) bool {
	frag := strings.ToLower(strings.TrimSpace(rawFragment))
	if frag == "" {
		return true
	}
	if anchors[frag] {
		return true
	}
	if unescaped, err := url.PathUnescape(frag); err == nil {
		if anchors[strings.ToLower(strings.TrimSpace(unescaped))] {
			return true
		}
	}
	return false
}

// extractMarkdownHeadingAnchors 从 Markdown AST 提取标题锚点集合，严格遵循 GFM 重复标题 `-1`/`-2` 递增规则。
func extractMarkdownHeadingAnchors(source []byte) map[string]bool {
	document := goldmark.DefaultParser().Parse(text.NewReader(source))
	anchors := make(map[string]bool)
	primaryCounts := make(map[string]int)
	gfmCounts := make(map[string]int)

	registerSlug := func(slug string, counts map[string]int) {
		if slug == "" {
			return
		}
		count := counts[slug]
		counts[slug] = count + 1
		if count == 0 {
			anchors[slug] = true
		} else {
			anchors[slug+"-"+strconv.Itoa(count)] = true
		}
	}

	_ = markdownast.Walk(document, func(n markdownast.Node, entering bool) (markdownast.WalkStatus, error) {
		if !entering {
			return markdownast.WalkContinue, nil
		}
		heading, ok := n.(*markdownast.Heading)
		if !ok {
			return markdownast.WalkContinue, nil
		}
		plain := extractHeadingPlainText(heading, source)
		primary := templateHeadingAnchorSlug(plain)
		gfm := gfmHeadingAnchorSlug(plain)
		registerSlug(primary, primaryCounts)
		if gfm != "" && gfm != primary {
			registerSlug(gfm, gfmCounts)
		}
		return markdownast.WalkSkipChildren, nil
	})
	return anchors
}

func extractHeadingPlainText(heading *markdownast.Heading, source []byte) string {
	var b strings.Builder
	_ = markdownast.Walk(heading, func(n markdownast.Node, entering bool) (markdownast.WalkStatus, error) {
		if !entering {
			return markdownast.WalkContinue, nil
		}
		switch t := n.(type) {
		case *markdownast.Text:
			b.Write(t.Segment.Value(source))
			if t.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *markdownast.String:
			b.Write(t.Value)
		}
		return markdownast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// templateHeadingAnchorSlug 与模板函数 anchor / stableHeadingAnchor 保持一致的标题锚点归一化。
func templateHeadingAnchorSlug(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	previousHyphen := false
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			previousHyphen = false
		case r == ' ' || r == '-' || r == '_' || r == '.':
			if !previousHyphen && b.Len() > 0 {
				b.WriteRune('-')
				previousHyphen = true
			}
		case r >= 0x4e00 && r <= 0x9fff, unicode.IsLetter(r), unicode.IsNumber(r):
			b.WriteRune(r)
			previousHyphen = false
		}
	}
	return strings.Trim(b.String(), "-")
}

// gfmHeadingAnchorSlug 遵循 GitHub Flavored Markdown 原生标题锚点规则（保留下划线与连续连字符）。
func gfmHeadingAnchorSlug(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range lower {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '_', r == '-':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

func requireRegularFile(root, path string) error {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return fmt.Errorf("skill readiness: expected file %q is missing: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("skill readiness: expected path %q is not a regular file", path)
	}
	return nil
}

func cleanAuditPaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		path = filepath.ToSlash(filepath.Clean(strings.TrimSpace(path)))
		if path == "" || path == "." || strings.HasPrefix(path, "../") || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}
