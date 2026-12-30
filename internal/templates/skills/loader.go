package skills

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"text/template"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
)

// Loader Skills 模板加载器
type Loader struct {
	agentName string
	locale    string
	templates map[string]*template.Template
}

// RenderedFile 表示由模板渲染出的附加文件
type RenderedFile struct {
	Path    string
	Content string
}

// ReferenceItem 描述 SKILL.md 中链接的一个按需参考文件。
type ReferenceItem struct {
	Title       string
	Description string
	Path        string
}

// ReferenceGroup 描述主技能文档中的一组参考文件。
type ReferenceGroup struct {
	Title string
	Items []ReferenceItem
}

// NewLoader 创建 Skills 模板加载器
func NewLoader(locale string) *Loader {
	return NewLoaderForAgent(metadata.CommonTemplateProvider, locale)
}

// NewLoaderForAgent 创建指定 Agent 的 Skills 模板加载器
func NewLoaderForAgent(agentName, locale string) *Loader {
	if agentName == "" {
		agentName = metadata.CommonTemplateProvider
	}
	if locale == "" {
		locale = config.DefaultSkillsLocale
	}
	return &Loader{
		agentName: strings.ToLower(agentName),
		locale:    locale,
		templates: make(map[string]*template.Template),
	}
}

// Load 加载指定名称的 Skills 模板
func (l *Loader) Load(name string) (*template.Template, error) {
	entry, ok := TemplateCatalogEntry(name)
	if !ok {
		return nil, fs.ErrNotExist
	}
	return l.loadCatalogTemplate(entry)
}

// LoadReference 加载 references 目录下的模板
// dir 表示目录名（如 "patterns"）
// category 表示分类名（如 "api", "business", "utils"）
func (l *Loader) LoadReference(dir, category string) (*template.Template, error) {
	key := dir + "/" + category
	tmpl, err := l.loadTemplate(key, "project/references/"+dir+"/"+category, metadata.SkillsTemplateExt)
	if err == nil {
		return tmpl, nil
	}
	if dir == "patterns" && category != "default" && errors.Is(err, fs.ErrNotExist) {
		return l.loadTemplate(dir+"/default", "project/references/"+dir+"/default", metadata.SkillsTemplateExt)
	}
	return nil, err
}

// LoadProjectOverview 加载项目概览模板（特殊处理）
func (l *Loader) LoadProjectOverview() (*template.Template, error) {
	return l.Load("project-reference-overview")
}

// LoadReferenceFile 加载 references/ 下的独立模板。
func (l *Loader) LoadReferenceFile(name string) (*template.Template, error) {
	return l.Load("project-reference-" + name)
}

// Render 渲染指定名称的模板
func (l *Loader) Render(name string, data interface{}) (string, error) {
	tmpl, err := l.Load(name)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return normalizeMarkdown(buf.String()), nil
}

// RenderReference 渲染 references 模板
// dir 表示目录名（如 "patterns"）
// category 表示分类名（如 "api", "business", "utils"）
func (l *Loader) RenderReference(dir, category string, data interface{}) (string, error) {
	tmpl, err := l.LoadReference(dir, category)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return normalizeMarkdown(buf.String()), nil
}

// RenderPattern 渲染模式模板（便捷方法）
func (l *Loader) RenderPattern(category string, data interface{}) (string, error) {
	return l.RenderReference("patterns", category, data)
}

// RenderProjectOverview 渲染项目概览模板（便捷方法）
func (l *Loader) RenderProjectOverview(data interface{}) (string, error) {
	tmpl, err := l.LoadProjectOverview()
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return normalizeMarkdown(buf.String()), nil
}

// RenderReferenceFile 渲染独立的 references/{name}.md 模板。
func (l *Loader) RenderReferenceFile(name string, data interface{}) (string, error) {
	tmpl, err := l.LoadReferenceFile(name)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return normalizeMarkdown(buf.String()), nil
}

// RenderRelative 渲染 skills 模板目录下的任意相对模板
func (l *Loader) RenderRelative(relativeName string, data interface{}) (string, error) {
	tmpl, err := l.loadTemplate("relative/"+relativeName, relativeName, metadata.SkillsTemplateExt)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return normalizeMarkdown(buf.String()), nil
}

func (l *Loader) catalogTemplatePath(entry TemplateEntry) (string, error) {
	var lastErr error
	for _, agentName := range l.templateAgentNames() {
		if !l.entryAllowsProvider(entry, agentName) {
			continue
		}
		localizedPath := metadata.SkillsTemplatePath(agentName, entry.RelativeName, l.locale, entry.Ext)
		if _, err := embedfs.FS.ReadFile(localizedPath); err == nil {
			return localizedPath, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			lastErr = err
		}

		defaultPath := metadata.SkillsTemplatePath(agentName, entry.RelativeName, "", entry.Ext)
		if _, err := embedfs.FS.ReadFile(defaultPath); err == nil {
			return defaultPath, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			lastErr = err
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return "", fs.ErrNotExist
}

func (l *Loader) entryAllowsProvider(entry TemplateEntry, provider string) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	for _, allowed := range entry.Providers {
		if provider == strings.ToLower(allowed) {
			return true
		}
	}
	return false
}

// Clear 清除缓存
func (l *Loader) Clear() {
	l.templates = make(map[string]*template.Template)
}

// TemplateExists 检查模板是否存在
func (l *Loader) TemplateExists(name string) bool {
	_, err := l.Load(name)
	return err == nil
}

// GetLocale 获取当前语言设置
func (l *Loader) GetLocale() string {
	return l.locale
}

func (l *Loader) loadTemplate(key, relativeName, ext string) (*template.Template, error) {
	if cached, ok := l.templates[key]; ok {
		return cached, nil
	}

	data, err := l.readTemplateData(relativeName, ext)
	if err != nil {
		return nil, err
	}

	tmpl, err := template.New(key).Option("missingkey=error").Funcs(funcMap()).Parse(string(data))
	if err != nil {
		return nil, err
	}

	l.templates[key] = tmpl
	return tmpl, nil
}

func (l *Loader) loadCatalogTemplate(entry TemplateEntry) (*template.Template, error) {
	if cached, ok := l.templates[entry.ID]; ok {
		return cached, nil
	}

	templatePath, err := l.catalogTemplatePath(entry)
	if err != nil {
		return nil, err
	}
	data, err := embedfs.FS.ReadFile(templatePath)
	if err != nil {
		return nil, err
	}
	tmpl, err := template.New(entry.ID).Option("missingkey=error").Funcs(funcMap()).Parse(string(data))
	if err != nil {
		return nil, err
	}
	l.templates[entry.ID] = tmpl
	return tmpl, nil
}

func (l *Loader) readTemplateData(relativeName, ext string) ([]byte, error) {
	var lastErr error
	for _, agentName := range l.templateAgentNames() {
		localizedPath := metadata.SkillsTemplatePath(agentName, relativeName, l.locale, ext)
		data, err := embedfs.FS.ReadFile(localizedPath)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			lastErr = err
		}

		defaultPath := metadata.SkillsTemplatePath(agentName, relativeName, "", ext)
		data, err = embedfs.FS.ReadFile(defaultPath)
		if err == nil {
			return data, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			lastErr = err
		}
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, fs.ErrNotExist
}

func (l *Loader) templateAgentNames() []string {
	return metadata.TemplateProviderFallbacks(l.agentName)
}

func funcMap() template.FuncMap {
	return template.FuncMap{
		"mul": func(a, b interface{}) float64 {
			return toFloat(a) * toFloat(b)
		},
		"upper": func(v interface{}) string {
			return strings.ToUpper(fmt.Sprint(v))
		},
		"add": func(a, b interface{}) int {
			return int(toFloat(a) + toFloat(b))
		},
		"anchor": markdownAnchor,
		"newAnchorTracker": func() map[string]bool {
			return make(map[string]bool)
		},
		"nextAnchor": func(used map[string]bool, value interface{}) string {
			return skilloutput.AllocateGFMHeadingAnchor(fmt.Sprint(value), used)
		},
		"yamlQuote": func(v interface{}) string {
			return strconv.Quote(strings.TrimSpace(fmt.Sprint(v)))
		},
		"mdCell": func(v interface{}) string {
			s := strings.TrimSpace(fmt.Sprint(v))
			s = strings.ReplaceAll(s, "\r\n", " ")
			s = strings.ReplaceAll(s, "\n", " ")
			s = strings.ReplaceAll(s, "|", `\|`)
			return s
		},
		"mdCode": func(v interface{}) string {
			return markdownInlineCode(fmt.Sprint(v))
		},
		"mdCodeBlock": func(lang, v interface{}) string {
			return markdownCodeBlock(fmt.Sprint(lang), fmt.Sprint(v))
		},
		"hasNewline": func(v interface{}) bool {
			return strings.Contains(fmt.Sprint(v), "\n")
		},
		"includeSkillsSeedGeneratedNotice": func() bool {
			return config.DefaultIncludeSkillsSeedGeneratedNotice
		},
	}
}

// markdownInlineCode 按 CommonMark §6.1 规范用安全多反引号定界包裹行内代码片段，
// 防止 .Function/.BadExample 内嵌反引号提前闭合代码段并把方括号表达式误解析为 Markdown 链接。
func markdownInlineCode(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	maxRun := longestBacktickRun(s)
	fence := strings.Repeat("`", maxRun+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

// markdownCodeBlock 按 CommonMark §4.5 规范以 max(3, longestBacktickRun+1) 个反引号围栏安全包裹多行代码块，
// 防止多行 DataFlow/DependencyGraph 内嵌 ``` / ```mermaid 围栏提前闭合外层代码块并破坏后续章节或触发 AuditReadiness 失败。
func markdownCodeBlock(lang, raw string) string {
	body := strings.ReplaceAll(raw, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.TrimRight(body, "\n")
	fenceLen := longestBacktickRun(body) + 1
	if fenceLen < 3 {
		fenceLen = 3
	}
	fence := strings.Repeat("`", fenceLen)
	info := strings.ReplaceAll(strings.TrimSpace(lang), "`", "")
	return fence + info + "\n" + body + "\n" + fence
}

func longestBacktickRun(s string) int {
	maxRun := 0
	curRun := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			curRun++
			if curRun > maxRun {
				maxRun = curRun
			}
		} else {
			curRun = 0
		}
	}
	return maxRun
}

func markdownAnchor(value interface{}) string {
	return skilloutput.GFMHeadingAnchor(fmt.Sprint(value))
}

func normalizeMarkdown(content string) string {
	lines := strings.Split(content, "\n")
	normalized := make([]string, 0, len(lines))
	inFence := false
	fenceChar := byte(0)
	fenceLen := 0
	blankCount := 0

	for _, line := range lines {
		if !inFence {
			if ch, n := skilloutput.DetectCodeFenceStart(line); n >= 3 {
				inFence = true
				fenceChar = ch
				fenceLen = n
				blankCount = 0
				normalized = append(normalized, line)
				continue
			}
		} else {
			if skilloutput.IsCodeFenceClose(line, fenceChar, fenceLen) {
				inFence = false
				fenceChar = 0
				fenceLen = 0
				blankCount = 0
			}
			normalized = append(normalized, line)
			continue
		}
		if strings.TrimSpace(line) == "" {
			blankCount++
			if blankCount > 1 {
				continue
			}
			normalized = append(normalized, "")
			continue
		}

		blankCount = 0
		normalized = append(normalized, line)
	}

	return strings.TrimRight(strings.Join(normalized, "\n"), "\n") + "\n"
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case float32:
		return float64(n)
	case float64:
		return n
	default:
		return 0
	}
}
