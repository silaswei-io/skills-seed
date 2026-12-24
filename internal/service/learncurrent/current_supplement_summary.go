package learncurrent

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
)

const (
	// oversizedSummaryMaxBytes 限制超大单文件降级摘要的最大文本长度，确保总请求远低于安全上限。
	oversizedSummaryMaxBytes = 32 * 1024
	// oversizedReadPrefixLimit 控制超大文件（>8 MiB）流式提取头部与符号注释时的最大内存读取量。
	oversizedReadPrefixLimit = 2 * 1024 * 1024
	// oversizedMaxDocCommentLines 限制单个符号最多向上提取的文档注释行数。
	oversizedMaxDocCommentLines = 8
)

// supplementOversizedSummary 为超过单次分析上限的超大单文件生成确定性结构摘要：
// 自动提取导出符号签名 + 文档注释 + 调用摘要参与分析，避免永久 block 卡死。
func supplementOversizedSummary(root string, index *codegraph.Index, gap semanticGap, patterns []domain.Pattern) (*agent.LearningSupplement, error) {
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	if !filepath.IsLocal(gap.Path) {
		return nil, fmt.Errorf("unsafe evidence path: %s", gap.Path)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(canonicalRoot, filepath.FromSlash(gap.Path)))
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(canonicalRoot, resolved)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("evidence leaves project: %s", gap.Path)
	}

	fileHash, fileSize, totalLines, prefixContent, err := readOversizedFileMetadata(resolved)
	if err != nil {
		return nil, err
	}

	summaryText, verifiedSyms, callSummary := buildOversizedFileSummary(gap.Path, prefixContent, fileSize, totalLines, index)
	if totalLines < 1 {
		totalLines = 1
	}

	sources := map[string]string{gap.Path: summaryText}
	hashes := map[string]string{gap.Path: fileHash}
	ranges := map[string][]agent.SourceRange{gap.Path: {{Start: 1, End: totalLines}}}
	verifiedSymbols := map[string][]agent.SupplementSymbol{}
	if len(verifiedSyms) > 0 {
		verifiedSymbols[gap.Path] = verifiedSyms
	}

	payload, err := json.Marshal(struct {
		Questions []semanticGap     `json:"questions"`
		Sources   map[string]string `json:"sources"`
		Calls     []string          `json:"calls"`
		Boundary  string            `json:"boundary"`
	}{
		Questions: []semanticGap{gap},
		Sources:   sources,
		Calls:     callSummary,
		Boundary:  "Oversized source file automatically degraded to exported symbol signatures, doc comments, and call summary to stay within safe analysis limits. Missing internal implementation bodies and dynamic targets remain unknown.",
	})
	if err != nil {
		return nil, err
	}

	id := fmt.Sprintf("semantic-%x", sha256.Sum256([]byte("summary\x00"+gap.Path)))[:25]
	return &agent.LearningSupplement{
		Evidence:     string(payload),
		SourceHashes: hashes,
		SourceRanges: ranges,
		Symbols:      verifiedSymbols,
		Focus: domain.EvidenceFocus{
			ID:            id,
			Name:          gap.Path,
			EntryPaths:    []string{gap.Path},
			Purpose:       domain.EvidenceFocusPurposeCoverage,
			ScopeReason:   "Analyze oversized file using exported symbol signatures, doc comments, and call summary.",
			AnalysisDepth: domain.EvidenceFocusDepthCareful,
		},
	}, nil
}

// readOversizedFileMetadata 流式计算文件 SHA-256、总字节数与总行数，同时只保留受限前缀用于提取注释与签名。
func readOversizedFileMetadata(resolved string) (hash string, size int64, totalLines int, prefix []byte, err error) {
	file, err := os.Open(resolved)
	if err != nil {
		return "", 0, 0, nil, err
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return "", 0, 0, nil, err
	}
	size = info.Size()

	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	lines := 1
	prefixCap := int(min(size, int64(oversizedReadPrefixLimit)))
	if prefixCap < 0 {
		prefixCap = 0
	}
	prefix = make([]byte, 0, prefixCap)
	for {
		n, readErr := file.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			_, _ = hasher.Write(chunk)
			for _, b := range chunk {
				if b == '\n' {
					lines++
				}
			}
			if len(prefix) < oversizedReadPrefixLimit {
				remain := oversizedReadPrefixLimit - len(prefix)
				if n <= remain {
					prefix = append(prefix, chunk...)
				} else {
					prefix = append(prefix, chunk[:remain]...)
				}
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", 0, 0, nil, readErr
		}
	}
	return fmt.Sprintf("%x", hasher.Sum(nil)), size, lines, prefix, nil
}

func buildOversizedFileSummary(path string, content []byte, fileSize int64, totalLines int, index *codegraph.Index) (string, []agent.SupplementSymbol, []string) {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	var out strings.Builder
	fmt.Fprintf(&out, "// [oversized-file-summary] %s (%d bytes, %d lines)\n", path, fileSize, totalLines)
	out.WriteString("// Auto-extracted exported symbol signatures, doc comments, and call summary.\n\n")

	// 1. 提取文件头部注释与包/模块声明（受限）。
	headerCount := 0
	for i := 0; i < len(lines) && i < 30 && headerCount < 16; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" {
			if headerCount > 0 {
				break
			}
			continue
		}
		if isSummaryCommentOrHeaderLine(trimmed) {
			out.WriteString(truncateSummaryLine(lines[i], 240))
			out.WriteByte('\n')
			headerCount++
			continue
		}
		break
	}
	if headerCount > 0 {
		out.WriteByte('\n')
	}

	// 2. 收集本文件符号（优先导出符号与路由，其次其他可调用符号）及调用摘要。
	var fileNodes []codegraph.Node
	nodeByID := make(map[string]codegraph.Node)
	if index != nil {
		for _, node := range index.Nodes {
			nodeByID[node.ID] = node
			if node.Path == path {
				fileNodes = append(fileNodes, node)
			}
		}
	}
	sort.Slice(fileNodes, func(i, j int) bool {
		leftPriority := oversizedNodePriority(fileNodes[i])
		rightPriority := oversizedNodePriority(fileNodes[j])
		if leftPriority != rightPriority {
			return leftPriority > rightPriority
		}
		if fileNodes[i].Line != fileNodes[j].Line {
			return fileNodes[i].Line < fileNodes[j].Line
		}
		return fileNodes[i].Name < fileNodes[j].Name
	})

	var verifiedSymbols []agent.SupplementSymbol
	if len(fileNodes) > 0 {
		out.WriteString("## Exported & Key Symbol Signatures\n")
		for _, node := range fileNodes {
			if out.Len() >= oversizedSummaryMaxBytes-4096 {
				out.WriteString("// ... remaining symbols omitted due to summary budget\n")
				break
			}
			commentBlock := extractPrecedingComments(lines, node.Line)
			sig := strings.TrimSpace(node.Signature)
			if sig == "" && node.Line >= 1 && node.Line <= len(lines) {
				sig = strings.TrimSpace(lines[node.Line-1])
			}
			if sig == "" {
				sig = node.Name
			}
			sig = truncateSummaryLine(sig, 300)
			if commentBlock != "" {
				out.WriteString(commentBlock)
			}
			visibility := "internal"
			if node.Exported {
				visibility = "exported"
			} else if node.Kind == "route" {
				visibility = "route"
			}
			if node.Line > 0 && node.EndLine >= node.Line {
				fmt.Fprintf(&out, "- [L%d-L%d] (%s %s) %s\n", node.Line, node.EndLine, visibility, node.Kind, sig)
			} else if node.Line > 0 {
				fmt.Fprintf(&out, "- [L%d] (%s %s) %s\n", node.Line, visibility, node.Kind, sig)
			} else {
				fmt.Fprintf(&out, "- (%s %s) %s\n", visibility, node.Kind, sig)
			}
			if !node.DeclarationOnly && node.Line >= 1 && (node.Kind == "function" || node.Kind == "method" || node.Kind == "route") {
				verifiedSymbols = append(verifiedSymbols, agent.SupplementSymbol{
					Name:      node.Name,
					Line:      node.Line,
					Signature: sig,
				})
			}
		}
		out.WriteByte('\n')
	} else {
		// CodeGraph 未解析出节点时，降级为纯文本扫描头部声明与注释行。
		out.WriteString("## Structural Outline (Fallback)\n")
		extracted := 0
		for idx, line := range lines {
			if out.Len() >= oversizedSummaryMaxBytes-4096 || extracted >= 120 {
				break
			}
			trimmed := strings.TrimSpace(line)
			if isLikelyTopLevelDeclaration(trimmed) || isSummaryCommentLine(trimmed) {
				fmt.Fprintf(&out, "L%d: %s\n", idx+1, truncateSummaryLine(trimmed, 240))
				extracted++
			}
		}
		if extracted == 0 {
			for idx := 0; idx < len(lines) && idx < 40 && out.Len() < oversizedSummaryMaxBytes-4096; idx++ {
				fmt.Fprintf(&out, "L%d: %s\n", idx+1, truncateSummaryLine(lines[idx], 240))
			}
		}
		out.WriteByte('\n')
	}

	// 3. 构建调用与依赖摘要。
	callSet := make(map[string]struct{})
	if index != nil {
		for _, call := range index.Calls {
			src, srcOK := nodeByID[call.Source]
			dst, dstOK := nodeByID[call.Target]
			if !srcOK || !dstOK {
				continue
			}
			if src.Path == path || dst.Path == path {
				callSet[src.Path+"::"+src.Name+" -> "+dst.Path+"::"+dst.Name] = struct{}{}
			}
		}
	}
	calls := make([]string, 0, len(callSet))
	for entry := range callSet {
		calls = append(calls, entry)
	}
	sort.Strings(calls)
	if len(calls) > 80 {
		calls = calls[:80]
	}

	depSet := make(map[string]struct{})
	if index != nil {
		for _, dep := range index.Dependencies {
			if dep.Source == path {
				depSet["imports -> "+dep.Target] = struct{}{}
			} else if dep.Target == path {
				depSet["imported-by <- "+dep.Source] = struct{}{}
			}
		}
	}
	deps := make([]string, 0, len(depSet))
	for dep := range depSet {
		deps = append(deps, dep)
	}
	sort.Strings(deps)
	if len(deps) > 40 {
		deps = deps[:40]
	}

	if len(calls) > 0 || len(deps) > 0 {
		out.WriteString("## Call & Dependency Summary\n")
		for _, entry := range calls {
			if out.Len() >= oversizedSummaryMaxBytes-256 {
				break
			}
			out.WriteString("- call: ")
			out.WriteString(entry)
			out.WriteByte('\n')
		}
		for _, dep := range deps {
			if out.Len() >= oversizedSummaryMaxBytes-256 {
				break
			}
			out.WriteString("- dep: ")
			out.WriteString(dep)
			out.WriteByte('\n')
		}
	}

	text := out.String()
	if len(text) > oversizedSummaryMaxBytes {
		text = truncateUTF8ByBytes(text, oversizedSummaryMaxBytes)
	}
	return text, verifiedSymbols, calls
}

func oversizedNodePriority(node codegraph.Node) int {
	switch {
	case node.Kind == "route":
		return 4
	case node.Exported && (node.Kind == "function" || node.Kind == "method"):
		return 3
	case node.Exported:
		return 2
	case node.Kind == "function" || node.Kind == "method":
		return 1
	default:
		return 0
	}
}

func extractPrecedingComments(lines []string, symbolLine int) string {
	if symbolLine <= 1 || symbolLine > len(lines) {
		return ""
	}
	collected := make([]string, 0, oversizedMaxDocCommentLines)
	for i := symbolLine - 2; i >= 0 && len(collected) < oversizedMaxDocCommentLines; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if isSummaryCommentLine(trimmed) {
			collected = append(collected, truncateSummaryLine(trimmed, 200))
			continue
		}
		break
	}
	if len(collected) == 0 {
		return ""
	}
	// 反转回源码原始顺序。
	var b strings.Builder
	for i := len(collected) - 1; i >= 0; i-- {
		b.WriteString("  ")
		b.WriteString(collected[i])
		b.WriteByte('\n')
	}
	return b.String()
}

func isSummaryCommentLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "//") ||
		strings.HasPrefix(trimmed, "/*") ||
		strings.HasPrefix(trimmed, "*") ||
		strings.HasPrefix(trimmed, "*/") ||
		strings.HasPrefix(trimmed, "#") ||
		strings.HasPrefix(trimmed, `"""`) ||
		strings.HasPrefix(trimmed, "'''")
}

func isSummaryCommentOrHeaderLine(trimmed string) bool {
	return isSummaryCommentLine(trimmed) ||
		strings.HasPrefix(trimmed, "package ") ||
		strings.HasPrefix(trimmed, "module ")
}

func isLikelyTopLevelDeclaration(trimmed string) bool {
	for _, prefix := range []string{
		"package ", "func ", "type ", "export ", "class ", "interface ", "enum ",
		"def ", "async def ", "public ", "protected ", "struct ", "trait ", "fn ", "pub ",
	} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

func truncateSummaryLine(line string, maxBytes int) string {
	line = strings.TrimRight(line, "\r\n")
	if len(line) <= maxBytes {
		return line
	}
	return truncateUTF8ByBytes(line, maxBytes) + "..."
}

// truncateUTF8ByBytes 按合法 UTF-8 rune 边界安全截断字符串，避免截断中文等多字节字符产生乱码。
func truncateUTF8ByBytes(text string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	if len(text) <= maxBytes {
		return text
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	for end > 0 && !utf8.ValidString(text[:end]) {
		_, size := utf8.DecodeLastRuneInString(text[:end])
		if size <= 0 {
			end--
		} else {
			end -= size
		}
	}
	return text[:end]
}
