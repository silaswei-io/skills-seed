package fileio

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/gofrs/flock"
	"github.com/silaswei-io/skills-seed/internal/i18n"
)

const (
	// lockDirMode 是跨进程目录替换锁的目录权限，仅允许当前用户访问锁文件。
	lockDirMode os.FileMode = 0o700
)

// ReplaceDirOptions 配置目录替换的权限和发布前边界复检。
type ReplaceDirOptions struct {
	Mode     os.FileMode
	Validate func() error
}

type directoryTransaction struct {
	Target    string `json:"target"`
	Staging   string `json:"staging"`
	Backup    string `json:"backup"`
	HadTarget bool   `json:"had_target"`
}

// ReplaceDir 在同级临时目录完成构建，再替换目标目录；发布失败时恢复旧目录。
func ReplaceDir(target string, build func(staging string) error) error {
	return ReplaceDirWithOptions(target, ReplaceDirOptions{Mode: 0o755}, build)
}

// ReplaceDirWithOptions 使用目标锁和持久化事务记录执行目录替换。
func ReplaceDirWithOptions(target string, opts ReplaceDirOptions, build func(staging string) error) error {
	if build == nil {
		return fmt.Errorf("%s", i18n.Get("DirectoryBuilderMissing"))
	}
	if opts.Mode.Perm() == 0 {
		return fmt.Errorf("%s", i18n.Get("DirectoryModeRequired"))
	}
	target, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		return err
	}
	parent, transactionFile, unlock, err := prepareDirectoryReplacement(target, opts.Validate)
	if err != nil {
		return err
	}
	defer unlock()

	backup := backupPath(target)
	if err := ensureBackupPathAvailable(backup); err != nil {
		return err
	}
	targetExists, err := directoryExists(target)
	if err != nil {
		return err
	}

	staging, err := os.MkdirTemp(parent, "."+filepath.Base(target)+"-staging-*")
	if err != nil {
		return err
	}
	tx := directoryTransaction{
		Target:    target,
		Staging:   staging,
		Backup:    backup,
		HadTarget: targetExists,
	}
	if err := saveDirectoryTransaction(transactionFile, tx); err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	cleanupBeforePublish := true
	defer func() {
		if cleanupBeforePublish {
			_ = os.RemoveAll(staging)
			_ = os.Remove(transactionFile)
		}
	}()

	if err := os.Chmod(staging, opts.Mode.Perm()); err != nil {
		return err
	}
	if err := build(staging); err != nil {
		return err
	}
	if err := validateDirectoryTarget(opts.Validate); err != nil {
		return err
	}

	cleanupBeforePublish = false
	if err := publishDirectoryTransaction(tx); err != nil {
		return err
	}
	if err := removeCommittedDirectoryTransaction(transactionFile); err != nil {
		return err
	}
	return nil
}

func prepareDirectoryReplacement(target string, validate func() error) (string, string, func(), error) {
	parent := filepath.Dir(target)
	if err := validateDirectoryTarget(validate); err != nil {
		return "", "", func() {}, err
	}
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", "", func() {}, err
	}
	lockFile, err := lockPath(target)
	if err != nil {
		return "", "", func() {}, err
	}
	if err := os.MkdirAll(filepath.Dir(lockFile), lockDirMode); err != nil {
		return "", "", func() {}, err
	}
	lock := flock.New(lockFile)
	if err := lock.Lock(); err != nil {
		return "", "", func() {}, fmt.Errorf("%s: %w", i18n.Get("DirectoryLockTargetFailed"), err)
	}
	unlock := func() { _ = lock.Unlock() }
	transactionFile := lockFile + ".transaction.json"
	if err := validateDirectoryTarget(validate); err != nil {
		unlock()
		return "", "", func() {}, err
	}
	if err := recoverDirectoryTransaction(target, transactionFile); err != nil {
		unlock()
		return "", "", func() {}, err
	}
	return parent, transactionFile, unlock, nil
}

func ensureBackupPathAvailable(backup string) error {
	if _, err := os.Lstat(backup); err == nil {
		return fmt.Errorf("%s", i18n.GetWithParams("DirectoryBackupPathExists", map[string]interface{}{"Path": backup}))
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

func directoryExists(path string) (bool, error) {
	if _, err := os.Lstat(path); err == nil {
		return true, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	return false, nil
}

func publishDirectoryTransaction(tx directoryTransaction) error {
	if tx.HadTarget {
		if err := os.Rename(tx.Target, tx.Backup); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("DirectoryBackupFailed"), err)
		}
	}
	if err := os.Rename(tx.Staging, tx.Target); err != nil {
		return rollbackDirectoryPublish(tx, err)
	}
	if tx.HadTarget {
		if err := os.RemoveAll(tx.Backup); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("DirectoryRemoveBackupFailed"), err)
		}
	}
	return nil
}

func rollbackDirectoryPublish(tx directoryTransaction, publishErr error) error {
	if !tx.HadTarget {
		return fmt.Errorf("%s: %w", i18n.Get("DirectoryPublishFailed"), publishErr)
	}
	if rollbackErr := os.Rename(tx.Backup, tx.Target); rollbackErr != nil {
		return errors.Join(
			fmt.Errorf("%s: %w", i18n.Get("DirectoryPublishFailed"), publishErr),
			fmt.Errorf("%s: %w", i18n.Get("DirectoryRestoreFailed"), rollbackErr),
		)
	}
	return fmt.Errorf("%s: %w", i18n.Get("DirectoryPublishFailed"), publishErr)
}

func removeCommittedDirectoryTransaction(transactionFile string) error {
	if err := os.Remove(transactionFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", i18n.Get("DirectoryRemoveTransactionFailed"), err)
	}
	return nil
}

func recoverDirectoryTransaction(target, transactionFile string) error {
	tx, err := loadDirectoryTransaction(transactionFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := validateDirectoryTransaction(target, tx); err != nil {
		return err
	}
	_, targetErr := os.Lstat(target)
	_, backupErr := os.Lstat(tx.Backup)
	if targetErr != nil && !os.IsNotExist(targetErr) {
		return targetErr
	}
	if backupErr != nil && !os.IsNotExist(backupErr) {
		return backupErr
	}
	if tx.HadTarget {
		switch {
		case os.IsNotExist(targetErr) && backupErr == nil:
			if err := os.Rename(tx.Backup, target); err != nil {
				return fmt.Errorf("%s: %w", i18n.Get("DirectoryRestoreInterruptedFailed"), err)
			}
		case targetErr == nil && backupErr == nil:
			if err := os.RemoveAll(tx.Backup); err != nil {
				return fmt.Errorf("%s: %w", i18n.Get("DirectoryRemoveCommittedBackupFailed"), err)
			}
		case os.IsNotExist(targetErr) && os.IsNotExist(backupErr):
			return fmt.Errorf("%s", i18n.GetWithParams("DirectoryTransactionLostTarget", map[string]interface{}{"Path": target}))
		}
	}
	if err := os.RemoveAll(tx.Staging); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("DirectoryRemoveStagingFailed"), err)
	}
	if err := os.Remove(transactionFile); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%s: %w", i18n.Get("DirectoryRemoveRecoveredTransactionFailed"), err)
	}
	return nil
}

func saveDirectoryTransaction(path string, tx directoryTransaction) error {
	data, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, data, 0o600)
}

func loadDirectoryTransaction(path string) (directoryTransaction, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return directoryTransaction{}, err
	}
	var tx directoryTransaction
	if err := json.Unmarshal(data, &tx); err != nil {
		return directoryTransaction{}, fmt.Errorf("%s: %w", i18n.Get("DirectoryParseTransactionFailed"), err)
	}
	return tx, nil
}

func validateDirectoryTransaction(target string, tx directoryTransaction) error {
	if tx.Target != target || tx.Backup != backupPath(target) {
		return fmt.Errorf("%s", i18n.GetWithParams("DirectoryTransactionTargetMismatch", map[string]interface{}{"Path": target}))
	}
	stagingParent := filepath.Dir(tx.Staging)
	stagingPrefix := "." + filepath.Base(target) + "-staging-"
	if stagingParent != filepath.Dir(target) || !strings.HasPrefix(filepath.Base(tx.Staging), stagingPrefix) {
		return fmt.Errorf("%s", i18n.GetWithParams("DirectoryInvalidStagingPath", map[string]interface{}{"Path": tx.Staging}))
	}
	return nil
}

func validateDirectoryTarget(validate func() error) error {
	if validate == nil {
		return nil
	}
	if err := validate(); err != nil {
		return fmt.Errorf("%s: %w", i18n.Get("DirectoryValidateTargetFailed"), err)
	}
	return nil
}

func lockPath(target string) (string, error) {
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	if resolvedParent, resolveErr := filepath.EvalSymlinks(filepath.Dir(absTarget)); resolveErr == nil {
		absTarget = filepath.Join(resolvedParent, filepath.Base(absTarget))
	}
	cacheDir, err := os.UserCacheDir()
	lockDir := writableLockDir(cacheDir, err)
	sum := sha256.Sum256([]byte(filepath.Clean(absTarget)))
	return filepath.Join(lockDir, hex.EncodeToString(sum[:])+".lock"), nil
}

func writableLockDir(userCacheDir string, userCacheErr error) string {
	if userCacheErr == nil && userCacheDir != "" {
		lockDir := filepath.Join(userCacheDir, "skills-seed", "locks")
		if ensureWritableDir(lockDir) == nil {
			return lockDir
		}
	}
	return filepath.Join(os.TempDir(), "skills-seed", "locks")
}

func ensureWritableDir(path string) error {
	if err := os.MkdirAll(path, lockDirMode); err != nil {
		return err
	}
	probe, err := os.CreateTemp(path, ".write-check-")
	if err != nil {
		return err
	}
	name := probe.Name()
	closeErr := probe.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return closeErr
	}
	return removeErr
}

func backupPath(target string) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".backup")
}

// SyncDirOptions 配置增量同步目录的权限、边界校验与受管文件清理范围。
// 严禁无差别删除目标目录下未受管的用户自定义文件。
type SyncDirOptions struct {
	Mode            os.FileMode
	Validate        func() error
	ManagedFiles    []string              // 上一次发布托管的相对路径列表，仅允许清理在此清单中的过期文件
	IsLegacyManaged func(rel string) bool // 可选：识别无清单历史版本遗留的受管哈希碎片文件
}

// SyncDirWithOptions 在 staging 目录完整构建并通过校验后，增量同步到目标目录：
// - 目标目录不存在时直接原子 rename 发布；
// - 目标目录已存在时仅更新字节内容变化的文件，保留未变文件不动；
// - 安全处理文件与目录类型互换（避免 ENOTDIR/EISDIR），写失败时回滚已改文件；
// - 仅清理受管清单或明确历史受管碎片中的过期文件，绝不误删用户自定义文件。
func SyncDirWithOptions(target string, opts SyncDirOptions, build func(staging string) error) error {
	if build == nil {
		return fmt.Errorf("%s", i18n.Get("DirectoryBuilderMissing"))
	}
	if opts.Mode.Perm() == 0 {
		return fmt.Errorf("%s", i18n.Get("DirectoryModeRequired"))
	}
	target, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		return err
	}
	parent, transactionFile, unlock, err := prepareDirectoryReplacement(target, opts.Validate)
	if err != nil {
		return err
	}
	defer unlock()
	managedStateFile := strings.TrimSuffix(transactionFile, ".transaction.json") + ".managed.json"

	targetExists, err := directoryExists(target)
	if err != nil {
		return err
	}

	combinedOpts := opts
	if persisted := loadManagedFilesState(managedStateFile); len(persisted) > 0 {
		combinedOpts.ManagedFiles = append(append([]string(nil), opts.ManagedFiles...), persisted...)
	}

	if targetExists {
		info, statErr := os.Lstat(target)
		if statErr != nil {
			return statErr
		}
		if !info.IsDir() && !isTopLevelTargetManaged(combinedOpts) {
			return fmt.Errorf("cannot replace unmanaged non-directory target %q with directory", target)
		}
	}

	staging, err := os.MkdirTemp(parent, "."+filepath.Base(target)+"-staging-*")
	if err != nil {
		return err
	}
	cleanupStaging := true
	defer func() {
		if cleanupStaging {
			_ = os.RemoveAll(staging)
		}
	}()

	if err := os.Chmod(staging, opts.Mode.Perm()); err != nil {
		return err
	}
	if err := build(staging); err != nil {
		return err
	}
	if err := validateDirectoryTarget(opts.Validate); err != nil {
		return err
	}

	if !targetExists {
		stagedPaths, listErr := listRegularRelativeFiles(staging)
		if listErr != nil {
			return listErr
		}
		if err := os.Rename(staging, target); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("DirectoryPublishFailed"), err)
		}
		cleanupStaging = false
		if err := saveManagedFilesState(managedStateFile, stagedPaths); err != nil {
			return err
		}
		return nil
	}

	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		if !isTopLevelTargetManaged(combinedOpts) {
			return fmt.Errorf("cannot replace unmanaged non-directory target %q with directory", target)
		}
		stagedPaths, listErr := listRegularRelativeFiles(staging)
		if listErr != nil {
			return listErr
		}
		if err := os.Remove(target); err != nil {
			return err
		}
		if err := os.Rename(staging, target); err != nil {
			return fmt.Errorf("%s: %w", i18n.Get("DirectoryPublishFailed"), err)
		}
		cleanupStaging = false
		if err := saveManagedFilesState(managedStateFile, stagedPaths); err != nil {
			return err
		}
		return nil
	}

	writtenPaths, err := syncDirectoryContents(staging, target, combinedOpts)
	if err != nil {
		return err
	}
	if err := saveManagedFilesState(managedStateFile, writtenPaths); err != nil {
		return err
	}
	return nil
}

func isTopLevelTargetManaged(opts SyncDirOptions) bool {
	for _, raw := range opts.ManagedFiles {
		cleaned := strings.TrimSpace(raw)
		if cleaned == "." {
			return true
		}
	}
	return opts.IsLegacyManaged != nil && opts.IsLegacyManaged(".")
}

type stagedFile struct {
	rel     string
	content []byte
	perm    os.FileMode
}

type syncUndoEntry struct {
	path      string
	wasDir    bool
	existed   bool
	oldBytes  []byte
	oldPerm   os.FileMode
	oldLink   string
	wasLink   bool
	createdIt bool
}

func rollbackSyncUndo(entries []syncUndoEntry) {
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if entry.createdIt {
			if entry.wasDir {
				_ = os.RemoveAll(entry.path)
			} else {
				_ = os.Remove(entry.path)
			}
			continue
		}
		if !entry.existed {
			continue
		}
		if entry.wasDir {
			_ = os.Remove(entry.path)
			_ = os.MkdirAll(entry.path, entry.oldPerm)
			continue
		}
		if entry.wasLink {
			_ = os.RemoveAll(entry.path)
			_ = os.Symlink(entry.oldLink, entry.path)
			continue
		}
		_ = os.RemoveAll(entry.path)
		_ = os.MkdirAll(filepath.Dir(entry.path), 0o755)
		perm := entry.oldPerm
		if perm == 0 {
			perm = 0o644
		}
		_ = WriteFileAtomic(entry.path, entry.oldBytes, perm)
	}
}

func syncDirectoryContents(staging, target string, opts SyncDirOptions) ([]string, error) {
	dirMode := opts.Mode.Perm()
	managedSet := make(map[string]bool, len(opts.ManagedFiles))
	for _, raw := range opts.ManagedFiles {
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.TrimSpace(raw))), "./")
		if clean != "" && clean != "." && !strings.HasPrefix(clean, "../") {
			managedSet[clean] = true
		}
	}
	isManagedRel := func(rel string) bool {
		rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if managedSet[rel] {
			return true
		}
		return opts.IsLegacyManaged != nil && opts.IsLegacyManaged(rel)
	}

	// 1. 收集 staging 目录中的所有目录与文件。
	var stagedDirs []string
	var stagedFiles []stagedFile
	expectedFiles := make(map[string]struct{})
	if err := filepath.WalkDir(staging, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(staging, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		if entry.IsDir() {
			stagedDirs = append(stagedDirs, slashRel)
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		expectedFiles[slashRel] = struct{}{}
		stagedFiles = append(stagedFiles, stagedFile{rel: slashRel, content: data, perm: perm})
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Strings(stagedDirs)
	sort.Slice(stagedFiles, func(i, j int) bool { return stagedFiles[i].rel < stagedFiles[j].rel })

	// 2. 预先检查文件↔目录类型互换冲突，避免写到一半触发 ENOTDIR/EISDIR 或误删未受管用户文件。
	requiredDirs := make(map[string]struct{}, len(stagedDirs))
	addRequiredDirChain := func(dirRel string) {
		for cur := dirRel; cur != "" && cur != "."; cur = filepath.ToSlash(filepath.Dir(cur)) {
			requiredDirs[cur] = struct{}{}
			if !strings.Contains(cur, "/") {
				break
			}
		}
	}
	for _, dirRel := range stagedDirs {
		addRequiredDirChain(dirRel)
	}
	for _, file := range stagedFiles {
		if parent := filepath.ToSlash(filepath.Dir(file.rel)); parent != "." && parent != "" {
			addRequiredDirChain(parent)
		}
	}
	sortedRequiredDirs := make([]string, 0, len(requiredDirs))
	for dirRel := range requiredDirs {
		sortedRequiredDirs = append(sortedRequiredDirs, dirRel)
	}
	sort.Strings(sortedRequiredDirs)

	// 检查“需要建目录但目标路径是普通文件/符号链接”的冲突（ENOTDIR 防护）。
	for _, dirRel := range sortedRequiredDirs {
		dstDir := filepath.Join(target, filepath.FromSlash(dirRel))
		info, err := os.Lstat(dstDir)
		if err != nil {
			if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
			return nil, err
		}
		if !info.IsDir() && !isManagedRel(dirRel) {
			return nil, fmt.Errorf("cannot replace unmanaged file %q with directory", dirRel)
		}
	}

	// 检查“需要写文件但目标路径是目录”的冲突（EISDIR 防护）。
	for _, file := range stagedFiles {
		dstPath := filepath.Join(target, filepath.FromSlash(file.rel))
		info, err := os.Lstat(dstPath)
		if err != nil {
			// 父路径为待替换的受管普通文件时 Lstat 会返回 ENOTDIR，该父路径已在上一步校验通过。
			if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
			return nil, err
		}
		if info.IsDir() {
			if err := verifyDirectoryContainsOnlyManagedFiles(target, dstPath, isManagedRel); err != nil {
				return nil, err
			}
		}
	}

	// 3. 写入阶段：记录每一步 undo，任意步骤失败立即回滚。
	var undo []syncUndoEntry
	failWithRollback := func(err error) ([]string, error) {
		rollbackSyncUndo(undo)
		return nil, err
	}

	// 3a. 确保所有必需目录存在（若冲突路径为受管文件则先备份并移除）。
	for _, dirRel := range sortedRequiredDirs {
		dstDir := filepath.Join(target, filepath.FromSlash(dirRel))
		info, err := os.Lstat(dstDir)
		if err == nil {
			if info.IsDir() {
				continue
			}
			// 受管文件与新目录同名：备份后移除再建目录。
			backupEntry, bErr := snapshotPathForUndo(dstDir, info)
			if bErr != nil {
				return failWithRollback(bErr)
			}
			if rmErr := os.Remove(dstDir); rmErr != nil {
				return failWithRollback(rmErr)
			}
			undo = append(undo, backupEntry)
		} else if !os.IsNotExist(err) {
			return failWithRollback(err)
		}
		if mkErr := os.Mkdir(dstDir, dirMode); mkErr != nil {
			return failWithRollback(mkErr)
		}
		undo = append(undo, syncUndoEntry{path: dstDir, wasDir: true, createdIt: true})
	}

	// 3b. 增量写入变更文件（内容一致时跳过写入，保留 mtime）。
	for _, file := range stagedFiles {
		dstPath := filepath.Join(target, filepath.FromSlash(file.rel))
		info, statErr := os.Lstat(dstPath)
		if statErr == nil {
			if info.IsDir() {
				// 已在预检确认目录内仅含受管文件：先快照全部子文件供回滚，再移除目录。
				dirBackups, snapErr := snapshotDirectoryForUndo(dstPath)
				if snapErr != nil {
					return failWithRollback(snapErr)
				}
				if rmErr := os.RemoveAll(dstPath); rmErr != nil {
					return failWithRollback(rmErr)
				}
				undo = append(undo, dirBackups...)
				if wErr := WriteFileAtomic(dstPath, file.content, file.perm); wErr != nil {
					return failWithRollback(wErr)
				}
				undo = append(undo, syncUndoEntry{path: dstPath, createdIt: true})
				continue
			}
			if info.Mode().IsRegular() {
				existing, rErr := os.ReadFile(dstPath)
				if rErr == nil && bytes.Equal(existing, file.content) {
					continue
				}
				if rErr == nil {
					if wErr := WriteFileAtomic(dstPath, file.content, file.perm); wErr != nil {
						return failWithRollback(wErr)
					}
					undo = append(undo, syncUndoEntry{
						path:     dstPath,
						existed:  true,
						oldBytes: existing,
						oldPerm:  info.Mode().Perm(),
					})
					continue
				}
			}
			// 符号链接或非常规文件：快照并覆盖。
			backupEntry, bErr := snapshotPathForUndo(dstPath, info)
			if bErr != nil {
				return failWithRollback(bErr)
			}
			if rmErr := os.Remove(dstPath); rmErr != nil {
				return failWithRollback(rmErr)
			}
			undo = append(undo, backupEntry)
			if wErr := WriteFileAtomic(dstPath, file.content, file.perm); wErr != nil {
				return failWithRollback(wErr)
			}
			undo = append(undo, syncUndoEntry{path: dstPath, createdIt: true})
			continue
		} else if !os.IsNotExist(statErr) {
			return failWithRollback(statErr)
		}

		if wErr := WriteFileAtomic(dstPath, file.content, file.perm); wErr != nil {
			return failWithRollback(wErr)
		}
		undo = append(undo, syncUndoEntry{path: dstPath, createdIt: true})
	}

	// 4. 全部写入成功后，仅清理受管清单或明确历史受管哈希碎片中的过期文件，绝不误删用户自定义文件。
	touchedDirs := make(map[string]struct{})
	if err := filepath.WalkDir(target, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(target, path)
		if err != nil {
			return err
		}
		if rel == "." || entry.IsDir() {
			return nil
		}
		slashRel := filepath.ToSlash(rel)
		if _, keep := expectedFiles[slashRel]; keep {
			return nil
		}
		if !isManagedRel(slashRel) {
			return nil
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		for dir := filepath.Dir(path); dir != target && strings.HasPrefix(dir, target+string(filepath.Separator)); dir = filepath.Dir(dir) {
			touchedDirs[dir] = struct{}{}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// 仅自底向上清理因移除受管过期文件而变空的目录，不碰用户无关目录。
	dirsToCheck := make([]string, 0, len(touchedDirs))
	for dir := range touchedDirs {
		dirsToCheck = append(dirsToCheck, dir)
	}
	sort.Slice(dirsToCheck, func(i, j int) bool {
		return len(dirsToCheck[i]) > len(dirsToCheck[j])
	})
	for _, dir := range dirsToCheck {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if len(entries) == 0 {
			_ = os.Remove(dir)
		}
	}

	written := make([]string, 0, len(stagedFiles))
	for _, file := range stagedFiles {
		written = append(written, file.rel)
	}
	return written, nil
}

func listRegularRelativeFiles(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(paths)
	return paths, err
}

func loadManagedFilesState(statePath string) []string {
	data, err := os.ReadFile(statePath)
	if err != nil {
		return nil
	}
	var paths []string
	if err := json.Unmarshal(data, &paths); err != nil {
		return nil
	}
	return paths
}

func saveManagedFilesState(statePath string, paths []string) error {
	if statePath == "" {
		return nil
	}
	sorted := append([]string(nil), paths...)
	sort.Strings(sorted)
	data, err := json.Marshal(sorted)
	if err != nil {
		return err
	}
	return WriteFileAtomic(statePath, data, 0o600)
}

func verifyDirectoryContainsOnlyManagedFiles(targetRoot, dirPath string, isManagedRel func(string) bool) error {
	return filepath.WalkDir(dirPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(targetRoot, path)
		if err != nil {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		if !isManagedRel(slashRel) {
			dirRel, _ := filepath.Rel(targetRoot, dirPath)
			return fmt.Errorf("cannot replace directory %q containing unmanaged file %q with file", filepath.ToSlash(dirRel), slashRel)
		}
		return nil
	})
}

func snapshotPathForUndo(path string, info os.FileInfo) (syncUndoEntry, error) {
	if info.Mode()&os.ModeSymlink != 0 {
		link, err := os.Readlink(path)
		if err != nil {
			return syncUndoEntry{}, err
		}
		return syncUndoEntry{path: path, existed: true, wasLink: true, oldLink: link}, nil
	}
	if info.IsDir() {
		return syncUndoEntry{path: path, existed: true, wasDir: true, oldPerm: info.Mode().Perm()}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return syncUndoEntry{}, err
	}
	return syncUndoEntry{path: path, existed: true, oldBytes: data, oldPerm: info.Mode().Perm()}, nil
}

func snapshotDirectoryForUndo(dirPath string) ([]syncUndoEntry, error) {
	var entries []syncUndoEntry
	err := filepath.WalkDir(dirPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		snap, err := snapshotPathForUndo(path, info)
		if err != nil {
			return err
		}
		entries = append(entries, snap)
		return nil
	})
	return entries, err
}
