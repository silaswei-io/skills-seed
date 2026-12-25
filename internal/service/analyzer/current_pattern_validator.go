package analyzer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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
	ruleGuard   *rulePathGuard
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
		ruleGuard:   loadRulePathGuard(ctx, projectRoot),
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
	if v.ruleGuard != nil {
		sanitized, ok := v.ruleGuard.sanitizePattern(pattern)
		if !ok {
			return domain.Pattern{}, false
		}
		pattern = sanitized
	}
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

	if !sourcecode.HasStructuredSymbols(source.symbols) {
		matchedLine, ok := sourcecode.MatchZeroSymbolLineWindow(source.lines, location.Line, location.Symbol)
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
	if !ok || sourcecode.IsGoProcessEntrypointSymbol(path, symbol) {
		return domain.PatternEvidenceLocation{}, false
	}
	location.Symbol = symbol.Name
	location.Kind = symbol.Kind
	location.Line = symbol.Line
	return location, true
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
