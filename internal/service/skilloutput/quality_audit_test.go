package skilloutput

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestAuditGeneratedQualityComputesFilesBrokenLinksMicroRatioAndPrimarySourceRatio(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	write("SKILL.md", "---\nname: demo\ndescription: demo\n---\n\n# Demo\n\n- [Good](./references/modules/core.md#section-a)\n- [BrokenAnchor](./references/modules/core.md#missing-anchor)\n- [BrokenFile](./references/does-not-exist.md)\n")
	write("references/modules/core.md", "# Core\n\n## Section A\n\nLine 1: detailed architecture explanation for order submission flow.\nLine 2: validates payload schema and idempotency keys.\nLine 3: dispatches event to downstream settlement pipeline.\nLine 4: enforces retry budget and timeout boundary.\nLine 5: records structured audit log entries.\nLine 6: preserves transactional integrity across writes.\nLine 7: isolates external gateway adapter failures.\nLine 8: maps domain errors to public status codes.\nLine 9: verifies role permissions prior to state mutation.\nLine 10: maintains monotonic version checks.\nLine 11: cleans up transient locks on completion.\nLine 12: emits latency metrics for alerting.\n")
	write("references/modules/tiny.md", "# Tiny\n\nShort stub.\n")

	patterns := []domain.Pattern{
		{
			ID:       "p-src",
			Name:     "Source backed business flow",
			Category: domain.CategoryBusiness,
			Status:   domain.PatternStatusActive,
			Source:   domain.SourceLearnedCurrent,
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "internal/orders/service.go", Line: 12, Symbol: "CreateOrder", Kind: "function"},
			},
		},
		{
			ID:       "p-swagger",
			Name:     "Swagger backed business flow",
			Category: domain.CategoryBusiness,
			Status:   domain.PatternStatusActive,
			Source:   domain.SourceLearnedCurrent,
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "desc/orders.swagger.json", Line: 5, Symbol: "CreateOrder", Kind: "route"},
			},
		},
	}

	audit := AuditGeneratedQuality(dir, nil, patterns)
	require.Equal(t, 3, audit.SkillFiles)
	require.Equal(t, 2, audit.ReferenceFiles)
	require.Equal(t, 1, audit.MicroFiles)
	require.Equal(t, "50.0% (1/2)", audit.MicroFileRatioText())
	require.Equal(t, 1, audit.BrokenLinks)
	require.Equal(t, 1, audit.BrokenAnchors)
	require.Equal(t, 2, audit.Patterns)
	require.Equal(t, 2, audit.EvidencePatterns)
	require.Equal(t, 1, audit.SourcePrimaryPatterns)
	require.Equal(t, "50.0% (1/2)", audit.SourcePrimaryRatioText())
}
