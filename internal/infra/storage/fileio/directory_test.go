package fileio

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/stretchr/testify/require"
)

func TestReplaceDirKeepsExistingTreeWhenBuildFails(t *testing.T) {
	target := filepath.Join(t.TempDir(), "output")
	require.NoError(t, os.MkdirAll(target, 0o755))
	oldPath := filepath.Join(target, "old.txt")
	require.NoError(t, os.WriteFile(oldPath, []byte("old"), 0o644))

	err := ReplaceDir(target, func(staging string) error {
		require.NoError(t, os.WriteFile(filepath.Join(staging, "partial.txt"), []byte("partial"), 0o644))
		return errors.New("build failed")
	})

	require.Error(t, err)
	content, readErr := os.ReadFile(oldPath)
	require.NoError(t, readErr)
	require.Equal(t, "old", string(content))
	require.NoFileExists(t, filepath.Join(target, "partial.txt"))
}

func TestReplaceDirPublishesCompleteTree(t *testing.T) {
	target := filepath.Join(t.TempDir(), "output")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "retired.txt"), []byte("old"), 0o644))

	err := ReplaceDir(target, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "current.txt"), []byte("new"), 0o644)
	})

	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(target, "retired.txt"))
	require.FileExists(t, filepath.Join(target, "current.txt"))
	info, statErr := os.Stat(target)
	require.NoError(t, statErr)
	require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}

func TestReplaceDirRecoversInterruptedBackup(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "output")
	backup := backupPath(target)
	staging := filepath.Join(parent, ".output-staging-123456789")
	require.NoError(t, os.MkdirAll(backup, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backup, "old.txt"), []byte("old"), 0o644))
	require.NoError(t, os.MkdirAll(staging, 0o755))
	lockFile, err := lockPath(target)
	require.NoError(t, err)
	require.NoError(t, saveDirectoryTransaction(lockFile+".transaction.json", directoryTransaction{
		Target: target, Staging: staging, Backup: backup, HadTarget: true,
	}))

	err = ReplaceDir(target, func(staging string) error { return errors.New("stop after recovery") })

	require.Error(t, err)
	require.FileExists(t, filepath.Join(target, "old.txt"))
	require.NoDirExists(t, backup)
}

func TestReplaceDirFinishesInterruptedPublish(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "output")
	backup := backupPath(target)
	staging := filepath.Join(parent, ".output-staging-123456789")
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "new.txt"), []byte("new"), 0o644))
	require.NoError(t, os.MkdirAll(backup, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backup, "old.txt"), []byte("old"), 0o644))
	lockFile, err := lockPath(target)
	require.NoError(t, err)
	require.NoError(t, saveDirectoryTransaction(lockFile+".transaction.json", directoryTransaction{
		Target: target, Staging: staging, Backup: backup, HadTarget: true,
	}))

	err = ReplaceDir(target, func(staging string) error { return errors.New("stop after recovery") })

	require.Error(t, err)
	require.FileExists(t, filepath.Join(target, "new.txt"))
	require.NoDirExists(t, backup)
}

func TestReplaceDirOnlyRemovesRecordedStagingDirectory(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "output")
	stale := filepath.Join(parent, ".output-staging-123456789")
	unrelated := filepath.Join(parent, ".output-staging-987654321")
	require.NoError(t, os.MkdirAll(stale, 0o755))
	require.NoError(t, os.MkdirAll(unrelated, 0o755))
	lockFile, err := lockPath(target)
	require.NoError(t, err)
	require.NoError(t, saveDirectoryTransaction(lockFile+".transaction.json", directoryTransaction{
		Target: target, Staging: stale, Backup: backupPath(target),
	}))

	err = ReplaceDir(target, func(staging string) error { return errors.New("stop after cleanup") })

	require.Error(t, err)
	require.NoDirExists(t, stale)
	require.DirExists(t, unrelated)
}

func TestReplaceDirPreservesUnownedBackup(t *testing.T) {
	require.NoError(t, i18n.Init(i18n.LocaleEnglish))
	parent := t.TempDir()
	target := filepath.Join(parent, "output")
	backup := backupPath(target)
	require.NoError(t, os.MkdirAll(target, 0o755))
	require.NoError(t, os.MkdirAll(backup, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backup, "user.txt"), []byte("user data"), 0o644))

	err := ReplaceDir(target, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "new.txt"), []byte("new"), 0o644)
	})

	require.ErrorContains(t, err, "backup path already exists")
	require.FileExists(t, filepath.Join(backup, "user.txt"))
}

func TestReplaceDirSerializesSameTarget(t *testing.T) {
	target := filepath.Join(t.TempDir(), "output")
	var active int32
	var maxActive int32
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- ReplaceDir(target, func(staging string) error {
				current := atomic.AddInt32(&active, 1)
				for {
					previous := atomic.LoadInt32(&maxActive)
					if current <= previous || atomic.CompareAndSwapInt32(&maxActive, previous, current) {
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
				atomic.AddInt32(&active, -1)
				return os.WriteFile(filepath.Join(staging, "complete.txt"), []byte("complete"), 0o644)
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	require.Equal(t, int32(1), maxActive)
	require.FileExists(t, filepath.Join(target, "complete.txt"))
}

func TestReplaceDirValidatesAgainBeforePublish(t *testing.T) {
	target := filepath.Join(t.TempDir(), "output")
	var calls int
	err := ReplaceDirWithOptions(target, ReplaceDirOptions{
		Mode: 0o755,
		Validate: func() error {
			calls++
			if calls == 2 {
				return errors.New("boundary changed")
			}
			return nil
		},
	}, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "new.txt"), []byte("new"), 0o644)
	})

	require.Error(t, err)
	require.Equal(t, 2, calls)
	require.NoDirExists(t, target)
}

func TestSyncDirPreservesUnmanagedFilesAndRollsBackOnWriteFailure(t *testing.T) {
	target := filepath.Join(t.TempDir(), "output")
	require.NoError(t, os.MkdirAll(filepath.Join(target, "locked"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(target, "a.txt"), []byte("original-a"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(target, "user-note.md"), []byte("keep-me"), 0o644))

	// 将 locked 目录设为只读，使第二个文件写入失败，触发已写入文件 a.txt 的回滚。
	lockedDir := filepath.Join(target, "locked")
	require.NoError(t, os.Chmod(lockedDir, 0o555))
	t.Cleanup(func() { _ = os.Chmod(lockedDir, 0o755) })

	err := SyncDirWithOptions(target, SyncDirOptions{
		Mode:         0o755,
		ManagedFiles: []string{"a.txt"},
	}, func(staging string) error {
		if err := os.WriteFile(filepath.Join(staging, "a.txt"), []byte("updated-a"), 0o644); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Join(staging, "locked"), 0o755); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(staging, "locked", "b.txt"), []byte("new-b"), 0o644)
	})
	require.Error(t, err)

	// a.txt 必须回滚为原始版本，且用户自定义文件保持完好。
	gotA, readErr := os.ReadFile(filepath.Join(target, "a.txt"))
	require.NoError(t, readErr)
	require.Equal(t, "original-a", string(gotA))

	gotUser, readErr := os.ReadFile(filepath.Join(target, "user-note.md"))
	require.NoError(t, readErr)
	require.Equal(t, "keep-me", string(gotUser))
}

func TestSyncDirRejectsUnmanagedNonDirectoryTarget(t *testing.T) {
	parent := t.TempDir()
	fileTarget := filepath.Join(parent, "user-file.md")
	require.NoError(t, os.WriteFile(fileTarget, []byte("important user doc"), 0o644))

	err := SyncDirWithOptions(fileTarget, SyncDirOptions{Mode: 0o755}, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("skill"), 0o644)
	})
	require.Error(t, err)
	require.ErrorContains(t, err, "unmanaged non-directory target")

	content, readErr := os.ReadFile(fileTarget)
	require.NoError(t, readErr)
	require.Equal(t, "important user doc", string(content))

	// 符号链接目标同样受保护，不得被直接 os.Remove。
	linkTarget := filepath.Join(parent, "user-symlink")
	require.NoError(t, os.Symlink(fileTarget, linkTarget))
	err = SyncDirWithOptions(linkTarget, SyncDirOptions{Mode: 0o755}, func(staging string) error {
		return os.WriteFile(filepath.Join(staging, "SKILL.md"), []byte("skill"), 0o644)
	})
	require.Error(t, err)
	info, statErr := os.Lstat(linkTarget)
	require.NoError(t, statErr)
	require.NotZero(t, info.Mode()&os.ModeSymlink)
}

func TestSaveManagedFilesStatePropagatesWriteError(t *testing.T) {
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	require.NoError(t, os.WriteFile(blockerFile, []byte("file"), 0o644))
	err := saveManagedFilesState(filepath.Join(blockerFile, "managed.json"), []string{"SKILL.md"})
	require.Error(t, err)
}
