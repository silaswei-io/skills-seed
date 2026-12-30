package projectpath

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"gopkg.in/yaml.v3"
)

// ErrUnsafeSeedPath 表示只读探测项目 .skills-seed 目录或配置文件时发现符号链接逃逸或非常规路径。
var ErrUnsafeSeedPath = errors.New("unsafe .skills-seed path")

// FindSeedPath 从当前目录向上查找项目级 .skills-seed 目录：
// 自动跳过用户全局配置目录 ~/.skills-seed，并在遇到 Git 仓库/worktree 顶层（.git 文件或目录）时截断，
// 防止嵌套 worktree（如 .worktrees/、.claude/worktrees/）或嵌套子仓库穿透命中父仓 .skills-seed。
func FindSeedPath() (string, error) {
	// 从当前目录开始向上查找
	currentDir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), err)
	}

	if seedPath, ok := findSeedPathWithinBoundary(currentDir, projectSeedExists, isGitBoundaryDir, filepath.Dir); ok {
		return seedPath, nil
	}

	return "", fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
}

func findSeedPathFrom(currentDir string, exists func(string) bool, parentOf func(string) string) (string, bool) {
	return findSeedPathWithinBoundary(currentDir, exists, nil, parentOf)
}

func findSeedPathWithinBoundary(
	currentDir string,
	exists func(string) bool,
	isBoundary func(string) bool,
	parentOf func(string) string,
) (string, bool) {
	dir := currentDir
	for {
		seedPath := filepath.Join(dir, ".skills-seed")
		if exists(seedPath) {
			return seedPath, true
		}

		// 若当前目录为 Git 仓库或 linked worktree 顶层（存在 .git 文件或目录），停止向上越界查找。
		if isBoundary != nil && isBoundary(dir) {
			break
		}

		parentDir := parentOf(dir)
		if parentDir == dir {
			break
		}

		dir = parentDir
	}

	return "", false
}

// isGitBoundaryDir 判断目录是否构成应截断 FindSeedPath 向上查找的 Git 仓库/worktree 边界：
// 1. .git 为目录（独立主仓或嵌套独立仓）或符号链接 -> 截断；
// 2. .git 为常规文件（gitdir: <target>）：
//   - 目标含 commondir（linked worktree，如 .worktrees/、.claude/worktrees/、direct submodule worktree）-> 截断；
//   - 目标位于 .../.git/worktrees/<wt>/modules/...（linked worktree 内的 submodule）-> 截断；
//   - 目标位于祖先仓 .../.git/modules/...（正常主仓 submodule）-> 不截断，允许向上定位父仓 .skills-seed；
//   - 其余异常或外部 gitdir -> 保守截断。
func isGitBoundaryDir(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	gitEntry := filepath.Join(dir, ".git")
	info, err := os.Lstat(gitEntry)
	if err != nil {
		return false
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return true
	}
	gitDir, ok := readGitDirPointer(dir, gitEntry)
	if !ok {
		return true
	}
	// linked worktree（含直接 submodule worktree）的 gitdir 必含 commondir 文件。
	if _, statErr := os.Lstat(filepath.Join(gitDir, "commondir")); statErr == nil {
		return true
	}
	// linked worktree 内部的 submodule 位于 .../.git/worktrees/<wt>/modules/...，不得穿越回主仓。
	if isWorktreeSubmoduleGitDir(gitDir) {
		return true
	}
	// 正常主仓 submodule 位于祖先仓 <super>/.git/modules/...，允许继续向上定位父仓 .skills-seed。
	if superRoot, isMainSub := mainSuperprojectRootFromModulesGitDir(gitDir); isMainSub {
		if _, err := CanonicalWithinRoot(superRoot, dir); err == nil {
			return false
		}
	}
	return true
}

func readGitDirPointer(dir, gitFile string) (string, bool) {
	f, err := os.Open(gitFile)
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, 4096)
	n, _ := f.Read(buf)
	if n <= 0 {
		return "", false
	}
	firstLine := strings.TrimSpace(strings.SplitN(string(buf[:n]), "\n", 2)[0])
	const prefix = "gitdir:"
	if len(firstLine) <= len(prefix) || !strings.EqualFold(firstLine[:len(prefix)], prefix) {
		return "", false
	}
	raw := strings.TrimSpace(firstLine[len(prefix):])
	if raw == "" {
		return "", false
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(dir, filepath.FromSlash(raw))
	}
	return filepath.Clean(raw), true
}

func isWorktreeSubmoduleGitDir(gitDir string) bool {
	parts := strings.Split(filepath.ToSlash(filepath.Clean(gitDir)), "/")
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == ".git" && parts[i+1] == "worktrees" && parts[i+3] == "modules" {
			return true
		}
	}
	return false
}

func mainSuperprojectRootFromModulesGitDir(gitDir string) (string, bool) {
	cleaned := filepath.Clean(gitDir)
	for cur := cleaned; ; {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		if filepath.Base(cur) == "modules" && filepath.Base(parent) == ".git" {
			superRoot := filepath.Dir(parent)
			if superRoot != "" && superRoot != parent {
				return superRoot, true
			}
		}
		cur = parent
	}
}

func projectSeedExists(path string) bool {
	if !pathExists(path) {
		return false
	}
	return !IsGlobalConfigDir(path)
}

// IsGlobalConfigDir 判断给定路径是否指向用户全局配置目录（SKILLS_SEED_HOME 或 ~/.skills-seed），
// 避免在用户主目录下未初始化项目里把全局凭据文件误判为项目级 .skills-seed 配置。
func IsGlobalConfigDir(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	target := normalizeComparePath(path)
	if target == "" {
		return false
	}
	if globalDir, err := config.GlobalConfigDir(); err == nil && globalDir != "" {
		if sameConfigDirPath(path, target, globalDir) {
			return true
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if sameConfigDirPath(path, target, filepath.Join(home, ".skills-seed")) {
			return true
		}
	}
	return false
}

func sameConfigDirPath(rawTarget, normalizedTarget, candidate string) bool {
	if rawInfo, err := os.Stat(rawTarget); err == nil {
		if candInfo, err := os.Stat(candidate); err == nil && os.SameFile(rawInfo, candInfo) {
			return true
		}
	}
	normalizedCandidate := normalizeComparePath(candidate)
	if normalizedCandidate == "" {
		return false
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.EqualFold(normalizedTarget, normalizedCandidate)
	}
	return normalizedTarget == normalizedCandidate
}

func normalizeComparePath(p string) string {
	if resolved, err := resolvePathFromExistingAncestor(p); err == nil {
		return filepath.Clean(resolved)
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	return filepath.Clean(abs)
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ProjectRootFromSeedPath 从 .skills-seed 目录路径规范推导权威项目根目录，不再信任配置内 profile.root_path。
func ProjectRootFromSeedPath(seedPath string) (string, error) {
	trimmed := strings.TrimSpace(seedPath)
	if trimmed == "" {
		return "", fmt.Errorf("seed path is empty")
	}
	absSeed, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	return filepath.Clean(filepath.Dir(filepath.Clean(absSeed))), nil
}

// ResolveLogsDir 校验并解析 logging.logs_path，确保其为 seedPath 内的规范子路径，拒绝绝对路径、"."、.. 越界及符号链接逃逸。
func ResolveLogsDir(seedPath, logsPath string) (string, error) {
	trimmedSeed := strings.TrimSpace(seedPath)
	if trimmedSeed == "" {
		return "", fmt.Errorf("seed path is empty")
	}
	rel := strings.TrimSpace(logsPath)
	if rel == "" {
		rel = "runtime/logs"
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "~") {
		return "", fmt.Errorf("logging.logs_path %q must be a relative path inside %q", logsPath, seedPath)
	}
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("logging.logs_path %q must be a subdirectory inside seed directory %q", logsPath, seedPath)
	}
	absSeed, err := filepath.Abs(trimmedSeed)
	if err != nil {
		return "", err
	}
	absSeed = filepath.Clean(absSeed)
	if info, lerr := os.Lstat(absSeed); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("seed directory %q must not be a symlink", seedPath)
	} else if lerr != nil && !os.IsNotExist(lerr) {
		return "", lerr
	}
	canonicalSeed, err := CanonicalWithinRoot(filepath.Dir(absSeed), absSeed)
	if err != nil {
		return "", err
	}
	canonicalTarget, err := CanonicalWithinRoot(absSeed, filepath.Join(absSeed, cleaned))
	if err != nil {
		return "", err
	}
	if filepath.Clean(canonicalTarget) == filepath.Clean(canonicalSeed) {
		return "", fmt.Errorf("logging.logs_path %q must be a subdirectory inside seed directory %q", logsPath, seedPath)
	}
	return canonicalTarget, nil
}

// LoadConfig 加载 .skills-seed/config.yaml，不创建 Container。
func LoadConfig(seedPath string) (*config.Config, error) {
	configPath := filepath.Join(seedPath, "config.yaml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("UtilsReadConfigFailed"), err)
	}

	var cfg config.Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", i18n.Get("UtilsParseConfigFailed"), err)
	}
	config.NormalizeLoadedConfig(&cfg)
	if root, err := ProjectRootFromSeedPath(seedPath); err == nil {
		cfg.Project.RootPath = root
	}

	return &cfg, nil
}

// LoadReadOnlySeedConfig 以绝对只读与符号链接沙箱校验方式读取 projectRoot/.skills-seed/config.yaml。
// 若目录或配置文件不存在返回 (nil, false, nil)；若发现符号链接或越界返回包裹 ErrUnsafeSeedPath 的错误。
func LoadReadOnlySeedConfig(projectRoot string) (*config.Config, bool, error) {
	trimmedRoot := strings.TrimSpace(projectRoot)
	if trimmedRoot == "" {
		return nil, false, nil
	}
	seedDir := filepath.Join(trimmedRoot, ".skills-seed")
	seedInfo, err := os.Lstat(seedDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if seedInfo.Mode()&os.ModeSymlink != 0 || !seedInfo.IsDir() {
		return nil, false, fmt.Errorf("%w: seed directory %q must be a regular directory", ErrUnsafeSeedPath, seedDir)
	}
	cfgPath := filepath.Join(seedDir, "config.yaml")
	cfgInfo, err := os.Lstat(cfgPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if cfgInfo.Mode()&os.ModeSymlink != 0 || !cfgInfo.Mode().IsRegular() {
		return nil, false, fmt.Errorf("%w: config file %q must be a regular file", ErrUnsafeSeedPath, cfgPath)
	}
	if _, err := CanonicalWithinRoot(trimmedRoot, cfgPath); err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrUnsafeSeedPath, err)
	}
	cfg, err := LoadConfig(seedDir)
	if err != nil {
		return nil, false, nil
	}
	return cfg, true, nil
}

// FindReadOnlySeedConfigUpTo 从 startDir 逐级向上到 stopDir（含边界）只读查找最近的项目 .skills-seed/config.yaml。
// 查找严格限定在 stopDir 根边界内；遇到符号链接逃逸等安全错误时立即返回。
func FindReadOnlySeedConfigUpTo(startDir, stopDir string) (string, *config.Config, bool, error) {
	if strings.TrimSpace(startDir) == "" || strings.TrimSpace(stopDir) == "" {
		return "", nil, false, nil
	}
	canonStop, err := resolvePathFromExistingAncestor(stopDir)
	if err != nil {
		return "", nil, false, err
	}
	canonStart, err := CanonicalWithinRoot(canonStop, startDir)
	if err != nil {
		return "", nil, false, fmt.Errorf("%w: %v", ErrUnsafeSeedPath, err)
	}
	cur := filepath.Clean(canonStart)
	stopClean := filepath.Clean(canonStop)
	for {
		cfg, found, loadErr := LoadReadOnlySeedConfig(cur)
		if loadErr != nil {
			return cur, nil, false, loadErr
		}
		if found {
			return cur, cfg, true, nil
		}
		if sameConfigDirPath(cur, cur, stopClean) {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", nil, false, nil
}

// Resolve 按项目根目录解析输出/配置路径，并展开 "~"。
func Resolve(projectRoot, path string) (string, error) {
	if path == "" {
		return projectRoot, nil
	}

	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) || path == "~" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), err)
		}
		if path == "~" {
			return homeDir, nil
		}
		return filepath.Join(homeDir, strings.TrimPrefix(strings.TrimPrefix(path, "~/"), `~\`)), nil
	}

	if filepath.IsAbs(path) {
		return path, nil
	}

	return filepath.Join(projectRoot, path), nil
}

// ResolveOutput 解析项目输出路径，并确保输出目录不逃出项目根目录且不指向项目根目录本身。
func ResolveOutput(projectRoot, outputPath string) (string, error) {
	resolvedPath, err := Resolve(projectRoot, outputPath)
	if err != nil {
		return "", err
	}
	if projectRoot == "" {
		return filepath.Clean(resolvedPath), nil
	}

	canonicalTarget, err := CanonicalWithinRoot(projectRoot, resolvedPath)
	if err != nil {
		return "", fmt.Errorf("%s", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
			"OutputPath":  outputPath,
			"ProjectRoot": projectRoot,
		}))
	}
	canonicalRoot, err := resolvePathFromExistingAncestor(projectRoot)
	if err != nil {
		return "", err
	}
	if filepath.Clean(canonicalTarget) == filepath.Clean(canonicalRoot) {
		return "", fmt.Errorf("%s: output path %q cannot be the project root", i18n.GetWithParams("GenerateOutputPathOutsideProjectRoot", map[string]interface{}{
			"OutputPath":  outputPath,
			"ProjectRoot": projectRoot,
		}), outputPath)
	}
	pathAbs, err := filepath.Abs(resolvedPath)
	if err != nil {
		return "", err
	}
	return filepath.Clean(pathAbs), nil
}

// ResolveCanonicalOutput 解析输出路径并返回已消解符号链接的项目内目标。
func ResolveCanonicalOutput(projectRoot, outputPath string) (string, error) {
	resolved, err := ResolveOutput(projectRoot, outputPath)
	if err != nil {
		return "", err
	}
	return CanonicalWithinRoot(projectRoot, resolved)
}

// ResolveWithinRoot 解析现有符号链接，并确保目标的真实路径位于根目录内。
// 目标尚不存在时，从最近存在的父目录开始解析，避免中间符号链接绕过边界。
func ResolveWithinRoot(root, target string) (string, error) {
	_, err := CanonicalWithinRoot(root, target)
	if err != nil {
		return "", err
	}
	targetAbs, err := filepath.Abs(target)
	if err != nil {
		return "", err
	}
	return filepath.Clean(targetAbs), nil
}

// CanonicalWithinRoot 返回解析符号链接后的安全目标路径。
func CanonicalWithinRoot(root, target string) (string, error) {
	rootPath, err := resolvePathFromExistingAncestor(root)
	if err != nil {
		return "", err
	}
	targetPath, err := resolvePathFromExistingAncestor(target)
	if err != nil {
		return "", err
	}
	relPath, err := filepath.Rel(rootPath, targetPath)
	if err != nil {
		return "", err
	}
	if relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || filepath.IsAbs(relPath) {
		return "", fmt.Errorf("path %q resolves outside root %q", target, root)
	}
	return targetPath, nil
}

func resolvePathFromExistingAncestor(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	absPath = filepath.Clean(absPath)
	current := absPath
	missingParts := make([]string, 0)
	for {
		if _, err := os.Lstat(current); err == nil {
			break
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("no existing ancestor for path %q", path)
		}
		missingParts = append(missingParts, filepath.Base(current))
		current = parent
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", err
	}
	for i := len(missingParts) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missingParts[i])
	}
	return filepath.Clean(resolved), nil
}

// ConfiguredSkillOutput 根据 skills 配置解析最终主输出路径（默认 .agents/skills/<name>）。
func ConfiguredSkillOutput(projectRoot string, configRepo config.Reader) (string, error) {
	outputPath := ""
	if configRepo != nil {
		outputPath = configRepo.GetEffectiveSkillsPath()
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = filepath.ToSlash(filepath.Join(config.DefaultSkillsDir, config.DefaultSkillsFallbackName))
	}
	return ResolveOutput(projectRoot, outputPath)
}

// Relative 返回相对于 projectRoot 的斜杠分隔路径。
func Relative(projectRoot string, paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	relPaths := make([]string, 0, len(paths))
	for _, path := range paths {
		relPath, err := filepath.Rel(projectRoot, path)
		if err != nil {
			continue
		}
		relPaths = append(relPaths, filepath.ToSlash(relPath))
	}
	return relPaths
}
