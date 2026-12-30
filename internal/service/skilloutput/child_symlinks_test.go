package skilloutput

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncManagedChildSymlinksLifecycleAndCleanup(t *testing.T) {
	wsRoot := t.TempDir()
	rootSkill := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	backendSkill := filepath.Join(wsRoot, "backend", ".agents", "skills", "backend-dev")
	frontendSkill := filepath.Join(wsRoot, "frontend", ".agents", "skills", "frontend-dev")
	for _, dir := range []string{rootSkill, backendSkill, frontendSkill} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: \"demo\"\ndescription: \"demo\"\n---\n\n# Demo\n"), 0o644))
	}

	children := []ChildSymlinkSpec{
		{SkillName: "backend-dev", TargetPath: backendSkill},
		{SkillName: "frontend-dev", TargetPath: frontendSkill},
	}

	// 1. 显式启用时在 .agents/skills 与 .claude/skills 同步相对软链。
	res, err := SyncManagedChildSymlinks(wsRoot, rootSkill, []string{".claude/skills"}, true, children, nil)
	require.NoError(t, err)
	require.Empty(t, res.Warnings)
	require.Len(t, res.Managed, 4)

	backendRootLink := filepath.Join(wsRoot, ".agents", "skills", "backend-dev")
	target, err := os.Readlink(backendRootLink)
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(target), "child symlink must be relative")
	require.Equal(t, "../../backend/.agents/skills/backend-dev", filepath.ToSlash(target))
	require.FileExists(t, filepath.Join(backendRootLink, "SKILL.md"))

	manifest := &Manifest{ManagedChildSymlinks: res.Managed}
	require.False(t, ManagedChildSymlinksOutOfSync(wsRoot, rootSkill, []string{".claude/skills"}, true, children, manifest))

	// 2. 移除 frontend 子项目后，应仅清理 frontend 的受管软链，绝不触碰子仓真实目录。
	onlyBackend := children[:1]
	require.True(t, ManagedChildSymlinksOutOfSync(wsRoot, rootSkill, []string{".claude/skills"}, true, onlyBackend, manifest))
	res2, err := SyncManagedChildSymlinks(wsRoot, rootSkill, []string{".claude/skills"}, true, onlyBackend, res.Managed)
	require.NoError(t, err)
	require.Len(t, res2.Managed, 2)
	require.Len(t, res2.Removed, 2)
	_, err = os.Lstat(filepath.Join(wsRoot, ".agents", "skills", "frontend-dev"))
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, filepath.Join(frontendSkill, "SKILL.md"), "child real skill directory must remain intact")

	// 3. 关闭 expose_child_skills（enabled=false）后，清理全部剩余受管子仓软链。
	manifest2 := &Manifest{ManagedChildSymlinks: res2.Managed}
	require.True(t, ManagedChildSymlinksOutOfSync(wsRoot, rootSkill, []string{".claude/skills"}, false, onlyBackend, manifest2))
	res3, err := SyncManagedChildSymlinks(wsRoot, rootSkill, []string{".claude/skills"}, false, onlyBackend, res2.Managed)
	require.NoError(t, err)
	require.Empty(t, res3.Managed)
	require.Len(t, res3.Removed, 2)
	_, err = os.Lstat(backendRootLink)
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, filepath.Join(backendSkill, "SKILL.md"))
}

func TestSyncManagedChildSymlinksProtectsUserDirsCollisionsSandboxAndWindowsDegrade(t *testing.T) {
	wsRoot := t.TempDir()
	rootSkill := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	childA := filepath.Join(wsRoot, "a", ".agents", "skills", "shared-name")
	childB := filepath.Join(wsRoot, "b", ".agents", "skills", "shared-name")
	childOccupied := filepath.Join(wsRoot, "c", ".agents", "skills", "user-owned")
	for _, dir := range []string{rootSkill, childA, childB, childOccupied} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	// 用户手写真实目录占位
	userDir := filepath.Join(wsRoot, ".agents", "skills", "user-owned")
	require.NoError(t, os.MkdirAll(userDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(userDir, "SKILL.md"), []byte("manual\n"), 0o644))

	// 1. 重名子仓与用户占位均输出警告并跳过，不破坏现有目录。
	res, err := SyncManagedChildSymlinks(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "shared-name", TargetPath: childA},
		{SkillName: "shared-name", TargetPath: childB},
		{SkillName: "user-owned", TargetPath: childOccupied},
		{SkillName: "suite-workspace-dev", TargetPath: childA},
	}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Managed)
	require.GreaterOrEqual(t, len(res.Warnings), 3)
	info, statErr := os.Lstat(userDir)
	require.NoError(t, statErr)
	require.True(t, info.IsDir())
	require.Zero(t, info.Mode()&os.ModeSymlink)

	// 2. 越出工作区根目录的子仓目标必须被沙箱硬拦截。
	outside := t.TempDir()
	_, err = SyncManagedChildSymlinks(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "escaped-dev", TargetPath: outside},
	}, nil)
	require.Error(t, err)

	// 3. Windows 无权限 Errno(1314) 时优雅降级为告警，不中断生成。
	origCreate := symlinkCreate
	symlinkCreate = func(_, _ string) error {
		return syscall.Errno(1314)
	}
	t.Cleanup(func() { symlinkCreate = origCreate })

	validChild := filepath.Join(wsRoot, "ok", ".agents", "skills", "ok-dev")
	require.NoError(t, os.MkdirAll(validChild, 0o755))
	winRes, winErr := SyncManagedChildSymlinks(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "ok-dev", TargetPath: validChild},
	}, nil)
	require.NoError(t, winErr)
	require.Empty(t, winRes.Managed)
	require.Len(t, winRes.Warnings, 1)
}

func TestCleanupAllManagedSymlinksRemovesChildSymlinksSafely(t *testing.T) {
	wsRoot := t.TempDir()
	seedPath := filepath.Join(wsRoot, ".skills-seed")
	rootSkill := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	childSkill := filepath.Join(wsRoot, "backend", ".agents", "skills", "backend-dev")
	for _, dir := range []string{rootSkill, childSkill} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Skill\n"), 0o644))
	}

	res, err := SyncManagedChildSymlinks(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "backend-dev", TargetPath: childSkill},
	}, nil)
	require.NoError(t, err)
	require.Len(t, res.Managed, 1)

	manifestPath := ManifestPath(seedPath, "default")
	require.NoError(t, WriteManifestWithFiles(manifestPath, Manifest{
		OutputPath:           ".agents/skills/suite-workspace-dev",
		ManagedChildSymlinks: res.Managed,
	}, nil))

	warnings := CleanupAllManagedSymlinks(wsRoot, seedPath)
	require.Empty(t, warnings)
	_, err = os.Lstat(filepath.Join(wsRoot, ".agents", "skills", "backend-dev"))
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, filepath.Join(childSkill, "SKILL.md"), "real child skill must not be deleted on reset")
}

func TestDetachManagedSymlinkCoversManagedChildSymlinks(t *testing.T) {
	wsRoot := t.TempDir()
	seedPath := filepath.Join(wsRoot, ".skills-seed")
	oldRootSkill := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	childSkill := filepath.Join(wsRoot, "backend", ".agents", "skills", "backend-dev")
	for _, dir := range []string{oldRootSkill, childSkill} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	childOriginal := "---\nname: \"backend-dev\"\ndescription: \"child real skill\"\n---\n\n# Child Real Skill\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkill, "SKILL.md"), []byte(childOriginal), 0o644))

	// 先将子仓技能暴露至工作区根技能目录 .agents/skills/backend-dev 并登记进 manifest.ManagedChildSymlinks。
	childRes, err := SyncManagedChildSymlinks(wsRoot, oldRootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "backend-dev", TargetPath: childSkill},
	}, nil)
	require.NoError(t, err)
	require.Len(t, childRes.Managed, 1)

	manifestPath := ManifestPath(seedPath, "default")
	require.NoError(t, WriteManifestWithFiles(manifestPath, Manifest{
		OutputPath:           ".agents/skills/suite-workspace-dev",
		ManagedChildSymlinks: childRes.Managed,
	}, nil))

	// P1-1: 当工作区根技能改名为与已暴露子仓软链同名的 backend-dev 时，
	// SyncWithinRoot 必须先摘除该子仓受管软链再写入真实目录，绝不穿透覆盖子仓真实 SKILL.md。
	renamedRootSkill := filepath.Join(wsRoot, ".agents", "skills", "backend-dev")
	rootContent := "---\nname: \"backend-dev\"\ndescription: \"workspace root\"\n---\n\n# Workspace Root\n"
	require.NoError(t, SyncWithinRoot(wsRoot, renamedRootSkill, manifestPath, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte(rootContent), 0o644)
	}))

	info, err := os.Lstat(renamedRootSkill)
	require.NoError(t, err)
	require.Zero(t, info.Mode()&os.ModeSymlink, "renamed root output must be a real directory, not a symlink")
	require.True(t, info.IsDir())

	gotChild, err := os.ReadFile(filepath.Join(childSkill, "SKILL.md"))
	require.NoError(t, err)
	require.Equal(t, childOriginal, string(gotChild), "child repo real SKILL.md must remain untouched")
}

func TestSyncManagedChildSymlinksDoesNotAdoptUserManualSymlink(t *testing.T) {
	wsRoot := t.TempDir()
	rootSkill := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	childSkill := filepath.Join(wsRoot, "backend", ".agents", "skills", "backend-dev")
	for _, dir := range []string{rootSkill, childSkill} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("# Skill\n"), 0o644))
	}

	// 用户在无 manifest 记录时手工创建了指向同一子仓目标的软链。
	manualLink := filepath.Join(wsRoot, ".agents", "skills", "backend-dev")
	require.NoError(t, os.Symlink("../../backend/.agents/skills/backend-dev", manualLink))

	// 开启 expose_child_skills 时绝不静默收编用户手工软链。
	res, err := SyncManagedChildSymlinks(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "backend-dev", TargetPath: childSkill},
	}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Managed, "user manual symlink must never be adopted into ManagedChildSymlinks")
	require.Len(t, res.Warnings, 1)

	// 随后检查失步判定应为 false（不陷入循环），且关闭开关不会删除用户手工软链。
	manifest := &Manifest{ManagedChildSymlinks: res.Managed}
	require.False(t, ManagedChildSymlinksOutOfSync(wsRoot, rootSkill, nil, true, []ChildSymlinkSpec{
		{SkillName: "backend-dev", TargetPath: childSkill},
	}, manifest))
	_, err = SyncManagedChildSymlinks(wsRoot, rootSkill, nil, false, nil, res.Managed)
	require.NoError(t, err)
	_, err = os.Lstat(manualLink)
	require.NoError(t, err, "user manual symlink must remain intact after disabling expose_child_skills")
}

func TestSyncManagedSymlinksWindowsDegradedIdempotentAndPrunesEmptyDirs(t *testing.T) {
	projectRoot := t.TempDir()
	primary := filepath.Join(projectRoot, ".agents", "skills", "demo-dev")
	require.NoError(t, os.MkdirAll(primary, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(primary, "SKILL.md"), []byte("# Demo\n"), 0o644))

	origCreate := symlinkCreate
	symlinkCreate = func(_, _ string) error {
		return syscall.Errno(1314)
	}
	t.Cleanup(func() { symlinkCreate = origCreate })

	res, err := SyncManagedSymlinks(projectRoot, primary, []string{".claude/skills"}, nil)
	require.NoError(t, err)
	require.Empty(t, res.Managed)
	require.Len(t, res.Degraded, 1)
	require.Len(t, res.Warnings, 1)
	// 软链创建降级失败时不得遗留新建的空 .claude 目录。
	require.NoDirExists(t, filepath.Join(projectRoot, ".claude"))

	// 将 DegradedSymlinks 持久化入 manifest 后，再次检查 OutOfSync 必须返回 false（避免无限重生成循环）。
	manifest := &Manifest{
		OutputPath:       ".agents/skills/demo-dev",
		ManagedSymlinks:  res.Managed,
		DegradedSymlinks: res.Degraded,
	}
	require.False(t, ManagedSymlinksOutOfSync(projectRoot, primary, []string{".claude/skills"}, manifest))
}
