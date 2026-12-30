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

// Clear 安全删除整个 runtime 根目录，拒绝空 seedPath 及任何经符号链接逃逸的删除目标。
func Clear(seedPath string) error {
	trimmedSeed := strings.TrimSpace(seedPath)
	if trimmedSeed == "" {
		return fmt.Errorf("seed path is empty")
	}
	seedInfo, err := os.Lstat(trimmedSeed)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if seedInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to clear runtime inside symlinked seed directory %q", trimmedSeed)
	}
	projectRoot, err := projectpath.ProjectRootFromSeedPath(trimmedSeed)
	if err != nil {
		return err
	}
	if _, err := projectpath.CanonicalWithinRoot(projectRoot, trimmedSeed); err != nil {
		return err
	}
	runtimePath := filepath.Clean(Path(trimmedSeed))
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
	canonicalRuntime, err := projectpath.CanonicalWithinRoot(trimmedSeed, runtimePath)
	if err != nil {
		return err
	}
	return os.RemoveAll(canonicalRuntime)
}
