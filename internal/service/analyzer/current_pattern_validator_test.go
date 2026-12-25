package analyzer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/stretchr/testify/require"
)

func TestCurrentPatternValidatorUsesVerifiedSourceEvidence(t *testing.T) {
	root := t.TempDir()
	source := "package service\n\nfunc LoadUser() error {\n\treturn nil\n}\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte(source), 0o644))

	pattern := domain.NewPattern("load-user", "Load User", domain.CategoryBusiness)
	pattern.Rule = "When loading a user, preserve the repository error boundary."
	pattern.GoodExample = "func LoadUser() error {\n\treturn nil\n}"
	pattern.Confidence = 0.99
	pattern.Frequency = 99
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "service.go", Line: 99, Symbol: "LoadUser", Kind: "function"},
	}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern})

	require.Len(t, patterns, 1)
	require.Equal(t, domain.SourceLearnedCurrent, patterns[0].Source)
	require.Empty(t, patterns[0].ScopePath)
	require.Equal(t, 3, patterns[0].EvidenceLocations[0].Line)
	require.Equal(t, "function", patterns[0].EvidenceLocations[0].Kind)
	require.Equal(t, 1, patterns[0].Frequency)
	require.Equal(t, 0.99, patterns[0].Confidence)
	require.Equal(t, pattern.GoodExample, patterns[0].GoodExample)
}

func TestCurrentPatternValidatorAcceptsTypeFamilyEvidence(t *testing.T) {
	root := t.TempDir()
	source := "class Base:\n    pass\n\nclass User(Base):\n    pass\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.py"), []byte(source), 0o644))

	pattern := domain.NewPattern("user-identity", "User Identity", domain.CategoryStructure)
	pattern.Rule = "When extending users, preserve the string identity field."
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "service.py", Symbol: "User", Kind: "type"},
	}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern})

	require.Len(t, patterns, 1)
	require.Equal(t, "class", patterns[0].EvidenceLocations[0].Kind)
	require.Equal(t, 4, patterns[0].EvidenceLocations[0].Line)
}

func TestCurrentPatternValidatorRejectsUnverifiedEvidence(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte("package service\n"), 0o644))

	missingRule := domain.NewPattern("missing-rule", "Missing Rule", domain.CategoryBusiness)
	missingRule.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go", Kind: "file"}}

	missingFile := domain.NewPattern("missing-file", "Missing File", domain.CategoryBusiness)
	missingFile.Rule = "Preserve the missing behavior."
	missingFile.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "missing.go", Kind: "file"}}

	missingSymbol := domain.NewPattern("missing-symbol", "Missing Symbol", domain.CategoryBusiness)
	missingSymbol.Rule = "Preserve the missing symbol behavior."
	missingSymbol.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go", Symbol: "Unknown", Kind: "function"}}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*missingRule, *missingFile, *missingSymbol})

	require.Empty(t, patterns)
}

func TestCurrentPatternValidatorDropsNonContiguousGoodExample(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte("package service\nfunc LoadUser() {}\n"), 0o644))

	pattern := domain.NewPattern("load-user", "Load User", domain.CategoryBusiness)
	pattern.Rule = "When loading a user, use LoadUser."
	pattern.GoodExample = "func LoadUser() {\n\t// ...\n}"
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go", Symbol: "LoadUser", Kind: "function"}}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern})

	require.Len(t, patterns, 1)
	require.Empty(t, patterns[0].GoodExample)
}

func TestCurrentPatternValidatorCleansEvidencePathWithLineSuffix(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte("package service\nfunc LoadUser() {}\n"), 0o644))

	pattern := domain.NewPattern("load-user", "Load User", domain.CategoryBusiness)
	pattern.Rule = "When loading a user, use LoadUser."
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go:2", Symbol: "LoadUser", Kind: "function"}}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern})

	require.Len(t, patterns, 1)
	require.Equal(t, "service.go", patterns[0].EvidenceLocations[0].Path)
	require.Empty(t, patterns[0].ScopePath)
}

func TestCurrentPatternValidatorPreservesExplicitScopePath(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "components", "identity"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "identity", "service.go"), []byte("package identity\nfunc LoadUser() {}\n"), 0o644))

	pattern := domain.NewPattern("load-user", "Load User", domain.CategoryBusiness)
	pattern.Rule = "When loading a user, use LoadUser."
	pattern.ScopePath = "components/identity"
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "components/identity/service.go", Symbol: "LoadUser", Kind: "function"}}

	patterns := validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern})

	require.Len(t, patterns, 1)
	require.Equal(t, "components/identity", patterns[0].ScopePath)
}

func TestCurrentPatternValidatorHasNoQuantityLimit(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte("package service\n"), 0o644))

	candidates := make([]domain.Pattern, 20)
	for i := range candidates {
		pattern := domain.NewPattern(fmt.Sprintf("pattern-%02d", i), "Project Rule", domain.CategoryBusiness)
		pattern.Rule = "When changing this behavior, preserve the evidenced project constraint."
		pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "service.go", Kind: "file"}}
		candidates[i] = *pattern
	}

	require.Len(t, validateCurrentPatternsForTest(t, root, candidates), len(candidates))
}

func TestCurrentPatternValidatorRejectsSymlinkEvidenceOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.go")
	require.NoError(t, os.WriteFile(outside, []byte("package outside\nfunc Secret() {}\n"), 0o644))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "linked.go")))
	pattern := domain.NewPattern("secret", "Secret", domain.CategoryBusiness)
	pattern.Rule = "Use Secret."
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "linked.go", Symbol: "Secret", Kind: "function"}}

	require.Empty(t, validateCurrentPatternsForTest(t, root, []domain.Pattern{*pattern}))
}

func TestCurrentPatternValidatorDegradesZeroSymbolFilesToLineWindowTokenMatch(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "codegen"), 0o755))
	tplSrc := strings.Join([]string{
		"// header",
		"// line 2",
		"// line 3",
		"// line 4",
		`{{- define "RenderHandler" -}}`,
		"func (h *{{.HandlerName}}) Serve() {}",
		"{{- end -}}",
		"// footer",
	}, "\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "codegen", "handler.tpl"), []byte(tplSrc), 0o644))

	sqlSrc := strings.Join([]string{
		"-- schema migration",
		"BEGIN;",
		"CREATE TABLE ledger_entries (",
		"  id BIGINT PRIMARY KEY,",
		"  tenant_id VARCHAR(64) NOT NULL",
		");",
		"COMMIT;",
	}, "\n")
	require.NoError(t, os.WriteFile(filepath.Join(root, "codegen", "schema.sql"), []byte(sqlSrc), 0o644))

	// 1. 0 符号模板文件在 line±3 内词元命中，保留真实对齐行号与符号锚点。
	tplPattern := domain.NewPattern("tpl-handler", "Handler Template", domain.CategoryStructure)
	tplPattern.Rule = "Preserve RenderHandler template entry."
	tplPattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/handler.tpl", Line: 7, Symbol: "RenderHandler", Kind: "template"},
	}

	// 2. 0 符号 SQL 文件多词声明在 line±3 内词元命中，保留行号证据。
	sqlPattern := domain.NewPattern("sql-ledger", "Ledger Table", domain.CategoryDatabase)
	sqlPattern.Rule = "Keep tenant_id non-null in ledger_entries."
	sqlPattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/schema.sql", Line: 4, Symbol: "CREATE TABLE ledger_entries", Kind: "table"},
	}

	// 3. 超出 line±3 距离（第 1 行声明但第 5 行才出现）或幻觉符号必须被拒绝。
	tooFar := domain.NewPattern("tpl-far", "Far Template", domain.CategoryStructure)
	tooFar.Rule = "Should be rejected when outside ±3 window."
	tooFar.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/handler.tpl", Line: 1, Symbol: "RenderHandler", Kind: "template"},
	}
	hallucinated := domain.NewPattern("sql-fake", "Fake Table", domain.CategoryDatabase)
	hallucinated.Rule = "Should be rejected when token does not exist."
	hallucinated.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/schema.sql", Line: 3, Symbol: "ghost_table", Kind: "table"},
	}
	// 4. 作用域限定符（Scope.Leaf）若前缀不在窗口内且叶子词元是过短高频词（如 id），必须拒绝防止误匹配。
	shortLeafHallucinated := domain.NewPattern("sql-short-leaf", "Hallucinated Short Leaf", domain.CategoryDatabase)
	shortLeafHallucinated.Rule = "Should reject hallucinated qualifier with short leaf token."
	shortLeafHallucinated.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/schema.sql", Line: 4, Symbol: "GhostTable.id", Kind: "column"},
	}
	// 5. 作用域限定符的前缀与叶子均在 line±3 窗口内时应通过校验。
	scopedValid := domain.NewPattern("sql-scoped-valid", "Scoped Ledger Column", domain.CategoryDatabase)
	scopedValid.Rule = "Keep tenant_id non-null on ledger_entries."
	scopedValid.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "codegen/schema.sql", Line: 5, Symbol: "ledger_entries.tenant_id", Kind: "column"},
	}

	validated := validateCurrentPatternsForTest(t, root, []domain.Pattern{*tplPattern, *sqlPattern, *tooFar, *hallucinated, *shortLeafHallucinated, *scopedValid})
	require.Len(t, validated, 3)

	byID := map[string]domain.Pattern{}
	for _, p := range validated {
		byID[p.ID] = p
	}
	require.Contains(t, byID, "tpl-handler")
	require.Equal(t, 5, byID["tpl-handler"].EvidenceLocations[0].Line)
	require.Equal(t, "RenderHandler", byID["tpl-handler"].EvidenceLocations[0].Symbol)
	require.Equal(t, "template", byID["tpl-handler"].EvidenceLocations[0].Kind)

	require.Contains(t, byID, "sql-ledger")
	require.Equal(t, 3, byID["sql-ledger"].EvidenceLocations[0].Line)
	require.Equal(t, "CREATE TABLE ledger_entries", byID["sql-ledger"].EvidenceLocations[0].Symbol)

	require.Contains(t, byID, "sql-scoped-valid")
	require.Equal(t, 5, byID["sql-scoped-valid"].EvidenceLocations[0].Line)
	require.NotContains(t, byID, "sql-short-leaf")
}

func validateCurrentPatternsForTest(t *testing.T, root string, patterns []domain.Pattern) []domain.Pattern {
	t.Helper()
	resolver := sourcecode.NewResolver("embedded")
	validator, err := newCurrentPatternValidator(context.Background(), root, patterns, resolver)
	require.NoError(t, err)
	return validator.validatePatterns(patterns)
}
