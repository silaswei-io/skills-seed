package skilloutput

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncWithinRootPrunesLegacyV101FragmentsWithoutManifestAndPreservesUserFiles(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")

	write := func(rel, content string) {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	// 构造完整的 v1.0.1 旧版多跳碎片产物（无 manifest.json，模拟新鲜克隆/CI/reset 后升级同步）
	write("SKILL.md", "<!-- generated-by: skills-seed v1.0.1 -->\n# demo 开发技能\n")
	write("references/code-navigation.md", "# 本地代码导航\n\n这是 CodeGraph 查询入口。\n")
	write("references/business-methods.md", "# demo 能力入口索引\n\n按模块和当前位置定位可复用能力。\n")
	write("references/business-methods/internal-service.md", "# Internal / Service 能力入口\n\n## Sync\n\n- **当前位置**: `internal/service/sync.go:10`\n")
	write("references/modules.md", "# demo 关键模块\n\n本文件提供模块导航。\n")
	write("references/modules/internal-service.md", "# internal/service\n\n**分类**: business\n**最后更新**: 2026-12-29\n")
	write("references/patterns/business.md", "# 业务模式地图\n\n**模式数量**: 2\n")
	write("references/patterns/api.md", "# api 模式概览\n\n**分类**: api\n**模式数量**: 1\n")
	write("references/patterns/error.md", "# error Pattern Overview\n\n**Category**: error\n**Pattern Count**: 1\n")
	write("references/project-docs.md", "# 仓内工程与测试文档索引\n\n- `README.md`\n")
	write("references/project-overview.md", "# demo 项目概览\n\n**语言**: go\n")
	write("references/project-spec.md", "# demo 项目规范\n\n**语言**: go\n")

	// 同时写入多个用户自定义文件（包括落在 references/ 及原碎片目录下的手写笔记），绝不能被误删！
	write("references/user-notes.md", "# My Personal Notes\n\nKeep this file.\n")
	write("references/modules/user-custom-guide.md", "# Team Manual Guide\n\nHand-written architecture notes.\n")
	write("references/patterns/custom-checklist.md", "# Release Checklist\n\nManual checklist.\n")
	write("custom/extra.md", "# Custom Doc\n")

	// manifestPath 指向不存在文件，模拟无 manifest 升级
	manifestPath := filepath.Join(root, ".skills-seed", "cache", "generated-skills", "default", "manifest.json")
	require.NoError(t, SyncWithinRoot(root, skillDir, manifestPath, func(staging string) error {
		require.NoError(t, os.MkdirAll(filepath.Join(staging, "references"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "entries.md"), []byte("# demo 能力入口完整清单\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "constraints.md"), []byte("# demo 业务约束与模式详情\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "architecture.md"), []byte("# demo 架构、权威规范与工程文档\n"), 0o644))
		return nil
	}))

	// 1. 新版多主题扁平产物就位
	require.FileExists(t, filepath.Join(skillDir, "SKILL.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "entries.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "constraints.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "architecture.md"))

	// 2. 所有 v1.0.1 碎片文件全部自动回收，零残留
	for _, legacy := range []string{
		"references/code-navigation.md",
		"references/business-methods.md",
		"references/business-methods/internal-service.md",
		"references/modules.md",
		"references/modules/internal-service.md",
		"references/patterns/business.md",
		"references/patterns/api.md",
		"references/patterns/error.md",
		"references/project-docs.md",
		"references/project-overview.md",
		"references/project-spec.md",
	} {
		require.NoFileExists(t, filepath.Join(skillDir, filepath.FromSlash(legacy)), "legacy file %s should be pruned", legacy)
	}
	// 清空后的 references/business-methods 空目录已被回收
	require.NoDirExists(t, filepath.Join(skillDir, "references", "business-methods"))

	// 3. 所有用户手写文件原样保留
	require.FileExists(t, filepath.Join(skillDir, "references", "user-notes.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "modules", "user-custom-guide.md"))
	require.FileExists(t, filepath.Join(skillDir, "references", "patterns", "custom-checklist.md"))
	require.FileExists(t, filepath.Join(skillDir, "custom", "extra.md"))
}

func TestSyncWithinRootCleansPreexistingEmptyLegacyDirsAndManifestFallback(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")

	// 预先存在空的历史碎片子目录 + 一份历史 claude/manifest.json 登记的旧文件
	for _, dir := range []string{"references/patterns", "references/modules", "references/business-methods"} {
		require.NoError(t, os.MkdirAll(filepath.Join(skillDir, filepath.FromSlash(dir)), 0o755))
	}
	legacyCustom := filepath.Join(skillDir, "references", "legacy-tracked.md")
	require.NoError(t, os.WriteFile(legacyCustom, []byte("# Old Tracked\n"), 0o644))

	oldManifestPath := ManifestPath(filepath.Join(root, ".skills-seed"), "claude")
	require.NoError(t, WriteManifestWithFiles(oldManifestPath, Manifest{
		TargetAgent: "claude",
		OutputPath:  ".agents/skills/demo-dev",
	}, []ManifestFile{
		{Path: "SKILL.md", SHA256: "abc"},
		{Path: "references/legacy-tracked.md", SHA256: "def"},
	}))

	// default manifest 尚未生成时，应回退读取同 OutputPath 的历史 claude manifest 并清理空目录
	newManifestPath := ManifestPath(filepath.Join(root, ".skills-seed"), "default")
	require.NoError(t, SyncWithinRoot(root, skillDir, newManifestPath, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644)
	}))

	require.NoFileExists(t, legacyCustom)
	require.NoDirExists(t, filepath.Join(skillDir, "references", "patterns"))
	require.NoDirExists(t, filepath.Join(skillDir, "references", "modules"))
	require.NoDirExists(t, filepath.Join(skillDir, "references", "business-methods"))
	require.NoDirExists(t, filepath.Join(skillDir, "references"))
}

func TestIsLegacyManagedSkillFileIgnoresSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.md")
	require.NoError(t, os.WriteFile(outside, []byte("# 本地代码导航\n"), 0o644))

	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "references"), 0o755))
	linkPath := filepath.Join(skillDir, "references", "code-navigation.md")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	require.False(t, isLegacyManagedSkillFile(skillDir, "references/code-navigation.md"))
}

func TestSyncWithinRootPrunesTransitionalReferenceMDAndPreservesUserAuthoredFile(t *testing.T) {
	t.Run("prunes generated transitional reference.md in both locales without manifest", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			content string
		}{
			{
				name:    "zh-CN",
				content: "# demo 按需参考\n\n**语言**: go | **更新**: 2026-12-30 15:00:00\n\n本页汇总 `SKILL.md` 未内联的剩余能力入口、入口完整契约、模块与业务约束、权威覆盖及仓内工程文档。\n",
			},
			{
				name:    "en-US",
				content: "# demo On-Demand Reference\n\n**Language**: go | **Updated**: 2026-12-30 15:00:00\n\nThis page consolidates remaining reusable entries not inlined in `SKILL.md`, full entry contracts, module/business constraints, authoritative coverage, and repository engineering docs.\n",
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")
				require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "references"), 0o755))
				require.NoError(t, os.WriteFile(filepath.Join(skillDir, "references", "reference.md"), []byte(tc.content), 0o644))

				manifestPath := filepath.Join(root, ".skills-seed", "cache", "generated-skills", "default", "manifest.json")
				require.NoError(t, SyncWithinRoot(root, skillDir, manifestPath, func(staging string) error {
					require.NoError(t, os.MkdirAll(filepath.Join(staging, "references"), 0o755))
					require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644))
					require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "constraints.md"), []byte("# demo 业务约束与模式详情\n"), 0o644))
					return nil
				}))

				require.NoFileExists(t, filepath.Join(skillDir, "references", "reference.md"))
				require.FileExists(t, filepath.Join(skillDir, "references", "constraints.md"))
			})
		}
	})

	t.Run("preserves user-authored references/reference.md without skills-seed fingerprint", func(t *testing.T) {
		root := t.TempDir()
		skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")
		require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "references"), 0o755))
		userContent := "# Team Reference Notes\n\nCustom API reference maintained manually.\n"
		require.NoError(t, os.WriteFile(filepath.Join(skillDir, "references", "reference.md"), []byte(userContent), 0o644))

		manifestPath := filepath.Join(root, ".skills-seed", "cache", "generated-skills", "default", "manifest.json")
		require.NoError(t, SyncWithinRoot(root, skillDir, manifestPath, func(staging string) error {
			require.NoError(t, os.MkdirAll(filepath.Join(staging, "references"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("---\nname: \"demo-dev\"\ndescription: \"demo\"\n---\n\n# demo\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(staging, "references", "architecture.md"), []byte("# demo 架构\n"), 0o644))
			return nil
		}))

		got, err := os.ReadFile(filepath.Join(skillDir, "references", "reference.md"))
		require.NoError(t, err)
		require.Equal(t, userContent, string(got))
	})

	t.Run("ignores symlinked references/reference.md", func(t *testing.T) {
		root := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.md")
		require.NoError(t, os.WriteFile(outside, []byte("# demo 按需参考\n\n**语言**: go | **更新**: 2026-12-30\n"), 0o644))

		skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")
		require.NoError(t, os.MkdirAll(filepath.Join(skillDir, "references"), 0o755))
		linkPath := filepath.Join(skillDir, "references", "reference.md")
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}

		require.False(t, isLegacyManagedSkillFile(skillDir, "references/reference.md"))
	})
}

func TestCleanupEmptyLegacyDirsBlocksSymlinkEscapeAndCaseMismatch(t *testing.T) {
	t.Run("refuses to delete empty dirs outside targetRoot via symlinked references", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		outsidePatterns := filepath.Join(outside, "patterns")
		require.NoError(t, os.MkdirAll(outsidePatterns, 0o755))
		outsideNav := filepath.Join(outside, "code-navigation.md")
		require.NoError(t, os.WriteFile(outsideNav, []byte("# 本地代码导航\n"), 0o644))

		skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")
		require.NoError(t, os.MkdirAll(skillDir, 0o755))
		if err := os.Symlink(outside, filepath.Join(skillDir, "references")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}

		// P0-2: 绝不允许穿透 references 符号链接删除外部空目录，也不得识别外部文件为遗留受管文件。
		cleanupEmptyLegacyDirs(skillDir)
		require.DirExists(t, outsidePatterns, "cleanupEmptyLegacyDirs must never remove dirs outside targetRoot")
		require.False(t, isLegacyManagedSkillFile(skillDir, "references/code-navigation.md"))
	})

	t.Run("preserves user empty directory with different casing on case-insensitive FS", func(t *testing.T) {
		skillDir := t.TempDir()
		userUpperPatterns := filepath.Join(skillDir, "references", "Patterns")
		require.NoError(t, os.MkdirAll(userUpperPatterns, 0o755))

		cleanupEmptyLegacyDirs(skillDir)
		require.DirExists(t, userUpperPatterns, "user directory with differing case must never be pruned")
	})
}

func TestLegacyConjunctiveFingerprintsProtectUserAuthoredDocs(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, ".agents", "skills", "demo-dev")

	// P1-6: 用户手写同名文档仅含宽泛词组时必须完整保留。
	userDocs := map[string]string{
		"references/modules.md":          "## Key Modules\n\nTeam curated architecture notes.\n",
		"references/project-overview.md": "## Project Overview\n\nHand-written onboarding summary.\n",
		"references/project-spec.md":     "# Custom Project Spec\n\nProduct requirements.\n",
		"references/business-methods.md": "## Business Methods\n\nManual API checklist.\n",
	}
	for rel, content := range userDocs {
		full := filepath.Join(skillDir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
		require.False(t, isLegacyManagedSkillFile(skillDir, rel), "user doc %s must not match legacy fingerprint", rel)
	}

	// 真实 v1.0.1 中英文模板头（多特征合取）应精确命中回收。
	legacyDocs := map[string]string{
		"references/modules.md":          "# demo Key Modules\n\nThis file provides module navigation.\n",
		"references/project-overview.md": "# demo Project Overview\n\n**Language**: go\n\nOnly saved navigation knowledge is listed.\n",
		"references/project-spec.md":     "# demo Project Spec\n\n**Language**: go\n**Generated At**: 2026-01-01\n",
		"references/business-methods.md": "# demo Capability Entry Index\n\nFind a reusable capability by module and current location.\n",
	}
	legacyRoot := t.TempDir()
	for rel, content := range legacyDocs {
		full := filepath.Join(legacyRoot, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
		require.True(t, isLegacyManagedSkillFile(legacyRoot, rel), "authentic v1.0.1 doc %s should match legacy fingerprint", rel)
	}
}
