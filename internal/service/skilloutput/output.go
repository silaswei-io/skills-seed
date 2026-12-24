package skilloutput

import (
	"fmt"
	"os"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/fileio"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

// Replace 在 staging 目录完整生成 Skill，并增量同步更新目标目录（平滑清理旧孤立文件）。
func Replace(outputPath string, build func(staging string) error) error {
	return fileio.SyncDirWithOptions(outputPath, fileio.ReplaceDirOptions{Mode: 0o755}, build)
}

// ReplaceWithinRoot 在构建前和发布前重新校验项目输出边界，并增量同步更新输出目录。
func ReplaceWithinRoot(projectRoot, outputPath string, build func(staging string) error) error {
	if strings.TrimSpace(projectRoot) == "" {
		return Replace(outputPath, build)
	}
	canonicalTarget, err := projectpath.ResolveCanonicalOutput(projectRoot, outputPath)
	if err != nil {
		return err
	}
	validate := func() error {
		current, err := projectpath.ResolveCanonicalOutput(projectRoot, outputPath)
		if err != nil {
			return err
		}
		if current != canonicalTarget {
			return fmt.Errorf("%s", i18n.Get("SkillOutputPathChanged"))
		}
		return nil
	}
	return fileio.SyncDirWithOptions(canonicalTarget, fileio.ReplaceDirOptions{Mode: 0o755, Validate: validate}, build)
}

// Remove 删除由配置指定的 skills-seed 输出目录。
func Remove(outputPath string) error {
	return os.RemoveAll(outputPath)
}
