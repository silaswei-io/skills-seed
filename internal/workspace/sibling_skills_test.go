package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiscoverSiblingRootSkillsFindsHandAuthoredAndExcludesSelfAndGenerated(t *testing.T) {
	wsRoot := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(wsRoot, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	selfDir := filepath.Join(wsRoot, ".agents", "skills", "acme-workspace-dev")
	write(".agents/skills/acme-workspace-dev/SKILL.md", "---\nname: acme-workspace-dev\ndescription: auto workspace root\n---\n<!-- generated-by: skills-seed 0.21.0 -->\n# Workspace\n")
	write(".agents/skills/stale-generated-ws/SKILL.md", "---\nname: stale-generated-ws\ndescription: old generated skill\n---\n<!-- generated-by: skills-seed 0.20.0 -->\n# Old\n")
	write(".agents/skills/release-runbook/SKILL.md", "---\nname: release-runbook\ndescription: End-to-end staging and canary release checklist\n---\n# Release Runbook\n")
	write(".agents/skills/db-ops/SKILL.md", "# Database Operations Guide\n\nHandle backup and failover.\n")
	write(".agents/skills/.hidden-skill/SKILL.md", "---\nname: hidden\ndescription: ignored\n---\n")
	write(".agents/skills/no-skill-md/README.md", "# Not a skill\n")

	got := DiscoverSiblingRootSkills(wsRoot, selfDir)
	require.Len(t, got, 2)

	require.Equal(t, SiblingSkill{
		Name:        "db-ops",
		Path:        ".agents/skills/db-ops/SKILL.md",
		Description: "Database Operations Guide",
	}, got[0])
	require.Equal(t, SiblingSkill{
		Name:        "release-runbook",
		Path:        ".agents/skills/release-runbook/SKILL.md",
		Description: "End-to-end staging and canary release checklist",
	}, got[1])
}

func TestDiscoverSiblingRootSkillsSanitizesMarkdownLinksAndImagesInNameAndDescription(t *testing.T) {
	wsRoot := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(wsRoot, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	selfDir := filepath.Join(wsRoot, ".agents", "skills", "acme-workspace-dev")
	write(".agents/skills/ops-guide/SKILL.md", "---\nname: \"[Ops](./ops.md) ![Icon](./icon.png)\"\ndescription: \"See [runbook](./runbook.md), [![Badge](./badge.svg)](../ci/run.md), [external](../../docs/missing.md), and <img src=\\\"./logo.png\\\"/> `guide`\"\n---\n# Ops\n")

	got := DiscoverSiblingRootSkills(wsRoot, selfDir)
	require.Len(t, got, 1)
	require.Equal(t, "Ops Icon", got[0].Name)
	require.NotContains(t, got[0].Name, "./ops.md")
	require.NotContains(t, got[0].Name, "./icon.png")
	require.NotContains(t, got[0].Description, "./runbook.md")
	require.NotContains(t, got[0].Description, "./badge.svg")
	require.NotContains(t, got[0].Description, "../ci/run.md")
	require.NotContains(t, got[0].Description, "../../docs/missing.md")
	require.NotContains(t, got[0].Description, "<img")
	require.NotContains(t, got[0].Description, "`")
	require.Contains(t, got[0].Description, "runbook")
	require.Contains(t, got[0].Description, "Badge")
	require.Contains(t, got[0].Description, "external")
	require.Contains(t, got[0].Description, "guide")
}
