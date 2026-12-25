package rule

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestWriteProjectsOriginalRuleTextWithoutRewriting(t *testing.T) {
	output := t.TempDir()
	content := "# 底座代码保护\n\n未经明确授权不得修改 `internal/platform/**`。"

	require.NoError(t, Write([]domain.Rule{{ID: "foundation", Name: "底座代码保护", Content: content}}, output))

	data, err := os.ReadFile(filepath.Join(output, "rules", "foundation.md"))
	require.NoError(t, err)
	require.Equal(t, content+"\n", string(data))
}

func TestApplicableToProjectRequiresExplicitTarget(t *testing.T) {
	rules := []domain.Rule{
		{ID: "shared", AffectedProjects: []string{"backend", "frontend"}},
		{ID: "backend-path", Paths: []string{"services/backend/**"}},
		{ID: "root-only", Paths: []string{"shared/contracts/**"}},
	}

	got := ApplicableToProject(rules, "backend", "services/backend")

	require.Len(t, got, 2)
	require.Equal(t, "shared", got[0].ID)
	require.Equal(t, "backend-path", got[1].ID)
}

func TestWorkspaceBacklinkReferencesResolvesRelativePathAndScopesChildPaths(t *testing.T) {
	wsRoot := t.TempDir()
	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "platform-workspace-dev")
	childSkillOut := filepath.Join(wsRoot, "services", "order", ".agents", "skills", "order-dev")

	refs, err := WorkspaceBacklinkReferences([]domain.Rule{
		{
			ID:               "repo-boundary",
			Name:             "Repository Boundary",
			Summary:          "Do not edit generated storage wrappers",
			AffectedProjects: []string{"order", "inventory"},
			Paths:            []string{"services/order/internal/repo/**", "services/inventory/internal/repo/**"},
			RouteTerms:       []string{"storage"},
		},
		{
			ID:               "whole-child",
			Name:             "Whole Child Policy",
			AffectedProjects: []string{"order"},
			Paths:            []string{"services/order/**"},
		},
	}, childSkillOut, wsSkillOut, "services/order")
	require.NoError(t, err)
	require.Len(t, refs, 2)

	require.Equal(t, "../../../../../.agents/skills/platform-workspace-dev/rules/repo-boundary.md", refs[0].Path)
	require.Equal(t, []string{"internal/repo/**"}, refs[0].Paths)

	require.Equal(t, "../../../../../.agents/skills/platform-workspace-dev/rules/whole-child.md", refs[1].Path)
	require.Empty(t, refs[1].Paths)
}
