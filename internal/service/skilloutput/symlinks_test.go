package skilloutput

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func createMinimalValidSkillDir(t *testing.T, dir string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: Demo skill\n---\n\nSee [Guide](./references/guide.md).\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "references", "guide.md"), []byte("# Guide\n\nDetails.\n"), 0o644))
}

func TestSyncManagedSymlinksCreatesRelativeSymlinksOnlyAndPassesReadiness(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	res, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills", ".cursor/skills", ".agents/skills"}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Warnings)
	require.Empty(t, res.Removed)
	require.Equal(t, []ManagedSymlink{
		{LinkPath: ".claude/skills/demo-dev", Target: "../../.agents/skills/demo-dev"},
		{LinkPath: ".cursor/skills/demo-dev", Target: "../../.agents/skills/demo-dev"},
	}, res.Managed)

	for _, relLink := range []string{".claude/skills/demo-dev", ".cursor/skills/demo-dev"} {
		linkAbs := filepath.Join(projectRoot, filepath.FromSlash(relLink))
		info, lstatErr := os.Lstat(linkAbs)
		require.NoError(t, lstatErr)
		require.NotZero(t, info.Mode()&os.ModeSymlink)

		rawTarget, readErr := os.Readlink(linkAbs)
		require.NoError(t, readErr)
		require.False(t, filepath.IsAbs(rawTarget), "managed symlink must be relative, got %q", rawTarget)
		require.Equal(t, "../../.agents/skills/demo-dev", filepath.ToSlash(rawTarget))

		// AuditReadiness 经由相对软链镜像校验与主目录完全一致。
		require.NoError(t, AuditReadiness(linkAbs, ReadinessRequirements{
			ExpectedFiles: []string{"SKILL.md", "references/guide.md"},
		}))
	}
}

func TestSyncManagedSymlinksUpdatesWhenPrimaryMoves(t *testing.T) {
	projectRoot := t.TempDir()
	oldPrimary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, oldPrimary)

	first, err := SyncManagedSymlinks(projectRoot, oldPrimary, []string{".claude/skills"}, nil)
	require.NoError(t, err)
	require.Len(t, first.Managed, 1)

	newPrimary := filepath.Join(projectRoot, "custom-skills", "demo-dev")
	createMinimalValidSkillDir(t, newPrimary)

	second, err := SyncManagedSymlinks(projectRoot, newPrimary, []string{".claude/skills"}, first.Managed)
	require.NoError(t, err)
	require.Empty(t, second.Warnings)
	require.Equal(t, []ManagedSymlink{
		{LinkPath: ".claude/skills/demo-dev", Target: "../../custom-skills/demo-dev"},
	}, second.Managed)

	rawTarget, err := os.Readlink(filepath.Join(projectRoot, ".claude", "skills", "demo-dev"))
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(rawTarget))
	require.Equal(t, "../../custom-skills/demo-dev", filepath.ToSlash(rawTarget))
}

func TestSyncManagedSymlinksRemovesOnlyManifestLinksAndPreservesSiblingSkills(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	// 在 .claude/skills 下预先放置用户自己的其他技能目录。
	userSkillFile := filepath.Join(projectRoot, ".claude", "skills", "user-own-skill", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(userSkillFile), 0o755))
	require.NoError(t, os.WriteFile(userSkillFile, []byte("# User Own Skill\n"), 0o644))

	first, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills", ".cursor/skills"}, nil)
	require.NoError(t, err)
	require.Len(t, first.Managed, 2)

	// 从 skills.links 移除 .claude/skills。
	second, err := SyncManagedSymlinks(projectRoot, primary, []string{".cursor/skills"}, first.Managed)
	require.NoError(t, err)
	require.Empty(t, second.Warnings)
	require.Equal(t, []string{".claude/skills/demo-dev"}, second.Removed)
	require.Equal(t, []ManagedSymlink{
		{LinkPath: ".cursor/skills/demo-dev", Target: "../../.agents/skills/demo-dev"},
	}, second.Managed)

	_, err = os.Lstat(filepath.Join(projectRoot, ".claude", "skills", "demo-dev"))
	require.True(t, os.IsNotExist(err), "removed managed symlink should be deleted")
	require.FileExists(t, userSkillFile)
	require.FileExists(t, filepath.Join(primary, "SKILL.md"))
	require.FileExists(t, filepath.Join(projectRoot, ".cursor", "skills", "demo-dev", "SKILL.md"))
}

func TestSyncManagedSymlinksRefusesToOverwriteUserRealDirFileOrUnmanagedSymlink(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	// 1. 用户真实目录
	realDirFile := filepath.Join(projectRoot, ".claude", "skills", "demo-dev", "custom.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(realDirFile), 0o755))
	require.NoError(t, os.WriteFile(realDirFile, []byte("user real dir\n"), 0o644))

	// 2. 用户普通文件
	regularFile := filepath.Join(projectRoot, ".cursor", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(filepath.Dir(regularFile), 0o755))
	require.NoError(t, os.WriteFile(regularFile, []byte("user file\n"), 0o644))

	// 3. 指向他处的非受管软链
	otherDir := filepath.Join(projectRoot, "other-skill")
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	unmanagedLink := filepath.Join(projectRoot, ".windsurf", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(filepath.Dir(unmanagedLink), 0o755))
	require.NoError(t, os.Symlink("../../other-skill", unmanagedLink))

	res, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills", ".cursor/skills", ".windsurf/skills"}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Managed)
	require.Len(t, res.Warnings, 3)

	// 确认三处均毫发无损。
	gotDirContent, err := os.ReadFile(realDirFile)
	require.NoError(t, err)
	require.Equal(t, "user real dir\n", string(gotDirContent))

	gotFileContent, err := os.ReadFile(regularFile)
	require.NoError(t, err)
	require.Equal(t, "user file\n", string(gotFileContent))

	gotTarget, err := os.Readlink(unmanagedLink)
	require.NoError(t, err)
	require.Equal(t, "../../other-skill", filepath.ToSlash(gotTarget))
}

func TestCleanupRefusesToDeleteReplacedRealDirOrRetargetedSymlink(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	first, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills", ".cursor/skills"}, nil)
	require.NoError(t, err)
	require.Len(t, first.Managed, 2)

	// 用户把 .claude/skills/demo-dev 软链替换成了真实目录。
	claudePath := filepath.Join(projectRoot, ".claude", "skills", "demo-dev")
	require.NoError(t, os.Remove(claudePath))
	require.NoError(t, os.MkdirAll(claudePath, 0o755))
	keepFile := filepath.Join(claudePath, "keep.md")
	require.NoError(t, os.WriteFile(keepFile, []byte("precious\n"), 0o644))

	// 用户把 .cursor/skills/demo-dev 改链向了自己的另一目录。
	otherDir := filepath.Join(projectRoot, "user-other")
	require.NoError(t, os.MkdirAll(otherDir, 0o755))
	cursorPath := filepath.Join(projectRoot, ".cursor", "skills", "demo-dev")
	require.NoError(t, os.Remove(cursorPath))
	require.NoError(t, os.Symlink("../../user-other", cursorPath))

	// 即使从 skills.links 全部移除，也必须拒绝删除这两处并给出告警。
	res, err := SyncManagedSymlinks(projectRoot, primary, nil, first.Managed)
	require.NoError(t, err)
	require.Empty(t, res.Removed)
	require.Len(t, res.Warnings, 2)
	require.FileExists(t, keepFile)
	gotTarget, err := os.Readlink(cursorPath)
	require.NoError(t, err)
	require.Equal(t, "../../user-other", filepath.ToSlash(gotTarget))
}

func TestSyncManagedSymlinksRejectsTraversalAndSymlinkEscapes(t *testing.T) {
	parent := t.TempDir()
	projectRoot := filepath.Join(parent, "repo")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(projectRoot, 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))

	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	for _, badLink := range []string{"../outside", "a/../../outside", "/tmp/outside", "~/skills", ".", ""} {
		t.Run("bad/"+badLink, func(t *testing.T) {
			_, err := SyncManagedSymlinks(projectRoot, primary, []string{badLink}, nil)
			require.Error(t, err)
		})
	}

	// 软链越界：仓库内的 .claude 指向仓库外的目录。
	require.NoError(t, os.Symlink(outside, filepath.Join(projectRoot, ".claude")))
	_, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills"}, nil)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(outside, "skills"))
}

func TestSyncManagedSymlinksGracefullyDegradesOnWindowsPrivilegeError(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	origCreate := symlinkCreate
	t.Cleanup(func() { symlinkCreate = origCreate })

	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "windows privilege 1314", err: syscall.Errno(1314)},
		{name: "permission denied", err: os.ErrPermission},
	} {
		t.Run(tc.name, func(t *testing.T) {
			symlinkCreate = func(oldname, newname string) error {
				return tc.err
			}
			res, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills"}, nil)
			require.NoError(t, err, "privilege error should degrade gracefully with warning, not crash")
			require.Empty(t, res.Managed)
			require.Len(t, res.Warnings, 1)
			require.Equal(t, ".claude/skills/demo-dev", res.Warnings[0].LinkPath)
			require.FileExists(t, filepath.Join(primary, "SKILL.md"))
		})
	}
}

func TestCleanupAllManagedSymlinksAndOutOfSyncDetection(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, primary)

	userSibling := filepath.Join(projectRoot, ".claude", "skills", "handwritten", "SKILL.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(userSibling), 0o755))
	require.NoError(t, os.WriteFile(userSibling, []byte("# Handwritten\n"), 0o644))

	// 尚未创建软链时，ManagedSymlinksOutOfSync 应返回 true。
	require.True(t, ManagedSymlinksOutOfSync(projectRoot, primary, []string{".claude/skills"}, nil))

	res, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills"}, nil)
	require.NoError(t, err)
	manifestPath := ManifestPath(seedPath, "default")
	manifest := Manifest{
		OutputPath:      ".agents/skills/demo-dev",
		ManagedSymlinks: res.Managed,
	}
	require.NoError(t, WriteManifest(primary, manifestPath, manifest))

	loaded, err := ReadManifest(manifestPath)
	require.NoError(t, err)
	require.Equal(t, res.Managed, loaded.ManagedSymlinks)

	// 已同步时应返回 false；移除 link 配置时返回 true。
	require.False(t, ManagedSymlinksOutOfSync(projectRoot, primary, []string{".claude/skills"}, loaded))
	require.True(t, ManagedSymlinksOutOfSync(projectRoot, primary, nil, loaded))

	// 用户真实目录冲突占位时不应导致无限重生成。
	conflictDir := filepath.Join(projectRoot, ".cursor", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(conflictDir, 0o755))
	require.False(t, ManagedSymlinksOutOfSync(projectRoot, primary, []string{".claude/skills", ".cursor/skills"}, loaded))

	// reset 清理仅删除 manifest 登记的受管软链，保留同级手写技能与主输出目录。
	warnings := CleanupAllManagedSymlinks(projectRoot, seedPath)
	require.Empty(t, warnings)
	_, err = os.Lstat(filepath.Join(projectRoot, ".claude", "skills", "demo-dev"))
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, userSibling)
	require.FileExists(t, filepath.Join(primary, "SKILL.md"))
}

func TestSyncWithinRootDetachesHistoricalAndDanglingManagedSymlinkOnPrimaryMigration(t *testing.T) {
	projectRoot := t.TempDir()
	seedPath := filepath.Join(projectRoot, ".skills-seed")
	oldPrimary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	createMinimalValidSkillDir(t, oldPrimary)

	// 建立受管软链 .claude/skills/demo-dev -> ../../.agents/skills/demo-dev 并登记入 manifest。
	symRes, err := SyncManagedSymlinks(projectRoot, oldPrimary, []string{".claude/skills"}, nil)
	require.NoError(t, err)
	manifestPath := ManifestPath(seedPath, "default")
	require.NoError(t, WriteManifest(oldPrimary, manifestPath, Manifest{
		OutputPath:      ".agents/skills/demo-dev",
		ManagedSymlinks: symRes.Managed,
	}))

	// 即使旧主目录已被删掉（.claude/skills/demo-dev 变成悬空受管软链），迁移至 .claude/skills/demo-dev 仍必须安全摘链并落盘真实目录。
	require.NoError(t, os.RemoveAll(oldPrimary))
	newPrimary := filepath.Join(projectRoot, ".claude", "skills", "demo-dev")
	require.NoError(t, SyncWithinRoot(projectRoot, newPrimary, manifestPath, func(staging string) error {
		createMinimalValidSkillDir(t, staging)
		return nil
	}))

	info, err := os.Lstat(newPrimary)
	require.NoError(t, err)
	require.Zero(t, info.Mode()&os.ModeSymlink)
	require.True(t, info.IsDir())
	require.FileExists(t, filepath.Join(newPrimary, "SKILL.md"))

	// SyncManagedSymlinks 清理旧受管软链列表时，严禁删除与当前主输出重合的路径。
	reconcileRes, err := SyncManagedSymlinks(projectRoot, newPrimary, nil, symRes.Managed)
	require.NoError(t, err)
	require.Empty(t, reconcileRes.Removed)
	require.Empty(t, reconcileRes.Warnings)
	require.FileExists(t, filepath.Join(newPrimary, "SKILL.md"))
}
