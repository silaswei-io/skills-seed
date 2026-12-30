package generator

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

const (
	// maxInlineDirectoryRows 控制 SKILL.md 核心目录速览表的最大行数。
	maxInlineDirectoryRows = 10
	// maxInlineReusableEntries 控制 SKILL.md 内联的高价值核心复用入口上限（Top 12-15）。
	maxInlineReusableEntries = 15
	// maxInlineReusablePerDir 在第一轮挑选 Top 15 时限制单目录占槽数，避免单一目录垄断入口表。
	maxInlineReusablePerDir = 3
	// maxInlineConstraints 控制 SKILL.md 内联的高风险防踩坑边界/关键业务约束上限（Top 5-8）。
	maxInlineConstraints = 8
	// maxInlineConstraintsPerDir 在第一轮挑选 Top 8 约束时限制单目录占槽数。
	maxInlineConstraintsPerDir = 2
	// maxInlineGuidanceRunes 控制内联表“何时复用/禁另写”单句摘要的最大字符数。
	maxInlineGuidanceRunes = 140
	// maxInlineConstraintRunes 控制内联约束单条摘要的最大字符数。
	maxInlineConstraintRunes = 150
	// maxInlineDirSummaryRunes 控制目录速览表职责列的最大字符数。
	maxInlineDirSummaryRunes = 110
	// dominantDirExpandRatio 当顶层目录文件占比达到该阈值且含多个子目录时，向下展开一层提升信息密度。
	dominantDirExpandRatio = 0.40
)

// reusableGuardrailSignals 识别说明何时复用或禁止另写的强动作信号词（跨语言通用）。
var reusableGuardrailSignals = []string{
	"不要", "禁止", "严禁", "避免", "勿", "统一", "复用", "优先", "必须",
	"avoid", "do not", "don't", "never", "must", "reuse", "prefer", "instead of",
}

// pitfallBoundarySignals 识别防踩坑边界、回滚、安全与不变量信号词（跨语言通用）。
var pitfallBoundarySignals = []string{
	"禁止", "不得", "严禁", "必须", "互斥", "回滚", "逃逸", "越界", "冲突", "失败", "降级", "边界", "锁", "并发", "风险", "安全", "校验", "覆盖",
	"forbid", "must", "never", "cannot", "avoid", "rollback", "escape", "conflict", "boundary", "invariant", "pitfall", "risk", "lock", "atomic", "security",
}

// buildProjectPositioning 生成 1-2 句确定性的项目定位，零虚构、跨语言通用。
func buildProjectPositioning(
	locale, projectName, language string,
	profile *domain.ProjectProfile,
	patterns []domain.Pattern,
	methods []domain.BusinessMethod,
	nav *codegraph.Index,
	idlSummary idlContractSummary,
	bindingsSummary bindingsSummary,
	dirs []directoryOverviewRow,
	resourceOnly bool,
) string {
	project := resolveGuidanceProjectName(projectName, locale, profile)
	if resourceOnly {
		if isChineseLocale(locale) {
			return fmt.Sprintf("%s 的项目资源入口技能，仅路由用户维护的规则与工作流。", project)
		}
		return fmt.Sprintf("Resource entry skill for %s, routing user-maintained rules and workflows only.", project)
	}

	var sentences []string
	if profile != nil {
		if summary := cleanProfileSummaryForPositioning(profile.Summary); summary != "" {
			sentences = append(sentences, ensureSentenceEnding(summary, locale))
		}
	}

	if len(sentences) == 0 {
		sentences = append(sentences, buildFactualPositioningSentence(locale, project, language, profile, patterns, methods, nav, idlSummary, bindingsSummary, dirs))
	} else if extra := buildProfileSecondarySentence(locale, language, profile, nav); extra != "" {
		sentences = append(sentences, extra)
	}

	if len(sentences) > 2 {
		sentences = sentences[:2]
	}
	return strings.Join(sentences, " ")
}

func cleanProfileSummaryForPositioning(raw string) string {
	trimmed := collapseWhitespace(raw)
	if trimmed == "" {
		return ""
	}
	if genericSummaryPlaceholders[strings.ToLower(trimmed)] {
		return ""
	}
	return trimmed
}

func buildFactualPositioningSentence(
	locale, project, language string,
	profile *domain.ProjectProfile,
	patterns []domain.Pattern,
	methods []domain.BusinessMethod,
	nav *codegraph.Index,
	idlSummary idlContractSummary,
	bindingsSummary bindingsSummary,
	dirs []directoryOverviewRow,
) string {
	lang := strings.TrimSpace(language)
	if strings.EqualFold(lang, "unknown") {
		lang = ""
	}
	var frameworks []string
	if profile != nil && len(profile.Frameworks) > 0 {
		limit := len(profile.Frameworks)
		if limit > 3 {
			limit = 3
		}
		for _, fw := range profile.Frameworks[:limit] {
			if t := strings.TrimSpace(fw); t != "" {
				frameworks = append(frameworks, t)
			}
		}
	}

	var areaNames []string
	for _, row := range dirs {
		if len(areaNames) >= 5 {
			break
		}
		p := strings.TrimSpace(row.Path)
		if p != "" && p != "." {
			areaNames = append(areaNames, "`"+p+"`")
		}
	}

	indexedFiles := 0
	if nav != nil {
		indexedFiles = len(nav.Files)
	}

	if isChineseLocale(locale) {
		var parts []string
		var subject string
		if lang != "" && len(frameworks) > 0 {
			subject = fmt.Sprintf("%s 是一个 %s 项目（技术栈：%s）", project, lang, strings.Join(frameworks, " / "))
		} else if lang != "" {
			subject = fmt.Sprintf("%s 是一个 %s 项目", project, lang)
		} else {
			subject = fmt.Sprintf("%s 项目开发入口", project)
		}
		parts = append(parts, subject)
		if len(areaNames) > 0 {
			parts = append(parts, fmt.Sprintf("核心目录覆盖 %s", strings.Join(areaNames, "、")))
		}
		var facts []string
		if indexedFiles > 0 {
			facts = append(facts, fmt.Sprintf("已索引 %d 个源码文件", indexedFiles))
		}
		if len(methods) > 0 {
			facts = append(facts, fmt.Sprintf("%d 个已验证复用入口", len(methods)))
		}
		if len(patterns) > 0 {
			facts = append(facts, fmt.Sprintf("%d 条源码模式", len(patterns)))
		}
		if !idlSummary.Empty() {
			facts = append(facts, fmt.Sprintf("%d 份 IDL 契约", idlSummary.TotalFiles))
		}
		if !bindingsSummary.Empty() {
			facts = append(facts, fmt.Sprintf("%d 个生成绑定文件摘要", bindingsSummary.SkippedFileCount))
		}
		if len(facts) > 0 {
			parts = append(parts, strings.Join(facts, "、"))
		}
		return strings.Join(parts, "，") + "。"
	}

	subject := fmt.Sprintf("%s project entry skill", project)
	if lang != "" && len(frameworks) > 0 {
		subject = fmt.Sprintf("%s is a %s repository (%s)", project, lang, strings.Join(frameworks, ", "))
	} else if lang != "" {
		subject = fmt.Sprintf("%s is a %s repository", project, lang)
	}
	var clauses []string
	clauses = append(clauses, subject)
	if len(areaNames) > 0 {
		clauses = append(clauses, fmt.Sprintf("spanning core directories %s", strings.Join(areaNames, ", ")))
	}
	var facts []string
	if indexedFiles > 0 {
		facts = append(facts, fmt.Sprintf("%d indexed source files", indexedFiles))
	}
	if len(methods) > 0 {
		facts = append(facts, fmt.Sprintf("%d verified reusable entries", len(methods)))
	}
	if len(patterns) > 0 {
		facts = append(facts, fmt.Sprintf("%d source patterns", len(patterns)))
	}
	if !idlSummary.Empty() {
		facts = append(facts, fmt.Sprintf("%d IDL contracts", idlSummary.TotalFiles))
	}
	if !bindingsSummary.Empty() {
		facts = append(facts, fmt.Sprintf("%d generated binding files", bindingsSummary.SkippedFileCount))
	}
	if len(facts) > 0 {
		clauses = append(clauses, "backed by "+strings.Join(facts, ", "))
	}
	return strings.Join(clauses, " ") + "."
}

func buildProfileSecondarySentence(locale, language string, profile *domain.ProjectProfile, nav *codegraph.Index) string {
	if profile == nil {
		return ""
	}
	arch := collapseWhitespace(profile.Architecture)
	if arch != "" && !genericSummaryPlaceholders[strings.ToLower(arch)] {
		if len(profile.Frameworks) > 0 {
			if isChineseLocale(locale) {
				return fmt.Sprintf("采用 %s 架构（主要框架：%s）。", arch, strings.Join(profile.Frameworks[:minInt(len(profile.Frameworks), 3)], "、"))
			}
			return fmt.Sprintf("Uses a %s architecture (%s).", arch, strings.Join(profile.Frameworks[:minInt(len(profile.Frameworks), 3)], ", "))
		}
		if isChineseLocale(locale) {
			return fmt.Sprintf("采用 %s 架构。", arch)
		}
		return fmt.Sprintf("Uses a %s architecture.", arch)
	}
	if len(profile.Frameworks) > 0 {
		fws := profile.Frameworks[:minInt(len(profile.Frameworks), 3)]
		if isChineseLocale(locale) {
			return fmt.Sprintf("核心技术栈：%s。", strings.Join(fws, "、"))
		}
		return fmt.Sprintf("Core stack: %s.", strings.Join(fws, ", "))
	}
	_ = language
	_ = nav
	return ""
}

func ensureSentenceEnding(text, locale string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	last, _ := utf8.DecodeLastRuneInString(text)
	switch last {
	case '.', '!', '?', '。', '！', '？':
		return text
	}
	if isChineseLocale(locale) {
		return text + "。"
	}
	return text + "."
}

// buildDirectoryOverview 跨语言自适应聚合核心目录速览表（自动折叠单子目录链并展开主导容器目录）。
func buildDirectoryOverview(
	nav *codegraph.Index,
	profile *domain.ProjectProfile,
	patterns []domain.Pattern,
	methods []domain.BusinessMethod,
	locale string,
) ([]directoryOverviewRow, bool) {
	allPaths := collectDirectorySourcePaths(nav)
	hasFileCounts := len(allPaths) > 0

	if !hasFileCounts {
		return buildDirectoryOverviewFromKnowledge(profile, patterns, methods, locale), false
	}

	buckets := adaptiveDirectoryBuckets(allPaths)
	if len(buckets) == 0 {
		return nil, false
	}

	keyModuleDesc := make(map[string]string)
	if profile != nil {
		for _, mod := range profile.KeyModules {
			p := cleanSlashDir(mod.Path)
			if p != "" && strings.TrimSpace(mod.Description) != "" {
				keyModuleDesc[p] = collapseWhitespace(mod.Description)
			}
		}
	}

	type scoredRow struct {
		row           directoryOverviewRow
		knowledgeHits int
		hasModuleDesc bool
	}

	rows := make([]scoredRow, 0, len(buckets))
	for _, bucket := range buckets {
		desc := keyModuleDesc[bucket.path]
		hasDesc := desc != ""
		methodNames := collectBucketMethods(bucket.path, methods)
		patternHints := collectBucketPatternHints(bucket.path, patterns)
		knowledgeHits := len(methodNames) + len(patternHints)

		summary := desc
		if summary == "" {
			summary = formatBucketSummary(bucket.childDirs, methodNames, patternHints, locale)
		}
		summary = conciseSingleSentence(summary, maxInlineDirSummaryRunes)
		rows = append(rows, scoredRow{
			row: directoryOverviewRow{
				Path:      bucket.path,
				FileCount: bucket.fileCount,
				Summary:   summary,
			},
			knowledgeHits: knowledgeHits,
			hasModuleDesc: hasDesc,
		})
	}

	sort.Slice(rows, func(i, j int) bool {
		// 优先展示有已验证能力/模式或显式模块职责的目录，再按文件数与路径排序。
		iKnown := rows[i].knowledgeHits > 0 || rows[i].hasModuleDesc
		jKnown := rows[j].knowledgeHits > 0 || rows[j].hasModuleDesc
		if iKnown != jKnown {
			return iKnown
		}
		if rows[i].knowledgeHits != rows[j].knowledgeHits {
			return rows[i].knowledgeHits > rows[j].knowledgeHits
		}
		if rows[i].row.FileCount != rows[j].row.FileCount {
			return rows[i].row.FileCount > rows[j].row.FileCount
		}
		return rows[i].row.Path < rows[j].row.Path
	})

	if len(rows) > maxInlineDirectoryRows {
		rows = rows[:maxInlineDirectoryRows]
	}
	out := make([]directoryOverviewRow, len(rows))
	for i, r := range rows {
		out[i] = r.row
	}
	return out, true
}

func collectDirectorySourcePaths(nav *codegraph.Index) []string {
	if nav == nil {
		return nil
	}
	seen := make(map[string]bool, len(nav.Files)+len(nav.Unindexed))
	paths := make([]string, 0, len(nav.Files)+len(nav.Unindexed))
	add := func(raw string) {
		cleaned := pathx.CleanEvidenceLocationPath(raw)
		if cleaned == "" {
			cleaned = strings.TrimPrefix(path.Clean(filepath.ToSlash(strings.TrimSpace(raw))), "./")
		}
		if cleaned == "" || cleaned == "." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
			return
		}
		if !seen[cleaned] {
			seen[cleaned] = true
			paths = append(paths, cleaned)
		}
	}
	for _, f := range nav.Files {
		add(f.Path)
	}
	for _, u := range nav.Unindexed {
		add(u)
	}
	sort.Strings(paths)
	return paths
}

type dirBucket struct {
	path      string
	fileCount int
	childDirs []string
}

func adaptiveDirectoryBuckets(filePaths []string) []dirBucket {
	topGroups := make(map[string][]string)
	for _, fp := range filePaths {
		dir := path.Dir(fp)
		if dir == "." || dir == "" {
			topGroups["."] = append(topGroups["."], fp)
			continue
		}
		first := strings.SplitN(dir, "/", 2)[0]
		topGroups[first] = append(topGroups[first], fp)
	}

	topKeys := make([]string, 0, len(topGroups))
	for k := range topGroups {
		topKeys = append(topKeys, k)
	}
	sort.Strings(topKeys)

	totalFiles := len(filePaths)
	rawBuckets := make(map[string][]string)
	for _, top := range topKeys {
		files := topGroups[top]
		if top == "." {
			rawBuckets["."] = append(rawBuckets["."], files...)
			continue
		}
		compressed := compressSingleChildDirChain(top, files)
		childSubdirs := immediateChildDirs(compressed, files)
		shouldExpand := len(childSubdirs) >= 2 && (float64(len(files))/float64(totalFiles) >= dominantDirExpandRatio || len(topKeys) <= 4)
		if !shouldExpand {
			rawBuckets[compressed] = append(rawBuckets[compressed], files...)
			continue
		}
		prefix := compressed + "/"
		for _, fp := range files {
			rel := strings.TrimPrefix(fp, prefix)
			if !strings.Contains(rel, "/") {
				rawBuckets[compressed] = append(rawBuckets[compressed], fp)
				continue
			}
			child := compressed + "/" + strings.SplitN(rel, "/", 2)[0]
			rawBuckets[child] = append(rawBuckets[child], fp)
		}
	}

	buckets := make([]dirBucket, 0, len(rawBuckets))
	for dirPath, files := range rawBuckets {
		finalPath := dirPath
		if dirPath != "." {
			finalPath = compressSingleChildDirChain(dirPath, files)
		}
		buckets = append(buckets, dirBucket{
			path:      finalPath,
			fileCount: len(files),
			childDirs: immediateChildDirs(finalPath, files),
		})
	}
	return buckets
}

func compressSingleChildDirChain(baseDir string, files []string) string {
	current := baseDir
	for {
		prefix := current + "/"
		childSet := make(map[string]bool)
		hasDirectFile := false
		for _, fp := range files {
			if !strings.HasPrefix(fp, prefix) {
				continue
			}
			rest := strings.TrimPrefix(fp, prefix)
			if !strings.Contains(rest, "/") {
				hasDirectFile = true
				break
			}
			childSet[strings.SplitN(rest, "/", 2)[0]] = true
		}
		if hasDirectFile || len(childSet) != 1 {
			return current
		}
		for only := range childSet {
			current = current + "/" + only
		}
	}
}

func immediateChildDirs(baseDir string, files []string) []string {
	prefix := ""
	if baseDir != "." {
		prefix = baseDir + "/"
	}
	seen := make(map[string]bool)
	for _, fp := range files {
		if prefix != "" && !strings.HasPrefix(fp, prefix) {
			continue
		}
		rest := strings.TrimPrefix(fp, prefix)
		if !strings.Contains(rest, "/") {
			continue
		}
		seg := strings.SplitN(rest, "/", 2)[0]
		if seg != "" {
			seen[seg] = true
		}
	}
	out := make([]string, 0, len(seen))
	for seg := range seen {
		out = append(out, seg)
	}
	sort.Strings(out)
	return out
}

func buildDirectoryOverviewFromKnowledge(profile *domain.ProjectProfile, patterns []domain.Pattern, methods []domain.BusinessMethod, locale string) []directoryOverviewRow {
	type bucketInfo struct {
		desc     string
		methods  []string
		patterns []string
		hits     int
	}
	byDir := make(map[string]*bucketInfo)
	ensure := func(dir string) *bucketInfo {
		if dir == "" {
			return nil
		}
		if b, ok := byDir[dir]; ok {
			return b
		}
		b := &bucketInfo{}
		byDir[dir] = b
		return b
	}
	if profile != nil {
		for _, mod := range profile.KeyModules {
			dir := cleanSlashDir(mod.Path)
			if b := ensure(dir); b != nil {
				if b.desc == "" && strings.TrimSpace(mod.Description) != "" {
					b.desc = collapseWhitespace(mod.Description)
				}
				b.hits++
			}
		}
	}
	for _, m := range methods {
		_, cleanFile, _ := normalizeBusinessMethodLocation(m.DisplayLocation())
		dir := cleanSlashDir(path.Dir(cleanFile))
		if b := ensure(dir); b != nil {
			b.methods = appendUnique(b.methods, strings.TrimSpace(m.Name))
			b.hits++
		}
	}
	for _, p := range patterns {
		dir := patternPrimaryDir(p)
		if b := ensure(dir); b != nil {
			b.patterns = appendUnique(b.patterns, strings.TrimSpace(p.Name))
			b.hits++
		}
	}
	if len(byDir) == 0 {
		return nil
	}
	dirs := make([]string, 0, len(byDir))
	for d := range byDir {
		dirs = append(dirs, d)
	}
	sort.Slice(dirs, func(i, j int) bool {
		bi, bj := byDir[dirs[i]], byDir[dirs[j]]
		if bi.hits != bj.hits {
			return bi.hits > bj.hits
		}
		return dirs[i] < dirs[j]
	})
	if len(dirs) > maxInlineDirectoryRows {
		dirs = dirs[:maxInlineDirectoryRows]
	}
	rows := make([]directoryOverviewRow, 0, len(dirs))
	for _, d := range dirs {
		b := byDir[d]
		summary := b.desc
		if summary == "" {
			summary = formatBucketSummary(nil, b.methods, b.patterns, locale)
		}
		rows = append(rows, directoryOverviewRow{
			Path:    d,
			Summary: conciseSingleSentence(summary, maxInlineDirSummaryRunes),
		})
	}
	return rows
}

func collectBucketMethods(bucketPath string, methods []domain.BusinessMethod) []string {
	var out []string
	for _, m := range methods {
		_, cleanFile, _ := normalizeBusinessMethodLocation(m.DisplayLocation())
		if pathMatchesBucket(cleanFile, bucketPath) {
			out = appendUnique(out, strings.TrimSpace(m.Name))
		}
	}
	return out
}

func collectBucketPatternHints(bucketPath string, patterns []domain.Pattern) []string {
	var out []string
	for _, p := range patterns {
		if patternMatchesBucket(p, bucketPath) {
			out = appendUnique(out, strings.TrimSpace(p.Name))
		}
	}
	return out
}

func pathMatchesBucket(filePath, bucketPath string) bool {
	filePath = cleanSlashDir(filePath)
	if filePath == "" {
		return false
	}
	if bucketPath == "." {
		return !strings.Contains(filePath, "/")
	}
	return filePath == bucketPath || strings.HasPrefix(filePath, bucketPath+"/")
}

func patternMatchesBucket(p domain.Pattern, bucketPath string) bool {
	if p.ScopePath != "" && pathMatchesBucket(p.ScopePath, bucketPath) {
		return true
	}
	for _, loc := range p.EvidenceLocations {
		if pathMatchesBucket(loc.Path, bucketPath) {
			return true
		}
	}
	if p.BusinessMethod != nil {
		_, cleanFile, _ := normalizeBusinessMethodLocation(p.BusinessMethod.DisplayLocation())
		if pathMatchesBucket(cleanFile, bucketPath) {
			return true
		}
	}
	return false
}

func formatBucketSummary(childDirs, methodNames, patternHints []string, locale string) string {
	var parts []string
	if len(methodNames) > 0 {
		shown := methodNames[:minInt(len(methodNames), 3)]
		if isChineseLocale(locale) {
			parts = append(parts, "核心入口："+strings.Join(shown, "、"))
		} else {
			parts = append(parts, "Entries: "+strings.Join(shown, ", "))
		}
	}
	if len(patternHints) > 0 {
		shown := patternHints[:minInt(len(patternHints), 2)]
		parts = append(parts, strings.Join(shown, " / "))
	}
	if len(parts) > 0 {
		return strings.Join(parts, "；")
	}
	if len(childDirs) > 0 {
		shown := childDirs[:minInt(len(childDirs), 4)]
		if isChineseLocale(locale) {
			return fmt.Sprintf("子目录：%s", strings.Join(shown, "、"))
		}
		return fmt.Sprintf("Subdirs: %s", strings.Join(shown, ", "))
	}
	if isChineseLocale(locale) {
		return "源码目录"
	}
	return "Source directory"
}

// selectReusableEntries 对全部已验证能力入口打分排序：
// 选出 Top 12-15 高价值入口内联至 SKILL.md，剩余入口归入 overflow，全部契约归入 allContracts。
func selectReusableEntries(
	methods []domain.BusinessMethod,
	patterns []domain.Pattern,
	nav *codegraph.Index,
) (inlined []inlineReusableEntry, overflow []inlineReusableEntry, allContracts []inlineReusableEntry, inlinedKeys map[string]bool) {
	inlinedKeys = make(map[string]bool)
	if len(methods) == 0 {
		return nil, nil, nil, inlinedKeys
	}

	patternByKey := make(map[string]domain.Pattern, len(patterns)*2)
	for _, p := range patterns {
		if p.BusinessMethod == nil {
			continue
		}
		patternByKey[businessMethodIdentityKey(*p.BusinessMethod)] = p
		_, cleanFile, _ := normalizeBusinessMethodLocation(p.BusinessMethod.DisplayLocation())
		if cleanFile != "" {
			patternByKey[strings.ToLower(cleanFile)+"\x00"+strings.ToLower(strings.TrimSpace(p.BusinessMethod.Name))] = p
		}
	}

	inDegreeByFileSym := make(map[string]int)
	if nav != nil {
		for _, node := range nav.Nodes {
			if node.CrossFileInDegree <= 0 || strings.TrimSpace(node.Name) == "" {
				continue
			}
			cleanFile := pathx.CleanEvidenceLocationPath(node.Path)
			key := strings.ToLower(cleanFile) + "\x00" + strings.ToLower(strings.TrimSpace(node.Name))
			if node.CrossFileInDegree > inDegreeByFileSym[key] {
				inDegreeByFileSym[key] = node.CrossFileInDegree
			}
		}
	}

	type scoredMethod struct {
		entry   inlineReusableEntry
		key     string
		dir     string
		hasLine bool
		score   float64
	}

	scored := make([]scoredMethod, 0, len(methods))
	for _, m := range methods {
		loc, cleanFile, hasLine := normalizeBusinessMethodLocation(m.DisplayLocation())
		fileSymKey := strings.ToLower(cleanFile) + "\x00" + strings.ToLower(strings.TrimSpace(m.Name))
		exactKey := businessMethodIdentityKey(m)
		pat, hasPat := patternByKey[exactKey]
		if !hasPat {
			pat, hasPat = patternByKey[fileSymKey]
		}

		score := 0.0
		if hasPat {
			score += pat.Metrics.EffectiveScore * 40
			score += pat.Confidence * 20
			score += float64(minInt(pat.Frequency, 10)) * 1.5
			score += float64(minInt(knowledge.PatternEvidenceCount(pat), 5)) * 2
			if pat.AllowsHardConstraint() {
				score += 25
			}
			if pat.HighRiskOperational() {
				score += 18
			}
		}
		if deg := inDegreeByFileSym[fileSymKey]; deg > 0 {
			score += float64(minInt(deg, 20)) * 1.5
		}
		descFull := collapseWhitespace(m.Description)
		usageFull := collapseWhitespace(m.Usage)
		guidanceRaw := stringx.FirstNonBlank(usageFull, descFull)
		if hasAnySignal(guidanceRaw, reusableGuardrailSignals) {
			score += 8
		}
		if strings.EqualFold(strings.TrimSpace(m.Type), "domain") {
			score += 3
		}
		if isTestHelperEntry(m.Name, cleanFile) {
			score -= 40
		}

		dir := cleanSlashDir(path.Dir(cleanFile))
		entry := inlineReusableEntry{
			Name:          strings.TrimSpace(m.Name),
			Location:      loc,
			Guidance:      conciseSingleSentence(guidanceRaw, maxInlineGuidanceRunes),
			Description:   descFull,
			Usage:         usageFull,
			Function:      collapseWhitespace(m.Function),
			Prerequisites: collapseWhitespace(m.Prerequisites),
			Returns:       collapseWhitespace(m.Returns),
			Module:        dir,
			Type:          strings.TrimSpace(m.Type),
		}
		scored = append(scored, scoredMethod{
			entry:   entry,
			key:     exactKey,
			dir:     dir,
			hasLine: hasLine,
			score:   score,
		})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].hasLine != scored[j].hasLine {
			return scored[i].hasLine
		}
		if scored[i].entry.Location != scored[j].entry.Location {
			return scored[i].entry.Location < scored[j].entry.Location
		}
		return scored[i].entry.Name < scored[j].entry.Name
	})

	selected := make([]bool, len(scored))
	dirCounts := make(map[string]int)
	picked := 0
	for i, item := range scored {
		if picked >= maxInlineReusableEntries {
			break
		}
		if item.dir != "" && dirCounts[item.dir] >= maxInlineReusablePerDir {
			continue
		}
		selected[i] = true
		dirCounts[item.dir]++
		picked++
	}
	for i := range scored {
		if picked >= maxInlineReusableEntries {
			break
		}
		if selected[i] {
			continue
		}
		selected[i] = true
		picked++
	}

	for i, item := range scored {
		if selected[i] {
			inlined = append(inlined, item.entry)
			inlinedKeys[item.key] = true
		} else {
			overflow = append(overflow, item.entry)
		}
	}

	sort.Slice(overflow, func(i, j int) bool {
		if overflow[i].Location != overflow[j].Location {
			return overflow[i].Location < overflow[j].Location
		}
		return overflow[i].Name < overflow[j].Name
	})

	for _, item := range scored {
		if item.entry.HasContractDetail() {
			allContracts = append(allContracts, item.entry)
		}
	}
	sort.Slice(allContracts, func(i, j int) bool {
		if allContracts[i].Location != allContracts[j].Location {
			return allContracts[i].Location < allContracts[j].Location
		}
		return allContracts[i].Name < allContracts[j].Name
	})

	return inlined, overflow, allContracts, inlinedKeys
}

// selectConstraintsAndPatterns 选出 Top 5-8 高风险防踩坑边界与关键业务约束内联至 SKILL.md，
// 同时将全部模式按稳定分类组织至 references/constraints.md（零丢失全部锚点、符号、范围、硬约束描述/规则与反例），
// 并预备一份全量无损内联视图（inlinedExpanded，覆盖全部 scored 模式，不受 8 条上限或微文件阈值漂移截断）。
// 当 includeEngineeringRules 为 false（如 architecture.md 已同页内联至 SKILL.md）时，
// 不重复向约束节追加非命令类工程规则，避免在 SKILL.md 连续两节重复渲染。
func selectConstraintsAndPatterns(
	patterns []domain.Pattern,
	engineeringRules []domain.EngineeringRule,
	inlinedMethodKeys map[string]bool,
	locale string,
	includeEngineeringRules bool,
) (inlined []inlineConstraintItem, inlinedExpanded []inlineConstraintItem, allGroups []referencePatternGroup, remainingCount int) {
	type scoredPattern struct {
		pattern domain.Pattern
		dir     string
		score   float64
		item    inlineConstraintItem
		refItem referencePatternItem
	}

	scored := make([]scoredPattern, 0, len(patterns))
	for _, raw := range patterns {
		p := patternForTemplate(raw)
		hard := p.AllowsHardConstraint()
		highRisk := p.HighRiskOperational()
		statement := knowledge.DisplayPatternText(p)

		score := p.Metrics.EffectiveScore*20 + p.Confidence*10 + float64(minInt(knowledge.PatternEvidenceCount(p), 5))*2
		if hard {
			score += 60
		}
		if highRisk {
			score += 45
		}
		switch p.Category {
		case domain.CategoryError, domain.CategoryConcurrency, domain.CategoryDatabase, domain.CategoryAPI, domain.CategoryConfig, domain.CategoryMiddleware:
			score += 15
		case domain.CategoryBusiness:
			score += 12
		case domain.CategoryStructure:
			score += 8
		default:
			score += 4
		}
		if hasAnySignal(p.Name+" "+p.Rule+" "+p.Description, pitfallBoundarySignals) {
			score += 14
		}
		if strings.TrimSpace(p.BadExample) != "" || strings.TrimSpace(p.Rule) != "" {
			score += 6
		}
		if p.BusinessMethod != nil && inlinedMethodKeys[businessMethodIdentityKey(*p.BusinessMethod)] && !hard && !highRisk {
			// 已在复用入口表展示的非高风险方法模式适度降权，让 Top 8 约束提供更高增量防踩坑价值。
			score -= 12
		}
		if p.BusinessMethod != nil && isTestHelperEntry(p.BusinessMethod.Name, p.BusinessMethod.DisplayLocation()) && !hard && !highRisk {
			// 测试注入辅助入口降权，避免挤占 Top 8 生产高风险边界槽位。
			score -= 25
		}

		badge := constraintBadge(hard, highRisk, locale)
		collapsedStatement := collapseWhitespace(statement)
		allAnchors := patternAnchorLocations(p, 0)
		previewAnchors := allAnchors
		if len(previewAnchors) > 2 {
			previewAnchors = previewAnchors[:2]
		}
		refItem := referencePatternItem{
			Title:               strings.TrimSpace(p.Name),
			Badge:               badge,
			Statement:           collapsedStatement,
			Scope:               strings.TrimSpace(p.ScopePath),
			Locations:           allAnchors,
			HardConstraint:      hard,
			HighRiskOperational: highRisk,
		}
		if hard {
			refItem.Rule = collapseWhitespace(p.Rule)
			refItem.BadExample = collapseWhitespace(p.BadExample)
			if strings.EqualFold(refItem.Rule, refItem.Statement) {
				refItem.Rule = ""
			}
			// 硬约束同时存在 Rule 与 Description 时，完整保留 Description 上下文说明，避免信息丢失。
			desc := collapseWhitespace(p.Description)
			if desc != "" && !strings.EqualFold(desc, refItem.Statement) && !strings.EqualFold(desc, refItem.Rule) {
				refItem.Description = desc
			}
		}

		scored = append(scored, scoredPattern{
			pattern: p,
			dir:     patternPrimaryDir(p),
			score:   score,
			item: inlineConstraintItem{
				Title:               strings.TrimSpace(p.Name),
				Badge:               badge,
				Summary:             conciseSingleSentence(statement, maxInlineConstraintRunes),
				Anchors:             previewAnchors,
				HardConstraint:      hard,
				HighRiskOperational: highRisk,
			},
			refItem: refItem,
		})
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		if scored[i].pattern.Name != scored[j].pattern.Name {
			return scored[i].pattern.Name < scored[j].pattern.Name
		}
		return scored[i].pattern.ID < scored[j].pattern.ID
	})

	selected := make([]bool, len(scored))
	dirCounts := make(map[string]int)
	picked := 0
	for i, sp := range scored {
		if picked >= maxInlineConstraints {
			break
		}
		if sp.dir != "" && dirCounts[sp.dir] >= maxInlineConstraintsPerDir && !sp.item.HardConstraint && !sp.item.HighRiskOperational {
			continue
		}
		selected[i] = true
		dirCounts[sp.dir]++
		picked++
	}
	for i := range scored {
		if picked >= maxInlineConstraints {
			break
		}
		if selected[i] {
			continue
		}
		selected[i] = true
		picked++
	}

	byCategory := make(map[string][]referencePatternItem)
	for i, sp := range scored {
		if selected[i] {
			inlined = append(inlined, sp.item)
		} else {
			remainingCount++
		}
		// 无条件收集全量 scored 模式至 inlinedExpanded，消除与微文件行数阈值的脆弱耦合。
		inlinedExpanded = append(inlinedExpanded, inlineConstraintItem{
			Title:               sp.refItem.Title,
			Badge:               sp.refItem.Badge,
			Summary:             sp.refItem.Statement,
			Description:         sp.refItem.Description,
			Scope:               sp.refItem.Scope,
			Anchors:             sp.refItem.Locations,
			Rule:                sp.refItem.Rule,
			BadExample:          sp.refItem.BadExample,
			HardConstraint:      sp.refItem.HardConstraint,
			HighRiskOperational: sp.refItem.HighRiskOperational,
		})
		cat := string(sp.pattern.Category)
		if cat == "" {
			cat = "other"
		}
		byCategory[cat] = append(byCategory[cat], sp.refItem)
	}

	// 仅当 architecture.md 独立落盘时，补充非命令类权威工程规则进入内联约束，确保 1 跳可见且不与同页内联架构节重复。
	if includeEngineeringRules {
		for _, rule := range engineeringRules {
			if len(inlined) >= maxInlineConstraints {
				break
			}
			if rule.CommandPolicy != "" || strings.TrimSpace(rule.Rule) == "" {
				continue
			}
			anchors := make([]patternAnchor, 0, 2)
			seenLoc := make(map[string]bool, 2)
			addRuleAnchor := func(raw string) {
				cleaned := strings.TrimSpace(raw)
				if cleaned == "" || seenLoc[cleaned] {
					return
				}
				seenLoc[cleaned] = true
				anchors = append(anchors, patternAnchor{Location: cleaned})
			}
			addRuleAnchor(rule.Source)
			for _, ev := range rule.Evidence {
				if len(anchors) >= 2 {
					break
				}
				addRuleAnchor(ev)
			}
			ruleItem := inlineConstraintItem{
				Title:          stringx.FirstNonBlank(rule.Title, rule.Source),
				Badge:          constraintBadge(true, false, locale),
				Summary:        conciseSingleSentence(rule.Rule, maxInlineConstraintRunes),
				Anchors:        anchors,
				HardConstraint: true,
			}
			inlined = append(inlined, ruleItem)
			inlinedExpanded = append(inlinedExpanded, ruleItem)
		}
	}

	categoryOrder := []string{
		string(domain.CategoryBusiness),
		string(domain.CategoryAPI),
		string(domain.CategoryDatabase),
		string(domain.CategoryError),
		string(domain.CategoryConcurrency),
		string(domain.CategoryMiddleware),
		string(domain.CategoryConfig),
		string(domain.CategoryStructure),
		string(domain.CategoryNaming),
		string(domain.CategoryUtils),
	}
	seenCat := make(map[string]bool, len(categoryOrder))
	for _, cat := range categoryOrder {
		seenCat[cat] = true
		items := byCategory[cat]
		if len(items) == 0 {
			continue
		}
		allGroups = append(allGroups, referencePatternGroup{
			Title: categoryDisplayTitle(cat, locale),
			Items: items,
		})
	}
	var extraCats []string
	for cat := range byCategory {
		if !seenCat[cat] {
			extraCats = append(extraCats, cat)
		}
	}
	sort.Strings(extraCats)
	for _, cat := range extraCats {
		allGroups = append(allGroups, referencePatternGroup{
			Title: categoryDisplayTitle(cat, locale),
			Items: byCategory[cat],
		})
	}

	return inlined, inlinedExpanded, allGroups, remainingCount
}

func buildProfileOverviewSection(profile *domain.ProjectProfile) *profileOverviewSection {
	if profile == nil {
		return nil
	}
	keyModules := disambiguatedKeyModules(profile.KeyModules)
	sec := &profileOverviewSection{
		Architecture:      collapseWhitespace(profile.Architecture),
		Frameworks:        profile.Frameworks,
		Dependencies:      profile.Dependencies,
		ConfigPatterns:    profile.ConfigPatterns,
		FrameworkPatterns: profile.FrameworkPatterns,
		DataFlow:          preserveStructuredText(profile.DataFlow),
		DependencyGraph:   preserveStructuredText(profile.DependencyGraph),
		Layers:            profile.Layers,
		KeyModules:        keyModules,
	}
	if sec.Architecture == "" &&
		len(sec.Frameworks) == 0 &&
		len(sec.Dependencies) == 0 &&
		len(sec.ConfigPatterns) == 0 &&
		len(sec.FrameworkPatterns) == 0 &&
		sec.DataFlow == "" &&
		sec.DependencyGraph == "" &&
		len(sec.Layers) == 0 &&
		len(sec.KeyModules) == 0 {
		return nil
	}
	return sec
}

func disambiguatedKeyModules(modules []domain.ModuleInfo) []domain.ModuleInfo {
	if len(modules) == 0 {
		return nil
	}
	nameCounts := make(map[string]int, len(modules))
	for _, module := range modules {
		name := stringx.FirstNonBlank(module.Name, module.Path)
		nameCounts[strings.ToLower(name)]++
	}
	out := make([]domain.ModuleInfo, 0, len(modules))
	for _, module := range modules {
		displayName := stringx.FirstNonBlank(module.Name, module.Path)
		if nameCounts[strings.ToLower(displayName)] > 1 {
			displayName = disambiguatedModuleName(displayName, module.Path)
		}
		module.DisplayName = displayName
		out = append(out, module)
	}
	return out
}

func disambiguatedModuleName(name, rawPath string) string {
	cleaned := cleanSlashDir(rawPath)
	if cleaned == "" {
		return name
	}
	parts := strings.Split(cleaned, "/")
	if len(parts) >= 2 {
		return name + " (" + strings.Join(parts[len(parts)-2:], "/") + ")"
	}
	return name + " (" + cleaned + ")"
}

func buildOnDemandReferences(
	locale string,
	hasEntriesDoc, hasConstraintsDoc, hasArchitectureDoc, hasIDLDoc, hasBindingsDoc bool,
) []skills.ReferenceItem {
	items := make([]skills.ReferenceItem, 0, 5)
	if hasEntriesDoc {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceEntriesTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceEntriesDescription"),
			Path:        "./references/entries.md",
		})
	}
	if hasConstraintsDoc {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceConstraintsTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceConstraintsDescription"),
			Path:        "./references/constraints.md",
		})
	}
	if hasArchitectureDoc {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceArchitectureTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceArchitectureDescription"),
			Path:        "./references/architecture.md",
		})
	}
	if hasIDLDoc {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceIDLContractsTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceIDLContractsDescription"),
			Path:        "./references/idl-contracts.md",
		})
	}
	if hasBindingsDoc {
		items = append(items, skills.ReferenceItem{
			Title:       generatorText(locale, "GeneratorProfileReferenceBindingsSummaryTitle"),
			Description: generatorText(locale, "GeneratorProfileReferenceBindingsSummaryDescription"),
			Path:        "./references/bindings-summary.md",
		})
	}
	return items
}

func constraintBadge(hard, highRisk bool, locale string) string {
	if hard {
		if isChineseLocale(locale) {
			return "权威"
		}
		return "Authoritative"
	}
	if highRisk {
		if isChineseLocale(locale) {
			return "高风险"
		}
		return "High-Risk"
	}
	return ""
}

// patternAnchorLocations 提取模式关联的源码锚点（含符号名与类型元数据）。
// limit <= 0 时不截断，完整保留全部唯一锚点；limit > 0 时按上限截断供紧凑摘要使用。
func patternAnchorLocations(p domain.Pattern, limit int) []patternAnchor {
	capHint := len(p.EvidenceLocations) + 1
	if limit > 0 && limit < capHint {
		capHint = limit
	}
	out := make([]patternAnchor, 0, capHint)
	indexByLoc := make(map[string]int, capHint)
	add := func(raw, symbol, kind string) {
		loc, _, _ := normalizeBusinessMethodLocation(raw)
		if loc == "" {
			return
		}
		sym := strings.TrimSpace(symbol)
		k := strings.TrimSpace(kind)
		if idx, exists := indexByLoc[loc]; exists {
			if out[idx].Symbol == "" && sym != "" {
				out[idx].Symbol = sym
			}
			if out[idx].Kind == "" && k != "" {
				out[idx].Kind = k
			}
			return
		}
		if limit > 0 && len(out) >= limit {
			return
		}
		indexByLoc[loc] = len(out)
		out = append(out, patternAnchor{
			Location: loc,
			Symbol:   sym,
			Kind:     k,
		})
	}
	for _, ev := range p.EvidenceLocations {
		add(ev.DisplayLocation(), ev.Symbol, ev.Kind)
	}
	if p.BusinessMethod != nil {
		add(p.BusinessMethod.DisplayLocation(), p.BusinessMethod.Name, p.BusinessMethod.Type)
	}
	if len(out) == 0 && strings.TrimSpace(p.ScopePath) != "" {
		add(p.ScopePath, "", "")
	}
	return out
}

// preserveStructuredText 保留多行结构化文本（如 ASCII 数据流/依赖图）的换行结构，
// 单行文本则做常规空白规范化，避免多行拓扑被压平为单行。
func preserveStructuredText(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	trimmed := strings.TrimSpace(normalized)
	if trimmed == "" {
		return ""
	}
	if !strings.Contains(trimmed, "\n") {
		return collapseWhitespace(trimmed)
	}
	lines := strings.Split(trimmed, "\n")
	out := make([]string, 0, len(lines))
	blank := false
	for _, line := range lines {
		rightTrimmed := strings.TrimRight(line, " \t")
		if strings.TrimSpace(rightTrimmed) == "" {
			if !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		blank = false
		out = append(out, rightTrimmed)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func patternPrimaryDir(p domain.Pattern) string {
	for _, ev := range p.EvidenceLocations {
		if cleaned := pathx.CleanEvidenceLocationPath(ev.DisplayLocation()); cleaned != "" {
			return cleanSlashDir(path.Dir(cleaned))
		}
	}
	if p.BusinessMethod != nil {
		_, cleanFile, _ := normalizeBusinessMethodLocation(p.BusinessMethod.DisplayLocation())
		if cleanFile != "" {
			return cleanSlashDir(path.Dir(cleanFile))
		}
	}
	return cleanSlashDir(p.ScopePath)
}

func isTestHelperEntry(name, filePath string) bool {
	lowerName := strings.ToLower(strings.TrimSpace(name))
	if strings.HasSuffix(lowerName, "fortest") || strings.HasSuffix(lowerName, "fortesting") || strings.HasPrefix(lowerName, "mock") {
		return true
	}
	lowerFile := strings.ToLower(strings.TrimSpace(filePath))
	return strings.Contains(lowerFile, "_test.") || strings.Contains(lowerFile, ".test.") || strings.Contains(lowerFile, ".spec.") || strings.HasPrefix(lowerFile, "test/") || strings.HasPrefix(lowerFile, "tests/")
}

func hasAnySignal(text string, signals []string) bool {
	lower := strings.ToLower(text)
	for _, s := range signals {
		if strings.Contains(lower, s) {
			return true
		}
	}
	return false
}

func conciseSingleSentence(raw string, maxRunes int) string {
	text := collapseWhitespace(raw)
	if text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	// 第一轮优先在完整句末标点截断，保持语义完整。
	for i := maxRunes / 2; i < maxRunes && i < len(runes); i++ {
		switch runes[i] {
		case '。', '！', '？':
			return strings.TrimSpace(string(runes[:i+1]))
		case '.':
			if i+1 >= len(runes) || runes[i+1] == ' ' {
				return strings.TrimSpace(string(runes[:i+1]))
			}
		}
	}
	// 第二轮在分号处截断，并把尾部悬空分号收尾为句号。
	for i := maxRunes / 2; i < maxRunes && i < len(runes); i++ {
		switch runes[i] {
		case '；':
			return strings.TrimSpace(string(runes[:i])) + "。"
		case ';':
			return strings.TrimSpace(string(runes[:i])) + "."
		}
	}
	return strings.TrimSpace(string(runes[:maxRunes-1])) + "…"
}

func collapseWhitespace(raw string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
}

func cleanSlashDir(raw string) string {
	trimmed := strings.TrimSpace(filepath.ToSlash(raw))
	trimmed = strings.TrimPrefix(path.Clean(trimmed), "./")
	trimmed = strings.Trim(trimmed, "/")
	if trimmed == "." {
		return "."
	}
	return trimmed
}

func appendUnique(slice []string, item string) []string {
	if item == "" {
		return slice
	}
	for _, existing := range slice {
		if existing == item {
			return slice
		}
	}
	return append(slice, item)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
