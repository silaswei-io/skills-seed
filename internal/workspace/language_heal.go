package workspace

import (
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

// IsUnknownLanguage 判断配置或画像中的语言标识是否为空或未识别的 "unknown"。
func IsUnknownLanguage(lang string) bool {
	trimmed := strings.TrimSpace(lang)
	return trimmed == "" || strings.EqualFold(trimmed, "unknown")
}

// NormalizeConcreteLanguage 规范化具体语言名称；若为空或 unknown 则返回空字符串。
func NormalizeConcreteLanguage(lang string) string {
	trimmed := strings.ToLower(strings.TrimSpace(lang))
	if trimmed == "" || trimmed == "unknown" {
		return ""
	}
	return trimmed
}

// InferLanguageFromNavigation 从最新 CodeGraph 导航索引推断仓库主导语言（支持全主流生态与多语言混合仓，按文件数主占比判定，无单一语言偏向）。
func InferLanguageFromNavigation(index *codegraph.Index) string {
	if index == nil {
		return ""
	}
	langCounts := make(map[string]int)
	for _, f := range index.Files {
		lang := NormalizeConcreteLanguage(f.Language)
		if lang == "" {
			if ext := strings.ToLower(filepath.Ext(f.Path)); ext != "" {
				if rule, ok := sourceExtensionRuleByExt[ext]; ok {
					lang = rule.language
				}
			}
		}
		if lang != "" {
			langCounts[lang]++
		}
	}
	if dominant := dominantLanguageFromCounts(langCounts); dominant != "" {
		return dominant
	}

	// 无已索引源码文件时（如纯模板仓、契约仓或脚本仓），基于未索引文件后缀做主占比推断。
	extCounts := make(map[string]int)
	for _, p := range index.Unindexed {
		if ext := strings.ToLower(filepath.Ext(p)); ext != "" {
			extCounts[ext]++
		}
	}
	_, lang, ok := dominantLanguageFromExtensionCounts(extCounts)
	if ok {
		return lang
	}
	return ""
}

// ResolveProjectConcreteLanguage 按优先级（显式探测线索 > 子项目自身配置 > 目录最新探测）解析子项目的明确语言。
func ResolveProjectConcreteLanguage(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfig config.Reader, hints ...string) string {
	for _, hint := range hints {
		if concrete := NormalizeConcreteLanguage(hint); concrete != "" {
			return concrete
		}
	}
	if childCfg, exists, _, err := loadChildConfig(workspaceRoot, project, rootConfig); err == nil && exists && childCfg != nil {
		if concrete := NormalizeConcreteLanguage(childCfg.GetProjectConfig().Language); concrete != "" {
			return concrete
		}
	}
	if childRoot, err := ResolveProjectRoot(workspaceRoot, project); err == nil {
		if _, detectedLang, ok := DetectProjectKindAndLanguage(childRoot); ok {
			if concrete := NormalizeConcreteLanguage(detectedLang); concrete != "" {
				return concrete
			}
		}
	}
	return ""
}

// HealWorkspaceProjectsLanguage 自愈工作区配置中陈旧的空或 "unknown" 子项目语言，绝不覆盖已明确配置的具体语言。
func HealWorkspaceProjectsLanguage(workspaceRoot string, projects []config.WorkspaceProjectConfig, rootConfig config.Reader, hintsByID map[string][]string) ([]config.WorkspaceProjectConfig, bool) {
	if len(projects) == 0 {
		return projects, false
	}
	updated := make([]config.WorkspaceProjectConfig, len(projects))
	copy(updated, projects)
	changed := false
	for i := range updated {
		if !IsUnknownLanguage(updated[i].Language) {
			continue
		}
		var hints []string
		if hintsByID != nil {
			hints = hintsByID[updated[i].ID]
		}
		if concrete := ResolveProjectConcreteLanguage(workspaceRoot, updated[i], rootConfig, hints...); concrete != "" {
			updated[i].Language = concrete
			changed = true
		}
	}
	return updated, changed
}

// dominantLanguageFromCounts 按严格主导占比（单一语言或 >=60% 明确多数且无并列）选择主导语言；
// 对 50/50 或无明确主导语言的均衡多语言混合仓返回空串，严禁按字母序强判单一语言覆盖 unknown。
func dominantLanguageFromCounts(counts map[string]int) string {
	if len(counts) == 0 {
		return ""
	}
	total := 0
	uniqueLangs := 0
	topLang := ""
	topCount := 0
	topTies := 0
	for rawLang, cnt := range counts {
		lang := NormalizeConcreteLanguage(rawLang)
		if cnt <= 0 || lang == "" {
			continue
		}
		total += cnt
		uniqueLangs++
		switch {
		case cnt > topCount:
			topCount = cnt
			topLang = lang
			topTies = 1
		case cnt == topCount:
			topTies++
		}
	}
	if total == 0 || topCount == 0 || topTies > 1 {
		return ""
	}
	// 多语言混合仓要求主导语言占比 >= 60%（整数比较 topCount*5 >= total*3），避免均衡混合仓被误覆盖。
	if uniqueLangs >= 2 && topCount*5 < total*3 {
		return ""
	}
	return topLang
}
