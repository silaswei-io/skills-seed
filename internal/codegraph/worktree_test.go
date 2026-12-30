package codegraph

import (
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = sanitizedGitEnv()
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v in %s failed: %s", args, dir, string(out))
	return string(out)
}

func initTestGitRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	runTestGit(t, dir, "init", "-b", "main")
	runTestGit(t, dir, "config", "user.name", "Test User")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}
	runTestGit(t, dir, "add", ".")
	runTestGit(t, dir, "commit", "-m", "init")
}

func requireBundleAvailable(t *testing.T) {
	t.Helper()
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
}

func TestResolveWorktreeFallbackNormalWorktreeAndStaleness(t *testing.T) {
	requireBundleAvailable(t)
	ctx := context.Background()

	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-repo")
	initTestGitRepo(t, mainRepo, map[string]string{
		"auth.go": "package auth\nfunc ValidateToken(tok string) bool { return tok != \"\" }\nfunc HandleLogin(tok string) bool { return ValidateToken(tok) }\n",
	})

	// 在主仓构建索引。
	_, err := Scan(ctx, mainRepo, []string{"auth.go"}, "embedded")
	require.NoError(t, err)

	// 创建隔离普通 Git worktree（缺失本地 .codegraph）。
	worktreeDir := filepath.Join(base, "wt-feature")
	runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/worktree", worktreeDir)
	require.NoDirExists(t, filepath.Join(worktreeDir, IndexDir))

	// 1. 主仓自身不属于 linked worktree，应返回 (nil, nil)。
	mainFB, err := ResolveWorktreeFallback(ctx, mainRepo)
	require.NoError(t, err)
	require.Nil(t, mainFB)

	// 2. 干净 worktree（同 HEAD、无脏文件）回退成功且不标记过期。
	fb, err := ResolveWorktreeFallback(ctx, worktreeDir)
	require.NoError(t, err)
	require.NotNil(t, fb)
	require.False(t, fb.Submodule)
	require.False(t, fb.HeadDiverged)
	require.Equal(t, 0, fb.DirtyCount)
	require.True(t, samePathString(mainRepo, fb.MainRoot))

	// 3. 在 worktree 产生未提交修改与未跟踪文件 -> DirtyCount 精确反映脏状态。
	require.NoError(t, os.WriteFile(filepath.Join(worktreeDir, "draft.go"), []byte("package auth\nfunc Draft() {}\n"), 0o644))
	fbDirty, err := ResolveWorktreeFallback(ctx, worktreeDir)
	require.NoError(t, err)
	require.False(t, fbDirty.HeadDiverged)
	require.Equal(t, 1, fbDirty.DirtyCount)

	// 4. 在 worktree 提交新 commit 形成 HEAD 分叉，同时保留另一个脏文件。
	runTestGit(t, worktreeDir, "add", "draft.go")
	runTestGit(t, worktreeDir, "commit", "-m", "diverge head")
	fbDiverged, err := ResolveWorktreeFallback(ctx, worktreeDir)
	require.NoError(t, err)
	require.True(t, fbDiverged.HeadDiverged)
	require.Equal(t, 0, fbDiverged.DirtyCount)

	require.NoError(t, os.WriteFile(filepath.Join(worktreeDir, "wip.go"), []byte("package auth\nfunc WIP() {}\n"), 0o644))
	fbBoth, err := ResolveWorktreeFallback(ctx, worktreeDir)
	require.NoError(t, err)
	require.True(t, fbBoth.HeadDiverged)
	require.Equal(t, 1, fbBoth.DirtyCount)

	// 5. 只读回退查询不创建 worktree .codegraph，且能正常查到主仓符号。
	raw, err := QueryReadOnly(ctx, fbBoth.MainRoot, "query", []string{"HandleLogin"}, "embedded")
	require.NoError(t, err)
	require.Contains(t, string(raw), "HandleLogin")
	require.NoDirExists(t, filepath.Join(worktreeDir, IndexDir))
}

func TestResolveWorktreeFallbackSubmoduleWorktrees(t *testing.T) {
	requireBundleAvailable(t)
	ctx := context.Background()

	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	initTestGitRepo(t, subOrigin, map[string]string{
		"cert.go": "package cert\nfunc SignLeaf() string { return \"ok\" }\nfunc IssueCert() string { return SignLeaf() }\n",
	})

	superRepo := filepath.Join(base, "super")
	initTestGitRepo(t, superRepo, map[string]string{
		"README.md": "# super\n",
	})
	runTestGit(t, superRepo, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "services/sub")
	runTestGit(t, superRepo, "commit", "-m", "add submodule")

	mainSub := filepath.Join(superRepo, "services", "sub")
	_, err := Scan(ctx, mainSub, []string{"cert.go"}, "embedded")
	require.NoError(t, err)

	// 场景 B：直接对 submodule 执行 git worktree add（core.worktree + .git/modules/services/sub/worktrees/...）。
	t.Run("direct submodule linked worktree", func(t *testing.T) {
		subWT := filepath.Join(base, "sub-direct-wt")
		runTestGit(t, mainSub, "worktree", "add", "-b", "feat/sub-direct", subWT)
		require.NoDirExists(t, filepath.Join(subWT, IndexDir))

		fb, err := ResolveWorktreeFallback(ctx, subWT)
		require.NoError(t, err)
		require.NotNil(t, fb)
		require.True(t, fb.Submodule)
		require.True(t, samePathString(mainSub, fb.MainRoot))

		raw, err := QueryReadOnly(ctx, fb.MainRoot, "query", []string{"IssueCert"}, "embedded")
		require.NoError(t, err)
		require.Contains(t, string(raw), "IssueCert")
		require.NoDirExists(t, filepath.Join(subWT, IndexDir))
	})

	// 场景 C：对 superproject 执行 git worktree add 并初始化 submodule（super-wt/services/sub）。
	t.Run("superproject worktree checked-out submodule", func(t *testing.T) {
		superWT := filepath.Join(base, "super-wt")
		runTestGit(t, superRepo, "worktree", "add", "-b", "feat/super-wt", superWT)
		runTestGit(t, superWT, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
		wtSub := filepath.Join(superWT, "services", "sub")
		require.NoDirExists(t, filepath.Join(wtSub, IndexDir))

		fb, err := ResolveWorktreeFallback(ctx, wtSub)
		require.NoError(t, err)
		require.NotNil(t, fb)
		require.True(t, fb.Submodule)
		require.True(t, samePathString(mainSub, fb.MainRoot))

		raw, err := QueryReadOnly(ctx, fb.MainRoot, "query", []string{"SignLeaf"}, "embedded")
		require.NoError(t, err)
		require.Contains(t, string(raw), "SignLeaf")
		require.NoDirExists(t, filepath.Join(wtSub, IndexDir))
	})
}

func TestResolveWorktreeFallbackMissingMainIndexError(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	mainRepo := filepath.Join(base, "main-no-index")
	initTestGitRepo(t, mainRepo, map[string]string{
		"main.go": "package main\nfunc Boot() {}\n",
	})

	wtDir := filepath.Join(base, "wt-no-index")
	runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/no-index", wtDir)

	fb, err := ResolveWorktreeFallback(ctx, wtDir)
	require.Nil(t, fb)
	require.ErrorIs(t, err, ErrWorktreeMainIndexNotFound)
	require.NoDirExists(t, filepath.Join(mainRepo, IndexDir))
	require.NoDirExists(t, filepath.Join(wtDir, IndexDir))
}

func TestResolveWorktreeFallbackBlocksSymlinkEscapesAndNonRegularDB(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on Windows")
	}
	ctx := context.Background()

	t.Run("main .codegraph directory is symlink escaping main root", func(t *testing.T) {
		base := t.TempDir()
		outside := filepath.Join(base, "outside-cg")
		require.NoError(t, os.MkdirAll(outside, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(outside, DatabaseFileName), []byte("fake"), 0o600))

		mainRepo := filepath.Join(base, "main")
		initTestGitRepo(t, mainRepo, map[string]string{"a.go": "package a\n"})
		require.NoError(t, os.Symlink(outside, filepath.Join(mainRepo, IndexDir)))

		wt := filepath.Join(base, "wt")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/sym1", wt)

		fb, err := ResolveWorktreeFallback(ctx, wt)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("main codegraph.db is symlink escaping main root", func(t *testing.T) {
		base := t.TempDir()
		outsideDB := filepath.Join(base, "secret.db")
		require.NoError(t, os.WriteFile(outsideDB, []byte("fake"), 0o600))

		mainRepo := filepath.Join(base, "main")
		initTestGitRepo(t, mainRepo, map[string]string{"a.go": "package a\n"})
		require.NoError(t, os.MkdirAll(filepath.Join(mainRepo, IndexDir), 0o755))
		require.NoError(t, os.Symlink(outsideDB, filepath.Join(mainRepo, IndexDir, DatabaseFileName)))

		wt := filepath.Join(base, "wt")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/sym2", wt)

		fb, err := ResolveWorktreeFallback(ctx, wt)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("main codegraph.db is a directory instead of regular file", func(t *testing.T) {
		base := t.TempDir()
		mainRepo := filepath.Join(base, "main")
		initTestGitRepo(t, mainRepo, map[string]string{"a.go": "package a\n"})
		require.NoError(t, os.MkdirAll(filepath.Join(mainRepo, IndexDir, DatabaseFileName), 0o755))

		wt := filepath.Join(base, "wt")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/dir-db", wt)

		fb, err := ResolveWorktreeFallback(ctx, wt)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("main codegraph.db-wal sidecar is a symlink", func(t *testing.T) {
		base := t.TempDir()
		outsideWal := filepath.Join(base, "evil-wal")
		require.NoError(t, os.WriteFile(outsideWal, []byte("wal"), 0o600))

		mainRepo := filepath.Join(base, "main")
		initTestGitRepo(t, mainRepo, map[string]string{"a.go": "package a\n"})
		require.NoError(t, os.MkdirAll(filepath.Join(mainRepo, IndexDir), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(mainRepo, IndexDir, DatabaseFileName), []byte("db"), 0o600))
		require.NoError(t, os.Symlink(outsideWal, filepath.Join(mainRepo, IndexDir, DatabaseFileName+"-wal")))

		wt := filepath.Join(base, "wt")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/sym-wal", wt)

		fb, err := ResolveWorktreeFallback(ctx, wt)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("worktree .git file replaced by symlink is rejected", func(t *testing.T) {
		base := t.TempDir()
		mainRepo := filepath.Join(base, "main")
		initTestGitRepo(t, mainRepo, map[string]string{"a.go": "package a\n"})
		require.NoError(t, os.MkdirAll(filepath.Join(mainRepo, IndexDir), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(mainRepo, IndexDir, DatabaseFileName), []byte("db"), 0o600))

		wt := filepath.Join(base, "wt")
		runTestGit(t, mainRepo, "worktree", "add", "-b", "feat/sym-git", wt)

		origGitFile := filepath.Join(wt, ".git")
		movedGitFile := filepath.Join(base, "real-git-pointer")
		data, err := os.ReadFile(origGitFile)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(movedGitFile, data, 0o600))
		require.NoError(t, os.Remove(origGitFile))
		require.NoError(t, os.Symlink(movedGitFile, origGitFile))

		fb, err := ResolveWorktreeFallback(ctx, wt)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("submodule core.worktree pointing through symlink outside superproject is rejected", func(t *testing.T) {
		base := t.TempDir()
		subOrigin := filepath.Join(base, "sub-origin")
		initTestGitRepo(t, subOrigin, map[string]string{"a.go": "package a\n"})
		superRepo := filepath.Join(base, "super")
		initTestGitRepo(t, superRepo, map[string]string{"README.md": "# super\n"})
		runTestGit(t, superRepo, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "sub")
		runTestGit(t, superRepo, "commit", "-m", "add sub")

		mainSub := filepath.Join(superRepo, "sub")
		subWT := filepath.Join(base, "sub-wt")
		runTestGit(t, mainSub, "worktree", "add", "-b", "feat/sub-escape", subWT)

		outside := filepath.Join(base, "outside-target")
		require.NoError(t, os.MkdirAll(filepath.Join(outside, IndexDir), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(outside, IndexDir, DatabaseFileName), []byte("db"), 0o600))
		evilLink := filepath.Join(superRepo, "evil-sub-link")
		require.NoError(t, os.Symlink(outside, evilLink))

		commonDir := filepath.Join(superRepo, ".git", "modules", "sub")
		runTestGit(t, superRepo, "--git-dir", commonDir, "config", "core.worktree", "../../../evil-sub-link")

		fb, err := ResolveWorktreeFallback(ctx, subWT)
		require.Nil(t, fb)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("local .codegraph symlink is rejected by HasLocalIndexDB", func(t *testing.T) {
		base := t.TempDir()
		outside := filepath.Join(base, "outside")
		require.NoError(t, os.MkdirAll(outside, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(outside, DatabaseFileName), []byte("db"), 0o600))

		repo := filepath.Join(base, "repo")
		require.NoError(t, os.MkdirAll(repo, 0o755))
		require.NoError(t, os.Symlink(outside, filepath.Join(repo, IndexDir)))

		has, err := HasLocalIndexDB(repo)
		require.False(t, has)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})
}

func TestQueryReadOnlyStrictlyZeroWritesOnReadOnlyMainIndex(t *testing.T) {
	requireBundleAvailable(t)
	ctx := context.Background()

	mainRepo := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(mainRepo, "service.go"), []byte("package svc\nfunc Helper() {}\nfunc Entry() { Helper() }\n"), 0o644))
	_, err := Scan(ctx, mainRepo, []string{"service.go"}, "embedded")
	require.NoError(t, err)

	cgDir := filepath.Join(mainRepo, IndexDir)
	dbPath := filepath.Join(cgDir, DatabaseFileName)
	// 删除 .gitignore 和 skills-seed.lock 以验证绝对只读查询绝不会重建它们。
	_ = os.Remove(filepath.Join(cgDir, ".gitignore"))
	_ = os.Remove(filepath.Join(cgDir, "skills-seed.lock"))
	_ = os.Remove(filepath.Join(cgDir, "navigation.json"))

	beforeEntries, err := os.ReadDir(cgDir)
	require.NoError(t, err)
	beforeNames := make([]string, 0, len(beforeEntries))
	for _, entry := range beforeEntries {
		beforeNames = append(beforeNames, entry.Name())
	}
	beforeBytes, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	beforeSum := sha256.Sum256(beforeBytes)

	// 在 Unix 上将主仓 .codegraph 目录与 codegraph.db 设为严格只读（0555 / 0444），物理验证零写入。
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Chmod(dbPath, 0o444))
		require.NoError(t, os.Chmod(cgDir, 0o555))
		defer func() {
			_ = os.Chmod(cgDir, 0o755)
			_ = os.Chmod(dbPath, 0o644)
		}()
	}

	raw, err := QueryReadOnly(ctx, mainRepo, "query", []string{"Entry"}, "embedded")
	require.NoError(t, err)
	require.Contains(t, string(raw), "Entry")

	// 校验 scan 动作在只读模式下被拒绝。
	_, err = QueryReadOnly(ctx, mainRepo, "scan", nil, "embedded")
	require.Error(t, err)

	afterEntries, err := os.ReadDir(cgDir)
	require.NoError(t, err)
	afterNames := make([]string, 0, len(afterEntries))
	for _, entry := range afterEntries {
		afterNames = append(afterNames, entry.Name())
	}
	require.Equal(t, beforeNames, afterNames, "read-only query must not create lock, .gitignore, -wal, or -shm files")

	afterBytes, err := os.ReadFile(dbPath)
	require.NoError(t, err)
	require.Equal(t, beforeSum, sha256.Sum256(afterBytes), "main codegraph.db content must remain byte-for-byte unchanged")
}

func TestSanitizedGitEnvFiltersConfigAndDiscoveryVars(t *testing.T) {
	injected := map[string]string{
		"GIT_DIR":                          "/tmp/evil-git",
		"GIT_WORK_TREE":                    "/tmp/evil-wt",
		"GIT_COMMON_DIR":                   "/tmp/evil-common",
		"GIT_INDEX_FILE":                   "/tmp/evil-index",
		"GIT_OBJECT_DIRECTORY":             "/tmp/evil-obj",
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": "/tmp/evil-alt",
		"GIT_CONFIG":                       "/tmp/evil-cfg",
		"GIT_CONFIG_GLOBAL":                "/tmp/evil-global",
		"GIT_CONFIG_SYSTEM":                "/tmp/evil-system",
		"GIT_CONFIG_NOSYSTEM":              "1",
		"GIT_CONFIG_PARAMETERS":            "'core.worktree=/tmp/evil'",
		"GIT_CONFIG_COUNT":                 "1",
		"GIT_CONFIG_KEY_0":                 "core.worktree",
		"GIT_CONFIG_VALUE_0":               "/tmp/evil",
		"GIT_CEILING_DIRECTORIES":          "/tmp",
		"GIT_DISCOVERY_ACROSS_FILESYSTEM":  "1",
		"GIT_PREFIX":                       "sub/",
	}
	for k, v := range injected {
		t.Setenv(k, v)
	}
	t.Setenv("SKILLS_SEED_TEST_KEEP", "ok")

	env := sanitizedGitEnv()
	seen := make(map[string]bool, len(env))
	for _, kv := range env {
		key := kv
		if eq := strings.IndexByte(kv, '='); eq >= 0 {
			key = kv[:eq]
		}
		seen[key] = true
	}
	for k := range injected {
		require.False(t, seen[k], "sanitizedGitEnv must strip %s", k)
	}
	require.True(t, seen["SKILLS_SEED_TEST_KEEP"])
}

func TestEnsureNoSymlinkSegmentsHandlesAliasPrefixAndBlocksInnerSymlink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink test requires POSIX")
	}
	base := t.TempDir()
	realRoot := filepath.Join(base, "private-root")
	aliasParent := filepath.Join(base, "alias-parent")
	require.NoError(t, os.MkdirAll(filepath.Join(realRoot, "repo", "pkg", "sub"), 0o755))
	require.NoError(t, os.Symlink(realRoot, aliasParent))

	canonRepo, err := filepath.EvalSymlinks(filepath.Join(realRoot, "repo"))
	require.NoError(t, err)
	aliasTarget := filepath.Join(aliasParent, "repo", "pkg", "sub")

	// 模拟 macOS /private/var (base) vs /var (target) 前缀差异，合法子路径必须通过。
	require.NoError(t, ensureNoSymlinkSegments(canonRepo, aliasTarget))
	rel, err := relativeWithinNoSymlink(canonRepo, aliasTarget)
	require.NoError(t, err)
	require.Equal(t, "pkg/sub", rel)

	// 根内中间段若为符号链接，即使经系统别名访问仍必须拒绝。
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(realRoot, "repo", "escape")))
	err = ensureNoSymlinkSegments(canonRepo, filepath.Join(aliasParent, "repo", "escape", "child"))
	require.ErrorIs(t, err, ErrWorktreeUnsafePath)
}

func TestUninitializedMainSubmoduleReturnsMainIndexNotFoundNotUnsafe(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	initTestGitRepo(t, subOrigin, map[string]string{"lib.go": "package lib\nfunc Lib() {}\n"})

	mainSuper := filepath.Join(base, "main-super")
	initTestGitRepo(t, mainSuper, map[string]string{"README.md": "# super\n"})
	runTestGit(t, mainSuper, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "libs/sub")
	runTestGit(t, mainSuper, "commit", "-m", "add submodule")

	wtSuper := filepath.Join(base, "wt-super")
	runTestGit(t, mainSuper, "worktree", "add", "-b", "feat/sub-uninit", wtSuper)
	runTestGit(t, wtSuper, "-c", "protocol.file.allow=always", "submodule", "update", "--init")

	// 模拟主仓 submodule 未初始化（仅保留空目录、不含 .git）。
	mainSubDir := filepath.Join(mainSuper, "libs", "sub")
	require.NoError(t, os.RemoveAll(mainSubDir))
	require.NoError(t, os.MkdirAll(mainSubDir, 0o755))

	wtSubDir := filepath.Join(wtSuper, "libs", "sub")
	_, err := ResolveWorktreeFallback(ctx, wtSubDir)
	require.ErrorIs(t, err, ErrWorktreeMainIndexNotFound, "uninitialized main submodule must return ErrWorktreeMainIndexNotFound, not ErrWorktreeUnsafePath")
	require.NotErrorIs(t, err, ErrWorktreeUnsafePath)
}

func TestUninitializedWorktreeSubmoduleAndOrphanBranchStaleness(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	initTestGitRepo(t, subOrigin, map[string]string{"lib.go": "package lib\nfunc Lib() {}\n"})

	mainSuper := filepath.Join(base, "main-super")
	initTestGitRepo(t, mainSuper, map[string]string{"README.md": "# super\n"})
	runTestGit(t, mainSuper, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "libs/sub")
	runTestGit(t, mainSuper, "commit", "-m", "add submodule")

	// 在 superproject worktree 中故意不初始化 submodule（wtSuper/libs/sub 为空目录）。
	wtSuper := filepath.Join(base, "wt-super")
	runTestGit(t, mainSuper, "worktree", "add", "-b", "feat/uninit-wt-sub", wtSuper)
	wtSubDir := filepath.Join(wtSuper, "libs", "sub")
	mainSubDir := filepath.Join(mainSuper, "libs", "sub")

	diverged, _ := inspectWorktreeStaleness(ctx, wtSubDir, mainSubDir)
	require.False(t, diverged, "uninitialized worktree submodule matching superproject gitlink commit must not falsely report HeadDiverged")

	// orphan 分支（无 HEAD 提交）必须视为 HeadDiverged=true。
	orphanWT := filepath.Join(base, "wt-orphan")
	runTestGit(t, mainSuper, "worktree", "add", "--orphan", "-b", "orphan-branch", orphanWT)
	orphanDiverged, _ := inspectWorktreeStaleness(ctx, orphanWT, mainSuper)
	require.True(t, orphanDiverged, "orphan branch without HEAD must report HeadDiverged=true")
}

func TestDirectWorktreeOfSubmoduleInsideSuperprojectWorktreeChainsToMain(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	initTestGitRepo(t, subOrigin, map[string]string{"lib.go": "package lib\nfunc Chained() {}\n"})

	mainSuper := filepath.Join(base, "main-super")
	initTestGitRepo(t, mainSuper, map[string]string{"README.md": "# super\n"})
	runTestGit(t, mainSuper, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "libs/sub")
	runTestGit(t, mainSuper, "commit", "-m", "add submodule")

	// 1. 先建 superproject linked worktree 并初始化其中的 submodule。
	wtSuper := filepath.Join(base, "wt-super")
	runTestGit(t, mainSuper, "worktree", "add", "-b", "feat/super-wt", wtSuper)
	runTestGit(t, wtSuper, "-c", "protocol.file.allow=always", "submodule", "update", "--init")

	// 2. 再从 superproject worktree 内的 submodule 创建直接 linked worktree。
	wtSubDirect := filepath.Join(base, "wt-sub-direct")
	runTestGit(t, filepath.Join(wtSuper, "libs", "sub"), "worktree", "add", "-b", "feat/sub-direct", wtSubDirect)

	link, err := ResolveWorktreeLink(ctx, wtSubDirect)
	require.NoError(t, err)
	require.NotNil(t, link)
	require.True(t, link.Submodule)
	require.True(t, samePathString(filepath.Join(mainSuper, "libs", "sub"), link.MainRoot),
		"direct worktree of submodule inside superproject worktree should chain to main superproject submodule, got %s", link.MainRoot)
}

func TestSceneCInitializedSubmoduleAndChainedWorktreeDetectHeadDiverged(t *testing.T) {
	requireBundleAvailable(t)
	ctx := context.Background()
	base := t.TempDir()
	subOrigin := filepath.Join(base, "sub-origin")
	initTestGitRepo(t, subOrigin, map[string]string{
		"pkg/lib.go": "package pkg\nfunc SubEntry() {}\n",
	})

	mainSuper := filepath.Join(base, "main-super")
	initTestGitRepo(t, mainSuper, map[string]string{"README.md": "# super\n"})
	runTestGit(t, mainSuper, "-c", "protocol.file.allow=always", "submodule", "add", subOrigin, "libs/sub")
	runTestGit(t, mainSuper, "commit", "-m", "add submodule")

	mainSub := filepath.Join(mainSuper, "libs", "sub")
	_, err := Scan(ctx, mainSub, []string{"pkg/lib.go"}, "embedded")
	require.NoError(t, err)

	// Scene C: superproject linked worktree 内已初始化 submodule。
	wtSuper := filepath.Join(base, "wt-super")
	runTestGit(t, mainSuper, "worktree", "add", "-b", "feat/scene-c", wtSuper)
	runTestGit(t, wtSuper, "-c", "protocol.file.allow=always", "submodule", "update", "--init")
	wtSub := filepath.Join(wtSuper, "libs", "sub")

	// 初始同 HEAD -> HeadDiverged == false。
	fbSame, err := ResolveWorktreeFallback(ctx, wtSub)
	require.NoError(t, err)
	require.NotNil(t, fbSame)
	require.False(t, fbSame.HeadDiverged)

	// R2-P1-2: 在 Scene C submodule 中新增提交形成 HEAD 分叉 -> 必须准确上报 HeadDiverged == true（含子目录）。
	runTestGit(t, wtSub, "config", "user.name", "Test User")
	runTestGit(t, wtSub, "config", "user.email", "test@example.com")
	require.NoError(t, os.WriteFile(filepath.Join(wtSub, "pkg", "extra.go"), []byte("package pkg\nfunc Extra() {}\n"), 0o644))
	runTestGit(t, wtSub, "add", ".")
	runTestGit(t, wtSub, "commit", "-m", "diverge scene c submodule")

	fbDiverged, err := ResolveWorktreeFallback(ctx, wtSub)
	require.NoError(t, err)
	require.NotNil(t, fbDiverged)
	require.True(t, fbDiverged.HeadDiverged, "Scene C initialized submodule with diverged commit must report HeadDiverged=true")

	divergedSubdir, _ := inspectWorktreeStaleness(ctx, filepath.Join(wtSub, "pkg"), filepath.Join(mainSub, "pkg"))
	require.True(t, divergedSubdir, "Scene C submodule subdirectory with diverged commit must report HeadDiverged=true")

	// 链式 submodule 直接 worktree 同样必须检测 HEAD 分叉。
	wtSubDirect := filepath.Join(base, "wt-sub-direct")
	runTestGit(t, wtSub, "worktree", "add", "-b", "feat/chained-diverge", wtSubDirect)
	fbChained, err := ResolveWorktreeFallback(ctx, wtSubDirect)
	require.NoError(t, err)
	require.NotNil(t, fbChained)
	require.True(t, fbChained.HeadDiverged, "chained submodule worktree with diverged HEAD must report HeadDiverged=true")
}
