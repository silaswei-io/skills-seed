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

func TestDiscoverSiblingRootSkillsDeduplicatesMirrorSymlinksViaEvalSymlinks(t *testing.T) {
	parent := t.TempDir()
	wsRoot := filepath.Join(parent, "ws")
	outside := filepath.Join(parent, "outside-skill")
	require.NoError(t, os.MkdirAll(wsRoot, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("---\nname: outside\ndescription: must never leak\n---\n"), 0o644))

	write := func(rel, content string) {
		p := filepath.Join(wsRoot, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	// 主根技能（不带 generated-by 注释，模拟默认 DefaultIncludeSkillsSeedGeneratedNotice=false）。
	selfDir := filepath.Join(wsRoot, ".agents", "skills", "acme-workspace-dev")
	write(".agents/skills/acme-workspace-dev/SKILL.md", "---\nname: acme-workspace-dev\ndescription: auto workspace root\n---\n# Workspace\n")

	// 手写根技能：一份位于 .agents/skills，一份仅位于 .claude/skills。
	write(".agents/skills/release-runbook/SKILL.md", "---\nname: release-runbook\ndescription: Release checklist\n---\n# Release\n")
	write(".claude/skills/claude-only/SKILL.md", "---\nname: claude-only\ndescription: Claude only manual guide\n---\n# Claude Only\n")

	// 构造镜像相对软链：.claude/skills/<self> 与 .cursor/skills/<self> 指向 .agents/skills/<self>，
	// .claude/skills/release-runbook 及别名软链指向 .agents/skills/release-runbook，
	// 以及指向仓库外的越界软链。
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, ".claude", "skills"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(wsRoot, ".cursor", "skills"), 0o755))
	require.NoError(t, os.Symlink("../../.agents/skills/acme-workspace-dev", filepath.Join(wsRoot, ".claude", "skills", "acme-workspace-dev")))
	require.NoError(t, os.Symlink("../../.agents/skills/acme-workspace-dev", filepath.Join(wsRoot, ".cursor", "skills", "acme-workspace-dev")))
	require.NoError(t, os.Symlink("../../.agents/skills/release-runbook", filepath.Join(wsRoot, ".claude", "skills", "release-runbook")))
	require.NoError(t, os.Symlink("../../.agents/skills/release-runbook", filepath.Join(wsRoot, ".claude", "skills", "release-alias")))
	require.NoError(t, os.Symlink(outside, filepath.Join(wsRoot, ".claude", "skills", "outside-escape")))

	got := DiscoverSiblingRootSkills(wsRoot, selfDir, ".cursor/skills")
	require.Equal(t, []SiblingSkill{
		{
			Name:        "claude-only",
			Path:        ".claude/skills/claude-only/SKILL.md",
			Description: "Claude only manual guide",
		},
		{
			Name:        "release-runbook",
			Path:        ".agents/skills/release-runbook/SKILL.md",
			Description: "Release checklist",
		},
	}, got)
}
