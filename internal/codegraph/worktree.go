package codegraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/projectpath"
)

const (
	// DatabaseFileName 是 CodeGraph SQLite 主索引文件名。
	DatabaseFileName = "codegraph.db"
	// maxWorktreeSuperprojectDepth 限制递归向上解析嵌套 submodule superproject 的最大深度，防止异常循环。
	maxWorktreeSuperprojectDepth = 4
)

var (
	// ErrWorktreeMainIndexNotFound 表示当前处于隔离 Git worktree 且缺少本地索引，同时推导出的主工作树也未建立 .codegraph/codegraph.db。
	ErrWorktreeMainIndexNotFound = errors.New("main worktree CodeGraph index not found")
	// ErrWorktreeUnsafePath 表示推导主工作树或校验索引文件时检测到符号链接逃逸、自指向或非常规数据库文件。
	ErrWorktreeUnsafePath = errors.New("unsafe CodeGraph worktree path")
)

// WorktreeLink 描述已通过安全校验的隔离 Git worktree 到主工作树的路径映射（不依赖 .codegraph 是否存在）。
type WorktreeLink struct {
	WorktreeTop string // 当前 Git worktree 顶层目录（规范路径）
	MainTop     string // 主 Git worktree 顶层目录（规范路径）
	TargetRoot  string // 当前查询目标根目录（等于 WorktreeTop 或其安全子目录）
	MainRoot    string // 主工作树对应目录（等于 MainTop 或对应安全子目录）
	Submodule   bool   // 是否经由 git submodule worktree 路径推导
}

// WorktreeFallback 描述隔离 Git worktree 只读回退至主仓索引的校验结果与过期状态。
type WorktreeFallback struct {
	TargetRoot   string // 当前待查询目标根目录（规范路径）
	MainRoot     string // 经校验的主工作树对应目标根目录（规范路径）
	DBPath       string // 经校验的主仓 .codegraph/codegraph.db 常规文件路径
	Submodule    bool   // 是否经由 git submodule worktree 推导
	HeadDiverged bool   // 当前 worktree 与主工作树 HEAD 是否分叉
	DirtyCount   int    // 当前目标目录内未提交变更（含未跟踪文件）条数
}

// WorktreeIndexError 携带结构化的主仓根路径，便于上层按 i18n 渲染清晰错误提示。
type WorktreeIndexError struct {
	Kind     error
	MainRoot string
	Detail   string
}

func (e *WorktreeIndexError) Error() string {
	if e == nil {
		return ""
	}
	if strings.TrimSpace(e.Detail) != "" {
		return fmt.Sprintf("%s: %s", e.Kind.Error(), e.Detail)
	}
	if strings.TrimSpace(e.MainRoot) != "" {
		return fmt.Sprintf("%s: %s", e.Kind.Error(), e.MainRoot)
	}
	return e.Kind.Error()
}

func (e *WorktreeIndexError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Kind
}

// HasLocalIndexDB 检查 targetRoot 下是否存在合法的本地 .codegraph/codegraph.db 常规文件。
// 若 .codegraph 或 codegraph.db 存在但为符号链接或非常规文件，则显式返回 ErrWorktreeUnsafePath。
func HasLocalIndexDB(targetRoot string) (bool, error) {
	canonRoot, err := canonicalExistingDir(targetRoot)
	if err != nil {
		return false, err
	}
	indexDir := filepath.Join(canonRoot, IndexDir)
	dirInfo, err := os.Lstat(indexDir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 {
		return false, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("index directory %q must not be a symlink", indexDir),
		}
	}
	if !dirInfo.IsDir() {
		return false, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("index path %q is not a directory", indexDir),
		}
	}
	dbPath := filepath.Join(indexDir, DatabaseFileName)
	dbInfo, err := os.Lstat(dbPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if dbInfo.Mode()&os.ModeSymlink != 0 || !dbInfo.Mode().IsRegular() {
		return false, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("database %q must be a regular file", dbPath),
		}
	}
	if _, err := projectpath.CanonicalWithinRoot(canonRoot, dbPath); err != nil {
		return false, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	return true, nil
}

// ResolveWorktreeLink 判断 targetRoot 是否位于隔离 Git linked worktree（兼容普通 worktree、直接 submodule worktree、
// superproject worktree 内的 submodule 以及 worktree 内子目录），并返回经安全校验的主工作树映射。
// 非 Git 目录或主工作树本身返回 (nil, nil)。
func ResolveWorktreeLink(ctx context.Context, targetRoot string) (*WorktreeLink, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return resolveWorktreeLink(ctx, targetRoot, 0)
}

// ResolveWorktreeFallback 解析隔离 Git worktree 的主工作树只读索引回退目标并检测过期状态。
// 非 linked worktree 返回 (nil, nil)；若为 linked worktree 但主仓缺索引返回 ErrWorktreeMainIndexNotFound；
// 若存在符号链接逃逸、自指向或非常规数据库文件，返回 ErrWorktreeUnsafePath。
func ResolveWorktreeFallback(ctx context.Context, targetRoot string) (*WorktreeFallback, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	link, err := resolveWorktreeLink(ctx, targetRoot, 0)
	if err != nil || link == nil {
		return nil, err
	}
	dbPath, err := validateReadOnlyIndexDir(link.MainRoot)
	if err != nil {
		return nil, err
	}
	headDiverged, dirtyCount := inspectWorktreeStaleness(ctx, link.TargetRoot, link.MainRoot)
	return &WorktreeFallback{
		TargetRoot:   link.TargetRoot,
		MainRoot:     link.MainRoot,
		DBPath:       dbPath,
		Submodule:    link.Submodule,
		HeadDiverged: headDiverged,
		DirtyCount:   dirtyCount,
	}, nil
}

func resolveWorktreeLink(ctx context.Context, targetRoot string, depth int) (*WorktreeLink, error) {
	if depth > maxWorktreeSuperprojectDepth {
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: "superproject nesting depth exceeded",
		}
	}
	canonTarget, err := canonicalExistingDir(targetRoot)
	if err != nil {
		return nil, nil
	}

	rawTop, err := runGit(ctx, canonTarget, "rev-parse", "--show-toplevel")
	if err != nil || rawTop == "" {
		return nil, nil
	}
	canonTop, err := canonicalExistingDir(rawTop)
	if err != nil {
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("invalid git toplevel %q: %v", rawTop, err),
		}
	}
	if err := ensureNotSymlink(filepath.Join(canonTop, ".git"), "worktree .git entry"); err != nil {
		return nil, err
	}
	relToTop, err := relativeWithinNoSymlink(canonTop, canonTarget)
	if err != nil {
		return nil, err
	}

	rawGitDir, err := runGit(ctx, canonTop, "rev-parse", "--git-dir")
	if err != nil || rawGitDir == "" {
		return nil, nil
	}
	rawCommonDir, err := runGit(ctx, canonTop, "rev-parse", "--git-common-dir")
	if err != nil || rawCommonDir == "" {
		return nil, nil
	}
	canonGitDir, err := canonicalGitPath(canonTop, rawGitDir)
	if err != nil {
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("resolve git-dir %q: %v", rawGitDir, err),
		}
	}
	canonCommonDir, err := canonicalGitPath(canonTop, rawCommonDir)
	if err != nil {
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("resolve git-common-dir %q: %v", rawCommonDir, err),
		}
	}

	// 场景 A / B：普通 linked worktree 或直接从 submodule 创建的 linked worktree（git-dir != git-common-dir）。
	if !sameDirectory(canonGitDir, canonCommonDir) {
		mainTop, isSubmodule, err := resolveMainTopFromPorcelain(ctx, canonTop, canonCommonDir)
		if err != nil || mainTop == "" {
			return nil, err
		}
		mainRoot, err := mapSubpathToMain(mainTop, relToTop, canonTarget)
		if err != nil {
			return nil, err
		}
		return &WorktreeLink{
			WorktreeTop: canonTop,
			MainTop:     mainTop,
			TargetRoot:  canonTarget,
			MainRoot:    mainRoot,
			Submodule:   isSubmodule,
		}, nil
	}

	// 场景 C：superproject linked worktree 内检出的 submodule（submodule 自身 git-dir == git-common-dir，但所属 superproject 为 linked worktree）。
	rawSuper, err := runGit(ctx, canonTop, "rev-parse", "--show-superproject-working-tree")
	if err != nil || rawSuper == "" {
		return nil, nil
	}
	if err := ensureNotSymlink(rawSuper, "superproject root"); err != nil {
		return nil, err
	}
	canonSuper, err := canonicalExistingDir(rawSuper)
	if err != nil {
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("invalid superproject root %q: %v", rawSuper, err),
		}
	}
	relSub, err := relativeWithinNoSymlink(canonSuper, canonTop)
	if err != nil || relSub == "." {
		if err != nil {
			return nil, err
		}
		return nil, &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("submodule root %q equals superproject root %q", canonTop, canonSuper),
		}
	}

	superLink, err := resolveWorktreeLink(ctx, canonSuper, depth+1)
	if err != nil || superLink == nil {
		return nil, err
	}
	mainSubTop, err := mapSubpathToMain(superLink.MainRoot, relSub, canonTop)
	if err != nil {
		return nil, err
	}
	// 若主仓对应的 submodule 目录存在，进一步校验其确实为该主 superproject 下的合法 submodule 工作树。
	if info, statErr := os.Lstat(mainSubTop); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule root %q is not a regular directory", mainSubTop),
			}
		}
		if err := ensureNotSymlink(filepath.Join(mainSubTop, ".git"), "main submodule .git entry"); err != nil {
			return nil, err
		}
		checkTop, topErr := runGit(ctx, mainSubTop, "rev-parse", "--show-toplevel")
		if topErr != nil || !samePathString(checkTop, mainSubTop) {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule %q failed git toplevel verification", mainSubTop),
			}
		}
		checkSuper, superErr := runGit(ctx, mainSubTop, "rev-parse", "--show-superproject-working-tree")
		if superErr != nil || !samePathString(checkSuper, superLink.MainRoot) {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule %q does not belong to main superproject %q", mainSubTop, superLink.MainRoot),
			}
		}
	} else if !os.IsNotExist(statErr) {
		return nil, statErr
	}

	mainRoot, err := mapSubpathToMain(mainSubTop, relToTop, canonTarget)
	if err != nil {
		return nil, err
	}
	return &WorktreeLink{
		WorktreeTop: canonTop,
		MainTop:     mainSubTop,
		TargetRoot:  canonTarget,
		MainRoot:    mainRoot,
		Submodule:   true,
	}, nil
}

type porcelainWorktree struct {
	path   string
	isBare bool
}

func resolveMainTopFromPorcelain(ctx context.Context, currentTop, canonCommonDir string) (string, bool, error) {
	out, err := runGit(ctx, currentTop, "worktree", "list", "--porcelain")
	if err != nil {
		return "", false, nil
	}
	entries := parseWorktreeListPorcelain(out)
	if len(entries) == 0 {
		return "", false, nil
	}
	// git-worktree(1) 保证首条记录为主工作树（若主仓为 bare 仓则标记 bare，无主工作树可回退）。
	first := entries[0]
	if first.isBare || strings.TrimSpace(first.path) == "" {
		return "", false, nil
	}

	rawMainTop := first.path
	isSubmodule := false
	// submodule 的共享目录（<super>/.git/modules/<name>）配置了 core.worktree 时，
	// git worktree list --porcelain 的首条 worktree 路径会输出 gitdir 本身，需要结合 core.worktree 解析主工作树。
	if samePathString(rawMainTop, canonCommonDir) {
		coreWorktree, cfgErr := runGit(ctx, "", "--git-dir", canonCommonDir, "config", "--get", "core.worktree")
		if cfgErr == nil && coreWorktree != "" {
			resolved := coreWorktree
			if !filepath.IsAbs(resolved) {
				resolved = filepath.Join(canonCommonDir, resolved)
			}
			resolved = filepath.Clean(resolved)
			if superRoot, ok := superprojectRootFromModulesDir(canonCommonDir); ok {
				if err := ensureNoSymlinkSegments(superRoot, resolved); err != nil {
					return "", false, err
				}
			}
			rawMainTop = resolved
			isSubmodule = true
		} else if filepath.Base(canonCommonDir) == ".git" {
			rawMainTop = filepath.Dir(canonCommonDir)
		} else {
			return "", false, nil
		}
	}

	if err := ensureNotSymlink(rawMainTop, "main worktree root"); err != nil {
		return "", false, err
	}
	canonMainTop, err := canonicalExistingDir(rawMainTop)
	if err != nil {
		return "", false, &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: rawMainTop,
			Detail:   fmt.Sprintf("main worktree root %q is not an accessible directory: %v", rawMainTop, err),
		}
	}
	if sameDirectory(canonMainTop, currentTop) {
		return "", false, &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMainTop,
			Detail:   fmt.Sprintf("main worktree root %q resolves to current worktree itself", canonMainTop),
		}
	}
	if err := ensureNotSymlink(filepath.Join(canonMainTop, ".git"), "main worktree .git entry"); err != nil {
		return "", false, err
	}

	// 双向校验主工作树的 git toplevel 与 git-common-dir 与当前 worktree 严格匹配。
	verifiedTop, err := runGit(ctx, canonMainTop, "rev-parse", "--show-toplevel")
	if err != nil || !samePathString(verifiedTop, canonMainTop) {
		return "", false, &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMainTop,
			Detail:   fmt.Sprintf("main worktree %q failed git toplevel verification", canonMainTop),
		}
	}
	verifiedCommonRaw, err := runGit(ctx, canonMainTop, "rev-parse", "--git-common-dir")
	if err != nil || verifiedCommonRaw == "" {
		return "", false, &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMainTop,
			Detail:   fmt.Sprintf("main worktree %q failed git-common-dir verification", canonMainTop),
		}
	}
	verifiedCommon, err := canonicalGitPath(canonMainTop, verifiedCommonRaw)
	if err != nil || !sameDirectory(verifiedCommon, canonCommonDir) {
		return "", false, &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMainTop,
			Detail:   fmt.Sprintf("main worktree %q git-common-dir mismatch", canonMainTop),
		}
	}
	return canonMainTop, isSubmodule, nil
}

func parseWorktreeListPorcelain(output string) []porcelainWorktree {
	var entries []porcelainWorktree
	var current *porcelainWorktree
	flush := func() {
		if current != nil && current.path != "" {
			entries = append(entries, *current)
		}
		current = nil
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			flush()
			current = &porcelainWorktree{path: strings.TrimPrefix(line, "worktree ")}
			continue
		}
		if current != nil && line == "bare" {
			current.isBare = true
		}
	}
	flush()
	return entries
}

// superprojectRootFromModulesDir 在 commonDir 位于 <super>/.git/modules/<...> 结构内时推导所属 superproject 根目录。
func superprojectRootFromModulesDir(commonDir string) (string, bool) {
	cleaned := filepath.Clean(commonDir)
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

func mapSubpathToMain(mainBase, relPath, currentTarget string) (string, error) {
	candidate := mainBase
	if relPath != "" && relPath != "." {
		candidate = filepath.Join(mainBase, filepath.FromSlash(relPath))
		if err := ensureNoSymlinkSegments(mainBase, candidate); err != nil {
			return "", err
		}
	}
	if samePathString(candidate, currentTarget) {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: candidate,
			Detail:   fmt.Sprintf("resolved main target %q equals current directory", candidate),
		}
	}
	return filepath.Clean(candidate), nil
}

// validateReadOnlyIndexDir 严格校验主仓 .codegraph 目录、codegraph.db 及伴随 WAL/SHM 文件均位于主仓内且无符号链接逃逸。
func validateReadOnlyIndexDir(mainRoot string) (string, error) {
	if strings.TrimSpace(mainRoot) == "" {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: "empty main repository root",
		}
	}
	rootInfo, err := os.Lstat(mainRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return "", &WorktreeIndexError{
				Kind:     ErrWorktreeMainIndexNotFound,
				MainRoot: mainRoot,
			}
		}
		return "", err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: mainRoot,
			Detail:   fmt.Sprintf("main repository root %q must be a regular directory", mainRoot),
		}
	}
	canonMain, err := filepath.EvalSymlinks(mainRoot)
	if err != nil {
		return "", err
	}
	canonMain = filepath.Clean(canonMain)

	indexDir := filepath.Join(canonMain, IndexDir)
	dirInfo, err := os.Lstat(indexDir)
	if err != nil {
		if os.IsNotExist(err) {
			return "", &WorktreeIndexError{
				Kind:     ErrWorktreeMainIndexNotFound,
				MainRoot: canonMain,
			}
		}
		return "", err
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMain,
			Detail:   fmt.Sprintf("main index directory %q must be a regular directory", indexDir),
		}
	}
	if _, err := projectpath.CanonicalWithinRoot(canonMain, indexDir); err != nil {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMain,
			Detail:   err.Error(),
		}
	}

	dbPath := filepath.Join(indexDir, DatabaseFileName)
	dbInfo, err := os.Lstat(dbPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", &WorktreeIndexError{
				Kind:     ErrWorktreeMainIndexNotFound,
				MainRoot: canonMain,
			}
		}
		return "", err
	}
	if dbInfo.Mode()&os.ModeSymlink != 0 || !dbInfo.Mode().IsRegular() {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMain,
			Detail:   fmt.Sprintf("main database %q must be a regular file", dbPath),
		}
	}
	if _, err := projectpath.CanonicalWithinRoot(canonMain, dbPath); err != nil {
		return "", &WorktreeIndexError{
			Kind:     ErrWorktreeUnsafePath,
			MainRoot: canonMain,
			Detail:   err.Error(),
		}
	}

	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := dbPath + suffix
		sideInfo, sideErr := os.Lstat(sidecar)
		if sideErr != nil {
			if os.IsNotExist(sideErr) {
				continue
			}
			return "", sideErr
		}
		if sideInfo.Mode()&os.ModeSymlink != 0 || !sideInfo.Mode().IsRegular() {
			return "", &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: canonMain,
				Detail:   fmt.Sprintf("main database sidecar %q must be a regular file", sidecar),
			}
		}
		if _, err := projectpath.CanonicalWithinRoot(canonMain, sidecar); err != nil {
			return "", &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: canonMain,
				Detail:   err.Error(),
			}
		}
	}

	return dbPath, nil
}

func inspectWorktreeStaleness(ctx context.Context, targetRoot, mainRoot string) (headDiverged bool, dirtyCount int) {
	wtHead, errWt := runGit(ctx, targetRoot, "rev-parse", "HEAD")
	mainHead, errMain := runGit(ctx, mainRoot, "rev-parse", "HEAD")
	if errWt == nil && errMain == nil && wtHead != "" && mainHead != "" && wtHead != mainHead {
		headDiverged = true
	}
	statusOut, errStatus := runGit(ctx, targetRoot, "status", "--porcelain", "--untracked-files=normal", "--", ".")
	if errStatus == nil && statusOut != "" {
		for _, line := range strings.Split(statusOut, "\n") {
			if strings.TrimSpace(line) != "" {
				dirtyCount++
			}
		}
	}
	return headDiverged, dirtyCount
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	gitArgs := make([]string, 0, len(args)+1)
	gitArgs = append(gitArgs, "--no-optional-locks")
	gitArgs = append(gitArgs, args...)
	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = sanitizedGitEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

func sanitizedGitEnv() []string {
	blocked := map[string]bool{
		"GIT_DIR":                          true,
		"GIT_WORK_TREE":                    true,
		"GIT_COMMON_DIR":                   true,
		"GIT_INDEX_FILE":                   true,
		"GIT_OBJECT_DIRECTORY":             true,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
	}
	env := os.Environ()
	filtered := make([]string, 0, len(env))
	for _, kv := range env {
		key := kv
		if eq := strings.IndexByte(kv, '='); eq >= 0 {
			key = kv[:eq]
		}
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		if blocked[key] {
			continue
		}
		filtered = append(filtered, kv)
	}
	return filtered
}

func canonicalExistingDir(dir string) (string, error) {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return "", fmt.Errorf("empty directory path")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", dir)
	}
	return filepath.Clean(resolved), nil
}

func canonicalGitPath(baseDir, rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if !filepath.IsAbs(p) {
		p = filepath.Join(baseDir, p)
	}
	p = filepath.Clean(p)
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(resolved), nil
}

func ensureNotSymlink(path, label string) error {
	info, err := os.Lstat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("%s %q must not be a symlink", label, path),
		}
	}
	return nil
}

// ensureNoSymlinkSegments 校验 target 严格位于 base 根目录内，且路径上所有已存在的相对段均不是符号链接。
func ensureNoSymlinkSegments(base, target string) error {
	canonBase, err := canonicalExistingDir(base)
	if err != nil {
		return &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	absTarget = filepath.Clean(absTarget)
	if _, err := projectpath.CanonicalWithinRoot(canonBase, absTarget); err != nil {
		return &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	// 将 absTarget 的已存在祖先前缀对齐到 canonBase（避免 macOS /var 与 /private/var 的前缀差异干扰相对路径计算）。
	rel, err := filepath.Rel(canonBase, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		// 若 absTarget 使用了系统别名（如 /var -> /private/var），先解析 base 原始路径后再算相对路径。
		absBase, absErr := filepath.Abs(base)
		if absErr != nil {
			return &WorktreeIndexError{Kind: ErrWorktreeUnsafePath, Detail: absErr.Error()}
		}
		rel, err = filepath.Rel(filepath.Clean(absBase), absTarget)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return &WorktreeIndexError{
				Kind:   ErrWorktreeUnsafePath,
				Detail: fmt.Sprintf("path %q escapes base %q", target, base),
			}
		}
	}
	if rel == "." {
		return nil
	}
	cur := canonBase
	for _, seg := range strings.Split(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		info, lerr := os.Lstat(cur)
		if lerr != nil {
			if os.IsNotExist(lerr) {
				break
			}
			return lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return &WorktreeIndexError{
				Kind:   ErrWorktreeUnsafePath,
				Detail: fmt.Sprintf("symlink segment %q is forbidden", cur),
			}
		}
	}
	return nil
}

func relativeWithinNoSymlink(base, target string) (string, error) {
	if err := ensureNoSymlinkSegments(base, target); err != nil {
		return "", err
	}
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("path %q escapes root %q", target, base),
		}
	}
	return filepath.ToSlash(filepath.Clean(rel)), nil
}

func sameDirectory(a, b string) bool {
	if infoA, errA := os.Stat(a); errA == nil {
		if infoB, errB := os.Stat(b); errB == nil && os.SameFile(infoA, infoB) {
			return true
		}
	}
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func samePathString(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	ra, errA := filepath.EvalSymlinks(a)
	if errA != nil {
		ra = filepath.Clean(a)
	}
	rb, errB := filepath.EvalSymlinks(b)
	if errB != nil {
		rb = filepath.Clean(b)
	}
	return sameDirectory(ra, rb)
}
