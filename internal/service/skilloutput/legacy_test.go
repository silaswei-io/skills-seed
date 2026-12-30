package skilloutput

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncWithinRootPrunesLegacyV110FlattenedFilesWithoutManifestAndPreservesUserFiles(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")

	write := func(rel, content string) {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	// 构造完整的 v1.1.0 扁平参考页与过渡态 reference.md（无 manifest.json，模拟新鲜克隆/CI/reset 后升级回分层版）
	write("SKILL.md", "<!-- generated-by: skills-seed v1.1.0 -->\n# demo 开发技能\n")
	write("references/entries.md", "# demo 能力入口完整清单\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总 `SKILL.md` 未内联的其余复用能力入口及全部入口的完整契约。\n")
	write("references/constraints.md", "# demo 业务约束与模式详情\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总项目的全部业务约束、高风险边界与分类源码模式（含源码锚点、硬约束规则与反例）。\n")
	write("references/architecture.md", "# demo 架构、权威规范与工程文档\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总项目的权威工程规则、同步覆盖、架构与依赖摘要及仓内工程与测试文档。\n")
	write("references/reference.md", "# demo 按需参考\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总 `SKILL.md` 未内联的剩余能力入口。\n")

	// 同时写入用户自定义文件，绝不能被误删！
	write("references/user-notes.md", "# My Personal Notes\n\nKeep this file.\n")
	write("references/modules/user-custom-guide.md", "# Team Manual Guide\n\nHand-written architecture notes.\n")
	write("custom/extra.md", "# Custom Doc\n")

	manifestPath := filepath.Join(root, ".skills-seed", "cache", "generated-skills", "default", "manifest.json")
	require.NoError(t, SyncWithinRoot(root, skillDir, manifestPath, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references", "modules"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references", "patterns"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "modules", "internal-service.md"), []byte("# internal/service\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "patterns", "business.md"), []byte("# 业务模式地图\n"), 0o644))
		return nil
	}))

	// 1. 分层参考产物就位
	require.FileExists(t, filepath.Join(skillDir, "SKILL.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "modules", "internal-service.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "patterns", "business.md"))

	// 2. 所有 v1.1.0 遗留扁平文件全部自动回收，零残留
	for _, legacy := range []string{
		"references/entries.md",
		"references/constraints.md",
		"references/architecture.md",
		"references/reference.md",
	} {
		require.NoFileExists(t, filepath.Join(skillDir, filepath.FromSlash(legacy)), "legacy v1.1.0 file %s should be pruned", legacy)
	}

	// 3. 所有用户手写文件原样保留
	require.FileExists(t, filepath.Join(skillDir, "references", "user-notes.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "modules", "user-custom-guide.md"))
	require.FileExists(t, filepath.Join(skillDir, "custom", "extra.md"))
}

func TestSyncWithinRootPrunesEnglishV110FlattenedFilesAndManifestFallback(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")

	write := func(rel, content string) {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	// 英文版 v1.1.0 遗留扁平文件
	write("references/entries.md", "# demo Reusable Entries & Contracts\n\n**Language**: go | **Updated**: 2026-12-30\n\nThis page lists additional reusable entries not inlined in `SKILL.md` along with full entry contracts.\n")
	write("references/constraints.md", "# demo Business Constraints & Pattern Details\n\n**Language**: go | **Updated**: 2026-12-30\n\nThis page consolidates all business constraints, high-risk boundaries, and categorized source patterns.\n")
	write("references/architecture.md", "# demo Architecture, Authoritative Rules & Engineering Docs\n\n**Language**: go | **Updated**: 2026-12-30\n\nThis page consolidates authoritative engineering rules, authority sync coverage, architecture and dependency summaries, and repository engineering/testing docs.\n")
	write("references/reference.md", "# demo On-Demand Reference\n\n**Language**: go | **Updated**: 2026-12-30\n\nThis page consolidates remaining reusable entries not inlined in `SKILL.md`.\n")
	// 历史 claude manifest 登记的旧文件
	write("references/legacy-tracked.md", "# Old Tracked\n")

	oldManifestPath := ManifestPath(filepath.Join(root, ".skills-seed"), "claude")
	require.NoError(t, WriteManifestWithFiles(oldManifestPath, Manifest{
		TargetAgent: "claude",
		OutputPath:  ".agents/skills/demo-dev",
	}, []ManifestFile{
		{Path: "SKILL.md", SHA256: "abc"},
		{Path: "references/legacy-tracked.md", SHA256: "def"},
	}))

	// default manifest 尚未生成时，回退读取同 OutputPath 的历史 claude manifest，同时经指纹清理英文扁平文件；
	// 当新产出仅含 SKILL.md 时，清空后的 references/ 自动被 syncDirectoryContents 清理。
	newManifestPath := ManifestPath(filepath.Join(root, ".skills-seed"), "default")
	require.NoError(t, SyncWithinRoot(root, skillDir, newManifestPath, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644)
	}))

	require.NoFileExists(t, filepath.Join(skillDir, "references", "entries.md"))
	require.NoFileExists(t, filepath.Join(skillDir, "references", "constraints.md"))
	require.NoFileExists(t, filepath.Join(skillDir, "references", "architecture.md"))
	require.NoFileExists(t, filepath.Join(skillDir, "references", "reference.md"))
	require.NoFileExists(t, filepath.Join(skillDir, "references", "legacy-tracked.md"))
	require.NoDirExists(t, filepath.Join(skillDir, "references"))
}

func TestIsLegacyManagedSkillFileProtectsUserAuthoredSameNameFilesSymlinksAndLayeredFiles(t *testing.T) {
	root := t.TempDir()
	refsDir := filepath.Join(root, "references")
	require.NoError(t, os.MkdirAll(filepath.Join(refsDir, "modules"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(refsDir, "patterns"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(refsDir, "business-methods"), 0o755))

	// 1. 用户自建同名 entries.md / constraints.md / architecture.md / reference.md 绝不能误判
	userFiles := map[string]string{
		"references/entries.md":      "# Team Entries\n\nHand-written entry catalog.\n",
		"references/constraints.md":  "# Constraints\n\nManual security notes.\n",
		"references/architecture.md": "# Architecture Overview\n\nCustom architecture diagram.\n",
		"references/reference.md":    "# Reference Guide\n\nHand-written team reference.\n",
	}
	for rel, body := range userFiles {
		require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), 0o644))
		require.False(t, isLegacyManagedSkillFile(root, rel), "user-authored %s must not be treated as legacy", rel)
	}

	// 2. 经典分层参考文件绝不再被判定为 legacy
	layeredFiles := map[string]string{
		"references/code-navigation.md":           "# 本地代码导航\n\n这是 CodeGraph 查询入口。\n",
		"references/business-methods.md":          "# demo 能力入口索引\n\n按模块和当前位置定位可复用能力。\n",
		"references/business-methods/internal.md": "# Internal 能力入口\n\n- **当前位置**: `internal/a.go:1`\n",
		"references/modules.md":                   "# demo 关键模块\n\n本文件提供模块导航。\n",
		"references/modules/internal-service.md":  "# internal/service\n\n**分类**: business\n",
		"references/patterns/business.md":         "# 业务模式地图\n\n**模式数量**: 2\n",
		"references/patterns/api.md":              "# api 模式概览\n\n**分类**: api\n",
		"references/project-docs.md":              "# 仓内工程与测试文档索引\n",
		"references/project-overview.md":          "# demo 项目概览\n\n**语言**: go\n",
		"references/project-spec.md":              "# demo 项目规范\n\n**语言**: go\n",
	}
	for rel, body := range layeredFiles {
		require.NoError(t, os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(body), 0o644))
		require.False(t, isLegacyManagedSkillFile(root, rel), "active layered file %s must never be treated as legacy", rel)
	}

	// 3. 符号链接（即便指向带合法 v1.1.0 指纹的外部文件）必须被 resolveSafeLegacyPath 拒绝
	outside := filepath.Join(t.TempDir(), "outside.md")
	validV110Arch := "# demo 架构、权威规范与工程文档\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总项目的权威工程规则、同步覆盖、架构与依赖摘要及仓内工程与测试文档。\n"
	require.NoError(t, os.WriteFile(outside, []byte(validV110Arch), 0o644))
	symRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(symRoot, "references"), 0o755))
	symPath := filepath.Join(symRoot, "references", "architecture.md")
	if err := os.Symlink(outside, symPath); err == nil {
		require.False(t, isLegacyManagedSkillFile(symRoot, "references/architecture.md"))
	}

	// 4. 大小写不敏感文件系统上，用户创建的 references/Entries.md 即使含相似头也不得被精确大小写校验命中
	caseRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(caseRoot, "references"), 0o755))
	validV110Entries := "# demo 能力入口完整清单\n\n**语言**: go | **更新**: 2026-12-30\n\n本页汇总 `SKILL.md` 未内联的其余复用能力入口。\n"
	require.NoError(t, os.WriteFile(filepath.Join(caseRoot, "references", "Entries.md"), []byte(validV110Entries), 0o644))
	require.False(t, isLegacyManagedSkillFile(caseRoot, "references/entries.md"), "case-mismatched filename must be rejected by resolveSafeLegacyPath")
}
