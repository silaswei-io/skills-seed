package generator

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

const (
	// maxGuidanceSummaryRunes 限制入口描述中职责摘要的最大字符数，防止长段落冲淡关键路由信号。
	maxGuidanceSummaryRunes = 44
	// maxGuidanceFrameworks 限制入口描述中展示的框架/运行时数量上限。
	maxGuidanceFrameworks = 3
	// maxGuidanceDomainTopics 限制从模块、模式与能力入口动态提取的高频主题词上限。
	maxGuidanceDomainTopics = 6
	// maxGuidanceShortTopics 限制 Agent 元数据简短描述中保留的核心主题词上限。
	maxGuidanceShortTopics = 3
	// maxGuidanceTemplateScopes 限制模板型子项目提取的代表性模板目录数上限。
	maxGuidanceTemplateScopes = 4
	// maxGuidanceResourceTerms 限制纯资源型子项目提取的规则/工作流信号词上限。
	maxGuidanceResourceTerms = 4
	// maxTopicTermDisplayWidth 限制单个动态主题短语的最大显示宽度（CJK 计 2，ASCII 计 1），兼顾中英文短语容量。
	maxTopicTermDisplayWidth = 32
	// minTopicTermRunes 限制单个动态主题短语的最小字符长度，过滤单字符噪声。
	minTopicTermRunes = 2
)

// skillGuidanceContext 汇总动态生成 SKILL.md 与 openai.yaml 描述所需的已学项目事实。
type skillGuidanceContext struct {
	ProjectName        string
	Language           string
	Profile            *domain.ProjectProfile
	Patterns           []domain.Pattern
	Navigation         *codegraph.Index
	ResourceOnly       bool
	RuleReferences     []RuleReference
	WorkflowReferences []WorkflowReference
}

// genericStructuralDirStopwords 定义跨语言通用的目录分层与脚手架噪音词（零特定业务或特定框架硬编码）。
var genericStructuralDirStopwords = map[string]bool{
	"src": true, "internal": true, "pkg": true, "lib": true, "libs": true,
	"app": true, "apps": true, "cmd": true, "bin": true,
	"server": true, "servers": true, "client": true, "clients": true,
	"common": true, "shared": true, "utils": true, "util": true, "helper": true, "helpers": true,
	"handler": true, "handlers": true, "controller": true, "controllers": true,
	"service": true, "services": true, "svc": true, "svcs": true, "logic": true, "usecase": true, "usecases": true,
	"model": true, "models": true, "entity": true, "entities": true,
	"repo": true, "repository": true, "repositories": true, "store": true, "stores": true, "storage": true,
	"domain": true, "types": true, "type": true, "dto": true, "vo": true,
	"api": true, "apis": true, "rpc": true, "http": true, "grpc": true, "rest": true,
	"middleware": true, "middlewares": true, "interceptor": true, "interceptors": true,
	"config": true, "configs": true, "conf": true, "settings": true,
	"constant": true, "constants": true, "const": true, "consts": true, "enum": true, "enums": true,
	"plugins": true, "plugin": true, "modules": true, "module": true,
	"components": true, "component": true, "views": true, "view": true, "pages": true, "page": true,
	"widget": true, "widgets": true, "layout": true, "layouts": true, "theme": true, "themes": true,
	"modal": true, "modals": true, "dialog": true, "dialogs": true, "drawer": true, "drawers": true,
	"table": true, "tables": true, "form": true, "forms": true, "input": true, "inputs": true,
	"button": true, "buttons": true, "card": true, "cards": true, "panel": true, "panels": true,
	"header": true, "footer": true, "sidebar": true, "navbar": true, "menu": true, "menus": true,
	"tab": true, "tabs": true, "grid": true, "container": true, "containers": true, "wrapper": true, "wrappers": true,
	"directive": true, "directives": true, "mixin": true, "mixins": true, "filter": true, "filters": true,
	"slice": true, "slices": true, "reducer": true, "reducers": true, "action": true, "actions": true,
	"provider": true, "providers": true, "locale": true, "locales": true, "i18n": true, "lang": true, "langs": true,
	"hooks": true, "hook": true, "composables": true, "router": true, "routes": true,
	"assets": true, "static": true, "public": true, "styles": true, "style": true, "icon": true, "icons": true,
	"scripts": true, "tools": true, "build": true, "deploy": true,
	"test": true, "tests": true, "testing": true, "gentest": true, "testdata": true,
	"mock": true, "mocks": true, "fixture": true, "fixtures": true, "stub": true, "stubs": true,
	"demo": true, "demos": true, "example": true, "examples": true, "sample": true, "samples": true, "hello": true,
	"hello-world": true, "helloworld": true, "playground": true, "playgrounds": true, "sandbox": true,
	"tutorial": true, "tutorials": true, "quickstart": true, "starter": true, "boilerplate": true,
	"desc": true, "descs": true, "description": true, "descriptions": true,
	"meta": true, "metadata": true, "schema": true, "schemas": true, "def": true, "defs": true,
	"definition": true, "definitions": true, "idl": true, "idls": true, "manifest": true, "manifests": true,
	"sql": true, "sqls": true, "migration": true, "migrations": true, "migrate": true, "sql_migration": true, "sql_migrations": true,
	"shell": true, "shells": true, "etc": true, "var": true, "opt": true, "tmp": true, "temp": true,
	"resource": true, "resources": true, "res": true, "e2e": true, "e2etest": true, "e2etests": true, "bench": true, "benchmarks": true,
	"main": true, "index": true, "default": true, "custom": true, "base": true, "core": true, "root": true,
	"bootstrap": true, "startup": true, "setup": true, "registry": true, "factory": true, "builder": true,
	"misc": true, "other": true, "others": true, "extra": true, "ui": true, "ux": true,
	"infra": true, "infrastructure": true, "adapter": true, "adapters": true, "transport": true,
	"impl": true, "gen": true, "generated": true, "proto": true, "pb": true, "v1": true, "v2": true, "v3": true,
	"system": true, "systems": true, "sys": true, "include": true, "includes": true, "inc": true,
	"exclude": true, "excludes": true, "copy": true, "copies": true, "doc": true, "docs": true,
	"spec": true, "specs": true, "source": true, "sources": true, "target": true, "targets": true,
	"output": true, "outputs": true, "out": true, "entry": true, "entries": true, "manager": true, "mgr": true,
	"support": true, "version": true, "versions": true, "release": true, "legacy": true, "archive": true,
	"backup": true, "vendor": true, "external": true, "private": true, "platform": true, "runtime": true,
	"env": true, "envs": true, "folder": true, "dirs": true, "dir": true, "paths": true, "tool": true,
	"script": true, "template": true, "templates": true, "tpl": true, "tmpl": true, "dist": true, "obj": true,
}

// genericCompositeWords 定义跨语言通用 UI/CRUD/脚手架词根；当 ASCII 复合词全部由这些词根组成（如 submitData、user-list）时视为低区分度噪音词过滤。
var genericCompositeWords = map[string]bool{
	// 通用 CRUD/交互动词
	"get": true, "set": true, "new": true, "init": true, "run": true, "start": true, "stop": true,
	"close": true, "open": true, "show": true, "hide": true, "toggle": true, "load": true, "save": true,
	"read": true, "write": true, "fetch": true, "send": true, "post": true, "put": true, "patch": true,
	"delete": true, "del": true, "remove": true, "add": true, "create": true, "edit": true, "update": true,
	"upsert": true, "insert": true, "submit": true, "reset": true, "clear": true, "cancel": true, "confirm": true,
	"apply": true, "check": true, "validate": true, "verify": true, "parse": true, "format": true, "render": true,
	"mount": true, "unmount": true, "bind": true, "handle": true, "on": true, "do": true, "exec": true,
	"execute": true, "call": true, "invoke": true, "process": true, "build": true, "make": true, "gen": true,
	"generate": true, "export": true, "import": true, "copy": true, "clone": true, "merge": true, "split": true,
	"sort": true, "filter": true, "search": true, "query": true, "find": true, "select": true, "refresh": true,
	"reload": true, "sync": true, "watch": true, "listen": true, "emit": true, "dispatch": true, "use": true,
	"with": true, "is": true, "has": true, "can": true, "to": true, "from": true, "click": true, "change": true,
	// 通用 UI/数据/脚手架名词
	"data": true, "info": true, "item": true, "items": true, "list": true, "lists": true,
	"table": true, "tables": true, "row": true, "rows": true, "col": true, "cols": true, "column": true, "columns": true, "cell": true,
	"form": true, "forms": true, "field": true, "fields": true, "input": true, "inputs": true,
	"value": true, "values": true, "val": true, "option": true, "options": true, "opt": true, "opts": true,
	"param": true, "params": true, "arg": true, "args": true, "prop": true, "props": true, "attr": true, "attrs": true,
	"state": true, "status": true, "result": true, "results": true, "res": true, "resp": true, "response": true,
	"req": true, "request": true, "payload": true, "body": true, "header": true, "headers": true, "footer": true,
	"page": true, "pages": true, "pager": true, "pagination": true, "view": true, "views": true,
	"modal": true, "modals": true, "dialog": true, "dialogs": true, "drawer": true, "drawers": true, "popup": true,
	"panel": true, "panels": true, "card": true, "cards": true, "tab": true, "tabs": true, "menu": true, "menus": true,
	"nav": true, "navbar": true, "sidebar": true, "bar": true, "btn": true, "button": true, "buttons": true,
	"icon": true, "icons": true, "label": true, "text": true, "title": true, "name": true, "id": true, "ids": true,
	"key": true, "keys": true, "type": true, "types": true, "kind": true, "flag": true, "code": true,
	"msg": true, "message": true, "err": true, "error": true, "errors": true, "log": true, "logs": true,
	"file": true, "files": true, "path": true, "dir": true, "url": true, "uri": true, "link": true, "node": true, "nodes": true, "tree": true,
	"index": true, "main": true, "app": true, "apps": true, "root": true, "base": true, "core": true,
	"common": true, "shared": true, "util": true, "utils": true, "helper": true, "helpers": true,
	"svc": true, "svcs": true, "service": true, "services": true, "handler": true, "controller": true, "logic": true,
	"api": true, "apis": true, "rpc": true, "http": true, "rest": true, "client": true, "server": true,
	"store": true, "stores": true, "repo": true, "model": true, "models": true, "entity": true, "dto": true, "vo": true,
	"ctx": true, "context": true, "config": true, "configs": true, "conf": true, "cfg": true, "setting": true, "settings": true,
	"const": true, "consts": true, "constant": true, "constants": true, "var": true, "vars": true, "enum": true, "enums": true,
	"widget": true, "widgets": true, "layout": true, "layouts": true, "component": true, "components": true,
	"module": true, "modules": true, "plugin": true, "plugins": true, "theme": true, "themes": true, "style": true, "styles": true,
	"user": true, "users": true, "admin": true, "home": true, "dashboard": true, "detail": true, "details": true,
	"default": true, "custom": true, "global": true, "local": true, "tmp": true, "temp": true, "test": true, "tests": true,
	"mock": true, "demo": true, "example": true, "sample": true, "ui": true, "ux": true, "i18n": true, "locale": true,
	"system": true, "systems": true, "sys": true, "include": true, "includes": true, "inc": true,
	"exclude": true, "excludes": true, "copies": true, "source": true, "sources": true, "target": true, "targets": true,
	"output": true, "outputs": true, "out": true, "entry": true, "entries": true, "manager": true, "mgr": true,
	"support": true, "version": true, "versions": true, "release": true, "legacy": true, "archive": true,
	"backup": true, "vendor": true, "external": true, "private": true, "platform": true, "runtime": true,
	"env": true, "envs": true, "folder": true, "dirs": true, "paths": true, "tool": true, "script": true,
	"template": true, "templates": true, "tpl": true, "tmpl": true, "doc": true, "docs": true, "spec": true, "specs": true,
}

// uiShellSuffixWords 标识虽携带业务前缀但属于常见 UI 壳层后缀的词，适度降低权重让核心业务概念优先排前。
var uiShellSuffixWords = map[string]bool{
	"list": true, "table": true, "form": true, "view": true, "page": true,
	"modal": true, "dialog": true, "drawer": true, "card": true, "panel": true,
	"widget": true, "layout": true,
}

// genericTopicStopwords 定义跨语言通用的元描述、编程原语和泛化占位停用词。
var genericTopicStopwords = map[string]bool{
	"project": true, "profile": true, "summary": true, "overview": true,
	"pattern": true, "patterns": true, "rule": true, "rules": true,
	"convention": true, "conventions": true, "workflow": true, "workflows": true,
	"business": true, "flow": true, "flows": true, "business flow": true,
	"error": true, "errors": true, "error wrapping": true, "error handling": true,
	"repository query": true, "generated rule": true, "code": true, "file": true, "files": true,
	"function": true, "functions": true, "method": true, "methods": true, "struct": true, "interface": true,
	"get": true, "set": true, "new": true, "init": true, "run": true, "close": true, "start": true, "stop": true,
	"list": true, "add": true, "edit": true, "update": true, "delete": true, "remove": true, "create": true,
	"load": true, "save": true, "build": true, "parse": true, "check": true, "handle": true, "execute": true,
	"data": true, "info": true, "item": true, "items": true, "value": true, "values": true,
	"status": true, "state": true, "result": true, "request": true, "response": true,
	"context": true, "ctx": true, "err": true, "req": true, "resp": true,
	"id": true, "ids": true, "uuid": true, "url": true, "uri": true,
	"ip": true, "ips": true, "io": true, "os": true, "vm": true, "fs": true, "gc": true,
	"ci": true, "cd": true, "kv": true, "ok": true, "pr": true, "qa": true, "cn": true, "dn": true,
	"tx": true, "rx": true, "tz": true, "ms": true, "kb": true, "mb": true, "gb": true,
	"desc": true, "descs": true, "sqls": true, "etc": true, "meta": true, "schema": true, "schemas": true,
	"json": true, "yaml": true, "toml": true, "xml": true, "html": true, "css": true, "sql": true, "db": true,
	"http": true, "https": true, "api": true, "rpc": true, "cli": true, "sdk": true, "todo": true,
	"go": true, "golang": true, "ts": true, "js": true, "typescript": true, "javascript": true, "python": true, "java": true, "rust": true,
	"system": true, "systems": true, "sys": true, "include": true, "includes": true, "inc": true,
	"exclude": true, "excludes": true, "copy": true, "copies": true, "source": true, "sources": true,
	"target": true, "targets": true, "output": true, "outputs": true, "entry": true, "entries": true,
	"manager": true, "mgr": true, "support": true, "version": true, "versions": true, "release": true,
	"legacy": true, "archive": true, "backup": true, "vendor": true, "external": true, "private": true,
	"platform": true, "runtime": true, "env": true, "envs": true, "template": true, "templates": true,
	"项目": true, "概览": true, "摘要": true, "模式": true, "规范": true, "约定": true, "规则": true,
	"流程": true, "业务流程": true, "业务逻辑": true, "方法": true, "函数": true, "入口": true, "能力": true,
	"实现": true, "逻辑": true, "处理": true, "配置": true, "接口": true, "模块": true, "代码": true, "文件": true,
	"通用": true, "默认": true, "基础": true, "公共": true, "工具": true, "辅助": true, "结构": true, "类型": true,
	"查询": true, "列表": true, "新增": true, "修改": true, "更新": true, "删除": true, "创建": true, "读取": true, "写入": true,
}

// genericSummaryPlaceholders 定义测试夹具或空白画像中无业务区分度的占位摘要。
var genericSummaryPlaceholders = map[string]bool{
	"profile":                         true,
	"summary":                         true,
	"overview":                        true,
	"project overview":                true,
	"profile-backed project overview": true,
	"demo summary":                    true,
	"unknown":                         true,
	"none":                            true,
	"n/a":                             true,
	"todo":                            true,
}

func skillTriggerDescription(projectName, locale string, profile *domain.ProjectProfile) string {
	return buildSkillTriggerDescription(locale, skillGuidanceContext{
		ProjectName: projectName,
		Profile:     profile,
	})
}

func buildSkillTriggerDescription(locale string, ctx skillGuidanceContext) string {
	project := resolveGuidanceProjectName(ctx.ProjectName, locale, ctx.Profile)
	lang := resolveGuidanceLanguage(ctx.Language, ctx.Profile, ctx.Navigation)

	if isTemplateResourceProject(lang, ctx) {
		traits := buildTemplateGuidanceTraits(locale, ctx)
		return sanitizeFrontmatterInlineText(locale, renderOptionalTraitTemplate(locale, "GeneratorSkillDescriptionTemplate", project, traits))
	}
	if ctx.ResourceOnly && !hasLearnedCodeSignals(ctx.Profile, ctx.Patterns) {
		traits := buildResourceOnlyGuidanceTraits(locale, ctx)
		return sanitizeFrontmatterInlineText(locale, renderOptionalTraitTemplate(locale, "GeneratorSkillDescriptionResourceOnly", project, traits))
	}

	traits := buildCodeProjectGuidanceTraits(locale, project, lang, ctx.Profile, ctx.Patterns)
	if traits == "" {
		return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillDescriptionDefault", map[string]interface{}{
			"Project": project,
		}))
	}
	return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillDescriptionEnriched", map[string]interface{}{
		"Project": project,
		"Traits":  traits,
	}))
}

func buildSkillShortDescription(locale string, ctx skillGuidanceContext) string {
	project := resolveGuidanceProjectName(ctx.ProjectName, locale, ctx.Profile)
	lang := resolveGuidanceLanguage(ctx.Language, ctx.Profile, ctx.Navigation)

	if isTemplateResourceProject(lang, ctx) {
		return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionTemplate", map[string]interface{}{
			"Project": project,
		}))
	}
	if ctx.ResourceOnly && !hasLearnedCodeSignals(ctx.Profile, ctx.Patterns) {
		return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionResourceOnly", map[string]interface{}{
			"Project": project,
		}))
	}
	if isZeroIndexedSymbolNavigation(ctx.Navigation) && !hasLearnedCodeSignals(ctx.Profile, ctx.Patterns) {
		return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionUnindexed", map[string]interface{}{
			"Project": project,
		}))
	}

	shortTraits := buildShortCodeGuidanceTraits(locale, project, lang, ctx.Profile, ctx.Patterns)
	if shortTraits == "" {
		return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionDefault", map[string]interface{}{
			"Project": project,
		}))
	}
	return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionEnriched", map[string]interface{}{
		"Project": project,
		"Traits":  shortTraits,
	}))
}

// WorkspaceSkillShortDescription 生成工作区根技能的 Agent 简短描述。
func WorkspaceSkillShortDescription(workspaceName, locale string) string {
	name := strings.TrimSpace(workspaceName)
	if name == "" {
		name = "workspace"
	}
	return sanitizeFrontmatterInlineText(locale, generatorTextWithParams(locale, "GeneratorSkillShortDescriptionWorkspace", map[string]interface{}{
		"Project": name,
	}))
}

func renderOptionalTraitTemplate(locale, key, project, traits string) string {
	return generatorTextWithParams(locale, key, map[string]interface{}{
		"Project": project,
		"Traits":  traits,
	})
}

func resolveGuidanceProjectName(projectName, locale string, profile *domain.ProjectProfile) string {
	project := strings.TrimSpace(projectName)
	if profile != nil && strings.TrimSpace(profile.ProjectName) != "" {
		project = strings.TrimSpace(profile.ProjectName)
	}
	if project == "" {
		project = generatorText(locale, "GeneratorDefaultProjectName")
	}
	return project
}

func resolveGuidanceLanguage(language string, profile *domain.ProjectProfile, nav *codegraph.Index) string {
	lang := strings.TrimSpace(language)
	if profile != nil && strings.TrimSpace(profile.Language) != "" {
		lang = strings.TrimSpace(profile.Language)
	}
	if (lang == "" || strings.EqualFold(lang, "unknown")) && nav != nil {
		lang = inferTemplateLanguageFromNavigation(nav, lang)
	}
	if strings.EqualFold(lang, "unknown") {
		return ""
	}
	return lang
}

func isZeroIndexedSymbolNavigation(nav *codegraph.Index) bool {
	if nav == nil {
		return false
	}
	return indexedSymbolCount(nav) == 0 && len(nav.Files)+len(nav.Unindexed)+len(nav.AuthorityPaths) > 0
}

func isTemplateResourceProject(lang string, ctx skillGuidanceContext) bool {
	if len(ctx.Patterns) > 0 || hasLearnedCodeCapabilities(ctx.Profile) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(lang), "template") {
		return true
	}
	if ctx.Navigation != nil && len(ctx.Navigation.Files) == 0 {
		for _, p := range ctx.Navigation.Unindexed {
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".tpl" || ext == ".tmpl" {
				return true
			}
		}
	}
	return false
}

func hasLearnedCodeCapabilities(profile *domain.ProjectProfile) bool {
	if profile == nil {
		return false
	}
	return len(profile.KeyModules) > 0 || len(profile.BusinessMethods) > 0 || len(profile.Frameworks) > 0
}

func hasLearnedCodeSignals(profile *domain.ProjectProfile, patterns []domain.Pattern) bool {
	if len(patterns) > 0 || hasLearnedCodeCapabilities(profile) {
		return true
	}
	return profile != nil && extractConciseResponsibility("", profile) != ""
}

func buildTemplateGuidanceTraits(locale string, ctx skillGuidanceContext) string {
	parts := make([]string, 0, 3)
	if summary := extractConciseResponsibility(ctx.ProjectName, ctx.Profile); summary != "" {
		parts = append(parts, summary)
	}
	exts, scopes := extractTemplateNavigationSignals(ctx.Navigation)
	if len(exts) > 0 || len(scopes) > 0 {
		if isChineseLocale(locale) {
			var b strings.Builder
			b.WriteString("覆盖 ")
			if len(exts) > 0 {
				b.WriteString(strings.Join(exts, "/"))
				b.WriteString(" 模板")
			}
			if len(scopes) > 0 {
				if len(exts) > 0 {
					b.WriteString("，目录 ")
				}
				b.WriteString(strings.Join(scopes, "、"))
			}
			parts = append(parts, b.String())
		} else {
			var b strings.Builder
			if len(exts) > 0 {
				b.WriteString("formats ")
				b.WriteString(strings.Join(exts, "/"))
			}
			if len(scopes) > 0 {
				if len(exts) > 0 {
					b.WriteString(", ")
				}
				b.WriteString("scopes ")
				b.WriteString(strings.Join(scopes, ", "))
			}
			parts = append(parts, b.String())
		}
	}
	if isChineseLocale(locale) {
		return strings.Join(parts, "；")
	}
	return strings.Join(parts, "; ")
}

func extractTemplateNavigationSignals(nav *codegraph.Index) (exts []string, scopes []string) {
	if nav == nil || len(nav.Unindexed) == 0 {
		return nil, nil
	}
	extSet := make(map[string]bool)
	scopeCounts := make(map[string]int)
	for _, raw := range nav.Unindexed {
		cleaned := strings.Trim(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "/")
		if cleaned == "" || cleaned == "." {
			continue
		}
		if ext := strings.ToLower(filepath.Ext(cleaned)); ext == ".tpl" || ext == ".tmpl" {
			extSet[ext] = true
		}
		dir := strings.Trim(filepath.ToSlash(filepath.Dir(cleaned)), "/")
		if dir == "" || dir == "." {
			continue
		}
		parts := strings.Split(dir, "/")
		if len(parts) > 2 {
			dir = parts[0] + "/" + parts[1]
		}
		scopeCounts[dir]++
	}
	for ext := range extSet {
		exts = append(exts, ext)
	}
	sort.Strings(exts)

	type scopeCount struct {
		scope string
		count int
	}
	ranked := make([]scopeCount, 0, len(scopeCounts))
	for sc, cnt := range scopeCounts {
		ranked = append(ranked, scopeCount{scope: sc, count: cnt})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].count != ranked[j].count {
			return ranked[i].count > ranked[j].count
		}
		return ranked[i].scope < ranked[j].scope
	})
	for i := 0; i < len(ranked) && i < maxGuidanceTemplateScopes; i++ {
		scopes = append(scopes, ranked[i].scope)
	}
	return exts, scopes
}

func buildResourceOnlyGuidanceTraits(locale string, ctx skillGuidanceContext) string {
	terms := make([]string, 0, maxGuidanceResourceTerms)
	seen := make(map[string]bool)
	add := func(raw string) {
		val := cleanTopicCandidate(raw)
		if val == "" || len(terms) >= maxGuidanceResourceTerms {
			return
		}
		key := strings.ToLower(val)
		if seen[key] {
			return
		}
		seen[key] = true
		terms = append(terms, val)
	}
	for _, r := range ctx.RuleReferences {
		add(r.Name)
	}
	for _, w := range ctx.WorkflowReferences {
		add(w.Name)
	}
	for _, r := range ctx.RuleReferences {
		for _, term := range r.RouteTerms {
			add(term)
		}
	}
	for _, w := range ctx.WorkflowReferences {
		for _, term := range w.RouteTerms {
			add(term)
		}
	}
	return generatorListJoin(locale, terms)
}

func buildCodeProjectGuidanceTraits(locale, project, lang string, profile *domain.ProjectProfile, patterns []domain.Pattern) string {
	summary := extractConciseResponsibility(project, profile)
	stack, hasFramework := extractTechStackLabel(project, lang, profile)
	topics := extractLearnedDomainTopics(project, lang, profile, patterns, maxGuidanceDomainTopics)

	// 若仅有裸语言字段而无职责摘要、无框架、无模块且无领域主题词，则退回通用默认描述，避免拼接无信息量的空壳后缀。
	if summary == "" && !hasFramework && len(topics) == 0 {
		return ""
	}

	clauses := make([]string, 0, 3)
	if summary != "" {
		clauses = append(clauses, summary)
	}
	if stack != "" {
		if isChineseLocale(locale) {
			clauses = append(clauses, "栈 "+stack)
		} else {
			clauses = append(clauses, "stack "+stack)
		}
	}
	if len(topics) > 0 {
		if isChineseLocale(locale) {
			clauses = append(clauses, "核心域与主题 "+strings.Join(topics, "、"))
		} else {
			clauses = append(clauses, "focus "+strings.Join(topics, ", "))
		}
	}
	if isChineseLocale(locale) {
		return strings.Join(clauses, "；")
	}
	return strings.Join(clauses, "; ")
}

func buildShortCodeGuidanceTraits(locale, project, lang string, profile *domain.ProjectProfile, patterns []domain.Pattern) string {
	stack, hasFramework := extractTechStackLabel(project, lang, profile)
	topics := extractLearnedDomainTopics(project, lang, profile, patterns, maxGuidanceShortTopics)
	summary := extractConciseResponsibility(project, profile)

	if summary == "" && !hasFramework && len(topics) == 0 {
		return ""
	}

	parts := make([]string, 0, 2)
	if stack != "" {
		parts = append(parts, stack)
	}
	if len(topics) > 0 {
		if isChineseLocale(locale) {
			parts = append(parts, strings.Join(topics, "、"))
		} else {
			parts = append(parts, strings.Join(topics, ", "))
		}
	} else if summary != "" {
		parts = append(parts, truncateRunes(summary, 20))
	}
	if isChineseLocale(locale) {
		return strings.Join(parts, "，")
	}
	return strings.Join(parts, "; ")
}

func extractConciseResponsibility(project string, profile *domain.ProjectProfile) string {
	if profile == nil {
		return ""
	}
	raw := strings.TrimSpace(profile.Summary)
	if raw == "" {
		return ""
	}
	normalized := strings.Join(strings.Fields(raw), " ")
	if genericSummaryPlaceholders[strings.ToLower(strings.Trim(normalized, ".。!！ "))] {
		return ""
	}

	first := firstSummarySentence(normalized)
	if first == "" || genericSummaryPlaceholders[strings.ToLower(first)] {
		return ""
	}
	// 去除与项目名重复的开头主语前缀，提升信息密度。
	if project != "" {
		for _, prefix := range []string{
			project + " 项目",
			project + "项目",
			project + " 服务",
			project + "服务",
			project + " 是",
			project + "是",
			"The " + project + " project ",
			project + " is ",
		} {
			if len(first) > len(prefix) && strings.EqualFold(first[:len(prefix)], prefix) {
				first = strings.TrimSpace(first[len(prefix):])
				break
			}
		}
	}
	first = strings.Trim(first, "，,；;：:-—.。 ")
	if utf8.RuneCountInString(first) < 3 {
		return ""
	}
	return truncateRunes(first, maxGuidanceSummaryRunes)
}

func firstSummarySentence(text string) string {
	for _, sep := range []string{"。", "；", "\n", ". ", "; "} {
		if idx := strings.Index(text, sep); idx > 0 {
			return strings.TrimSpace(text[:idx])
		}
	}
	return strings.TrimSpace(text)
}

func extractTechStackLabel(project, lang string, profile *domain.ProjectProfile) (label string, hasFramework bool) {
	items := make([]string, 0, 1+maxGuidanceFrameworks)
	seen := make(map[string]bool)
	projectLower := strings.ToLower(strings.TrimSpace(project))

	add := func(raw string, isFw bool) {
		val := cleanStackToken(raw)
		if val == "" {
			return
		}
		key := strings.ToLower(val)
		if seen[key] || key == projectLower {
			return
		}
		seen[key] = true
		items = append(items, val)
		if isFw {
			hasFramework = true
		}
	}

	if lang != "" {
		add(lang, false)
	}
	if profile != nil {
		fwCount := 0
		for _, fw := range profile.Frameworks {
			if fwCount >= maxGuidanceFrameworks {
				break
			}
			prevLen := len(items)
			add(fw, true)
			if len(items) > prevLen {
				fwCount++
			}
		}
	}
	return strings.Join(items, "/"), hasFramework
}

func cleanStackToken(raw string) string {
	val := strings.TrimSpace(raw)
	if idx := strings.IndexAny(val, "（(\n\r,，;；"); idx > 0 {
		val = strings.TrimSpace(val[:idx])
	}
	val = strings.ReplaceAll(val, ":", "-")
	val = strings.Trim(val, "`'\"/ ")
	if val == "" || strings.EqualFold(val, "unknown") || strings.EqualFold(val, "none") {
		return ""
	}
	return truncateRunes(val, 20)
}

type scoredTopic struct {
	display string
	key     string
	score   int
	order   int
}

// extractLearnedDomainTopics 纯动态从项目的 KeyModules、Patterns 与 BusinessMethods 中提取去噪后的核心域与高频主题词。
func extractLearnedDomainTopics(project, lang string, profile *domain.ProjectProfile, patterns []domain.Pattern, limit int) []string {
	if limit <= 0 {
		return nil
	}
	excluded := buildDynamicStopwords(project, lang, profile)
	candidates := make(map[string]*scoredTopic)
	nextOrder := 0

	record := func(raw string, weight int) {
		term := cleanTopicCandidate(raw)
		if term == "" {
			return
		}
		key := strings.ToLower(term)
		if excluded[key] || genericTopicStopwords[key] || genericStructuralDirStopwords[key] || isGenericCompositeTopic(term) {
			return
		}
		if isNoiseTableOrHashToken(key) || isStandaloneDigitNoiseToken(term) {
			return
		}
		effectiveWeight := adjustTopicDistinctivenessWeight(term, weight)
		if existing, ok := candidates[key]; ok {
			existing.score += effectiveWeight
			return
		}
		candidates[key] = &scoredTopic{
			display: term,
			key:     key,
			score:   effectiveWeight,
			order:   nextOrder,
		}
		nextOrder++
	}

	// 1. 提取关键模块的领域目录段与职责短语（严格排除示例/演示/备份及无活跃模式证据支撑的死目录名）。
	activeScopes := collectActivePatternScopes(patterns)
	if profile != nil {
		for _, mod := range profile.KeyModules {
			if isInactiveOrNoiseModulePath(mod.Path, activeScopes) {
				continue
			}
			for _, seg := range extractDomainModuleSegments(mod.Path, mod.Name) {
				record(seg, 5)
			}
			for _, method := range mod.KeyMethods {
				if isCleanSymbolTopic(method) {
					record(strings.TrimSuffix(strings.TrimSpace(method), "()"), 2)
				}
			}
		}
	}

	// 2. 提取已验证模式标题中的高频主题短语与技术标识（业务分类模式权重更高）。
	for _, pat := range patterns {
		baseWeight := 3
		if pat.Category == domain.CategoryBusiness {
			baseWeight = 6
		}
		for _, phrase := range extractPatternTopicPhrases(pat.Name) {
			record(phrase, baseWeight)
		}
		for _, ident := range extractTechnicalIdentifierTokens(pat.Name) {
			record(ident, 3)
		}
		if pat.ScopePath != "" {
			for _, seg := range extractDomainModuleSegments(pat.ScopePath, "") {
				record(seg, 2)
			}
		}
	}

	// 3. 提取可复用能力入口的场景短语与代表性入口符号。
	if profile != nil {
		for _, bm := range profile.BusinessMethods {
			for _, seg := range extractDomainModuleSegments(bm.DisplayLocation(), "") {
				record(seg, 2)
			}
			if isCleanSymbolTopic(bm.Name) {
				record(bm.Name, 2)
			}
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	ranked := make([]*scoredTopic, 0, len(candidates))
	for _, item := range candidates {
		ranked = append(ranked, item)
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].order < ranked[j].order
	})

	selected := make([]string, 0, limit)
	selectedLower := make([]string, 0, limit)
	for _, item := range ranked {
		if len(selected) >= limit {
			break
		}
		if isRedundantTopicSubstring(item.key, selectedLower) {
			continue
		}
		selected = append(selected, item.display)
		selectedLower = append(selectedLower, item.key)
	}
	return selected
}

func buildDynamicStopwords(project, lang string, profile *domain.ProjectProfile) map[string]bool {
	stop := make(map[string]bool)
	addWord := func(raw string) {
		trimmed := strings.ToLower(strings.TrimSpace(raw))
		if trimmed == "" {
			return
		}
		stop[trimmed] = true
		for _, w := range knowledge.SplitIdentifierWords(trimmed) {
			if len(w) >= 2 && genericStructuralDirStopwords[w] {
				stop[w] = true
			}
		}
	}
	addWord(project)
	addWord(lang)
	if profile != nil {
		addWord(profile.ProjectName)
		addWord(profile.Language)
		for _, fw := range profile.Frameworks {
			addWord(cleanStackToken(fw))
		}
	}
	return stop
}

func extractDomainModuleSegments(rawPath, rawName string) []string {
	out := make([]string, 0, 2)
	collect := func(p string) {
		cleaned := strings.Trim(filepath.ToSlash(strings.TrimSpace(p)), "/")
		if cleaned == "" || cleaned == "." {
			return
		}
		// 若带文件扩展名与行号，先剥离文件名仅看目录语义段。
		if idx := strings.LastIndex(cleaned, ":"); idx > 0 {
			cleaned = cleaned[:idx]
		}
		if ext := filepath.Ext(filepath.Base(cleaned)); ext != "" {
			cleaned = filepath.ToSlash(filepath.Dir(cleaned))
		}
		if sourcecode.IsDemoOrPlaceholderPath(cleaned) {
			return
		}
		segments := strings.Split(cleaned, "/")
		for _, seg := range segments {
			if sourcecode.HasBackupOrCopyName(seg) || sourcecode.IsDemoOrPlaceholderSegment(seg) {
				return
			}
		}
		// 自右向左优先取最具体的领域子目录名（最多保留 2 个非结构层目录段）。
		picked := 0
		for i := len(segments) - 1; i >= 0 && picked < 2; i-- {
			seg := strings.TrimSpace(segments[i])
			if seg == "" || seg == "." {
				continue
			}
			lower := strings.ToLower(seg)
			if genericStructuralDirStopwords[lower] || genericTopicStopwords[lower] || isGenericCompositeTopic(seg) || isNoiseTableOrHashToken(lower) || isStandaloneDigitNoiseToken(seg) {
				continue
			}
			out = append(out, seg)
			picked++
		}
	}
	collect(rawPath)
	if rawName != "" && !strings.Contains(rawName, "/") {
		collect(rawName)
	}
	return out
}

func collectActivePatternScopes(patterns []domain.Pattern) []string {
	seen := make(map[string]bool)
	var scopes []string
	add := func(raw string) {
		clean := strings.Trim(filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(raw), "./")), "/")
		if clean == "" || clean == "." {
			return
		}
		if idx := strings.LastIndex(clean, ":"); idx > 0 {
			clean = clean[:idx]
		}
		if ext := filepath.Ext(filepath.Base(clean)); ext != "" {
			clean = strings.Trim(filepath.ToSlash(filepath.Dir(clean)), "/")
		}
		if clean == "" || clean == "." || seen[clean] {
			return
		}
		seen[clean] = true
		scopes = append(scopes, clean)
	}
	for _, pat := range patterns {
		if pat.ScopePath != "" {
			add(pat.ScopePath)
		}
		for _, ev := range pat.EvidenceLocations {
			add(pathx.CleanEvidenceLocationPath(ev.Path))
		}
		if pat.BusinessMethod != nil {
			add(pathx.CleanEvidenceLocationPath(pat.BusinessMethod.DisplayLocation()))
		}
	}
	return scopes
}

func isInactiveOrNoiseModulePath(rawPath string, activeScopes []string) bool {
	clean := strings.Trim(filepath.ToSlash(strings.TrimPrefix(strings.TrimSpace(rawPath), "./")), "/")
	if clean == "" || clean == "." {
		return false
	}
	if sourcecode.IsDemoOrPlaceholderPath(clean) {
		return true
	}
	for _, seg := range strings.Split(clean, "/") {
		if sourcecode.HasBackupOrCopyName(seg) || sourcecode.IsDemoOrPlaceholderSegment(seg) {
			return true
		}
	}
	if len(activeScopes) == 0 {
		return false
	}
	for _, active := range activeScopes {
		if active == clean || strings.HasPrefix(active, clean+"/") || strings.HasPrefix(clean, active+"/") {
			return false
		}
	}
	return true
}

func extractPatternTopicPhrases(title string) []string {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return nil
	}
	cleanedWhole := stripGenericTopicSuffix(cleanTopicCandidate(trimmed))
	if cleanedWhole != "" && topicDisplayWidth(cleanedWhole) <= maxTopicTermDisplayWidth {
		return []string{cleanedWhole}
	}

	replacer := strings.NewReplacer(
		"、", "\n",
		"/", "\n",
		"：", "\n",
		":", "\n",
		"—", "\n",
		"->", "\n",
		"（", "\n",
		"）", "\n",
		"(", "\n",
		")", "\n",
		"与", "\n",
		"和", "\n",
		"及", "\n",
	)
	parts := strings.Split(replacer.Replace(trimmed), "\n")
	phrases := make([]string, 0, len(parts))
	for _, part := range parts {
		candidate := stripGenericTopicSuffix(cleanTopicCandidate(part))
		if candidate == "" {
			continue
		}
		phrases = append(phrases, candidate)
	}
	return phrases
}

func stripGenericTopicSuffix(term string) string {
	val := strings.TrimSpace(term)
	for _, suffix := range []string{
		"业务模式", "代码模式", "设计模式", "处理模式", "模式",
		"编码规范", "开发规范", "规范", "约定", "规则",
		" Pattern", " Patterns", " Convention", " Conventions", " Rule", " Rules",
	} {
		if len(val) > len(suffix) && strings.HasSuffix(strings.ToLower(val), strings.ToLower(suffix)) {
			candidate := strings.TrimSpace(val[:len(val)-len(suffix)])
			if utf8.RuneCountInString(candidate) >= minTopicTermRunes {
				val = candidate
			}
		}
	}
	return strings.Trim(val, "-_/· ")
}

func extractTechnicalIdentifierTokens(text string) []string {
	type rawSpan struct {
		token string
		start int
		end   int
	}
	isIdentRune := func(r rune) bool {
		return (unicode.IsLetter(r) && r <= unicode.MaxASCII) || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
	}

	var spans []rawSpan
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if !isIdentRune(r) {
			i += size
			continue
		}
		start := i
		for i < len(text) {
			nr, nsize := utf8.DecodeRuneInString(text[i:])
			if !isIdentRune(nr) {
				break
			}
			i += nsize
		}
		tok := strings.Trim(text[start:i], "-_.")
		if tok != "" {
			spans = append(spans, rawSpan{token: tok, start: start, end: i})
		}
	}

	tokens := make([]string, 0, len(spans))
	for i := 0; i < len(spans); i++ {
		tok := spans[i].token
		// 将相邻的“字母标识 + 单空格 + 短版本/代次后缀”（如 "Engine 8s"、"TLS 1.3"、"Spec 11"）保持为复合词，
		// 绝不把版本后缀拆成孤立碎片（如 "8s"）。
		if i+1 < len(spans) && isSingleSpaceSeparator(text[spans[i].end:spans[i+1].start]) &&
			startsWithASCIILetter(tok) && isShortVersionOrEditionSuffix(spans[i+1].token) {
			combined := tok + " " + spans[i+1].token
			i++
			tok = combined
		}
		if len(tok) < 2 || len(tok) > 28 {
			continue
		}
		if isStandaloneDigitNoiseToken(tok) {
			continue
		}
		hasUpperOrDigit := false
		for _, r := range tok {
			if unicode.IsUpper(r) || unicode.IsDigit(r) {
				hasUpperOrDigit = true
				break
			}
		}
		if !hasUpperOrDigit {
			continue
		}
		lower := strings.ToLower(tok)
		if genericTopicStopwords[lower] || genericStructuralDirStopwords[lower] || isGenericCompositeTopic(tok) {
			continue
		}
		tokens = append(tokens, tok)
	}
	return tokens
}

func isSingleSpaceSeparator(sep string) bool {
	return sep == " "
}

func startsWithASCIILetter(s string) bool {
	if s == "" {
		return false
	}
	c := s[0]
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// isShortVersionOrEditionSuffix 识别紧随技术名词后的短版本/代次标识（如 8s、11、2.0、1.3、v2、3.x）。
func isShortVersionOrEditionSuffix(tok string) bool {
	if len(tok) == 0 || len(tok) > 8 {
		return false
	}
	lower := strings.ToLower(tok)
	c0 := lower[0]
	if c0 >= '0' && c0 <= '9' {
		for i := 1; i < len(lower); i++ {
			c := lower[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || c == '.') {
				return false
			}
		}
		return true
	}
	if c0 == 'v' && len(lower) >= 2 && lower[1] >= '0' && lower[1] <= '9' {
		for i := 2; i < len(lower); i++ {
			c := lower[i]
			if !((c >= '0' && c <= '9') || c == '.' || c == 'x') {
				return false
			}
		}
		return true
	}
	return false
}

// isStandaloneDigitNoiseToken 过滤脱离前置主体后无独立区分度的数字开头碎片（如 8s、30s、500ms、2x、16g、2026、1st）。
func isStandaloneDigitNoiseToken(tok string) bool {
	if tok == "" || tok[0] < '0' || tok[0] > '9' {
		return false
	}
	lower := strings.ToLower(tok)
	// 纯数字或版本号（如 2026、1.0、2.2.0）
	allDigitOrDot := true
	digitPrefixEnd := 0
	for i := 0; i < len(lower); i++ {
		c := lower[i]
		if c >= '0' && c <= '9' || c == '.' {
			if allDigitOrDot {
				digitPrefixEnd = i + 1
			}
			continue
		}
		allDigitOrDot = false
	}
	if allDigitOrDot {
		return true
	}
	// 短数字开头碎片（<=3 字符，如 8s、2x、3d、4g）一律视为噪音
	if len(lower) <= 3 {
		return true
	}
	// 常见时间/容量/序数/倍率单位后缀
	suffix := lower[digitPrefixEnd:]
	switch suffix {
	case "s", "ms", "us", "ns", "m", "min", "h", "hr", "d", "w",
		"k", "kb", "mb", "gb", "tb", "g", "b", "x", "px", "em", "rem",
		"bit", "bits", "st", "nd", "rd", "th":
		return true
	}
	return false
}

func isCleanSymbolTopic(raw string) bool {
	sym := strings.TrimSuffix(strings.TrimSpace(raw), "()")
	if sym == "" || len(sym) < 3 || len(sym) > 32 {
		return false
	}
	if strings.ContainsAny(sym, " \t:：。，,") {
		return false
	}
	lower := strings.ToLower(sym)
	if strings.HasPrefix(lower, "todo") || strings.HasPrefix(lower, "new") && len(sym) > 3 && unicode.IsUpper(rune(sym[3])) {
		return false
	}
	return !genericTopicStopwords[lower] && !genericStructuralDirStopwords[lower] && !isGenericCompositeTopic(sym)
}

// isGenericCompositeTopic 检测仅由跨语言通用 UI/CRUD/脚手架词根拼接而成的 ASCII 标识符（如 submitData、user-list、getTableData）。
// 含非 ASCII 业务语义短语（如中文业务流程名）不受此规则误杀。
func isGenericCompositeTopic(term string) bool {
	trimmed := strings.TrimSpace(term)
	if trimmed == "" {
		return true
	}
	for _, r := range trimmed {
		if r > unicode.MaxASCII {
			return false
		}
	}
	words := knowledge.SplitIdentifierWords(trimmed)
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		lw := strings.ToLower(w)
		if lw == "" {
			continue
		}
		if !genericCompositeWords[lw] && !genericStructuralDirStopwords[lw] && !genericTopicStopwords[lw] {
			return false
		}
	}
	return true
}

func adjustTopicDistinctivenessWeight(term string, weight int) int {
	if weight <= 1 {
		return weight
	}
	words := knowledge.SplitIdentifierWords(term)
	if len(words) >= 2 && uiShellSuffixWords[strings.ToLower(words[len(words)-1])] {
		return weight - 1
	}
	return weight
}

func isNoiseTableOrHashToken(lower string) bool {
	if strings.HasPrefix(lower, "t_") && len(lower) > 2 {
		return true
	}
	if len(lower) >= 16 {
		allHex := true
		for i := 0; i < len(lower); i++ {
			c := lower[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				allHex = false
				break
			}
		}
		if allHex {
			return true
		}
	}
	return false
}

func cleanTopicCandidate(raw string) string {
	val := strings.TrimSpace(raw)
	val = strings.Trim(val, "`'\"()（）[]【】<>《》,，.。;；:：-_/ ")
	val = strings.Join(strings.Fields(val), " ")
	if val == "" {
		return ""
	}
	rc := utf8.RuneCountInString(val)
	if rc < minTopicTermRunes || topicDisplayWidth(val) > maxTopicTermDisplayWidth {
		return ""
	}
	return val
}

func topicDisplayWidth(text string) int {
	width := 0
	for _, r := range text {
		if r > unicode.MaxASCII {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isRedundantTopicSubstring(candidate string, selected []string) bool {
	for _, existing := range selected {
		if existing == candidate {
			return true
		}
		// 避免把已入选复合短语的紧邻碎片重复塞入，保持触发词正交精炼。
		if utf8.RuneCountInString(candidate) >= 3 && strings.Contains(existing, candidate) {
			return true
		}
		if utf8.RuneCountInString(existing) >= 4 && strings.Contains(candidate, existing) {
			return true
		}
	}
	return false
}

func truncateRunes(text string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	return strings.TrimRight(string(runes[:maxRunes]), " ，,；;：:-")
}

// sanitizeFrontmatterInlineText 清理单行描述中的换行、连续注释符 `#` 与映射冒号，结合模板层 yamlQuote 双重保障 frontmatter 安全。
func sanitizeFrontmatterInlineText(locale, text string) string {
	cleaned := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(text)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if isChineseLocale(locale) {
		cleaned = strings.ReplaceAll(cleaned, ": ", "：")
	} else {
		cleaned = strings.ReplaceAll(cleaned, ": ", " - ")
	}
	for strings.Contains(cleaned, " #") {
		cleaned = strings.ReplaceAll(cleaned, " #", " ")
	}
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	cleaned = strings.TrimLeft(cleaned, "-?:,[]{}#&*!|>'\"%@` ")
	return strings.TrimSpace(cleaned)
}

func isChineseLocale(locale string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "zh")
}
