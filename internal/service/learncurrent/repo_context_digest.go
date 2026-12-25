package learncurrent

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
)

const (
	// repoDocExcerptMaxBytes 控制注入现有合成上下文的仓内 README/docs 精简摘录总字节上限（≤ 2KB）。
	repoDocExcerptMaxBytes = 2048
	// repoDocSingleReadLimit 控制单个文档文件的最大前缀读取量，避免超大文档占用内存。
	repoDocSingleReadLimit = 16 * 1024
	// repoDocMaxDocsFiles 控制 docs/*.md 最多纳入的文档文件数。
	repoDocMaxDocsFiles = 6
	// generatedBindingsMaxBytes 控制纯绑定仓分组导出签名摘要的最大字节预算。
	generatedBindingsMaxBytes = 6 * 1024
	// pureBindingGeneratedPercentThreshold 判定纯绑定仓的生成头跳过导出符号占比阈值（严格大于 70%）。
	pureBindingGeneratedPercentThreshold = 70
)

// repoContextDigest 汇总零额外 LLM 调用即可注入现有上下文的仓级文档摘录与纯绑定导出摘要。
type repoContextDigest struct {
	RepoDocs          string
	GeneratedBindings string
}

// buildRepoContextDigest 纯本地构造仓级精简文档摘录（≤ 2KB）及纯绑定仓（>70% 导出符号因生成头跳过）分组导出签名摘要。
func buildRepoContextDigest(root string, index *codegraph.Index, filteredReasons map[string]string) repoContextDigest {
	return repoContextDigest{
		RepoDocs:          collectRepoDocExcerpts(root),
		GeneratedBindings: buildGeneratedBindingsDigest(root, index, filteredReasons),
	}
}

// collectRepoDocExcerpts 安全收集仓内根目录 README、tests/README.md 与 docs/*.md 的精简摘录，总长度严格不超过 2KB。
func collectRepoDocExcerpts(root string) string {
	if strings.TrimSpace(root) == "" {
		return ""
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ""
	}

	candidates := discoverRepoDocCandidates(canonicalRoot)
	if len(candidates) == 0 {
		return ""
	}

	type docChunk struct {
		relPath string
		excerpt string
	}
	var chunks []docChunk
	for _, relPath := range candidates {
		content, ok := readSafeDocPrefix(canonicalRoot, relPath, repoDocSingleReadLimit)
		if !ok {
			continue
		}
		excerpt := extractConciseMarkdownExcerpt(content)
		if excerpt == "" {
			continue
		}
		chunks = append(chunks, docChunk{relPath: relPath, excerpt: excerpt})
	}
	if len(chunks) == 0 {
		return ""
	}

	var out strings.Builder
	remainingBudget := repoDocExcerptMaxBytes
	for i, chunk := range chunks {
		if remainingBudget < 48 {
			break
		}
		header := fmt.Sprintf("### `%s`\n", chunk.relPath)
		if i > 0 {
			header = "\n" + header
		}
		if len(header)+16 >= remainingBudget {
			break
		}
		remainDocs := len(chunks) - i
		alloc := remainingBudget / remainDocs
		// 根目录 README 作为首份文档适当给予更高份额，仍为后续 docs/tests README 预留空间。
		if i == 0 && remainDocs > 1 {
			preferred := remainingBudget / 2
			if preferred > alloc {
				alloc = preferred
			}
		}
		maxBody := alloc - len(header)
		if maxBody < 32 {
			maxBody = remainingBudget - len(header)
		}
		body := chunk.excerpt
		if len(body) > maxBody {
			body = truncateExcerptOnBoundary(body, maxBody)
		}
		if body == "" {
			continue
		}
		block := header + body + "\n"
		if len(block) > remainingBudget {
			allowed := remainingBudget - len(header) - 1
			if allowed <= 0 {
				break
			}
			body = truncateExcerptOnBoundary(body, allowed)
			if body == "" {
				break
			}
			block = header + body + "\n"
		}
		out.WriteString(block)
		remainingBudget = repoDocExcerptMaxBytes - out.Len()
	}

	result := strings.TrimSpace(out.String())
	if len(result) > repoDocExcerptMaxBytes {
		result = truncateUTF8ByBytes(result, repoDocExcerptMaxBytes)
	}
	return result
}

func discoverRepoDocCandidates(canonicalRoot string) []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(rel string) {
		rel = filepath.ToSlash(strings.TrimPrefix(filepath.Clean(rel), "./"))
		if rel == "" || seen[rel] {
			return
		}
		seen[rel] = true
		paths = append(paths, rel)
	}

	// 1. 根目录 README（大小写无关，优先 Markdown）。
	if entries, err := os.ReadDir(canonicalRoot); err == nil {
		var readmes []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			lower := strings.ToLower(entry.Name())
			switch lower {
			case "readme.md", "readme.mdx", "readme.rst", "readme.txt", "readme":
				readmes = append(readmes, entry.Name())
			}
		}
		sort.Slice(readmes, func(i, j int) bool {
			pi, pj := readmeExtPriority(readmes[i]), readmeExtPriority(readmes[j])
			if pi != pj {
				return pi < pj
			}
			return readmes[i] < readmes[j]
		})
		if len(readmes) > 0 {
			add(readmes[0])
		}
	}

	// 2. tests/README.md（兼容大小写）。
	for _, testDir := range []string{"tests", "test"} {
		if entries, err := os.ReadDir(filepath.Join(canonicalRoot, testDir)); err == nil {
			var found []string
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				if strings.EqualFold(entry.Name(), "readme.md") {
					found = append(found, filepath.ToSlash(filepath.Join(testDir, entry.Name())))
				}
			}
			sort.Strings(found)
			if len(found) > 0 {
				add(found[0])
				break
			}
		}
	}

	// 3. docs/*.md（按字典序稳定采集，README.md 排在最前）。
	if entries, err := os.ReadDir(filepath.Join(canonicalRoot, "docs")); err == nil {
		var docFiles []string
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if strings.EqualFold(filepath.Ext(entry.Name()), ".md") {
				docFiles = append(docFiles, filepath.ToSlash(filepath.Join("docs", entry.Name())))
			}
		}
		sort.Slice(docFiles, func(i, j int) bool {
			ri := strings.EqualFold(filepath.Base(docFiles[i]), "readme.md")
			rj := strings.EqualFold(filepath.Base(docFiles[j]), "readme.md")
			if ri != rj {
				return ri
			}
			return docFiles[i] < docFiles[j]
		})
		if len(docFiles) > repoDocMaxDocsFiles {
			docFiles = docFiles[:repoDocMaxDocsFiles]
		}
		for _, doc := range docFiles {
			add(doc)
		}
	}

	return paths
}

func readmeExtPriority(name string) int {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md":
		return 0
	case ".mdx":
		return 1
	case ".rst":
		return 2
	case ".txt":
		return 3
	default:
		return 4
	}
}

func readSafeDocPrefix(canonicalRoot, relPath string, limit int) (string, bool) {
	if !filepath.IsLocal(relPath) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(canonicalRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	f, err := os.Open(resolved)
	if err != nil {
		return "", false
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, int64(limit)))
	if err != nil || len(data) == 0 {
		return "", false
	}
	if len(data) == limit {
		data = trimIncompleteUTF8Tail(data)
	}
	return string(data), true
}

// extractConciseMarkdownExcerpt 提炼 Markdown 文档的标题、核心概述与关键要点，剔除徽章、HTML 注释与冗长代码块。
func extractConciseMarkdownExcerpt(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(normalized, "\n")

	var out []string
	inCodeBlock := false
	inHTMLComment := false
	codeBlockLines := 0

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if inHTMLComment {
			if strings.Contains(trimmed, "-->") {
				inHTMLComment = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "<!--") {
			if !strings.Contains(trimmed, "-->") {
				inHTMLComment = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCodeBlock = !inCodeBlock
			codeBlockLines = 0
			continue
		}
		if inCodeBlock {
			codeBlockLines++
			// 仅保留极短命令行/关键用法首行，跳过大段示例输出。
			if codeBlockLines > 2 || len(trimmed) == 0 || len(trimmed) > 120 {
				continue
			}
			out = append(out, "  `"+trimmed+"`")
			continue
		}
		if trimmed == "" {
			continue
		}
		// 跳过徽章、图片、纯分割线与 HTML 标签装饰行。
		if strings.HasPrefix(trimmed, "[![") || strings.HasPrefix(trimmed, "![") ||
			strings.HasPrefix(trimmed, "<img") || strings.HasPrefix(trimmed, "<p ") ||
			strings.HasPrefix(trimmed, "</p>") || strings.HasPrefix(trimmed, "<div") ||
			strings.HasPrefix(trimmed, "</div>") || isMarkdownDividerLine(trimmed) {
			continue
		}
		out = append(out, truncateSummaryLine(trimmed, 180))
		if len(out) >= 24 {
			break
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func isMarkdownDividerLine(line string) bool {
	if len(line) < 3 {
		return false
	}
	ch := line[0]
	if ch != '-' && ch != '=' && ch != '*' && ch != '_' {
		return false
	}
	for i := 0; i < len(line); i++ {
		if line[i] != ch && line[i] != ' ' {
			return false
		}
	}
	return true
}

func truncateExcerptOnBoundary(text string, maxBytes int) string {
	if len(text) <= maxBytes {
		return text
	}
	cut := truncateUTF8ByBytes(text, maxBytes)
	if idx := strings.LastIndex(cut, "\n"); idx >= maxBytes/2 {
		return strings.TrimSpace(cut[:idx])
	}
	return strings.TrimSpace(cut)
}

func isGeneratedExcludeReason(reason string) bool {
	return reason == "generated source header" || reason == "generated source artifact"
}

func isTestOrMockExcludeReason(reason string) bool {
	switch reason {
	case "test or mock fixture directory", "test or mock source file", "mock source file":
		return true
	default:
		return false
	}
}

// buildGeneratedBindingsDigest 检测纯绑定仓（>70% 导出符号因生成头/生成产物被跳过），
// 按目录与符号角色生成紧凑的分组导出签名摘要，零额外 LLM 调用注入现有上下文。
func buildGeneratedBindingsDigest(root string, index *codegraph.Index, filteredReasons map[string]string) string {
	if index == nil || len(index.Nodes) == 0 {
		return ""
	}

	reasonCache := make(map[string]string, len(filteredReasons))
	for p, r := range filteredReasons {
		if norm := normalizeModuleRelPath(p); norm != "" {
			reasonCache[norm] = r
		}
	}
	reasonForPath := func(path string) string {
		if r, ok := reasonCache[path]; ok {
			return r
		}
		r := candidateExcludeReason(root, path)
		reasonCache[path] = r
		return r
	}

	totalExported := 0
	generatedSkippedExported := 0
	grouped := make(map[string][]codegraph.Node)

	for _, node := range index.Nodes {
		path := normalizeModuleRelPath(node.Path)
		if path == "" || !isMeaningfulCodeGraphKind(node.Kind) {
			continue
		}
		if sourcecode.IsProcedureSource(path) {
			continue
		}
		reason := reasonForPath(path)
		if isTestOrMockExcludeReason(reason) {
			continue
		}
		if !(node.Exported || node.Kind == "route" || node.Kind == "component") {
			continue
		}
		totalExported++
		if isGeneratedExcludeReason(reason) {
			generatedSkippedExported++
			if !isTrivialAccessorSymbol(node.Name) {
				dir := filepath.ToSlash(filepath.Dir(path))
				if dir == "" || dir == "." {
					dir = "."
				}
				grouped[dir] = append(grouped[dir], node)
			}
		}
	}

	if totalExported == 0 || generatedSkippedExported*100 <= totalExported*pureBindingGeneratedPercentThreshold {
		return ""
	}
	if len(grouped) == 0 {
		return ""
	}

	dirs := make([]string, 0, len(grouped))
	for dir := range grouped {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)

	pct := generatedSkippedExported * 100 / totalExported
	var out strings.Builder
	fmt.Fprintf(&out, "Pure-binding repository detected: %d/%d (%d%%) exported symbols belong to generated-header files and were skipped from normal module synthesis. Grouped read-only API surface below (never recommend editing generated files):\n",
		generatedSkippedExported, totalExported, pct)

	for _, dir := range dirs {
		if out.Len() >= generatedBindingsMaxBytes-128 {
			out.WriteString("- ... (additional generated binding groups omitted to stay within context budget)\n")
			break
		}
		nodes := grouped[dir]
		sort.Slice(nodes, func(i, j int) bool {
			ti, tj := isTypeCodeGraphKind(nodes[i].Kind), isTypeCodeGraphKind(nodes[j].Kind)
			if ti != tj {
				return ti
			}
			if nodes[i].Path != nodes[j].Path {
				return nodes[i].Path < nodes[j].Path
			}
			if nodes[i].Line != nodes[j].Line {
				return nodes[i].Line < nodes[j].Line
			}
			return nodes[i].Name < nodes[j].Name
		})

		fmt.Fprintf(&out, "\n### `%s` (%d exported symbols)\n", dir, len(nodes))
		shown := 0
		seenSig := make(map[string]bool)
		const maxSymbolsPerGroup = 24
		for _, n := range nodes {
			if out.Len() >= generatedBindingsMaxBytes-128 || shown >= maxSymbolsPerGroup {
				if len(nodes) > shown {
					fmt.Fprintf(&out, "- ... (+%d more exported symbols in `%s`)\n", len(nodes)-shown, dir)
				}
				break
			}
			sig := strings.TrimSpace(n.Signature)
			if sig == "" {
				sig = strings.TrimSpace(n.Name)
			}
			key := n.Kind + "|" + n.Name + "|" + sig
			if seenSig[key] {
				continue
			}
			seenSig[key] = true
			lineTag := ""
			if n.Line > 0 {
				lineTag = fmt.Sprintf(":L%d", n.Line)
			}
			fmt.Fprintf(&out, "- `%s%s` [%s] `%s`: `%s`\n", filepath.Base(n.Path), lineTag, canonicalPromptSymbolKind(n.Kind), n.Name, truncateSummaryLine(sig, 140))
			shown++
		}
	}

	result := strings.TrimSpace(out.String())
	if len(result) > generatedBindingsMaxBytes {
		result = truncateUTF8ByBytes(result, generatedBindingsMaxBytes)
	}
	return result
}
