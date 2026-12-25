package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

// rulePathGuard 从生效工作区与项目 rules/*.md 通用解析路径修改禁令，
// 在 pattern 与 BusinessMethod 校验阶段拦截把受禁目录推为“可复用手写扩展点”的冲突条目。
type rulePathGuard struct {
	forbiddenPaths []forbiddenPathRule
}

type forbiddenPathRule struct {
	prefix     string // 规范化小写相对路径（无前导 ./ 或尾随 /）
	multiSeg   bool   // 是否包含至少两级路径段（如 internal/gen），允许段边界子路径匹配
	rawDisplay string
}

// FilterPatternsAgainstRuleProhibitions 按生效工作区/项目 rules/*.md 路径禁令过滤冲突模式与受禁能力入口。
func FilterPatternsAgainstRuleProhibitions(ctx context.Context, projectRoot string, patterns []domain.Pattern) []domain.Pattern {
	if len(patterns) == 0 {
		return patterns
	}
	guard := loadRulePathGuard(ctx, projectRoot)
	if guard == nil || len(guard.forbiddenPaths) == 0 {
		return patterns
	}
	out := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		if sanitized, ok := guard.sanitizePattern(pattern); ok {
			out = append(out, sanitized)
		}
	}
	return out
}

func loadRulePathGuard(ctx context.Context, projectRoot string) *rulePathGuard {
	seen := make(map[string]forbiddenPathRule)
	addMarkdown := func(md string) {
		for _, rule := range parseRuleForbiddenPaths(md) {
			if _, exists := seen[rule.prefix]; !exists {
				seen[rule.prefix] = rule
			}
		}
	}

	// 1. 从运行上下文读取适用于当前子项目的工作区作用域规则（已按 AffectedProjects 过滤）。
	for _, r := range maintained.ScopedRulesFromContext(ctx) {
		addMarkdown(r.Summary + "\n" + r.Content)
	}

	// 2. 读取项目本地生效的 .skills-seed/rules/**/*.md 与 rules/**/*.md。
	if strings.TrimSpace(projectRoot) != "" {
		for _, relDir := range []string{filepath.Join(".skills-seed", "rules"), "rules"} {
			for _, content := range readRuleMarkdownFiles(projectRoot, relDir) {
				addMarkdown(content)
			}
		}
	}

	if len(seen) == 0 {
		return &rulePathGuard{}
	}
	rules := make([]forbiddenPathRule, 0, len(seen))
	for _, r := range seen {
		rules = append(rules, r)
	}
	sort.Slice(rules, func(i, j int) bool {
		return rules[i].prefix < rules[j].prefix
	})
	return &rulePathGuard{forbiddenPaths: rules}
}

func readRuleMarkdownFiles(projectRoot, relDir string) []string {
	dirPath := filepath.Join(projectRoot, relDir)
	canonicalDir, err := projectpath.CanonicalWithinRoot(projectRoot, dirPath)
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(canonicalDir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() {
			if strings.EqualFold(filepath.Ext(name), ".md") {
				paths = append(paths, filepath.Join(canonicalDir, name))
			}
			continue
		}
		subDir := filepath.Join(canonicalDir, name)
		subEntries, subErr := os.ReadDir(subDir)
		if subErr != nil {
			continue
		}
		for _, sub := range subEntries {
			if !sub.IsDir() && strings.EqualFold(filepath.Ext(sub.Name()), ".md") {
				paths = append(paths, filepath.Join(subDir, sub.Name()))
			}
		}
	}
	sort.Strings(paths)
	contents := make([]string, 0, len(paths))
	for _, p := range paths {
		resolved, resErr := projectpath.CanonicalWithinRoot(projectRoot, p)
		if resErr != nil {
			continue
		}
		data, readErr := os.ReadFile(resolved)
		if readErr == nil && len(data) > 0 {
			contents = append(contents, string(data))
		}
	}
	return contents
}

// parseRuleForbiddenPaths 从 Markdown 规则文本中通用解析“严禁/禁止/do not edit + 反引号路径”禁令。
// 严格按子句与转折边界隔离（例如 `严禁修改 \`a/\`，扩展请放在 \`b/\`` 仅禁 `a/`、绝不误禁 `b/`），
// 同时支持“禁令标题/冒号行 + 后续无序列表项”结构。
func parseRuleForbiddenPaths(markdown string) []forbiddenPathRule {
	if strings.TrimSpace(markdown) == "" {
		return nil
	}
	normalized := strings.ReplaceAll(markdown, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	seen := make(map[string]forbiddenPathRule)
	addRule := func(raw string) {
		if r, ok := normalizeForbiddenPathToken(raw); ok {
			if _, exists := seen[r.prefix]; !exists {
				seen[r.prefix] = r
			}
		}
	}

	inFence := false
	inProhibitionSection := false
	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if trimmed == "" {
			inProhibitionSection = false
			continue
		}

		isHeading := strings.HasPrefix(trimmed, "#")
		isBullet := strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "• ")
		if isHeading {
			inProhibitionSection = hasProhibitionCue(trimmed) && !hasAllowContrastCue(trimmed)
			if inProhibitionSection {
				for _, tok := range extractProhibitedBackticksFromClause(trimmed) {
					addRule(tok)
				}
			}
			continue
		}

		// 若当前行本身含禁令子句，逐子句解析受禁反引号路径。
		clauses := splitRuleClauses(trimmed)
		lineMatchedProhibition := false
		lineExtractedAny := false
		for _, clause := range clauses {
			if !hasProhibitionCue(clause) {
				continue
			}
			lineMatchedProhibition = true
			for _, tok := range extractProhibitedBackticksFromClause(clause) {
				addRule(tok)
				lineExtractedAny = true
			}
		}

		if lineMatchedProhibition {
			// 若禁令行以冒号结尾且本行未列具体路径（如 `严禁手改以下目录：`），将禁令作用域延续到紧邻列表项。
			if !lineExtractedAny && (strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, "：")) {
				inProhibitionSection = true
			}
			continue
		}

		if inProhibitionSection && isBullet && !hasAllowContrastCue(trimmed) {
			for _, tok := range extractBacktickTokens(trimmed) {
				addRule(tok)
			}
		} else if !isBullet {
			inProhibitionSection = false
		}
	}

	if len(seen) == 0 {
		return nil
	}
	out := make([]forbiddenPathRule, 0, len(seen))
	for _, r := range seen {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].prefix < out[j].prefix })
	return out
}

func splitRuleClauses(line string) []string {
	// 仅在不在反引号内部的句号/分号/中英文转折边界处切分，保护反引号路径完整。
	var clauses []string
	var cur strings.Builder
	inBacktick := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '`' {
			inBacktick = !inBacktick
			cur.WriteRune(r)
			continue
		}
		if !inBacktick {
			if r == '。' || r == '；' || r == ';' {
				if s := strings.TrimSpace(cur.String()); s != "" {
					clauses = append(clauses, s)
				}
				cur.Reset()
				continue
			}
			if r == '.' && (i+1 >= len(runes) || runes[i+1] == ' ') {
				if s := strings.TrimSpace(cur.String()); s != "" {
					clauses = append(clauses, s)
				}
				cur.Reset()
				continue
			}
			if r == '，' || r == ',' {
				rest := strings.TrimSpace(string(runes[i+1:]))
				if startsWithAllowContrast(rest) || hasProhibitionCuePrefix(rest) {
					if s := strings.TrimSpace(cur.String()); s != "" {
						clauses = append(clauses, s)
					}
					cur.Reset()
					continue
				}
			}
		}
		cur.WriteRune(r)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		clauses = append(clauses, s)
	}
	return clauses
}

func extractProhibitedBackticksFromClause(clause string) []string {
	// 若同一子句后半段出现转折放行提示（如 `— instead edit \`internal/custom/\``），在转折提示处截断。
	cutoff := findAllowContrastCutIndex(clause)
	scoped := clause
	if cutoff >= 0 {
		scoped = clause[:cutoff]
	}
	if !hasProhibitionCue(scoped) {
		return nil
	}
	return extractBacktickTokens(scoped)
}

func extractBacktickTokens(text string) []string {
	var tokens []string
	for i := 0; i < len(text); {
		start := strings.IndexByte(text[i:], '`')
		if start < 0 {
			break
		}
		absStart := i + start + 1
		end := strings.IndexByte(text[absStart:], '`')
		if end < 0 {
			break
		}
		tok := strings.TrimSpace(text[absStart : absStart+end])
		if tok != "" {
			tokens = append(tokens, tok)
		}
		i = absStart + end + 1
	}
	return tokens
}

func normalizeForbiddenPathToken(raw string) (forbiddenPathRule, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return forbiddenPathRule{}, false
	}
	if strings.Contains(trimmed, "://") || strings.Contains(trimmed, "{{") || strings.Contains(trimmed, "$") {
		return forbiddenPathRule{}, false
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "~") {
		return forbiddenPathRule{}, false
	}
	slash := filepath.ToSlash(trimmed)
	// 必须显式包含 `/`（目录路径如 `generated/` 或多段路径如 `internal/gen/models`），防止把普通命令或标识符误判为路径。
	if !strings.Contains(slash, "/") {
		return forbiddenPathRule{}, false
	}
	cleaned := strings.TrimPrefix(slash, "./")
	if star := strings.IndexByte(cleaned, '*'); star >= 0 {
		cleaned = strings.TrimRight(cleaned[:star], "/")
	}
	cleaned = strings.Trim(cleaned, "/")
	cleaned = filepath.ToSlash(filepath.Clean(cleaned))
	if cleaned == "" || cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.Contains(cleaned, "/../") {
		return forbiddenPathRule{}, false
	}
	lower := strings.ToLower(cleaned)
	return forbiddenPathRule{
		prefix:     lower,
		multiSeg:   strings.Contains(lower, "/"),
		rawDisplay: cleaned,
	}, true
}

func hasProhibitionCue(text string) bool {
	lower := strings.ToLower(text)
	for _, cue := range []string{
		"严禁", "禁止", "切勿", "不得", "禁用", "不可手", "不可直接", "不可修改", "不可编辑",
		"不要手", "不要修改", "不要编辑", "不要使用", "勿手改", "勿修改", "勿编辑",
		"do not edit", "don't edit", "do not modify", "don't modify", "do not use", "don't use",
		"do not manually edit", "do not manually modify",
		"never edit", "never modify", "never manually edit", "never manually modify", "never use",
		"must not edit", "must not modify", "must not use", "avoid using",
		"forbidden to edit", "prohibited from edit",
		"forbidden", "prohibited",
	} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

func hasProhibitionCuePrefix(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{
		"严禁", "禁止", "切勿", "不得", "不可", "不要", "勿",
		"do not ", "don't ", "never ", "must not ", "forbidden", "prohibited",
	} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func hasAllowContrastCue(text string) bool {
	return findAllowContrastCutIndex(text) >= 0
}

func startsWithAllowContrast(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range allowContrastCues {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

var allowContrastCues = []string{
	"请放在", "请写在", "请改在", "请改用", "请改为", "请在", "应放在", "应写在", "应在",
	"业务扩展请", "扩展请", "自定义请", "手写扩展请", "仅允许在", "仅可在", "允许在", "改为在", "改在", "而是", "而应",
	"instead use ", "rather use ", "please use ",
	"instead ", "instead,", "place custom", "put custom", "write custom", "extend in ", "edit in ", "allowed in ", "only in ",
}

func findAllowContrastCutIndex(text string) int {
	lower := strings.ToLower(text)
	best := -1
	for _, cue := range allowContrastCues {
		idx := strings.Index(lower, cue)
		if idx >= 0 && (best < 0 || idx < best) {
			best = idx
		}
	}
	return best
}

func (g *rulePathGuard) matchesForbiddenPath(rawPath string) bool {
	if g == nil || len(g.forbiddenPaths) == 0 {
		return false
	}
	cleaned := pathx.CleanEvidenceLocationPath(rawPath)
	if cleaned == "" {
		cleaned = strings.TrimSpace(filepath.ToSlash(rawPath))
	}
	cleaned = strings.TrimPrefix(strings.ToLower(filepath.ToSlash(filepath.Clean(cleaned))), "./")
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" || cleaned == "." {
		return false
	}
	padded := "/" + cleaned + "/"
	for _, fp := range g.forbiddenPaths {
		if cleaned == fp.prefix || strings.HasPrefix(cleaned, fp.prefix+"/") {
			return true
		}
		if fp.multiSeg && strings.Contains(padded, "/"+fp.prefix+"/") {
			return true
		}
	}
	return false
}

func (g *rulePathGuard) textMentionsForbiddenPath(text string) bool {
	if g == nil || len(g.forbiddenPaths) == 0 {
		return false
	}
	lower := strings.ToLower(filepath.ToSlash(text))
	for _, fp := range g.forbiddenPaths {
		if strings.Contains(lower, fp.prefix+"/") || strings.Contains(lower, "`"+fp.prefix+"`") {
			return true
		}
	}
	return false
}

func (g *rulePathGuard) sanitizePattern(pattern domain.Pattern) (domain.Pattern, bool) {
	if g == nil || len(g.forbiddenPaths) == 0 || pattern.AllowsHardConstraint() {
		return pattern, true
	}

	hadForbiddenBM := false
	if pattern.BusinessMethod != nil && g.matchesForbiddenPath(pattern.BusinessMethod.DisplayLocation()) {
		pattern.BusinessMethod = nil
		hadForbiddenBM = true
	}

	forbiddenEvCount := 0
	keptLocations := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations))
	for _, loc := range pattern.EvidenceLocations {
		if g.matchesForbiddenPath(loc.Path) {
			forbiddenEvCount++
			continue
		}
		keptLocations = append(keptLocations, loc)
	}
	scopeForbidden := g.matchesForbiddenPath(pattern.ScopePath)
	corpus := strings.Join([]string{pattern.Name, pattern.Rule, pattern.Description}, "\n")
	textMentionsForbidden := g.textMentionsForbiddenPath(corpus)

	if !hadForbiddenBM && forbiddenEvCount == 0 && !scopeForbidden && !textMentionsForbidden {
		return pattern, true
	}

	prohibitionFramed := isProhibitionWarningPatternText(corpus)
	hasForbiddenAnchor := hadForbiddenBM || forbiddenEvCount > 0 || scopeForbidden
	promotesEditOrExt := g.promotesForbiddenExtensionOrEdit(corpus, hasForbiddenAnchor)

	// 1. 明确将受禁目录推为可复用手写扩展点或建议手工编辑/新增代码，直接拦截（已按子句排除前置否定警示与转折允许目录）。
	if promotesEditOrExt {
		return domain.Pattern{}, false
	}

	// 2. 证据全部落在受禁目录内：仅保留明确重申“只读/禁止修改/由生成器维护”的警示性模式，拦截其他扩展/复用条目。
	if len(pattern.EvidenceLocations) > 0 && forbiddenEvCount == len(pattern.EvidenceLocations) {
		if !prohibitionFramed || hadForbiddenBM {
			return domain.Pattern{}, false
		}
		return pattern, true
	}

	// 3. 混合证据或仅 BusinessMethod 命中受禁目录：剥离受禁证据与受禁 BusinessMethod，若失去所有合法证据则拦截。
	if forbiddenEvCount > 0 && !prohibitionFramed {
		if len(keptLocations) == 0 {
			return domain.Pattern{}, false
		}
		pattern.EvidenceLocations = keptLocations
		pattern.Frequency = domain.PatternEvidenceFileCount(keptLocations)
		pattern.RefreshMetrics()
	}
	if scopeForbidden && !prohibitionFramed {
		if len(keptLocations) == 0 {
			return domain.Pattern{}, false
		}
		pattern.ScopePath = ""
	}
	return pattern, true
}

func isProhibitionWarningPatternText(text string) bool {
	lower := strings.ToLower(text)
	for _, cue := range []string{
		"严禁", "禁止", "不得", "不可修改", "不可编辑", "不可手", "不要手改", "不要修改", "不要编辑", "只读", "自动生成", "请勿修改", "由生成器", "切勿",
		"do not edit", "don't edit", "do not modify", "don't modify", "do not use", "don't use",
		"never edit", "never modify", "never manually", "never use", "must not edit", "must not modify", "must not use",
		"read-only", "readonly", "auto-generated", "regenerate", "code generated",
	} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

// promotesForbiddenExtensionOrEdit 按子句精确判定模式文本是否真正把受禁目录推为“可复用手写扩展点”或建议手工编辑。
// 带有前置否定/禁令提示词的警示子句（如「严禁手工修改 X」）或仅指向非受禁允许目录的转折子句（如「手写扩展请放在 Y」）绝不误判。
func (g *rulePathGuard) promotesForbiddenExtensionOrEdit(text string, hasForbiddenAnchor bool) bool {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		for _, clause := range splitRuleClauses(trimmed) {
			if clause == "" {
				continue
			}
			// 含否定/禁令/只读警示语境的子句（如「严禁手工修改 X」「Do not edit X directly」）绝不视为推广编辑。
			if hasProhibitionCue(clause) || isProhibitionWarningPatternText(clause) {
				continue
			}
			if !hasPromotionActionCue(clause) {
				continue
			}
			// 若该子句显式提及了路径：仅当提及路径命中受禁目录时才算冲突；若仅指向允许目录（如 `internal/custom/`）则放行。
			mentionedPaths := extractClausePathCandidates(clause)
			if len(mentionedPaths) > 0 {
				for _, p := range mentionedPaths {
					if g.matchesForbiddenPath(p) {
						return true
					}
				}
				continue
			}
			// 子句未直接写路径时，仅当整条模式锚定在受禁目录且该子句并非转折指向其他允许位置的引导句时拦截。
			if hasForbiddenAnchor && !hasAllowContrastCue(clause) {
				return true
			}
		}
	}
	return false
}

func hasPromotionActionCue(clause string) bool {
	lower := strings.ToLower(clause)
	for _, cue := range []string{
		"扩展点", "手写扩展", "手动修改", "手工修改", "手写实现", "直接修改", "直接编辑", "在此目录新增", "在此添加", "自定义实现", "可复用扩展",
		"extension point", "hand-written extension", "handwritten extension", "manual edit", "edit directly",
		"modify directly", "add custom", "implement custom", "extend directly", "customize in", "reusable extension",
		"extend ",
	} {
		if strings.Contains(lower, cue) {
			return true
		}
	}
	return false
}

// extractClausePathCandidates 从子句中提取反引号路径与裸斜杠路径片段（如 `internal/custom/` 或 `internal/dao_gen/user.go`）。
func extractClausePathCandidates(clause string) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(raw string) {
		trimmed := strings.Trim(strings.TrimSpace(raw), "`'\"()[]{}.,;:!?。，；：")
		if trimmed == "" || !strings.Contains(trimmed, "/") || strings.Contains(trimmed, "://") {
			return
		}
		norm := strings.ToLower(filepath.ToSlash(trimmed))
		if !seen[norm] {
			seen[norm] = true
			out = append(out, trimmed)
		}
	}
	for _, tok := range extractBacktickTokens(clause) {
		add(tok)
	}
	for _, field := range strings.FieldsFunc(clause, func(r rune) bool {
		return !isASCIIPathCandidateRune(r)
	}) {
		add(field)
	}
	return out
}

func isASCIIPathCandidateRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') ||
		(r >= '0' && r <= '9') ||
		r == '/' || r == '.' || r == '_' || r == '-' || r == '@' || r == '~' || r == ':'
}
