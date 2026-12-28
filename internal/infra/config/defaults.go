package config

import (
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
)

const (
	// DefaultToolLocale 控制 CLI 文案、配置模板和 seed context 模板的默认语言。
	DefaultToolLocale = i18n.DefaultLocale
	// DefaultSkillsLocale 控制 AI 输出、沉淀内容和生成 Skills 的默认语言。
	DefaultSkillsLocale = i18n.LocaleEnglish
	// DefaultSaveRenderedPrompts 表示默认保留渲染后的提示词文件，便于排查 AI 调用输入。
	DefaultSaveRenderedPrompts = true
	// DefaultAutoDeleteRenderedPrompts 表示默认不自动删除运行时提示词文件。
	DefaultAutoDeleteRenderedPrompts = false
	// DefaultSaveAgentOutputs 表示默认保留 Agent 原始输出文件，便于排查 AI 调用结果。
	DefaultSaveAgentOutputs = DefaultSaveRenderedPrompts
	// DefaultAutoDeleteAgentOutputs 表示默认不自动删除运行时 Agent 输出文件。
	DefaultAutoDeleteAgentOutputs = DefaultAutoDeleteRenderedPrompts
	// DefaultIncludeSkillsSeedGeneratedNotice 表示默认不在生成文件中写入 skills-seed 生成标记。
	DefaultIncludeSkillsSeedGeneratedNotice = false
	// DefaultAnalyzeSourceFilesOnly 表示默认只把源码和构建配置纳入结构化分析。
	DefaultAnalyzeSourceFilesOnly = true
	// DefaultSkillsDir 是 Skills 主输出的默认单一真源基目录（与 LLM 厂商彻底解耦）。
	DefaultSkillsDir = ".agents/skills"
	// DefaultSkillsFallbackName 是项目名与 skills.name 均为空时的兜底 Skill 目录名。
	DefaultSkillsFallbackName = "skills-seed-skills"
	// DefaultSkillsTarget 表示未指定旧版 skills.target 时的统一目标键（供 manifest 等内部归档使用）。
	DefaultSkillsTarget = "default"
)

// IsSupportedLocale 判断 CLI 或配置中的语言值是否受支持。
// 空值也视为合法，调用方可在后续流程中套用默认语言。
func IsSupportedLocale(locale string) bool {
	switch strings.TrimSpace(locale) {
	case "", i18n.LocaleChinese, i18n.LocaleEnglish:
		return true
	default:
		return false
	}
}

func NormalizeToolLocale(locale string) string {
	switch strings.TrimSpace(locale) {
	case i18n.LocaleEnglish:
		return i18n.LocaleEnglish
	case i18n.LocaleChinese:
		return i18n.LocaleChinese
	default:
		return DefaultToolLocale
	}
}

func NormalizeSkillsLocale(locale string) string {
	switch strings.TrimSpace(locale) {
	case i18n.LocaleChinese:
		return i18n.LocaleChinese
	case i18n.LocaleEnglish:
		return i18n.LocaleEnglish
	default:
		return DefaultSkillsLocale
	}
}

// TemplateLocaleSuffix 返回模板语言后缀；zh-CN 模板沿用无后缀的内嵌默认文件。
func TemplateLocaleSuffix(locale string) string {
	locale = strings.TrimSpace(locale)
	if locale == "" || strings.EqualFold(locale, DefaultToolLocale) {
		return ""
	}
	return locale
}

func DefaultSkillsPathForTarget(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "claude":
		return filepath.ToSlash(filepath.Join(".claude", "skills", "skills-seed-skills"))
	case "codex":
		return filepath.ToSlash(filepath.Join(".agents", "skills", "skills-seed-skills"))
	default:
		return filepath.ToSlash(filepath.Join(".skills", "skills-seed-skills"))
	}
}

// DefaultHiddenExcludePatterns 返回新版安全隐藏元目录与根隐藏配置文件排除集，
// 用于初始化默认排除规则，以及在加载存量配置时原地替换历史遗留的宽泛条目 ".*"，
// 既阻断常见工具/IDE/缓存/沙箱隐藏目录，又保留 */.template/ 等嵌套源码模板或契约目录。
func DefaultHiddenExcludePatterns() []string {
	return []string{
		"**/.git/**",
		"**/.svn/**",
		"**/.hg/**",
		"**/.skills-seed/**",
		"**/.skills-seed.backup/**",
		"**/.codegraph/**",
		"**/.agents/**",
		"**/.claude/**",
		"**/.cursor/**",
		"**/.windsurf/**",
		"**/.codex/**",
		"**/.skills/**",
		"**/.idea/**",
		"**/.vscode/**",
		"**/.vs/**",
		"**/.fleet/**",
		"**/.eclipse/**",
		"**/.settings/**",
		"**/.test/**",
		"**/.cache/**",
		"**/.pytest_cache/**",
		"**/.mypy_cache/**",
		"**/.ruff_cache/**",
		"**/.tox/**",
		"**/.venv/**",
		"**/.gradle/**",
		"**/.mvn/**",
		"**/.next/**",
		"**/.nuxt/**",
		"**/.turbo/**",
		"**/.parcel-cache/**",
		"**/.svelte-kit/**",
		"**/.output/**",
		"**/.terraform/**",
		".DS_Store",
		".env",
		".env.*",
		".gitignore",
		".gitattributes",
		".gitmodules",
		".dockerignore",
		".npmignore",
		".editorconfig",
		".eslintcache",
	}
}

// DefaultExcludePatterns 返回初始化配置写入的全局排除规则。
// 这些规则精确排除常见隐藏工具/IDE/缓存/沙箱目录、根隐藏配置文件、依赖目录、构建产物、临时文件和常见二进制资源，
// 避免使用宽泛的 ".*" 误伤嵌套源码模板或契约目录（如 */.template/）。
func DefaultExcludePatterns() []string {
	patterns := DefaultHiddenExcludePatterns()
	return append(patterns,
		"vendor/**",
		"node_modules/**",
		"dist/**",
		"build/**",
		"out/**",
		"target/**",
		"coverage/**",
		"tmp/**",
		"temp/**",
		"*.log",
		"*.tmp",
		"*.bak",
		"*.swp",
		"*.zip",
		"*.tar",
		"*.tar.gz",
		"*.tgz",
		"*.rar",
		"*.7z",
		"*.png",
		"*.jpg",
		"*.jpeg",
		"*.gif",
		"*.webp",
		"*.ico",
		"*.pdf",
		"*.mp4",
		"*.mov",
	)
}

// LearnBuiltinExcludePatterns 返回学习阶段必须排除的内置目录，防止分析 Git 元数据和根级/嵌套子项目已生成的技能与索引产物。
func LearnBuiltinExcludePatterns() []string {
	return []string{
		".git/**",
		".skills-seed/**",
		".skills-seed.backup/**",
		".codegraph/**",
		".claude/**",
		".agents/**",
		".cursor/**",
		".windsurf/**",
		".codex/**",
		".skills/**",
		"**/.git/**",
		"**/.skills-seed/**",
		"**/.skills-seed.backup/**",
		"**/.codegraph/**",
		"**/.claude/**",
		"**/.agents/**",
		"**/.cursor/**",
		"**/.windsurf/**",
		"**/.codex/**",
		"**/.skills/**",
	}
}

// LearnExcludePatterns 合并用户配置排除规则和生成的 Skills 输出目录，用于 learn/current 的文件选择。
func LearnExcludePatterns(configExcludes, generatedSkillDirs []string) []string {
	excludes := LearnBuiltinExcludePatterns()
	excludes = append(excludes, configExcludes...)
	for _, dir := range generatedSkillDirs {
		dir = strings.TrimSpace(filepath.ToSlash(dir))
		if dir != "" {
			excludes = append(excludes, dir+"/**")
		}
	}
	return excludes
}
