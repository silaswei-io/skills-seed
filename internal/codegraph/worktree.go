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
		// 若从 superproject linked worktree 内的 submodule 再建直接 worktree，继续链式解析到主 superproject 对应的主 submodule。
		if isSubmodule {
			chained, chainErr := resolveWorktreeLink(ctx, mainTop, depth+1)
			if chainErr != nil {
				return nil, chainErr
			}
			if chained != nil {
				mainTop = chained.MainTop
			}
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
	// 若主仓 submodule 仅为空占位目录（未初始化，缺少 .git），返回主仓缺索引错误而非安全错误。
	if info, statErr := os.Lstat(mainSubTop); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule root %q is not a regular directory", mainSubTop),
			}
		}
		mainSubGitPath := filepath.Join(mainSubTop, ".git")
		gitInfo, gitStatErr := os.Lstat(mainSubGitPath)
		if gitStatErr != nil {
			if os.IsNotExist(gitStatErr) {
				return nil, &WorktreeIndexError{
					Kind:     ErrWorktreeMainIndexNotFound,
					MainRoot: mainSubTop,
				}
			}
			return nil, gitStatErr
		}
		if gitInfo.Mode()&os.ModeSymlink != 0 {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule .git entry %q must not be a symlink", mainSubGitPath),
			}
		}
		checkTop, topErr := defaultGitRunner.revParse(ctx, mainSubTop, "--show-toplevel")
		if topErr != nil || !samePathString(checkTop, mainSubTop) {
			return nil, &WorktreeIndexError{
				Kind:     ErrWorktreeUnsafePath,
				MainRoot: mainSubTop,
				Detail:   fmt.Sprintf("main submodule %q failed git toplevel verification", mainSubTop),
			}
		}
		checkSuper, superErr := defaultGitRunner.revParse(ctx, mainSubTop, "--show-superproject-working-tree")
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
	// submodule 的共享目录（<super>/.git/modules/<name> 或 <main>/.git/worktrees/<wt>/modules/<name>）
	// 配置了 core.worktree 时，git worktree list --porcelain 的首条 worktree 路径会输出 gitdir 本身，
	// 仅允许通过 --local 读取本地仓库配置解析主工作树，防止全局配置或环境变量劫持。
	if samePathString(rawMainTop, canonCommonDir) {
		coreWorktree, cfgErr := defaultGitRunner.localConfigGet(ctx, canonCommonDir, "core.worktree")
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

// superprojectRootFromModulesDir 在 commonDir 位于 <super>/.git/modules/<...> 或
// <main>/.git/worktrees/<wt>/modules/<...> 结构内时推导所属 superproject 工作树根目录。
func superprojectRootFromModulesDir(commonDir string) (string, bool) {
	cleaned := filepath.Clean(commonDir)
	for cur := cleaned; ; {
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		if filepath.Base(cur) == "modules" {
			if filepath.Base(parent) == ".git" {
				superRoot := filepath.Dir(parent)
				if superRoot != "" && superRoot != parent {
					return superRoot, true
				}
			}
			grandParent := filepath.Dir(parent)
			greatGrandParent := filepath.Dir(grandParent)
			if filepath.Base(grandParent) == "worktrees" && filepath.Base(greatGrandParent) == ".git" {
				if wtRoot, ok := worktreeRootFromGitDirMetadata(parent); ok {
					return wtRoot, true
				}
			}
		}
		cur = parent
	}
}

// worktreeRootFromGitDirMetadata 读取 <main>/.git/worktrees/<wt>/gitdir 还原对应 superproject worktree 根目录。
func worktreeRootFromGitDirMetadata(wtGitDir string) (string, bool) {
	metaPath := filepath.Join(wtGitDir, "gitdir")
	info, err := os.Lstat(metaPath)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return "", false
	}
	raw := strings.TrimSpace(string(data))
	if raw == "" {
		return "", false
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(wtGitDir, raw)
	}
	raw = filepath.Clean(raw)
	if filepath.Base(raw) != ".git" {
		return "", false
	}
	root := filepath.Dir(raw)
	if root == "" || root == raw {
		return "", false
	}
	return root, true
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
	targetCommonRaw, errTargetCommon := defaultGitRunner.revParse(ctx, targetRoot, "--git-common-dir")
	mainCommonRaw, errMainCommon := defaultGitRunner.revParse(ctx, mainRoot, "--git-common-dir")
	sameRepo := false
	if errTargetCommon == nil && errMainCommon == nil && targetCommonRaw != "" && mainCommonRaw != "" {
		targetCommon, errA := canonicalGitPath(targetRoot, targetCommonRaw)
		mainCommon, errB := canonicalGitPath(mainRoot, mainCommonRaw)
		if errA == nil && errB == nil && sameDirectory(targetCommon, mainCommon) {
			sameRepo = true
		}
	}

	mainHead, errMain := defaultGitRunner.headCommit(ctx, mainRoot)
	checkedUninitializedSubmodule := false
	if !sameRepo {
		// 仅当明确命中「worktree 内未初始化 submodule」（targetRoot 落入 superproject 而 mainRoot 为已初始化 submodule 顶层）时，
		// 改用 superproject HEAD 的 gitlink 提交与主仓 submodule HEAD 比较，避免跨仓库 SHA 误报分叉。
		if targetTop, errTop := defaultGitRunner.revParse(ctx, targetRoot, "--show-toplevel"); errTop == nil && targetTop != "" {
			if mainTop, errMTop := defaultGitRunner.revParse(ctx, mainRoot, "--show-toplevel"); errMTop == nil && samePathString(mainTop, mainRoot) && !samePathString(targetTop, targetRoot) {
				if subRel, relErr := relativeWithinNoSymlink(targetTop, targetRoot); relErr == nil && subRel != "" && subRel != "." {
					checkedUninitializedSubmodule = true
					linkCommit, errLink := defaultGitRunner.gitlinkCommit(ctx, targetTop, subRel)
					if errMain == nil && mainHead != "" {
						if errLink != nil || linkCommit == "" || linkCommit != mainHead {
							headDiverged = true
						}
					}
				}
			}
		}
	}
	if !checkedUninitializedSubmodule {
		// 其余全部场景（普通 linked worktree、直接 submodule worktree、Scene C 已初始化 submodule 及链式 submodule worktree）
		// 均直接比较双方 HEAD，并保留 orphan 分支（一方无 HEAD 提交）分叉判定。
		wtHead, errWt := defaultGitRunner.headCommit(ctx, targetRoot)
		switch {
		case (errWt == nil) != (errMain == nil):
			headDiverged = true
		case errWt == nil && errMain == nil && wtHead != mainHead:
			headDiverged = true
		}
	}

	statusOut, errStatus := defaultGitRunner.statusPorcelain(ctx, targetRoot)
	if errStatus == nil && statusOut != "" {
		for _, line := range strings.Split(statusOut, "\n") {
			if strings.TrimSpace(line) != "" {
				dirtyCount++
			}
		}
	}
	return headDiverged, dirtyCount
}

// gitRunner 收拢所有只读 Git 查询调用：统一净化 GIT_* 环境变量、禁用可选锁与 fsmonitor，
// 确保隔离 worktree 回退对主仓与当前 worktree 均保持绝对只读且免受外部环境/配置注入影响。
type gitRunner struct{}

var defaultGitRunner = gitRunner{}

func (g gitRunner) run(ctx context.Context, dir string, args ...string) (string, error) {
	gitArgs := make([]string, 0, len(args)+3)
	gitArgs = append(gitArgs, "--no-optional-locks", "-c", "core.fsmonitor=false")
	gitArgs = append(gitArgs, args...)
	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = g.sanitizedEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}

func (g gitRunner) revParse(ctx context.Context, dir string, flags ...string) (string, error) {
	args := make([]string, 0, len(flags)+1)
	args = append(args, "rev-parse")
	args = append(args, flags...)
	return g.run(ctx, dir, args...)
}

func (g gitRunner) localConfigGet(ctx context.Context, gitDir, key string) (string, error) {
	return g.run(ctx, "", "--git-dir", gitDir, "config", "--local", "--get", key)
}

func (g gitRunner) headCommit(ctx context.Context, dir string) (string, error) {
	return g.run(ctx, dir, "rev-parse", "--verify", "HEAD")
}

func (g gitRunner) gitlinkCommit(ctx context.Context, superDir, relPath string) (string, error) {
	out, err := g.run(ctx, superDir, "ls-tree", "HEAD", "--", filepath.ToSlash(relPath))
	if err != nil || strings.TrimSpace(out) == "" {
		return "", err
	}
	// git ls-tree 输出格式：160000 commit <sha>\t<path>
	line := strings.SplitN(out, "\n", 2)[0]
	fields := strings.Fields(line)
	if len(fields) >= 3 && fields[0] == "160000" && fields[1] == "commit" {
		return fields[2], nil
	}
	return "", nil
}

func (g gitRunner) statusPorcelain(ctx context.Context, dir string) (string, error) {
	return g.run(ctx, dir, "status", "--porcelain", "--untracked-files=normal", "--", ".")
}

func (g gitRunner) sanitizedEnv() []string {
	blocked := map[string]bool{
		"GIT_DIR":                          true,
		"GIT_WORK_TREE":                    true,
		"GIT_COMMON_DIR":                   true,
		"GIT_INDEX_FILE":                   true,
		"GIT_OBJECT_DIRECTORY":             true,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
		"GIT_CONFIG":                       true,
		"GIT_CONFIG_GLOBAL":                true,
		"GIT_CONFIG_SYSTEM":                true,
		"GIT_CONFIG_NOSYSTEM":              true,
		"GIT_CONFIG_PARAMETERS":            true,
		"GIT_CONFIG_COUNT":                 true,
		"GIT_CEILING_DIRECTORIES":          true,
		"GIT_DISCOVERY_ACROSS_FILESYSTEM":  true,
		"GIT_PREFIX":                       true,
	}
	env := os.Environ()
	filtered := make([]string, 0, len(env))
	for _, kv := range env {
		key := kv
		if eq := strings.IndexByte(kv, '='); eq >= 0 {
			key = kv[:eq]
		}
		normKey := key
		if runtime.GOOS == "windows" {
			normKey = strings.ToUpper(key)
		}
		if blocked[normKey] || strings.HasPrefix(normKey, "GIT_CONFIG_KEY_") || strings.HasPrefix(normKey, "GIT_CONFIG_VALUE_") {
			continue
		}
		filtered = append(filtered, kv)
	}
	return filtered
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	return defaultGitRunner.run(ctx, dir, args...)
}

func sanitizedGitEnv() []string {
	return defaultGitRunner.sanitizedEnv()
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
	_, err := resolveRelativeNoSymlink(base, target)
	return err
}

func relativeWithinNoSymlink(base, target string) (string, error) {
	rel, err := resolveRelativeNoSymlink(base, target)
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(filepath.Clean(rel)), nil
}

// resolveRelativeNoSymlink 规范对齐 base 与 target（兼容 macOS /var 与 /private/var 系统别名差异），
// 校验 target 严格位于 base 内且 base 之下每个已存在路径段均非符号链接，并返回相对路径。
func resolveRelativeNoSymlink(base, target string) (string, error) {
	canonBase, err := canonicalExistingDir(base)
	if err != nil {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}
	absTarget = filepath.Clean(absTarget)
	if _, err := projectpath.CanonicalWithinRoot(canonBase, absTarget); err != nil {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: err.Error(),
		}
	}

	rel, ok := relativeFromCanonicalOrRawBase(base, canonBase, absTarget)
	if !ok {
		return "", &WorktreeIndexError{
			Kind:   ErrWorktreeUnsafePath,
			Detail: fmt.Sprintf("path %q escapes base %q", target, base),
		}
	}
	if rel == "." {
		return ".", nil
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
			return "", lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", &WorktreeIndexError{
				Kind:   ErrWorktreeUnsafePath,
				Detail: fmt.Sprintf("symlink segment %q is forbidden", cur),
			}
		}
	}
	return rel, nil
}

// relativeFromCanonicalOrRawBase 计算 absTarget 相对于 base 的相对路径；
// 当 base 已规范化为 /private/var/... 而 absTarget 仍以 /var/... 表达时，按从浅到深匹配首个
// 非符号链接且 EvalSymlinks 等于 canonBase 的祖先目录，既兼容系统前缀别名又不放过根内自指软链。
func relativeFromCanonicalOrRawBase(rawBase, canonBase, absTarget string) (string, bool) {
	isInside := func(rel string, err error) bool {
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
	}
	if rel, err := filepath.Rel(canonBase, absTarget); isInside(rel, err) {
		return rel, true
	}
	if absBase, err := filepath.Abs(rawBase); err == nil {
		if rel, err := filepath.Rel(filepath.Clean(absBase), absTarget); isInside(rel, err) {
			return rel, true
		}
	}

	ancestors := make([]string, 0, 8)
	for cur := absTarget; ; {
		ancestors = append(ancestors, cur)
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	for i := len(ancestors) - 1; i >= 0; i-- {
		anc := ancestors[i]
		info, err := os.Lstat(anc)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			continue
		}
		resolved, err := filepath.EvalSymlinks(anc)
		if err != nil {
			continue
		}
		if sameDirectory(resolved, canonBase) {
			if rel, err := filepath.Rel(anc, absTarget); isInside(rel, err) {
				return rel, true
			}
		}
	}
	return "", false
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
