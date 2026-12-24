package skilloutput

import (
	"encoding/json"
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
// 仅删除上一次 manifest 清单内或明确的旧版 64/16 位哈希碎片过期文件，绝不误删用户自定义文件。
func SyncWithinRoot(projectRoot, outputPath, manifestPath string, build func(staging string) error) error {
	managedFiles := ReadManagedFiles(manifestPath)
	syncOpts := fileio.SyncDirOptions{
		Mode:            0o755,
		ManagedFiles:    managedFiles,
		IsLegacyManaged: isLegacyHashReferenceFile,
	}
	if strings.TrimSpace(projectRoot) == "" {
		return fileio.SyncDirWithOptions(outputPath, syncOpts, build)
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

// ReadManagedFiles 从上次生成的运行时清单读取受管相对路径列表；清单不存在时返回 nil。
func ReadManagedFiles(manifestPath string) []string {
	if strings.TrimSpace(manifestPath) == "" {
		return nil
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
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

// isLegacyHashReferenceFile 识别旧版 skills-seed 生成的 64 位 SHA256 与 16 位动态哈希碎片文件。
// 仅匹配固定目录前缀与纯十六进制文件名，绝不匹配任何用户自定义文档。
func isLegacyHashReferenceFile(rel string) bool {
	rel = strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
	switch {
	case strings.HasPrefix(rel, "references/patterns/business/items/"):
		name := strings.TrimPrefix(rel, "references/patterns/business/items/")
		return isHexMarkdownName(name, 64)
	case strings.HasPrefix(rel, "references/patterns/business/groups/"):
		name := strings.TrimPrefix(rel, "references/patterns/business/groups/")
		return isHexMarkdownName(name, 16)
	case strings.HasPrefix(rel, "references/business-methods/"):
		name := strings.TrimPrefix(rel, "references/business-methods/")
		return isHexMarkdownName(name, 64)
	default:
		return false
	}
}

func isHexMarkdownName(name string, hexLen int) bool {
	if strings.Contains(name, "/") || !strings.HasSuffix(name, ".md") {
		return false
	}
	stem := strings.TrimSuffix(name, ".md")
	if len(stem) != hexLen {
		return false
	}
	for i := 0; i < len(stem); i++ {
		c := stem[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// Remove 删除由配置指定的 skills-seed 输出目录。
func Remove(outputPath string) error {
	return os.RemoveAll(outputPath)
}
