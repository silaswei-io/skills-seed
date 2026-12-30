package runtimeclean

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRuntimeLifecycle(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	runtimePath := filepath.Join(seedPath, "runtime")
	require.Equal(t, runtimePath, Path(seedPath))

	exists, err := Exists(seedPath)
	require.NoError(t, err)
	require.False(t, exists)

	require.NoError(t, os.MkdirAll(runtimePath, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(runtimePath, "run.log"), []byte("log"), 0o644))
	exists, err = Exists(seedPath)
	require.NoError(t, err)
	require.True(t, exists)

	require.NoError(t, Clear(seedPath))
	require.NoDirExists(t, runtimePath)
	require.NoError(t, Clear(seedPath))
}

func TestExistsReturnsFalseForRuntimeFile(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	require.NoError(t, os.MkdirAll(seedPath, 0o755))
	require.NoError(t, os.WriteFile(Path(seedPath), []byte("file"), 0o644))

	exists, err := Exists(seedPath)
	require.NoError(t, err)
	require.False(t, exists)
}

func TestClearRejectsEmptySeedPathAndSymlinks(t *testing.T) {
	// 1. 空 seedPath 必须返回错误，绝不误删当前工作目录下的 runtime/。
	cwd := t.TempDir()
	cwdRuntime := filepath.Join(cwd, "runtime")
	require.NoError(t, os.MkdirAll(cwdRuntime, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(cwdRuntime, "keep.txt"), []byte("keep"), 0o644))
	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(cwd))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	require.Error(t, Clear(""))
	require.Error(t, Clear("   "))
	require.Error(t, Clear("."))
	require.Error(t, Clear(cwd))
	require.FileExists(t, filepath.Join(cwdRuntime, "keep.txt"))

	// 1b. 全局配置目录 ~/.skills-seed / SKILLS_SEED_HOME 绝不允许清理。
	globalHome := filepath.Join(t.TempDir(), ".skills-seed")
	globalRuntime := filepath.Join(globalHome, "runtime")
	require.NoError(t, os.MkdirAll(globalRuntime, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(globalRuntime, "auth.tmp"), []byte("keep"), 0o644))
	t.Setenv("SKILLS_SEED_HOME", globalHome)
	require.Error(t, Clear(globalHome))
	require.FileExists(t, filepath.Join(globalRuntime, "auth.tmp"))

	// 2. .skills-seed 本身为外部符号链接时拒绝删除外部目录。
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside")
	outsideRuntime := filepath.Join(outside, "runtime")
	require.NoError(t, os.MkdirAll(outsideRuntime, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outsideRuntime, "precious.txt"), []byte("ok"), 0o644))

	repo := filepath.Join(parent, "repo")
	require.NoError(t, os.MkdirAll(repo, 0o755))
	linkedSeed := filepath.Join(repo, ".skills-seed")
	require.NoError(t, os.Symlink(outside, linkedSeed))

	require.Error(t, Clear(linkedSeed))
	require.FileExists(t, filepath.Join(outsideRuntime, "precious.txt"))

	// 3. .skills-seed/runtime 为符号链接时拒绝删除外部目录。
	repo2 := filepath.Join(parent, "repo2")
	seed2 := filepath.Join(repo2, ".skills-seed")
	require.NoError(t, os.MkdirAll(seed2, 0o755))
	require.NoError(t, os.Symlink(outsideRuntime, filepath.Join(seed2, "runtime")))

	require.Error(t, Clear(seed2))
	require.FileExists(t, filepath.Join(outsideRuntime, "precious.txt"))
}
