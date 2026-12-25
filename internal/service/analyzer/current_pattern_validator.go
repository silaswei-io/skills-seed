package analyzer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/repositoryscope"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/silaswei-io/skills-seed/internal/utils/pathx"
)

type currentPatternSource struct {
	content   string
	lines     []string
	lineCount int
	symbols   []sourcecode.Symbol
}

type currentPatternValidator struct {
	projectRoot string
	catalog     sourcecode.Catalog
	files       map[string]currentPatternSource
}

func newCurrentPatternValidator(ctx context.Context, projectRoot string, patterns []domain.Pattern, resolver sourcecode.Resolver) (*currentPatternValidator, error) {
	if resolver == nil {
		return nil, fmt.Errorf("symbol resolver is required")
	}
	refs := make([]sourcecode.Reference, 0)
	for _, pattern := range patterns {
		refs = append(refs, sourcecode.EvidenceReferences(pattern.EvidenceLocations)...)
	}
	catalog, err := resolver.Resolve(ctx, projectRoot, refs)
	if err != nil {
		return nil, fmt.Errorf("resolve pattern evidence: %w", err)
	}
	return &currentPatternValidator{
		projectRoot: projectRoot,
		catalog:     catalog,
		files:       make(map[string]currentPatternSource),
	}, nil
}

func (v *currentPatternValidator) validatePatterns(patterns []domain.Pattern) []domain.Pattern {
	validated := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		if candidate, ok := v.validate(pattern); ok {
			validated = append(validated, candidate)
		}
	}
	return validated
}

func (v *currentPatternValidator) validate(pattern domain.Pattern) (domain.Pattern, bool) {
	if strings.TrimSpace(pattern.ID) == "" || strings.TrimSpace(pattern.Name) == "" || strings.TrimSpace(pattern.Rule) == "" || !domain.ValidKnowledgeFlags(pattern.KnowledgeFlags) {
		return domain.Pattern{}, false
	}

	locations := make([]domain.PatternEvidenceLocation, 0, len(pattern.EvidenceLocations))
	seen := make(map[string]struct{}, len(pattern.EvidenceLocations))
	for _, location := range pattern.EvidenceLocations {
		verified, ok := v.validateLocation(location)
		if !ok {
			continue
		}
		key := evidenceKey(verified)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		locations = append(locations, verified)
	}
	if len(locations) == 0 {
		return domain.Pattern{}, false
	}

	pattern.EvidenceLocations = locations
	pattern.KnowledgeFlags = domain.CanonicalKnowledgeFlags(pattern.KnowledgeFlags)
	pattern.Source = domain.SourceLearnedCurrent
	pattern.Status = domain.PatternStatusActive
	pattern.Frequency = domain.PatternEvidenceFileCount(locations)
	if strings.TrimSpace(pattern.GoodExample) != "" && !v.exampleExists(pattern.GoodExample, locations) {
		pattern.GoodExample = ""
	}
	pattern.RefreshMetrics()
	return pattern, true
}

// hasLiveEvidence 报告模式是否仍有范围内可验证的源码证据。
func (v *currentPatternValidator) hasLiveEvidence(locations []domain.PatternEvidenceLocation, scope repositoryscope.Scope) bool {
	for _, location := range locations {
		if !scope.AllowsKnowledge(location.Path) {
			continue
		}
		if _, ok := v.validateLocation(location); ok {
			return true
		}
	}
	return false
}

func (v *currentPatternValidator) validateLocation(location domain.PatternEvidenceLocation) (domain.PatternEvidenceLocation, bool) {
	if sourcecode.IsProcedureSource(location.Path) || sourcecode.GeneratedFileExcludeReason(v.projectRoot, location.Path) != "" {
		return domain.PatternEvidenceLocation{}, false
	}
	path, source, ok := v.source(location.Path)
	if !ok {
		return domain.PatternEvidenceLocation{}, false
	}
	location.Path = path
	if strings.TrimSpace(location.Symbol) == "" {
		if location.Line < 0 || location.Line > source.lineCount {
			return domain.PatternEvidenceLocation{}, false
		}
		if location.Kind == "" {
			location.Kind = "file"
		}
		return location, true
	}

	if len(source.symbols) == 0 {
		matchedLine, ok := matchZeroSymbolLineWindow(source.lines, location.Line, location.Symbol)
		if !ok {
			return domain.PatternEvidenceLocation{}, false
		}
		location.Symbol = strings.TrimSpace(location.Symbol)
		location.Line = matchedLine
		if strings.TrimSpace(location.Kind) == "" {
			location.Kind = "file"
		}
		return location, true
	}

	symbol, ok := sourcecode.FindSymbol(source.symbols, location.Symbol, location.Kind, location.Line)
	if !ok {
		return domain.PatternEvidenceLocation{}, false
	}
	location.Symbol = symbol.Name
	location.Kind = symbol.Kind
	location.Line = symbol.Line
	return location, true
}

const zeroSymbolTokenWindowRadius = 3

// matchZeroSymbolLineWindow 对无 AST 符号文件（如模板、SQL、IDL、声明式配置）降级做 line±3 词元校验，
// 既保留真实行号与符号锚点，又拒绝无词元支撑的幻觉证据。
func matchZeroSymbolLineWindow(lines []string, line int, rawSymbol string) (int, bool) {
	if line < 1 || line > len(lines) {
		return 0, false
	}
	rawSymbol = strings.TrimSpace(rawSymbol)
	tokens := extractEvidenceIdentifierTokens(rawSymbol)
	if len(tokens) == 0 {
		return 0, false
	}

	startLine := max(1, line-zeroSymbolTokenWindowRadius)
	endLine := min(len(lines), line+zeroSymbolTokenWindowRadius)

	// 构建窗口内所有行的词元集合（保留精确大小写与小写两种索引）。
	lineTokens := make(map[int]map[string]bool, endLine-startLine+1)
	lineTokensLower := make(map[int]map[string]bool, endLine-startLine+1)
	windowTokensLower := make(map[string]bool)
	for ln := startLine; ln <= endLine; ln++ {
		exact := make(map[string]bool)
		lower := make(map[string]bool)
		for _, tok := range extractEvidenceIdentifierTokens(lines[ln-1]) {
			exact[tok] = true
			low := strings.ToLower(tok)
			lower[low] = true
			windowTokensLower[low] = true
		}
		lineTokens[ln] = exact
		lineTokensLower[ln] = lower
	}

	// 按与声明行号的距离由近到远遍历候选行（0, -1, +1, -2, +2, -3, +3）。
	orderedLines := make([]int, 0, endLine-startLine+1)
	orderedLines = append(orderedLines, line)
	for d := 1; d <= zeroSymbolTokenWindowRadius; d++ {
		if line-d >= startLine {
			orderedLines = append(orderedLines, line-d)
		}
		if line+d <= endLine {
			orderedLines = append(orderedLines, line+d)
		}
	}

	hasSpace := strings.ContainsAny(rawSymbol, " \t")
	if !hasSpace {
		// 作用域限定符（如 Service.Method / pkg::Type / .FieldName）：
		// 1. 优先全词元在单行精确命中；
		// 2. 其次全部词元在 line±3 窗口内共同出现且叶子词元在候选行命中；
		// 3. 若限定前缀声明在窗口外，仅当叶子词元具备足够区分度（>=4 字符且非高频泛词）时允许精确大小写叶子降级，
		//    避免 `GhostTable.id` / `Fake.name` 等高频短词误匹配。
		leaf := tokens[len(tokens)-1]
		leafLower := strings.ToLower(leaf)
		for _, ln := range orderedLines {
			allExact := true
			for _, tok := range tokens {
				if !lineTokens[ln][tok] {
					allExact = false
					break
				}
			}
			if allExact {
				return ln, true
			}
		}
		if len(tokens) == 1 {
			if len(leaf) >= 4 {
				for _, ln := range orderedLines {
					if lineTokensLower[ln][leafLower] {
						return ln, true
					}
				}
			}
			return 0, false
		}
		allInWindow := true
		for _, tok := range tokens {
			if !windowTokensLower[strings.ToLower(tok)] {
				allInWindow = false
				break
			}
		}
		if allInWindow {
			for _, ln := range orderedLines {
				if lineTokens[ln][leaf] || lineTokensLower[ln][leafLower] {
					return ln, true
				}
			}
		}
		if isDistinctiveLeafEvidenceToken(leaf) {
			for _, ln := range orderedLines {
				if lineTokens[ln][leaf] {
					return ln, true
				}
			}
		}
		return 0, false
	}

	// 多词声明（如 `CREATE TABLE orders`、`service OrderGateway`）：要求所有词元均出现在 line±3 窗口内。
	for _, tok := range tokens {
		if !windowTokensLower[strings.ToLower(tok)] {
			return 0, false
		}
	}
	bestLine := 0
	bestHits := -1
	leafLower := strings.ToLower(tokens[len(tokens)-1])
	for _, ln := range orderedLines {
		hits := 0
		for _, tok := range tokens {
			if lineTokensLower[ln][strings.ToLower(tok)] {
				hits++
			}
		}
		if lineTokensLower[ln][leafLower] {
			hits += 2
		}
		if hits > bestHits {
			bestHits = hits
			bestLine = ln
		}
	}
	if bestLine == 0 {
		return 0, false
	}
	return bestLine, true
}

// isDistinctiveLeafEvidenceToken 限制无限定前缀时的叶子降级校验仅接受具备区分度的词元，
// 避免 id/name/type/key 等短高频词导致幻觉作用域符号（如 GhostTable.id）误通过。
func isDistinctiveLeafEvidenceToken(token string) bool {
	if len(token) < 4 {
		return false
	}
	switch strings.ToLower(token) {
	case "type", "name", "data", "item", "list", "info", "code", "text", "body",
		"args", "opts", "conf", "init", "main", "func", "true", "false", "null",
		"none", "void", "else", "case", "from", "with", "into", "char", "bool",
		"self", "this", "value", "error", "field", "index", "count", "state", "status":
		return false
	default:
		return true
	}
}

func extractEvidenceIdentifierTokens(text string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			tokens = append(tokens, cur.String())
			cur.Reset()
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func (v *currentPatternValidator) source(path string) (string, currentPatternSource, bool) {
	path = pathx.CleanEvidenceLocationPath(path)
	if path == "" {
		return "", currentPatternSource{}, false
	}
	fullPath := filepath.Join(v.projectRoot, filepath.FromSlash(path))
	resolvedPath, err := projectpath.CanonicalWithinRoot(v.projectRoot, fullPath)
	if err != nil {
		return "", currentPatternSource{}, false
	}
	if source, ok := v.files[path]; ok {
		return path, source, true
	}

	content, err := os.ReadFile(resolvedPath)
	if err != nil {
		return "", currentPatternSource{}, false
	}
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	source := currentPatternSource{
		content:   normalized,
		lines:     lines,
		lineCount: len(lines),
		symbols:   v.catalog[path],
	}
	v.files[path] = source
	return path, source, true
}

func (v *currentPatternValidator) exampleExists(example string, locations []domain.PatternEvidenceLocation) bool {
	example = strings.TrimSpace(strings.ReplaceAll(example, "\r\n", "\n"))
	for _, location := range locations {
		_, source, ok := v.source(location.Path)
		if ok && strings.Contains(source.content, example) {
			return true
		}
	}
	return false
}

func evidenceKey(location domain.PatternEvidenceLocation) string {
	return location.Path + "|" + strconv.Itoa(location.Line) + "|" + location.Symbol + "|" + location.Kind
}
