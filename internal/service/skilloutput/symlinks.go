package skilloutput

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

// SymlinkWarning 描述单条镜像软链跳过、冲突或降级的非致命告警。
type SymlinkWarning struct {
	LinkPath string
	Message  string
	Err      error
}

// SyncSymlinksResult 汇总一次受管相对软链同步后的登记列表、降级记录、清理项和告警。
type SyncSymlinksResult struct {
	Managed  []ManagedSymlink
	Degraded []ManagedSymlink
	Removed  []string
	Warnings []SymlinkWarning
}

// symlinkCreate 允许单测注入跨平台（如 Windows 无权限）软链创建错误，默认直接调用 os.Symlink。
var symlinkCreate = os.Symlink

// ValidateLinkDirs 校验所有 skills.links 镜像基目录严格位于仓库根内，拦截 ../ 逃逸、绝对路径与软链越界。
func ValidateLinkDirs(projectRoot string, linkDirs []string) error {
	if len(linkDirs) == 0 {
		return nil
	}
	for _, raw := range linkDirs {
		if err := config.ValidateSkillsRelativeDir("skills.links", raw); err != nil {
			return err
		}
		if strings.TrimSpace(projectRoot) == "" {
			continue
		}
		resolved, err := projectpath.ResolveOutput(projectRoot, raw)
		if err != nil {
			return err
		}
		if _, err := projectpath.CanonicalWithinRoot(projectRoot, resolved); err != nil {
			return fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
				"OutputPath":  raw,
				"ProjectRoot": projectRoot,
			}))
		}
	}
	return nil
}

// SyncManagedSymlinks 根据主输出目录与 skills.links 安全同步相对软链镜像：
// 1. 仅使用 filepath.Rel 相对软链，严禁绝对路径；
// 2. 严格拦截 skills.dir 与 skills.links 越出仓库根或经软链越界；
// 3. 严禁覆盖/删除用户真实目录、普通文件或指向他处的非受管软链，冲突时输出清晰告警跳过；
// 4. 从 skills.links 移除某项时，仅安全清理 manifest 登记且仍指向受管目标的软链；
// 5. Windows/受限环境无权限创建目录软链时优雅降级告警，不中断主输出生成。
func SyncManagedSymlinks(projectRoot, primaryOutputPath string, linkDirs []string, previousManaged []ManagedSymlink) (SyncSymlinksResult, error) {
	result := SyncSymlinksResult{
		Managed: make([]ManagedSymlink, 0, len(linkDirs)),
	}
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(primaryOutputPath) == "" {
		return result, nil
	}
	if err := ValidateLinkDirs(projectRoot, linkDirs); err != nil {
		return result, err
	}

	canonRoot, err := projectpath.CanonicalWithinRoot(projectRoot, projectRoot)
	if err != nil {
		return result, err
	}
	canonPrimary, err := projectpath.ResolveCanonicalOutput(projectRoot, primaryOutputPath)
	if err != nil {
		return result, err
	}
	primaryRel, err := relWithinRoot(canonRoot, canonPrimary)
	if err != nil {
		return result, err
	}
	skillName := filepath.Base(canonPrimary)
	if skillName == "" || skillName == "." || skillName == ".." {
		return result, fmt.Errorf("invalid skill directory name %q", skillName)
	}

	prevByPath := make(map[string]ManagedSymlink, len(previousManaged))
	for _, prev := range previousManaged {
		p := normalizeManifestSlashPath(prev.LinkPath)
		t := normalizeManifestSlashPath(prev.Target)
		if p != "" && t != "" {
			prevByPath[p] = ManagedSymlink{LinkPath: p, Target: t}
		}
	}

	type desiredLink struct {
		linkAbs string
		linkRel string
	}
	desired := make([]desiredLink, 0, len(linkDirs))
	desiredSet := make(map[string]bool, len(linkDirs))

	for _, rawDir := range linkDirs {
		canonBase, err := projectpath.ResolveCanonicalOutput(projectRoot, rawDir)
		if err != nil {
			return result, err
		}
		linkAbs := filepath.Join(canonBase, skillName)
		if filepath.Clean(linkAbs) == filepath.Clean(canonPrimary) {
			// 与主输出路径重合时直接跳过，避免自链。
			continue
		}
		linkRel, err := relWithinRoot(canonRoot, linkAbs)
		if err != nil {
			return result, fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
				"OutputPath":  rawDir,
				"ProjectRoot": projectRoot,
			}))
		}
		if desiredSet[linkRel] {
			continue
		}
		desiredSet[linkRel] = true
		desired = append(desired, desiredLink{linkAbs: linkAbs, linkRel: linkRel})
	}

	for _, item := range desired {
		relTarget, err := filepath.Rel(filepath.Dir(item.linkAbs), canonPrimary)
		if err != nil {
			return result, err
		}
		if filepath.IsAbs(relTarget) {
			return result, fmt.Errorf("refusing to create absolute symlink target %q for %q", relTarget, item.linkRel)
		}
		relTargetSlash := filepath.ToSlash(filepath.Clean(relTarget))

		managed, degraded, warn, syncErr := ensureRelativeSymlink(canonRoot, item.linkAbs, item.linkRel, relTarget, relTargetSlash, canonPrimary, prevByPath[item.linkRel])
		if syncErr != nil {
			return result, syncErr
		}
		if warn != nil {
			result.Warnings = append(result.Warnings, *warn)
		}
		if managed != nil {
			result.Managed = append(result.Managed, *managed)
		}
		if degraded != nil {
			result.Degraded = append(result.Degraded, *degraded)
		}
	}

	// 清理已从 skills.links 移除的历史受管软链（按确定性顺序），严禁触碰当前主输出目录。
	stalePaths := make([]string, 0, len(prevByPath))
	for linkPath := range prevByPath {
		if linkPath == primaryRel || desiredSet[linkPath] {
			continue
		}
		stalePaths = append(stalePaths, linkPath)
	}
	sort.Strings(stalePaths)
	for _, linkPath := range stalePaths {
		removed, warn := removeManagedSymlink(canonRoot, prevByPath[linkPath], canonPrimary)
		if warn != nil {
			result.Warnings = append(result.Warnings, *warn)
		}
		if removed {
			result.Removed = append(result.Removed, linkPath)
		}
	}

	sort.Slice(result.Managed, func(i, j int) bool {
		return result.Managed[i].LinkPath < result.Managed[j].LinkPath
	})
	sort.Slice(result.Degraded, func(i, j int) bool {
		return result.Degraded[i].LinkPath < result.Degraded[j].LinkPath
	})
	return result, nil
}

// ChildSymlinkSpec 描述工作区需要暴露到根技能目录的单个子项目 Skill 目标。
type ChildSymlinkSpec struct {
	SkillName  string // 子项目 Skill 目录名（必须为单段安全名称）
	TargetPath string // 子项目 Skill 真实目录路径（必须位于工作区根目录内）
}

// SyncManagedChildSymlinks 在工作区显式开启 workspace.expose_child_skills 时，
// 于工作区根技能目录（skills.dir 及 skills.links）中为各子项目维护受管相对软链；
// 关闭该开关或移除子项目时，仅安全清理 manifest 登记且目标仍匹配的软链，绝不触碰子仓真实目录或用户文件。
func SyncManagedChildSymlinks(workspaceRoot, rootSkillOutputPath string, linkDirs []string, enabled bool, children []ChildSymlinkSpec, previousManaged []ManagedSymlink) (SyncSymlinksResult, error) {
	result := SyncSymlinksResult{
		Managed: make([]ManagedSymlink, 0),
	}
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(rootSkillOutputPath) == "" {
		return result, nil
	}
	if err := ValidateLinkDirs(workspaceRoot, linkDirs); err != nil {
		return result, err
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(workspaceRoot, workspaceRoot)
	if err != nil {
		return result, err
	}
	canonRootSkill, err := projectpath.ResolveCanonicalOutput(workspaceRoot, rootSkillOutputPath)
	if err != nil {
		return result, err
	}
	rootSkillRel, err := relWithinRoot(canonRoot, canonRootSkill)
	if err != nil {
		return result, err
	}
	rootSkillName := filepath.Base(canonRootSkill)

	prevByPath := make(map[string]ManagedSymlink, len(previousManaged))
	for _, prev := range previousManaged {
		p := normalizeManifestSlashPath(prev.LinkPath)
		t := normalizeManifestSlashPath(prev.Target)
		if p != "" && t != "" {
			prevByPath[p] = ManagedSymlink{LinkPath: p, Target: t}
		}
	}

	desiredSet := make(map[string]bool)
	if enabled && len(children) > 0 {
		baseDirs, err := resolveWorkspaceExposureBaseDirs(workspaceRoot, canonRoot, canonRootSkill, linkDirs)
		if err != nil {
			return result, err
		}
		validChildren, childWarnings, err := resolveExposeChildTargets(workspaceRoot, rootSkillName, children)
		if err != nil {
			return result, err
		}
		result.Warnings = append(result.Warnings, childWarnings...)

		for _, baseDir := range baseDirs {
			for _, child := range validChildren {
				linkAbs := filepath.Join(baseDir, child.skillName)
				if filepath.Clean(linkAbs) == filepath.Clean(canonRootSkill) || filepath.Clean(linkAbs) == filepath.Clean(child.canonTarget) {
					continue
				}
				linkRel, err := relWithinRoot(canonRoot, linkAbs)
				if err != nil {
					return result, fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
						"OutputPath":  linkAbs,
						"ProjectRoot": workspaceRoot,
					}))
				}
				if desiredSet[linkRel] {
					continue
				}
				desiredSet[linkRel] = true

				relTarget, err := filepath.Rel(filepath.Dir(linkAbs), child.canonTarget)
				if err != nil {
					return result, err
				}
				if filepath.IsAbs(relTarget) {
					return result, fmt.Errorf("refusing to create absolute symlink target %q for %q", relTarget, linkRel)
				}
				relTargetSlash := filepath.ToSlash(filepath.Clean(relTarget))

				managed, degraded, warn, syncErr := ensureRelativeSymlink(canonRoot, linkAbs, linkRel, relTarget, relTargetSlash, child.canonTarget, prevByPath[linkRel])
				if syncErr != nil {
					return result, syncErr
				}
				if warn != nil {
					result.Warnings = append(result.Warnings, *warn)
				}
				if managed != nil {
					result.Managed = append(result.Managed, *managed)
				}
				if degraded != nil {
					result.Degraded = append(result.Degraded, *degraded)
				}
			}
		}
	}

	stalePaths := make([]string, 0, len(prevByPath))
	for linkPath := range prevByPath {
		if linkPath == rootSkillRel || desiredSet[linkPath] {
			continue
		}
		stalePaths = append(stalePaths, linkPath)
	}
	sort.Strings(stalePaths)
	for _, linkPath := range stalePaths {
		removed, warn := removeManagedSymlink(canonRoot, prevByPath[linkPath], "")
		if warn != nil {
			result.Warnings = append(result.Warnings, *warn)
		}
		if removed {
			result.Removed = append(result.Removed, linkPath)
		}
	}

	sort.Slice(result.Managed, func(i, j int) bool {
		return result.Managed[i].LinkPath < result.Managed[j].LinkPath
	})
	sort.Slice(result.Degraded, func(i, j int) bool {
		return result.Degraded[i].LinkPath < result.Degraded[j].LinkPath
	})
	return result, nil
}

// ManagedChildSymlinksOutOfSync 检查工作区子仓技能暴露配置（workspace.expose_child_skills）与磁盘及 manifest 状态是否不一致。
func ManagedChildSymlinksOutOfSync(workspaceRoot, rootSkillOutputPath string, linkDirs []string, enabled bool, children []ChildSymlinkSpec, manifest *Manifest) bool {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(rootSkillOutputPath) == "" {
		return false
	}
	if err := ValidateLinkDirs(workspaceRoot, linkDirs); err != nil {
		return true
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(workspaceRoot, workspaceRoot)
	if err != nil {
		return false
	}
	canonRootSkill, err := projectpath.ResolveCanonicalOutput(workspaceRoot, rootSkillOutputPath)
	if err != nil {
		return true
	}
	prevByPath := indexManifestSymlinks(nil)
	degradedByPath := indexManifestSymlinks(nil)
	if manifest != nil {
		prevByPath = indexManifestSymlinks(manifest.ManagedChildSymlinks)
		degradedByPath = indexManifestSymlinks(manifest.DegradedChildSymlinks)
	}
	if !enabled {
		return len(prevByPath) > 0 || len(degradedByPath) > 0
	}
	baseDirs, err := resolveWorkspaceExposureBaseDirs(workspaceRoot, canonRoot, canonRootSkill, linkDirs)
	if err != nil {
		return true
	}
	validChildren, _, err := resolveExposeChildTargets(workspaceRoot, filepath.Base(canonRootSkill), children)
	if err != nil {
		return true
	}

	desiredSet := make(map[string]bool)
	for _, baseDir := range baseDirs {
		for _, child := range validChildren {
			linkAbs := filepath.Join(baseDir, child.skillName)
			if filepath.Clean(linkAbs) == filepath.Clean(canonRootSkill) || filepath.Clean(linkAbs) == filepath.Clean(child.canonTarget) {
				continue
			}
			linkRel, err := relWithinRoot(canonRoot, linkAbs)
			if err != nil {
				return true
			}
			desiredSet[linkRel] = true
			relTarget, err := filepath.Rel(filepath.Dir(linkAbs), child.canonTarget)
			if err != nil {
				return true
			}
			wantTarget := filepath.ToSlash(filepath.Clean(relTarget))
			if symlinkEntryOutOfSync(linkAbs, linkRel, wantTarget, child.canonTarget, prevByPath, degradedByPath) {
				return true
			}
		}
	}
	for linkPath := range prevByPath {
		if !desiredSet[linkPath] {
			return true
		}
	}
	for linkPath := range degradedByPath {
		if !desiredSet[linkPath] {
			return true
		}
	}
	return false
}

// PruneStaleManagedSymlinks 在批量建链前预先清理不再位于 skills.links 中的历史受管软链，
// 返回仍保留的受管记录、已删除路径及告警，避免工作区根技能与子仓软链互换命名时发生首轮冲突。
func PruneStaleManagedSymlinks(projectRoot, primaryOutputPath string, linkDirs []string, previousManaged []ManagedSymlink) ([]ManagedSymlink, []string, []SymlinkWarning, error) {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(primaryOutputPath) == "" || len(previousManaged) == 0 {
		return previousManaged, nil, nil, nil
	}
	if err := ValidateLinkDirs(projectRoot, linkDirs); err != nil {
		return nil, nil, nil, err
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(projectRoot, projectRoot)
	if err != nil {
		return nil, nil, nil, err
	}
	canonPrimary, err := projectpath.ResolveCanonicalOutput(projectRoot, primaryOutputPath)
	if err != nil {
		return nil, nil, nil, err
	}
	primaryRel, err := relWithinRoot(canonRoot, canonPrimary)
	if err != nil {
		return nil, nil, nil, err
	}
	skillName := filepath.Base(canonPrimary)
	if skillName == "" || skillName == "." || skillName == ".." {
		return nil, nil, nil, fmt.Errorf("invalid skill directory name %q", skillName)
	}
	desiredSet := make(map[string]bool, len(linkDirs))
	for _, rawDir := range linkDirs {
		canonBase, err := projectpath.ResolveCanonicalOutput(projectRoot, rawDir)
		if err != nil {
			return nil, nil, nil, err
		}
		linkAbs := filepath.Join(canonBase, skillName)
		if filepath.Clean(linkAbs) == filepath.Clean(canonPrimary) {
			continue
		}
		linkRel, err := relWithinRoot(canonRoot, linkAbs)
		if err != nil {
			return nil, nil, nil, err
		}
		desiredSet[linkRel] = true
	}
	return pruneStaleSymlinkRecords(canonRoot, previousManaged, desiredSet, primaryRel, canonPrimary)
}

// PruneStaleManagedChildSymlinks 在批量建链前预先清理已禁用或不再期望暴露的历史子仓受管软链。
func PruneStaleManagedChildSymlinks(workspaceRoot, rootSkillOutputPath string, linkDirs []string, enabled bool, children []ChildSymlinkSpec, previousManaged []ManagedSymlink) ([]ManagedSymlink, []string, []SymlinkWarning, error) {
	if strings.TrimSpace(workspaceRoot) == "" || strings.TrimSpace(rootSkillOutputPath) == "" || len(previousManaged) == 0 {
		return previousManaged, nil, nil, nil
	}
	if err := ValidateLinkDirs(workspaceRoot, linkDirs); err != nil {
		return nil, nil, nil, err
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(workspaceRoot, workspaceRoot)
	if err != nil {
		return nil, nil, nil, err
	}
	canonRootSkill, err := projectpath.ResolveCanonicalOutput(workspaceRoot, rootSkillOutputPath)
	if err != nil {
		return nil, nil, nil, err
	}
	rootSkillRel, err := relWithinRoot(canonRoot, canonRootSkill)
	if err != nil {
		return nil, nil, nil, err
	}
	desiredSet := make(map[string]bool)
	if enabled && len(children) > 0 {
		baseDirs, err := resolveWorkspaceExposureBaseDirs(workspaceRoot, canonRoot, canonRootSkill, linkDirs)
		if err != nil {
			return nil, nil, nil, err
		}
		validChildren, _, err := resolveExposeChildTargets(workspaceRoot, filepath.Base(canonRootSkill), children)
		if err != nil {
			return nil, nil, nil, err
		}
		for _, baseDir := range baseDirs {
			for _, child := range validChildren {
				linkAbs := filepath.Join(baseDir, child.skillName)
				if filepath.Clean(linkAbs) == filepath.Clean(canonRootSkill) || filepath.Clean(linkAbs) == filepath.Clean(child.canonTarget) {
					continue
				}
				linkRel, err := relWithinRoot(canonRoot, linkAbs)
				if err != nil {
					return nil, nil, nil, err
				}
				desiredSet[linkRel] = true
			}
		}
	}
	return pruneStaleSymlinkRecords(canonRoot, previousManaged, desiredSet, rootSkillRel, "")
}

func pruneStaleSymlinkRecords(canonRoot string, previousManaged []ManagedSymlink, desiredSet map[string]bool, protectRel, primaryGuard string) ([]ManagedSymlink, []string, []SymlinkWarning, error) {
	prevByPath := indexManifestSymlinks(previousManaged)
	stalePaths := make([]string, 0, len(prevByPath))
	remaining := make([]ManagedSymlink, 0, len(prevByPath))
	for linkPath, item := range prevByPath {
		if linkPath == protectRel || desiredSet[linkPath] {
			remaining = append(remaining, item)
			continue
		}
		stalePaths = append(stalePaths, linkPath)
	}
	sort.Strings(stalePaths)
	var removed []string
	var warnings []SymlinkWarning
	for _, linkPath := range stalePaths {
		didRemove, warn := removeManagedSymlink(canonRoot, prevByPath[linkPath], primaryGuard)
		if warn != nil {
			warnings = append(warnings, *warn)
		}
		if didRemove {
			removed = append(removed, linkPath)
		}
	}
	sort.Slice(remaining, func(i, j int) bool {
		return remaining[i].LinkPath < remaining[j].LinkPath
	})
	return remaining, removed, warnings, nil
}

type resolvedExposeChild struct {
	skillName   string
	canonTarget string
}

func resolveWorkspaceExposureBaseDirs(workspaceRoot, canonRoot, canonRootSkill string, linkDirs []string) ([]string, error) {
	baseDirs := make([]string, 0, 1+len(linkDirs))
	seen := make(map[string]bool, 1+len(linkDirs))
	addBase := func(dir string) error {
		canonDir, err := projectpath.CanonicalWithinRoot(canonRoot, dir)
		if err != nil {
			return fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
				"OutputPath":  dir,
				"ProjectRoot": workspaceRoot,
			}))
		}
		if seen[canonDir] {
			return nil
		}
		seen[canonDir] = true
		baseDirs = append(baseDirs, canonDir)
		return nil
	}
	if err := addBase(filepath.Dir(canonRootSkill)); err != nil {
		return nil, err
	}
	for _, rawDir := range linkDirs {
		resolved, err := projectpath.ResolveCanonicalOutput(workspaceRoot, rawDir)
		if err != nil {
			return nil, err
		}
		if err := addBase(resolved); err != nil {
			return nil, err
		}
	}
	return baseDirs, nil
}

func resolveExposeChildTargets(workspaceRoot, rootSkillName string, children []ChildSymlinkSpec) ([]resolvedExposeChild, []SymlinkWarning, error) {
	sorted := append([]ChildSymlinkSpec(nil), children...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].SkillName != sorted[j].SkillName {
			return sorted[i].SkillName < sorted[j].SkillName
		}
		return sorted[i].TargetPath < sorted[j].TargetPath
	})

	nameCounts := make(map[string]int, len(sorted))
	for _, child := range sorted {
		name := strings.TrimSpace(child.SkillName)
		if name != "" {
			// 按大小写不敏感计数，防止 macOS/Windows 大小写不敏感文件系统上的名称冲突。
			nameCounts[strings.ToLower(name)]++
		}
	}

	resolved := make([]resolvedExposeChild, 0, len(sorted))
	var warnings []SymlinkWarning
	warnedDuplicate := make(map[string]bool)
	for _, child := range sorted {
		name := strings.TrimSpace(child.SkillName)
		target := strings.TrimSpace(child.TargetPath)
		if name == "" || target == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
			continue
		}
		if strings.EqualFold(name, rootSkillName) {
			warnings = append(warnings, SymlinkWarning{
				LinkPath: name,
				Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
					"LinkPath": name,
					"Reason":   "collides with workspace root skill name",
				}),
			})
			continue
		}
		lowerName := strings.ToLower(name)
		if nameCounts[lowerName] > 1 {
			if !warnedDuplicate[lowerName] {
				warnedDuplicate[lowerName] = true
				warnings = append(warnings, SymlinkWarning{
					LinkPath: name,
					Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
						"LinkPath": name,
						"Reason":   "duplicate child skill name across workspace projects",
					}),
				})
			}
			continue
		}
		canonTarget, err := projectpath.ResolveCanonicalOutput(workspaceRoot, target)
		if err != nil {
			return nil, nil, err
		}
		info, statErr := os.Stat(canonTarget)
		if statErr != nil || !info.IsDir() {
			// 子仓尚未生成 Skill 目录时不创建悬空软链。
			continue
		}
		resolved = append(resolved, resolvedExposeChild{
			skillName:   name,
			canonTarget: canonTarget,
		})
	}
	return resolved, warnings, nil
}

// CleanupAllManagedSymlinks 读取 .skills-seed 下所有 manifest 清单并安全清理受管软链（供 reset 使用）。
// 仅删除 manifest 登记且仍为对应受管软链的条目，绝不误删用户真实目录、子仓真实技能目录或其他同级技能。
func CleanupAllManagedSymlinks(projectRoot, seedPath string) []SymlinkWarning {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(seedPath) == "" {
		return nil
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(projectRoot, projectRoot)
	if err != nil {
		return nil
	}
	var warnings []SymlinkWarning
	seen := make(map[string]bool)
	for _, manifestPath := range AllManifestPaths(seedPath) {
		manifest, readErr := ReadManifest(manifestPath)
		if readErr != nil || manifest == nil {
			continue
		}
		prevPrimary := ""
		if strings.TrimSpace(manifest.OutputPath) != "" {
			if p, resolveErr := projectpath.ResolveCanonicalOutput(projectRoot, manifest.OutputPath); resolveErr == nil {
				prevPrimary = p
			}
		}
		cleanupItems := func(items []ManagedSymlink, primaryGuard string) {
			for _, item := range items {
				linkPath := normalizeManifestSlashPath(item.LinkPath)
				target := normalizeManifestSlashPath(item.Target)
				if linkPath == "" || target == "" {
					continue
				}
				key := linkPath + "->" + target
				if seen[key] {
					continue
				}
				seen[key] = true
				if _, warn := removeManagedSymlink(canonRoot, ManagedSymlink{LinkPath: linkPath, Target: target}, primaryGuard); warn != nil {
					warnings = append(warnings, *warn)
				}
			}
		}
		cleanupItems(manifest.ManagedSymlinks, prevPrimary)
		cleanupItems(manifest.ManagedChildSymlinks, "")
	}
	return warnings
}

// ManagedSymlinksOutOfSync 检查当前配置的 skills.links 与 manifest 登记及磁盘软链状态是否不一致。
// 若被用户真实目录/非受管文件阻挡则不视为缺失，避免 sync 陷入无意义重复生成。
func ManagedSymlinksOutOfSync(projectRoot, primaryOutputPath string, linkDirs []string, manifest *Manifest) bool {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(primaryOutputPath) == "" {
		return false
	}
	if err := ValidateLinkDirs(projectRoot, linkDirs); err != nil {
		// 非法越界配置返回 true，促使 sync 阶段立刻执行并报错拦停。
		return true
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(projectRoot, projectRoot)
	if err != nil {
		return false
	}
	canonPrimary, err := projectpath.ResolveCanonicalOutput(projectRoot, primaryOutputPath)
	if err != nil {
		return true
	}
	skillName := filepath.Base(canonPrimary)
	if skillName == "" || skillName == "." || skillName == ".." {
		return false
	}

	prevByPath := indexManifestSymlinks(nil)
	degradedByPath := indexManifestSymlinks(nil)
	if manifest != nil {
		prevByPath = indexManifestSymlinks(manifest.ManagedSymlinks)
		degradedByPath = indexManifestSymlinks(manifest.DegradedSymlinks)
	}

	desiredSet := make(map[string]bool, len(linkDirs))
	for _, rawDir := range linkDirs {
		canonBase, err := projectpath.ResolveCanonicalOutput(projectRoot, rawDir)
		if err != nil {
			return true
		}
		linkAbs := filepath.Join(canonBase, skillName)
		if filepath.Clean(linkAbs) == filepath.Clean(canonPrimary) {
			continue
		}
		linkRel, err := relWithinRoot(canonRoot, linkAbs)
		if err != nil {
			return true
		}
		desiredSet[linkRel] = true

		relTarget, err := filepath.Rel(filepath.Dir(linkAbs), canonPrimary)
		if err != nil {
			return true
		}
		wantTarget := filepath.ToSlash(filepath.Clean(relTarget))
		if symlinkEntryOutOfSync(linkAbs, linkRel, wantTarget, canonPrimary, prevByPath, degradedByPath) {
			return true
		}
	}

	// 若历史受管软链或历史降级记录已从 skills.links 移除，则触发单次同步清理 manifest。
	for linkPath := range prevByPath {
		if !desiredSet[linkPath] {
			return true
		}
	}
	for linkPath := range degradedByPath {
		if !desiredSet[linkPath] {
			return true
		}
	}
	return false
}

func indexManifestSymlinks(items []ManagedSymlink) map[string]ManagedSymlink {
	out := make(map[string]ManagedSymlink, len(items))
	for _, item := range items {
		p := normalizeManifestSlashPath(item.LinkPath)
		t := normalizeManifestSlashPath(item.Target)
		if p != "" && t != "" {
			out[p] = ManagedSymlink{LinkPath: p, Target: t}
		}
	}
	return out
}

// symlinkEntryOutOfSync 统一判定单条期望受管软链是否失步：
// 1. 磁盘缺失时，若 manifest 已记录同目标降级（Windows 无软链权限），保持幂等不陷入重生成死循环；
// 2. 磁盘为非软链或未在 manifest 登记的用户手工软链时，绝不收编也不触发重复生成；
// 3. 仅当已登记受管软链的目标已漂移时返回 true。
func symlinkEntryOutOfSync(linkAbs, linkRel, wantTarget, canonTarget string, prevByPath, degradedByPath map[string]ManagedSymlink) bool {
	info, lstatErr := os.Lstat(linkAbs)
	if lstatErr != nil {
		if os.IsNotExist(lstatErr) {
			if degraded, ok := degradedByPath[linkRel]; ok && degraded.Target == wantTarget {
				return false
			}
			return true
		}
		return false
	}
	if info.Mode()&os.ModeSymlink == 0 {
		// 被用户真实目录或普通文件占位，跳过而非触发重复生成。
		return false
	}
	prev, recorded := prevByPath[linkRel]
	if !recorded {
		// 未在 manifest 登记的软链属于用户手工创建，绝不静默收编，也不触发重复生成。
		return false
	}
	existingTarget, readErr := os.Readlink(linkAbs)
	if readErr != nil {
		return false
	}
	existingSlash := filepath.ToSlash(filepath.Clean(existingTarget))
	if existingSlash == wantTarget && !filepath.IsAbs(existingTarget) {
		return false
	}
	return isManagedExistingSymlink(existingTarget, linkAbs, canonTarget, prev)
}

func ensureRelativeSymlink(canonRoot, linkAbs, linkRel, relTargetOS, relTargetSlash, canonPrimary string, prev ManagedSymlink) (*ManagedSymlink, *ManagedSymlink, *SymlinkWarning, error) {
	info, err := os.Lstat(linkAbs)
	if err == nil {
		if info.Mode()&os.ModeSymlink == 0 {
			return nil, nil, &SymlinkWarning{
				LinkPath: linkRel,
				Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
					"LinkPath": linkRel,
					"Reason":   describeNonSymlinkEntry(info),
				}),
			}, nil
		}
		existingTarget, readErr := os.Readlink(linkAbs)
		if readErr != nil {
			return nil, nil, &SymlinkWarning{
				LinkPath: linkRel,
				Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
					"LinkPath": linkRel,
					"Reason":   readErr.Error(),
				}),
				Err: readErr,
			}, nil
		}
		// 严格受管边界：仅当该路径明确登记在 manifest（prev.LinkPath != ""）时才认定归属 skills-seed；
		// 未登记的既有软链即使用户手工指向同一目标也绝不静默收编或改写，防止关闭开关/reset 时误删用户软链。
		if strings.TrimSpace(prev.LinkPath) == "" {
			return nil, nil, &SymlinkWarning{
				LinkPath: linkRel,
				Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
					"LinkPath": linkRel,
					"Reason":   fmt.Sprintf("unmanaged symlink -> %s", existingTarget),
				}),
			}, nil
		}
		if !filepath.IsAbs(existingTarget) && filepath.ToSlash(filepath.Clean(existingTarget)) == relTargetSlash {
			return &ManagedSymlink{LinkPath: linkRel, Target: relTargetSlash}, nil, nil, nil
		}
		if !isManagedExistingSymlink(existingTarget, linkAbs, canonPrimary, prev) {
			return nil, nil, &SymlinkWarning{
				LinkPath: linkRel,
				Message: i18n.GetWithParams("SkillSymlinkSkippedConflict", map[string]interface{}{
					"LinkPath": linkRel,
					"Reason":   fmt.Sprintf("unmanaged symlink -> %s", existingTarget),
				}),
			}, nil
		}
		if removeErr := os.Remove(linkAbs); removeErr != nil {
			return nil, nil, nil, fmt.Errorf("remove outdated managed symlink %q: %w", linkRel, removeErr)
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, nil, fmt.Errorf("inspect symlink path %q: %w", linkRel, err)
	}

	parentDir := filepath.Dir(linkAbs)
	createdDirs := missingAncestorDirsWithinRoot(canonRoot, parentDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return nil, nil, nil, fmt.Errorf("create symlink parent directory %q: %w", parentDir, err)
	}
	if _, err := projectpath.CanonicalWithinRoot(canonRoot, parentDir); err != nil {
		pruneEmptyCreatedDirs(createdDirs)
		return nil, nil, nil, fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
			"OutputPath":  linkRel,
			"ProjectRoot": canonRoot,
		}))
	}

	if err := symlinkCreate(relTargetOS, linkAbs); err != nil {
		pruneEmptyCreatedDirs(createdDirs)
		if isSymlinkDegradableError(err) {
			degraded := &ManagedSymlink{LinkPath: linkRel, Target: relTargetSlash}
			return nil, degraded, &SymlinkWarning{
				LinkPath: linkRel,
				Message: i18n.GetWithParams("SkillSymlinkSkippedDegraded", map[string]interface{}{
					"LinkPath": linkRel,
					"Target":   relTargetSlash,
					"Error":    err.Error(),
				}),
				Err: err,
			}, nil
		}
		return nil, nil, nil, fmt.Errorf("create relative symlink %q -> %q: %w", linkRel, relTargetSlash, err)
	}

	return &ManagedSymlink{LinkPath: linkRel, Target: relTargetSlash}, nil, nil, nil
}

// missingAncestorDirsWithinRoot 在 MkdirAll 前记录 canonRoot 内尚不存在的父目录链（从深到浅），
// 供软链降级或失败时精准回滚新建的空目录。
func missingAncestorDirsWithinRoot(canonRoot, dir string) []string {
	var missing []string
	cur := filepath.Clean(dir)
	cleanRoot := filepath.Clean(canonRoot)
	for cur != cleanRoot {
		rel, err := filepath.Rel(cleanRoot, cur)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			break
		}
		if _, statErr := os.Lstat(cur); os.IsNotExist(statErr) {
			missing = append(missing, cur)
		} else {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return missing
}

func pruneEmptyCreatedDirs(dirs []string) {
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 0 {
			break
		}
		if removeErr := os.Remove(dir); removeErr != nil {
			break
		}
	}
}

func removeManagedSymlink(canonRoot string, prev ManagedSymlink, prevPrimary string) (bool, *SymlinkWarning) {
	linkRel := normalizeManifestSlashPath(prev.LinkPath)
	if linkRel == "" {
		return false, nil
	}
	if err := config.ValidateSkillsRelativeDir("skills.links", linkRel); err != nil {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   err.Error(),
			}),
			Err: err,
		}
	}
	fullLinkPath := filepath.Join(canonRoot, filepath.FromSlash(linkRel))
	if strings.TrimSpace(prevPrimary) != "" && filepath.Clean(fullLinkPath) == filepath.Clean(prevPrimary) {
		return false, nil
	}
	if _, err := projectpath.CanonicalWithinRoot(canonRoot, filepath.Dir(fullLinkPath)); err != nil {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   err.Error(),
			}),
			Err: err,
		}
	}
	info, err := os.Lstat(fullLinkPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   err.Error(),
			}),
			Err: err,
		}
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   describeNonSymlinkEntry(info),
			}),
		}
	}
	currentTarget, readErr := os.Readlink(fullLinkPath)
	if readErr != nil {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   readErr.Error(),
			}),
			Err: readErr,
		}
	}
	if !isManagedExistingSymlink(currentTarget, fullLinkPath, prevPrimary, prev) {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   fmt.Sprintf("symlink retargeted -> %s", currentTarget),
			}),
		}
	}
	if removeErr := os.Remove(fullLinkPath); removeErr != nil && !os.IsNotExist(removeErr) {
		return false, &SymlinkWarning{
			LinkPath: linkRel,
			Message: i18n.GetWithParams("SkillSymlinkCleanupSkipped", map[string]interface{}{
				"LinkPath": linkRel,
				"Reason":   removeErr.Error(),
			}),
			Err: removeErr,
		}
	}
	return true, nil
}

func isManagedExistingSymlink(existingTarget, linkAbs, canonPrimary string, prev ManagedSymlink) bool {
	if prev.Target != "" && filepath.ToSlash(filepath.Clean(existingTarget)) == filepath.ToSlash(filepath.Clean(prev.Target)) {
		return true
	}
	if strings.TrimSpace(canonPrimary) == "" {
		return false
	}
	resolved := existingTarget
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(filepath.Dir(linkAbs), resolved)
	}
	resolved = filepath.Clean(resolved)
	if eval, err := filepath.EvalSymlinks(resolved); err == nil {
		resolved = filepath.Clean(eval)
	}
	return resolved == filepath.Clean(canonPrimary)
}

func describeNonSymlinkEntry(info os.FileInfo) string {
	if info.IsDir() {
		return "existing directory"
	}
	return "existing file"
}

func isSymlinkDegradableError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrPermission) ||
		errors.Is(err, errors.ErrUnsupported) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && errno == 1314 {
		// Windows ERROR_PRIVILEGE_NOT_HELD (1314): 未开启开发者模式或管理员权限时创建软链失败。
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "privilege is not held") ||
		strings.Contains(lower, "operation not supported") ||
		strings.Contains(lower, "not supported") ||
		strings.Contains(lower, "permission denied")
}

func relWithinRoot(canonRoot, targetAbs string) (string, error) {
	rel, err := filepath.Rel(canonRoot, filepath.Clean(targetAbs))
	if err != nil {
		return "", err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("path %q outside root %q", targetAbs, canonRoot)
	}
	return filepath.ToSlash(rel), nil
}

func normalizeManifestSlashPath(raw string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if trimmed == "" {
		return ""
	}
	return strings.TrimPrefix(filepath.ToSlash(filepath.Clean(trimmed)), "./")
}

// detachManagedSymlinkAtOutput 在 SyncWithinRoot 写入主输出目录前检查目标路径本身是否为历史受管软链
// （例如用户将 skills.dir 从 .agents/skills 迁移至原本挂载镜像软链的 .claude/skills）。
// 若命中历史受管软链（登记在旧 manifest 的 ManagedSymlinks 中或直接指向旧主输出目录），
// 则先安全摘除该软链再由后续流程创建真实主目录，防止 ResolveCanonicalOutput 穿透软链覆盖旧主目录并导致新主目录随后被误删。
func detachManagedSymlinkAtOutput(projectRoot, outputPath, manifestPath string) error {
	if strings.TrimSpace(projectRoot) == "" || strings.TrimSpace(outputPath) == "" {
		return nil
	}
	rawTarget, err := projectpath.Resolve(projectRoot, outputPath)
	if err != nil {
		return err
	}
	canonRoot, err := projectpath.CanonicalWithinRoot(projectRoot, projectRoot)
	if err != nil {
		return err
	}
	canonParent, err := projectpath.CanonicalWithinRoot(projectRoot, filepath.Dir(rawTarget))
	if err != nil {
		// 父目录越界时交由后续 ResolveCanonicalOutput 统一返回标准越界错误。
		return nil
	}
	base := filepath.Base(filepath.Clean(rawTarget))
	if base == "" || base == "." || base == ".." {
		return nil
	}
	directTarget := filepath.Join(canonParent, base)
	if filepath.Clean(directTarget) == filepath.Clean(canonRoot) {
		return nil
	}
	info, err := os.Lstat(directTarget)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return nil
	}
	directRel, err := relWithinRoot(canonRoot, directTarget)
	if err != nil {
		return nil
	}
	currentTarget, err := os.Readlink(directTarget)
	if err != nil {
		return err
	}
	if !isHistoricalManagedSymlink(projectRoot, manifestPath, directTarget, directRel, currentTarget) {
		return nil
	}
	if err := os.Remove(directTarget); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("detach managed symlink %q before primary migration: %w", directRel, err)
	}
	return nil
}

func isHistoricalManagedSymlink(projectRoot, manifestPath, directTarget, directRel, currentTarget string) bool {
	seenPaths := make(map[string]bool)
	candidates := make([]string, 0, 4)
	addManifest := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		cleaned := filepath.Clean(p)
		if seenPaths[cleaned] {
			return
		}
		seenPaths[cleaned] = true
		candidates = append(candidates, cleaned)
	}
	addManifest(manifestPath)
	for _, p := range AllManifestPaths(filepath.Join(projectRoot, ".skills-seed")) {
		addManifest(p)
	}

	for _, mp := range candidates {
		manifest, err := ReadManifest(mp)
		if err != nil || manifest == nil {
			continue
		}
		prevPrimary := ""
		if strings.TrimSpace(manifest.OutputPath) != "" {
			if resolvedPrimary, resolveErr := projectpath.ResolveCanonicalOutput(projectRoot, manifest.OutputPath); resolveErr == nil {
				prevPrimary = resolvedPrimary
			}
		}
		for _, item := range manifest.ManagedSymlinks {
			if normalizeManifestSlashPath(item.LinkPath) != directRel {
				continue
			}
			if isManagedExistingSymlink(currentTarget, directTarget, prevPrimary, item) {
				return true
			}
		}
		for _, item := range manifest.ManagedChildSymlinks {
			if normalizeManifestSlashPath(item.LinkPath) != directRel {
				continue
			}
			if isManagedExistingSymlink(currentTarget, directTarget, "", item) {
				return true
			}
		}
		if prevPrimary != "" && isManagedExistingSymlink(currentTarget, directTarget, prevPrimary, ManagedSymlink{}) {
			return true
		}
	}
	return false
}
