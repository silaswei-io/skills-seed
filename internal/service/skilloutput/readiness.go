package skilloutput

import (
	"go/parser"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/i18n"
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
// 支持直接传入真实目录或相对软链镜像路径。
func AuditReadiness(root string, requirements ReadinessRequirements) error {
	auditRoot := canonicalizeExistingPath(root)
	if err := auditSkillFrontmatter(filepath.Join(auditRoot, "SKILL.md")); err != nil {
		return err
	}
	for _, path := range cleanAuditPaths(requirements.ExpectedFiles) {
		if err := requireRegularFile(auditRoot, path); err != nil {
			return err
		}
	}
	if err := auditRequiredContent(auditRoot, requirements.RequiredContent); err != nil {
		return err
	}
	return auditMarkdownLinks(auditRoot, requirements.AllowedExternalRoots...)
}

// ReadinessError 表示生成技能产物的确定性就绪校验失败（支持国际化与结构化错误展示）。
type ReadinessError struct {
	CauseText string
	Err       error
}

func (e *ReadinessError) Error() string {
	return e.CauseText
}

func (e *ReadinessError) Unwrap() error {
	return e.Err
}

// UIErrorDetail 提供结构化终端错误块信息。
func (e *ReadinessError) UIErrorDetail() (title, cause, diagnostics string, hints []string) {
	return i18n.Get("UIErrorTitleReadiness"),
		e.CauseText,
		"",
		[]string{i18n.Get("UIErrorHintReadiness")}
}

func newReadinessError(key string, params map[string]interface{}, err error) error {
	msg := i18n.GetWithParams(key, params)
	return &ReadinessError{CauseText: msg, Err: err}
}

func auditSkillFrontmatter(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return newReadinessError("ReadinessErrReadSkillMD", map[string]interface{}{"Error": err.Error()}, err)
	}
	text := string(content)
	if !strings.HasPrefix(text, "---\n") {
		return newReadinessError("ReadinessErrFrontmatterMissing", nil, nil)
	}
	end := strings.Index(text[4:], "\n---\n")
	if end < 0 {
		return newReadinessError("ReadinessErrFrontmatterUnclosed", nil, nil)
	}
	var metadata map[string]any
	if err := yaml.Unmarshal([]byte(text[4:4+end]), &metadata); err != nil {
		return newReadinessError("ReadinessErrFrontmatterInvalid", map[string]interface{}{"Error": err.Error()}, err)
	}
	for _, field := range []string{"name", "description"} {
		value, ok := metadata[field].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return newReadinessError("ReadinessErrFrontmatterFieldMissing", map[string]interface{}{"Field": field}, nil)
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
			return newReadinessError("ReadinessErrReadProjection", map[string]interface{}{"Path": path, "Error": err.Error()}, err)
		}
		for _, value := range required[path] {
			value = strings.TrimSpace(value)
			if value != "" && !strings.Contains(string(content), value) {
				return newReadinessError("ReadinessErrMissingProjection", map[string]interface{}{"Path": path, "Value": value}, nil)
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
						return newReadinessError("ReadinessErrBrokenAnchor", map[string]interface{}{
							"Anchor": fragment,
							"Path":   filepath.ToSlash(path),
							"Link":   rawTarget,
						}, nil)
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
					return newReadinessError("ReadinessErrLinkEscapesRoot", map[string]interface{}{
						"Link": rawTarget,
						"Path": filepath.ToSlash(path),
					}, nil)
				}
				info, statErr := os.Stat(resolved)
				if statErr != nil || !info.Mode().IsRegular() {
					return newReadinessError("ReadinessErrBrokenLink", map[string]interface{}{
						"Link": rawTarget,
						"Path": filepath.ToSlash(path),
					}, statErr)
				}
				if _, canonErr := projectpath.CanonicalWithinRoot(allowedRoot, resolved); canonErr != nil {
					return newReadinessError("ReadinessErrLinkEscapesRoot", map[string]interface{}{
						"Link": rawTarget,
						"Path": filepath.ToSlash(path),
					}, canonErr)
				}
			} else {
				info, err := os.Stat(resolved)
				if err != nil || !info.Mode().IsRegular() {
					return newReadinessError("ReadinessErrBrokenLink", map[string]interface{}{
						"Link": rawTarget,
						"Path": filepath.ToSlash(path),
					}, err)
				}
				if _, err := projectpath.CanonicalWithinRoot(root, resolved); err != nil {
					return newReadinessError("ReadinessErrLinkEscapesRoot", map[string]interface{}{
						"Link": rawTarget,
						"Path": filepath.ToSlash(path),
					}, err)
				}
			}
			if fragment != "" && strings.EqualFold(filepath.Ext(resolved), ".md") {
				anchors, anchorErr := loadAnchors(resolved)
				if anchorErr != nil {
					return anchorErr
				}
				if !hasMarkdownHeadingAnchor(anchors, fragment) {
					return newReadinessError("ReadinessErrBrokenAnchor", map[string]interface{}{
						"Anchor": fragment,
						"Path":   filepath.ToSlash(path),
						"Link":   rawTarget,
					}, nil)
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

// extractMarkdownHeadingAnchors 从 Markdown AST 提取标题锚点集合，严格遵循单一 GFM slug 规则与无碰撞 `-1`/`-2` 递增规范。
func extractMarkdownHeadingAnchors(source []byte) map[string]bool {
	document := goldmark.DefaultParser().Parse(text.NewReader(source))
	anchors := make(map[string]bool)

	_ = markdownast.Walk(document, func(n markdownast.Node, entering bool) (markdownast.WalkStatus, error) {
		if !entering {
			return markdownast.WalkContinue, nil
		}
		heading, ok := n.(*markdownast.Heading)
		if !ok {
			return markdownast.WalkContinue, nil
		}
		plain := extractHeadingPlainText(heading, source)
		AllocateGFMHeadingAnchor(plain, anchors)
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
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *markdownast.String:
			b.Write(t.Value)
		case *markdownast.RawHTML:
			// 保留跨语言泛型标题（如 Result<T>、Option<Box<T>>）中被 CommonMark 识别为 RawHTML 的尖括号内容，
			// 确保 AST 校验与 GFMHeadingAnchor 生成的锚点 100% 一致。
			for i := 0; i < t.Segments.Len(); i++ {
				seg := t.Segments.At(i)
				b.Write(seg.Value(source))
			}
		case *markdownast.AutoLink:
			b.Write(t.Label(source))
		}
		return markdownast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// GFMHeadingAnchor 生成严格遵循 GitHub Flavored Markdown 规范的标题锚点 slug：
// 小写化、保留 Unicode 字母/数字（含 CJK）/下划线 `_`/连字符 `-`、空白字符转为 `-`、
// 删除 `.`/`*` 及其他标点符号（严禁将 `_` 或 `.` 替换为 `-`）。
func GFMHeadingAnchor(value string) string {
	lower := strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range lower {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '_', r == '-':
			b.WriteRune(r)
		case r == ' ' || r == '\t':
			b.WriteByte('-')
		}
	}
	return b.String()
}

// AllocateGFMHeadingAnchor 按 GFM 重复标题 `-1`/`-2` 规范分配全局唯一的最终锚点：
// used 记录已占用的完整最终锚点集合；当 base 或 base-N 已被占用时继续递增直到未占用，
// 并将最终分配的锚点登记进 used，彻底消除 Foo / Foo / Foo-1 与 Foo / Foo-1 / Foo 等交叉碰撞。
func AllocateGFMHeadingAnchor(value string, used map[string]bool) string {
	base := GFMHeadingAnchor(value)
	if base == "" {
		return ""
	}
	if used == nil {
		return base
	}
	if !used[base] {
		used[base] = true
		return base
	}
	for n := 1; ; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

func requireRegularFile(root, path string) error {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(path)))
	if err != nil {
		return newReadinessError("ReadinessErrExpectedFileMissing", map[string]interface{}{"Path": path, "Error": err.Error()}, err)
	}
	if !info.Mode().IsRegular() {
		return newReadinessError("ReadinessErrExpectedNotRegularFile", map[string]interface{}{"Path": path}, nil)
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
