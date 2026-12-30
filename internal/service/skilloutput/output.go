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
// 仅删除上一次 manifest 清单内或经指纹核验的 v1.0.x 遗留碎片文件，绝不误删用户自定义文件。
func SyncWithinRoot(projectRoot, outputPath, manifestPath string, build func(staging string) error) error {
	managedFiles := readManagedFilesForSync(projectRoot, outputPath, manifestPath)
	syncOpts := fileio.SyncDirOptions{
		Mode:         0o755,
		ManagedFiles: managedFiles,
	}
	if strings.TrimSpace(projectRoot) == "" {
		syncOpts.IsLegacyManaged = func(rel string) bool {
			return isLegacyManagedSkillFile(outputPath, rel)
		}
		if err := fileio.SyncDirWithOptions(outputPath, syncOpts, build); err != nil {
			return err
		}
		cleanupEmptyLegacyDirs(outputPath)
		return nil
	}
	if err := detachManagedSymlinkAtOutput(projectRoot, outputPath, manifestPath); err != nil {
		return err
	}
	canonicalTarget, err := projectpath.ResolveCanonicalOutput(projectRoot, outputPath)
	if err != nil {
		return err
	}
	syncOpts.IsLegacyManaged = func(rel string) bool {
		return isLegacyManagedSkillFile(canonicalTarget, rel)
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
	if err := fileio.SyncDirWithOptions(canonicalTarget, syncOpts, build); err != nil {
		return err
	}
	cleanupEmptyLegacyDirs(canonicalTarget)
	return nil
}

// readManagedFilesForSync 读取当前目标 manifest 的受管文件清单；若当前 manifest 缺失，
// 尝试回退读取同输出路径的历史 target manifest（如早期 claude/codex 清单）。
func readManagedFilesForSync(projectRoot, outputPath, manifestPath string) []string {
	if files := ReadManagedFiles(manifestPath); len(files) > 0 {
		return files
	}
	if strings.TrimSpace(projectRoot) == "" {
		return nil
	}
	wantRel := ""
	if rel, err := filepath.Rel(projectRoot, outputPath); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		wantRel = normalizeManifestSlashPath(rel)
	}
	if wantRel == "" {
		return nil
	}
	var merged []string
	seen := make(map[string]bool)
	for _, candidate := range AllManifestPaths(filepath.Join(projectRoot, ".skills-seed")) {
		if manifestPath != "" && filepath.Clean(candidate) == filepath.Clean(manifestPath) {
			continue
		}
		manifest, err := ReadManifest(candidate)
		if err != nil || manifest == nil {
			continue
		}
		if normalizeManifestSlashPath(manifest.OutputPath) != wantRel {
			continue
		}
		for _, file := range manifest.OutputFiles {
			if p := strings.TrimSpace(file.Path); p != "" {
				slash := filepath.ToSlash(p)
				if !seen[slash] {
					seen[slash] = true
					merged = append(merged, slash)
				}
			}
		}
	}
	return merged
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
