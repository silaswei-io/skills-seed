package generator

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestGroupBusinessPatternsByModuleUsesStableReadableSlugs(t *testing.T) {
	first := domain.NewPattern("approval", "资源审批", domain.CategoryBusiness)
	first.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/service/approval/handler.go", Line: 10}}
	second := domain.NewPattern("renewal", "资源续期", domain.CategoryBusiness)
	second.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/service/approval/renew.go", Line: 20}}
	third := domain.NewPattern("audit", "审计日志", domain.CategoryBusiness)
	third.ScopePath = "pkg/audit"

	groups := groupBusinessPatternsByModule([]domain.Pattern{*first, *second, *third})

	require.Len(t, groups, 2)
	require.Equal(t, "internal-service-approval", groups[0].Slug)
	require.Equal(t, "../modules/internal-service-approval.md", groups[0].ReferencePath)
	require.Equal(t, "references/modules/internal-service-approval.md", groups[0].OutputPath)
	require.Len(t, groups[0].Items, 2)
	require.Equal(t, "pkg-audit", groups[1].Slug)
	require.Equal(t, "../modules/pkg-audit.md", groups[1].ReferencePath)
	require.Len(t, groups[1].Items, 1)
}

func TestStableModuleSlugDisambiguatesCollisionsWithoutHashes(t *testing.T) {
	used := make(map[string]int)
	require.Equal(t, "foo-bar", allocateStableSlug(stableModuleSlug("foo/bar"), used))
	require.Equal(t, "foo-bar-2", allocateStableSlug(stableModuleSlug("foo_bar"), used))
	require.Equal(t, "general", allocateStableSlug(stableModuleSlug(""), used))
}
