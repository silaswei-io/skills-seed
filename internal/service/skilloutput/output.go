package skilloutput

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

// Replace 在 staging 目录完整生成 Skill，并事务性替换现有输出。
func Replace(outputPath string, build func(staging string) error) error {
	return fileio.ReplaceDir(outputPath, build)
}

// ReplaceWithinRoot 在构建前和发布前重新校验项目输出边界，并安全增量同步输出目录（仅清理受管与历史哈希碎片文件）。
func ReplaceWithinRoot(projectRoot, outputPath string, build func(staging string) error) error {
	return SyncWithinRoot(projectRoot, outputPath, "", build)
}

// SyncWithinRoot 在 staging 目录构建并通过校验后增量同步到目标目录：
// 仅删除上一次 manifest 清单内的过期受管文件，绝不误删用户自定义文件。
func SyncWithinRoot(projectRoot, outputPath, manifestPath string, build func(staging string) error) error {
	managedFiles := ReadManagedFiles(manifestPath)
	syncOpts := fileio.SyncDirOptions{
		Mode:         0o755,
		ManagedFiles: managedFiles,
	}
	if strings.TrimSpace(projectRoot) == "" {
		return fileio.SyncDirWithOptions(outputPath, syncOpts, build)
	}
	if err := detachManagedSymlinkAtOutput(projectRoot, outputPath, manifestPath); err != nil {
		return err
	}
	canonicalTarget, err := projectpath.ResolveCanonicalOutput(projectRoot, outputPath)
	if err != nil {
		return err
	}
	syncOpts.Validate = func() error {
		current, err := projectpath.ResolveCanonicalOutput(projectRoot, outputPath)
		if err != nil {
			return err
		}
		if current != canonicalTarget {
			return fmt.Errorf("%s", i18n.Get("SkillOutputPathChanged"))
		}
		return nil
	}
	return fileio.SyncDirWithOptions(canonicalTarget, syncOpts, build)
}

// ReadManagedFiles 从上次生成的受管清单读取受管相对路径列表（兼容旧版 runtime 清单迁移）；清单不存在时返回 nil。
func ReadManagedFiles(manifestPath string) []string {
	manifest, err := ReadManifest(manifestPath)
	if err != nil || manifest == nil {
		return nil
	}
	paths := make([]string, 0, len(manifest.OutputFiles))
	for _, file := range manifest.OutputFiles {
		if p := strings.TrimSpace(file.Path); p != "" {
			paths = append(paths, filepath.ToSlash(p))
		}
	}
	return paths
}

// Remove 删除由配置指定的 skills-seed 输出目录。
func Remove(outputPath string) error {
	return os.RemoveAll(outputPath)
}
