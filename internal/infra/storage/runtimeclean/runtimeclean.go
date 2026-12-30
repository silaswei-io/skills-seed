package runtimeclean

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

// Path 返回 .skills-seed 下的 runtime 根目录。
func Path(seedPath string) string {
	return layout.New(seedPath).Runtime()
}

// Exists 报告 runtime 根目录是否存在。
func Exists(seedPath string) (bool, error) {
	if strings.TrimSpace(seedPath) == "" {
		return false, nil
	}
	info, err := os.Stat(Path(seedPath))
	if err == nil {
		return info.IsDir(), nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// Clear 安全删除整个 runtime 根目录，拒绝空/非 .skills-seed 路径、全局配置目录及任何经符号链接逃逸的删除目标。
func Clear(seedPath string) error {
	trimmedSeed := strings.TrimSpace(seedPath)
	if trimmedSeed == "" {
		return fmt.Errorf("seed path is empty")
	}
	cleanedRaw := filepath.Clean(trimmedSeed)
	if cleanedRaw == "." || cleanedRaw == ".." {
		return fmt.Errorf("refusing to clear runtime for relative directory %q", seedPath)
	}
	absSeed, err := filepath.Abs(cleanedRaw)
	if err != nil {
		return err
	}
	absSeed = filepath.Clean(absSeed)
	if filepath.Base(absSeed) != ".skills-seed" {
		return fmt.Errorf("refusing to clear runtime outside .skills-seed directory: %q", seedPath)
	}
	if projectpath.IsGlobalConfigDir(absSeed) {
		return fmt.Errorf("refusing to clear runtime in global config directory: %q", absSeed)
	}
	seedInfo, err := os.Lstat(absSeed)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if seedInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to clear runtime inside symlinked seed directory %q", absSeed)
	}
	projectRoot, err := projectpath.ProjectRootFromSeedPath(absSeed)
	if err != nil {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(projectRoot, absSeed); err != nil {
		return err
	}
	runtimePath := filepath.Clean(Path(absSeed))
	runtimeInfo, err := os.Lstat(runtimePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if runtimeInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to clear symlinked runtime path %q", runtimePath)
	}
	canonicalRuntime, err := projectpath.CanonicalWithinRoot(absSeed, runtimePath)
	if err != nil {
		return err
	}
	return os.RemoveAll(canonicalRuntime)
}
