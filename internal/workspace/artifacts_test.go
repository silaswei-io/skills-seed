package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/require"
)

func TestReconcileProfileValidatesConfiguredIdentityAndPaths(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "shared"), 0o755))

	base := &domain.WorkspaceProfile{
		Name:     "demo-ws",
		RootPath: root,
		Projects: []domain.WorkspaceProject{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
		},
	}
	stored := &domain.WorkspaceProfile{
		Name:     "demo-ws",
		RootPath: root,
		Summary:  "workspace summary",
		Projects: []domain.WorkspaceProject{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go", Responsibility: "api"},
		},
		Shared: []domain.WorkspacePath{
			{Path: "shared", Consumers: []string{"backend"}},
		},
	}

	reconciled, err := ReconcileProfile(base, stored)
	require.NoError(t, err)
	require.Equal(t, "workspace summary", reconciled.Summary)
	require.Equal(t, "api", reconciled.Projects[0].Responsibility)
	require.Len(t, reconciled.Shared, 1)

	mismatch := *stored
	mismatch.Name = "other-ws"
	_, err = ReconcileProfile(base, &mismatch)
	require.Error(t, err)
}

func TestSpecFromProfileAndReconcileSpec(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "api"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "web"), 0o755))

	profile := &domain.WorkspaceProfile{
		Name:     "demo-ws",
		RootPath: root,
		Projects: []domain.WorkspaceProject{
			{ID: "api", Path: "api", Type: "backend", Language: "go"},
			{ID: "web", Path: "web", Type: "frontend", Language: "typescript"},
		},
	}

	baseSpec := SpecFromProfile(profile, "zh-CN")
	require.Len(t, baseSpec.Routing, 2)
	require.Len(t, baseSpec.Rules, 1)
	require.Equal(t, domain.WorkspaceRuleAuthoritySystem, baseSpec.Rules[0].Authority)

	reconciled, err := ReconcileSpec(baseSpec, baseSpec, profile, ValidationOptions{RootPath: root})
	require.NoError(t, err)
	require.Len(t, reconciled.Routing, 2)

	invalid := &domain.WorkspaceSpec{
		Rules: []domain.WorkspaceRule{{
			Title:       "Bad Rule",
			Description: "Desc",
			AppliesTo:   []domain.WorkspaceReference{{Kind: domain.WorkspaceReferenceProject, Value: "unknown"}},
			Source:      workspaceRuleSourceSystem,
		}},
	}
	_, err = ReconcileSpec(baseSpec, invalid, profile, ValidationOptions{RootPath: root})
	require.Error(t, err)
}
