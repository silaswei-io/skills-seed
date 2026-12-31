package generator

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
)

const (
	// maxPositioningWidth 控制外层 SKILL.md 顶部项目定位说明的最大展示宽度。
	maxPositioningWidth = 150
	// maxSingleModuleTitleLen 控制单模式模块标题的宽度上限。
	maxSingleModuleTitleLen = 34
	// maxMultiModuleTitleLen 控制多模式模块单条标题的宽度上限。
	maxMultiModuleTitleLen = 22
	// maxModuleSignalRowWidth 控制单个模块检索关键词列的基础展示宽度预算。
	maxModuleSignalRowWidth = 48
	// maxModuleSignalTotalWidth 控制包含跨分类模式与 CodeGraph 反哺词时的整列硬宽度上限，防止撑大 SKILL.md。
	maxModuleSignalTotalWidth = 84
	// maxModuleSignalItems 控制模块检索列最多直接展示的业务模式标题数。
	maxModuleSignalItems = 2
	// maxModuleExtraSymbolHint 控制从业务模式追加的高区分度符号上限。
	maxModuleExtraSymbolHint = 1
	// maxModuleRelatedSignalHints 控制从同目录非 business 已学模式反哺进检索列的最大信号词数。
	maxModuleRelatedSignalHints = 2
	// maxModuleCodeGraphSignalHints 控制从 CodeGraph 未覆盖子包/导出入口反哺进检索列的最大关键词数。
	maxModuleCodeGraphSignalHints = 2
)

var genericModuleSignalSymbols = map[string]bool{
	"cmd": true, "run": true, "new": true, "init": true,
	"load": true, "save": true, "open": true, "close": true,
	"read": true, "write": true, "scan": true, "build": true,
	"parse": true, "get": true, "set": true, "list": true,
	"check": true, "match": true, "start": true, "stop": true,
	"main": true, "exec": true, "call": true, "sync": true,
	"query": true, "handle": true, "process": true, "execute": true,
	"serve": true, "apply": true, "invoke": true, "constructor": true,
	"setup": true, "teardown": true,
}

// moduleRetrievalRow 描述外层 SKILL.md「模块知识直达检索表」中的单行索引条目。
type moduleRetrievalRow struct {
	Path      string // 源码目录前缀（如 internal/workspace）
	Signals   string // 检索关键词与风险信号
	LinkLabel string // 紧凑直达链接文本（如 查看 / view）
	DocPath   string // 2 跳直达路径（如 ./references/modules/internal-workspace.md）
}

// buildProjectPositioning 生成外层 SKILL.md 顶部的 1-2 句简洁定位说明。
func buildProjectPositioning(locale, projectName, language string, profile *domain.ProjectProfile, hasKnowledge bool) string {
	name := strings.TrimSpace(projectName)
	if name == "" {
		if isChineseLocale(locale) {
			name = "当前项目"
		} else {
			name = "this project"
		}
	}
	lang := strings.TrimSpace(language)
	if strings.EqualFold(lang, "unknown") {
		lang = ""
	}
	if !hasKnowledge {
		if isChineseLocale(locale) {
			return "这是项目资源入口 skill，仅路由用户维护的规则与工作流；缺少代码模式和项目画像时不要补造项目事实。"
		}
		return "Project resource entry skill routing user-maintained rules and workflows; do not invent project facts when learned code patterns and profile data are absent."
	}

	summary := ""
	if profile != nil {
		summary = cleanPositioningSentence(profile.Summary)
	}
	if summary != "" {
		if isChineseLocale(locale) {
			if !strings.HasSuffix(summary, "。") && !strings.HasSuffix(summary, "…") {
				summary += "。"
			}
			return summary + "按下方条件触发规则拉取最小必要参考，改动前以当前源码与显式权威规则为准。"
		}
		if !strings.HasSuffix(summary, ".") && !strings.HasSuffix(summary, "…") {
			summary += "."
		}
		return summary + " Follow the conditional read rules below to load only the minimal needed reference, then verify against current source and explicit authoritative rules."
	}

	if isChineseLocale(locale) {
		if lang != "" {
			return fmt.Sprintf("%s（%s）按需知识检索入口：按下方条件触发规则拉取最小必要参考，改动前以当前源码与显式权威规则为准。", name, lang)
		}
		return fmt.Sprintf("%s 按需知识检索入口：按下方条件触发规则拉取最小必要参考，改动前以当前源码与显式权威规则为准。", name)
	}
	if lang != "" {
		return fmt.Sprintf("On-demand knowledge retrieval entry for %s (%s): follow the conditional read rules below to load only the minimal reference, then verify against current source and explicit authoritative rules.", name, lang)
	}
	return fmt.Sprintf("On-demand knowledge retrieval entry for %s: follow the conditional read rules below to load only the minimal reference, then verify against current source and explicit authoritative rules.", name)
}

func cleanPositioningSentence(raw string) string {
	s := strings.Join(strings.Fields(strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", " "), "\n", " ")), " ")
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if idx := firstSentenceEnd(s); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return truncateDisplayWidth(s, maxPositioningWidth)
}

func firstSentenceEnd(s string) int {
	for i, r := range s {
		if r == '。' || r == '！' || r == '？' {
			return i + utf8.RuneLen(r)
		}
		if r == '.' || r == '!' || r == '?' {
			nextIdx := i + 1
			if nextIdx == len(s) || s[nextIdx] == ' ' {
				return nextIdx
			}
		}
	}
	return -1
}

// buildModuleRetrievalRows 将已按稳定目录分组的业务模块转换为外层 SKILL.md 直达检索表行，
// 保证每行精确对应一个已生成的 references/modules/<slug>.md 文件（2 跳直达、零死链）。
func buildModuleRetrievalRows(modules []businessModuleGroup, locale string) []moduleRetrievalRow {
	if len(modules) == 0 {
		return nil
	}
	linkLabel := shelfLabel(locale, "查看", "view")
	rows := make([]moduleRetrievalRow, 0, len(modules))
	for _, module := range modules {
		pathLabel := strings.TrimSpace(module.SourcePath)
		if pathLabel == "" {
			pathLabel = strings.TrimSpace(module.Title)
		}
		docPath := "./references/modules/" + module.Slug + ".md"
		rows = append(rows, moduleRetrievalRow{
			Path:      pathLabel,
			Signals:   summarizeModuleSignals(module, locale),
			LinkLabel: linkLabel,
			DocPath:   docPath,
		})
	}
	return rows
}

func summarizeModuleSignals(module businessModuleGroup, locale string) string {
	items := module.Items
	if len(items) == 0 && len(module.RelatedPatterns) == 0 && len(module.UncoveredIndex.Entries) == 0 {
		return ""
	}
	zh := isChineseLocale(locale)
	sep := ", "
	if zh {
		sep = "、"
	}

	hasRisk := false
	hasHard := false
	ordered := make([]patternRenderModel, 0, len(items))
	// 高风险与硬约束条目优先展示，其余保持原稳定顺序。
	for _, item := range items {
		if item.HighRiskOperational {
			hasRisk = true
		}
		if item.HardConstraint {
			hasHard = true
		}
		if item.HighRiskOperational || item.HardConstraint {
			ordered = append(ordered, item)
		}
	}
	for _, item := range items {
		if !item.HighRiskOperational && !item.HardConstraint {
			ordered = append(ordered, item)
		}
	}

	orderedRelated := make([]moduleRelatedPattern, 0, len(module.RelatedPatterns))
	for _, rel := range module.RelatedPatterns {
		if rel.HighRiskOperational {
			hasRisk = true
		}
		if rel.HardConstraint {
			hasHard = true
		}
		if rel.HighRiskOperational || rel.HardConstraint {
			orderedRelated = append(orderedRelated, rel)
		}
	}
	for _, rel := range module.RelatedPatterns {
		if !rel.HighRiskOperational && !rel.HardConstraint {
			orderedRelated = append(orderedRelated, rel)
		}
	}

	var badges []string
	if hasRisk {
		if zh {
			badges = append(badges, "**[高风险]**")
		} else {
			badges = append(badges, "**[high-risk]**")
		}
	}
	if hasHard {
		if zh {
			badges = append(badges, "**[硬约束]**")
		} else {
			badges = append(badges, "**[hard-rule]**")
		}
	}

	titleLimit := maxMultiModuleTitleLen
	if len(ordered) == 1 {
		titleLimit = maxSingleModuleTitleLen
	}

	terms := make([]string, 0, maxModuleSignalItems+maxModuleExtraSymbolHint+maxModuleRelatedSignalHints+maxModuleCodeGraphSignalHints+1)
	seenLower := make(map[string]bool)
	usedWidth := 0
	includedPatterns := 0

	appendTermWithin := func(raw string, perItemLimit, widthBudget int) bool {
		cleaned := sanitizeModuleSignalTerm(raw)
		if cleaned == "" {
			return false
		}
		if perItemLimit > 0 {
			cleaned = condenseSignalPhrase(cleaned, perItemLimit)
		}
		lower := strings.ToLower(cleaned)
		if seenLower[lower] {
			return false
		}
		w := displayWidth(cleaned)
		sepW := 0
		if len(terms) > 0 {
			sepW = displayWidth(sep)
		}
		if len(terms) > 0 && usedWidth+sepW+w > widthBudget {
			return false
		}
		seenLower[lower] = true
		terms = append(terms, cleaned)
		usedWidth += sepW + w
		return true
	}

	for _, item := range ordered {
		if includedPatterns >= maxModuleSignalItems {
			break
		}
		if appendTermWithin(item.Name, titleLimit, maxModuleSignalRowWidth) {
			includedPatterns++
		}
	}

	// 业务模式被截断时紧跟在业务模式标题之后追加计数提示，避免插在跨分类信号之后产生语序矛盾。
	allJoinedLower := strings.ToLower(strings.Join(terms, " "))
	if remaining := len(ordered) - includedPatterns; remaining > 0 {
		var suffix string
		if zh {
			suffix = fmt.Sprintf("等 %d 项", len(ordered))
		} else {
			suffix = fmt.Sprintf("+%d more", remaining)
		}
		sepW := 0
		if len(terms) > 0 {
			sepW = displayWidth(sep)
		}
		terms = append(terms, suffix)
		usedWidth += sepW + displayWidth(suffix)
		allJoinedLower += " " + strings.ToLower(suffix)
	}

	// 同目录非 business 已学模式反哺（优先高区分度符号，其次紧凑标题），保持整列总宽受控。
	addedRelated := 0
	for _, rel := range orderedRelated {
		if addedRelated >= maxModuleRelatedSignalHints {
			break
		}
		candidate := cleanSignalSymbol(rel.PrimarySymbol)
		limit := 28
		if candidate == "" {
			candidate = rel.Name
			limit = maxMultiModuleTitleLen
		}
		cleaned := sanitizeModuleSignalTerm(candidate)
		if cleaned == "" {
			continue
		}
		if strings.Contains(allJoinedLower, strings.ToLower(cleaned)) {
			continue
		}
		if appendTermWithin(cleaned, limit, maxModuleSignalTotalWidth) {
			allJoinedLower += " " + strings.ToLower(terms[len(terms)-1])
			addedRelated++
		}
	}

	// CodeGraph 未覆盖子包/导出入口反哺（克制配额、严控整列总宽），实现盲查 1 跳命中模块页。
	addedCodeGraph := 0
	for _, entry := range module.UncoveredIndex.Entries {
		if addedCodeGraph >= maxModuleCodeGraphSignalHints {
			break
		}
		token := sanitizeModuleSignalTerm(entry.SignalToken)
		if token == "" {
			continue
		}
		if !entry.IsSubpackage && (len(token) < 3 || len(token) > 32 || genericModuleSignalSymbols[strings.ToLower(token)]) {
			continue
		}
		if strings.Contains(allJoinedLower, strings.ToLower(token)) {
			continue
		}
		if appendTermWithin(token, 28, maxModuleSignalTotalWidth) {
			allJoinedLower += " " + strings.ToLower(terms[len(terms)-1])
			addedCodeGraph++
		}
	}

	// 若仍有行宽余量，追加 1 个高区分度业务符号名增强检索命中率（同时保持既有单模式模块行为兼容）。
	addedSymbols := 0
	extraWidthCap := maxModuleSignalRowWidth
	if addedRelated > 0 || addedCodeGraph > 0 {
		extraWidthCap = maxModuleSignalTotalWidth
	}
	for _, item := range ordered {
		if addedSymbols >= maxModuleExtraSymbolHint {
			break
		}
		sym := sanitizeModuleSignalTerm(primaryModuleItemSymbol(item))
		if sym == "" || strings.Contains(allJoinedLower, strings.ToLower(sym)) {
			continue
		}
		if addedRelated == 0 && addedCodeGraph == 0 && len(ordered) == 1 && len(terms) == 1 && usedWidth+displayWidth(sep)+displayWidth(sym) <= maxModuleSignalRowWidth+14 {
			terms = append(terms, sym)
			usedWidth += displayWidth(sep) + displayWidth(sym)
			allJoinedLower += " " + strings.ToLower(sym)
			addedSymbols++
			continue
		}
		if appendTermWithin(sym, 28, extraWidthCap) {
			allJoinedLower += " " + strings.ToLower(sym)
			addedSymbols++
		}
	}

	body := strings.Join(terms, sep)
	if len(badges) > 0 {
		if body == "" {
			return strings.Join(badges, " ")
		}
		return strings.Join(badges, " ") + " " + body
	}
	return body
}

// condenseSignalPhrase 在标题超出单条宽度上限时，优先按自然语义分隔符（： / : / （ / (）提取核心主语短语，
// 避免出现僵硬的半词截断；仍超长时再按词边界安全截断并附省略号。
func condenseSignalPhrase(s string, maxWidth int) string {
	if maxWidth <= 0 || displayWidth(s) <= maxWidth {
		return s
	}
	for _, delim := range []string{"：", ": ", "（", " ("} {
		if idx := strings.Index(s, delim); idx > 0 {
			head := strings.TrimSpace(s[:idx])
			w := displayWidth(head)
			if w >= 8 && w <= maxWidth {
				return head
			}
		}
	}
	return truncateDisplayWidth(s, maxWidth)
}

func primaryModuleItemSymbol(item patternRenderModel) string {
	if item.BusinessMethod != nil {
		if sym := cleanSignalSymbol(item.BusinessMethod.Name); sym != "" {
			return sym
		}
	}
	for _, loc := range item.EvidenceLocations {
		if sym := cleanSignalSymbol(loc.Symbol); sym != "" {
			return sym
		}
	}
	return ""
}

func cleanSignalSymbol(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "()")
	if s == "" || len(s) < 5 || len(s) > 36 {
		return ""
	}
	if strings.ContainsAny(s, " \t\r\n|`/\\") {
		return ""
	}
	if genericModuleSignalSymbols[strings.ToLower(s)] {
		return ""
	}
	return s
}

func sanitizeModuleSignalTerm(raw string) string {
	s := strings.NewReplacer(
		"\r\n", " ",
		"\n", " ",
		"\r", " ",
		"\t", " ",
		"|", "/",
		"`", "",
	).Replace(raw)
	s = strings.Join(strings.Fields(s), " ")
	// 在剥离反引号与折叠空白后再执行 `](` 拆散，杜绝 ``Tag `[v1]`(legacy)`` 在单趟替换中合成非法链接。
	s = strings.ReplaceAll(s, "](", "] (")
	return strings.TrimSpace(s)
}

func displayWidth(s string) int {
	width := 0
	for _, r := range s {
		if r > unicode.MaxASCII {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func isASCIIWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
}

func truncateDisplayWidth(s string, maxWidth int) string {
	if maxWidth <= 0 || displayWidth(s) <= maxWidth {
		return s
	}
	target := maxWidth - 2 // 为省略号留出宽度
	if target < 4 {
		target = maxWidth
	}
	runes := []rune(s)
	cut := 0
	cur := 0
	for i, r := range runes {
		rw := 1
		if r > unicode.MaxASCII {
			rw = 2
		}
		if cur+rw > target {
			break
		}
		cur += rw
		cut = i + 1
	}
	// 若切点落在 ASCII 英文单词中间，回退到该单词起始边界，杜绝 "operati…" / ".skills-see…" 类半词断字。
	if cut > 0 && cut < len(runes) && isASCIIWordRune(runes[cut-1]) && isASCIIWordRune(runes[cut]) {
		wordStart := cut - 1
		for wordStart > 0 && isASCIIWordRune(runes[wordStart-1]) {
			wordStart--
		}
		if wordStart > 0 && displayWidth(strings.TrimSpace(string(runes[:wordStart]))) >= 4 {
			cut = wordStart
		}
	}
	trimmed := strings.TrimRight(string(runes[:cut]), " ，,；;：:、-/(")
	if trimmed == "" {
		return s
	}
	return trimmed + "…"
}

// buildShelfCoreReferences 组装外层 SKILL.md 分层参考书架的核心文档列表，仅包含本次实际落盘的文件。
func buildShelfCoreReferences(locale string, references ReferenceAvailability, overviewRefs []skills.ReferenceItem, hasNavigation bool) []skills.ReferenceItem {
	items := make([]skills.ReferenceItem, 0, len(overviewRefs)+3)
	if references.Enabled {
		if references.ProjectSpec {
			items = append(items, skills.ReferenceItem{
				Title:       shelfLabel(locale, "项目规范", "Project Spec"),
				Description: shelfLabel(locale, "显式权威规则、命令边界与同步覆盖", "Explicit authoritative rules, boundaries, and sync coverage"),
				Path:        "./references/project-spec.md",
			})
		}
		if references.ProjectOverview {
			items = append(items, skills.ReferenceItem{
				Title:       shelfLabel(locale, "项目概览", "Project Overview"),
				Description: shelfLabel(locale, "架构分层、依赖关系、数据流与技术栈", "Architecture layers, dependencies, data flow, and tech stack"),
				Path:        "./references/project-overview.md",
			})
		}
		items = append(items, overviewRefs...)
	}
	if hasNavigation {
		items = append(items, skills.ReferenceItem{
			Title:       shelfLabel(locale, "本地代码导航", "Local Code Navigation"),
			Description: shelfLabel(locale, "CodeGraph 查询指南、未索引文件说明与权威原文入口", "CodeGraph query guide, unindexed files, and authoritative repo docs"),
			Path:        "./references/code-navigation.md",
		})
	}
	return items
}

// buildShelfPatternReferences 将分类模式参考页扁平收口为紧凑有序的书架链接列表。
func buildShelfPatternReferences(patterns []domain.Pattern, locale string, enabled bool) []skills.ReferenceItem {
	groups := conditionalCategoryReferenceGroups(patterns, locale, enabled)
	if len(groups) == 0 {
		return nil
	}
	items := make([]skills.ReferenceItem, 0, len(groups)*2)
	for _, group := range groups {
		items = append(items, group.Items...)
	}
	return items
}

func shelfLabel(locale, zhText, enText string) string {
	if isChineseLocale(locale) {
		return zhText
	}
	return enText
}
