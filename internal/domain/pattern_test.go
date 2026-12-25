package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPatternAllowsHardConstraintOnlyForMaintainedSources(t *testing.T) {
	for _, source := range []Source{SourceUserDefined, SourceDefault} {
		pattern := Pattern{Source: source}
		assert.True(t, pattern.AllowsHardConstraint(), source)
	}
	for _, source := range []Source{SourceLearned, SourceLearnedCurrent, SourceInit} {
		pattern := Pattern{Source: source}
		assert.False(t, pattern.AllowsHardConstraint(), source)
	}
}

func TestActivePatternsExcludesRetiredPatterns(t *testing.T) {
	active := Pattern{ID: "active", Category: CategoryError, Status: PatternStatusActive}
	stale := Pattern{ID: "stale", Status: PatternStatusStale}
	superseded := Pattern{ID: "superseded", Status: PatternStatusSuperseded}

	patterns := ActivePatterns([]Pattern{active, stale, superseded})

	require.Equal(t, []Pattern{active}, patterns)
}

func TestPatternEvidenceFileCountCountsFilesInsteadOfSymbols(t *testing.T) {
	count := PatternEvidenceFileCount([]PatternEvidenceLocation{
		{Path: "internal/health.go", Line: 10, Symbol: "Check"},
		{Path: "internal/health.go", Line: 20, Symbol: "collect"},
		{Path: "internal/health.go", Line: 30, Symbol: "worker"},
	})

	require.Equal(t, 1, count)
}

func TestPatternEvidenceFileCountUsesDistinctFileCoverage(t *testing.T) {
	count := PatternEvidenceFileCount([]PatternEvidenceLocation{
		{Path: "internal/a.go", Symbol: "A"},
		{Path: "internal/b.go", Symbol: "B"},
		{Path: "internal/c.go", Symbol: "C"},
	})

	require.Equal(t, 3, count)
}

func TestIsSemanticKnowledgePermitsDeclarativeTemplatesAndHighConfidenceContracts(t *testing.T) {
	for _, path := range []string{
		"codegen/handler.tpl",
		"codegen/router.tmpl",
		"contracts/orders.proto",
		"contracts/orders.api",
		"contracts/schema.graphql",
		"migrations/001_init.sql",
		"config/defaults.yaml",
	} {
		p := Pattern{
			Category:          CategoryStructure,
			Rule:              "Follow declarative contract structure.",
			Confidence:        0.75,
			EvidenceLocations: []PatternEvidenceLocation{{Path: path, Line: 3}},
		}
		require.True(t, p.IsSemanticKnowledge(), "declarative/template/IDL evidence %s should pass", path)
	}

	for _, cat := range []Category{
		CategoryAPI,
		CategoryDatabase,
		CategoryStructure,
		CategoryConfig,
		CategoryMiddleware,
		CategoryConcurrency,
	} {
		highConf := Pattern{
			Category:          cat,
			Rule:              "Preserve explicit cross-module contract.",
			Confidence:        0.85,
			EvidenceLocations: []PatternEvidenceLocation{{Path: "internal/orders/service.go", Line: 10}},
		}
		require.True(t, highConf.IsSemanticKnowledge(), "high-confidence contract category %s should pass", cat)

		lowConf := highConf
		lowConf.Confidence = 0.65
		require.False(t, lowConf.IsSemanticKnowledge(), "low-confidence non-business category %s without BusinessMethod should be filtered", cat)
	}

	genericErr := Pattern{
		Category:          CategoryError,
		Rule:              "Wrap errors consistently.",
		Confidence:        0.9,
		EvidenceLocations: []PatternEvidenceLocation{{Path: "internal/billing/charge.go", Line: 5}},
	}
	require.False(t, genericErr.IsSemanticKnowledge(), "generic error pattern without BusinessMethod or operational risk must stay filtered")

	opRiskErr := genericErr
	opRiskErr.KnowledgeFlags = []string{KnowledgeFlagOperationalRisk}
	require.True(t, opRiskErr.IsSemanticKnowledge(), "high-confidence operational_risk pattern should pass")
}
