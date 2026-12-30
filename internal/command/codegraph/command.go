// Package codegraph 提供已有能力检索入口，使用与本地扫描一致的索引和范围；
// 在隔离 Git worktree（含 submodule worktree）缺少本地索引时，自动只读回退主工作树索引。
package codegraph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	graph "github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

const defaultLocalRefreshCmd = "skills-seed sync"

type subcommandMeta struct {
	action   string
	usage    string
	argCount int
	shortKey string
	longKey  string
	exKey    string
}

type codeGraphTarget struct {
	root            string        // 当前待查询的项目或工作区子项目根目录
	cfg             config.Reader // 本地配置读取器；未初始化的隔离 worktree 回退时为空
	runtime         string        // 生效的 CodeGraph 运行时选择（auto / external / embedded）
	refreshCmd      string        // 提示用户构建或刷新本地索引的命令
	allowLocalBuild bool          // 非隔离 worktree 且存在本地配置时允许首次 Refresh 建库
}

var codegraphSubcommands = []subcommandMeta{
	{
		action:   "query",
		usage:    "query <search-text>",
		argCount: 1,
		shortKey: "CodeGraphQueryShort",
		longKey:  "CodeGraphQueryLongDesc",
		exKey:    "CodeGraphQueryExample",
	},
	{
		action:   "node",
		usage:    "node <symbol-id>",
		argCount: 1,
		shortKey: "CodeGraphNodeShort",
		longKey:  "CodeGraphNodeLongDesc",
		exKey:    "CodeGraphNodeExample",
	},
	{
		action:   "callers",
		usage:    "callers <symbol-id>",
		argCount: 1,
		shortKey: "CodeGraphCallersShort",
		longKey:  "CodeGraphCallersLongDesc",
		exKey:    "CodeGraphCallersExample",
	},
	{
		action:   "callees",
		usage:    "callees <symbol-id>",
		argCount: 1,
		shortKey: "CodeGraphCalleesShort",
		longKey:  "CodeGraphCalleesLongDesc",
		exKey:    "CodeGraphCalleesExample",
	},
	{
		action:   "impact",
		usage:    "impact <symbol-id>",
		argCount: 1,
		shortKey: "CodeGraphImpactShort",
		longKey:  "CodeGraphImpactLongDesc",
		exKey:    "CodeGraphImpactExample",
	},
	{
		action:   "trace",
		usage:    "trace <from-id> <to-id>",
		argCount: 2,
		shortKey: "CodeGraphTraceShort",
		longKey:  "CodeGraphTraceLongDesc",
		exKey:    "CodeGraphTraceExample",
	},
}

// Cmd 只暴露业务开发需要的只读结构查询，不透传索引修改或任意脚本。
func Cmd(cont *container.Container) *cobra.Command {
	projectFlag := ""
	cmd := &cobra.Command{
		Use:     "codegraph",
		Short:   i18n.Get("CodeGraphShort"),
		Long:    i18n.Get("CodeGraphLongDesc"),
		Example: i18n.Get("CodeGraphExample"),
	}
	cmd.PersistentFlags().StringVar(&projectFlag, "project", "", i18n.Get("CodeGraphFlagProject"))

	for _, meta := range codegraphSubcommands {
		subMeta := meta
		cmd.AddCommand(&cobra.Command{
			Use:     subMeta.usage,
			Short:   i18n.Get(subMeta.shortKey),
			Long:    i18n.Get(subMeta.longKey),
			Example: i18n.Get(subMeta.exKey),
			Args:    cobra.ExactArgs(subMeta.argCount),
			RunE: func(cmd *cobra.Command, args []string) error {
				ctx := cmd.Context()
				if ctx == nil {
					ctx = context.Background()
				}
				target, err := resolveCodeGraphTarget(ctx, cont, projectFlag)
				if err != nil {
					return err
				}
				result, fallback, err := executeCodeGraphQuery(ctx, target, subMeta.action, args)
				if err != nil {
					return err
				}
				if fallback != nil {
					if notice := formatWorktreeFallbackNotice(fallback, target.refreshCmd); notice != "" {
						_, _ = fmt.Fprintln(cmd.ErrOrStderr(), notice)
					}
				}
				var output any
				if err := json.Unmarshal(result, &output); err != nil {
					return err
				}
				encoder := json.NewEncoder(cmd.OutOrStdout())
				encoder.SetIndent("", "  ")
				return encoder.Encode(output)
			},
		})
	}
	return cmd
}

func executeCodeGraphQuery(ctx context.Context, target codeGraphTarget, action string, args []string) (json.RawMessage, *graph.WorktreeFallback, error) {
	hasLocalDB, err := graph.HasLocalIndexDB(target.root)
	if err != nil {
		return nil, nil, formatWorktreeQueryError(err, target.refreshCmd)
	}
	if hasLocalDB {
		if target.cfg != nil {
			if _, _, err := navigation.Refresh(ctx, target.cfg, target.root); err != nil {
				return nil, nil, err
			}
			result, err := graph.Query(ctx, target.root, action, args, target.runtime)
			return result, nil, err
		}
		result, err := graph.QueryReadOnly(ctx, target.root, action, args, target.runtime)
		return result, nil, err
	}

	// 本地缺少 .codegraph/codegraph.db 时，若处于隔离 Git worktree（含 submodule worktree），
	// 自动以绝对只读方式回退查询主工作树索引，严禁在主仓或当前 worktree 写入任何文件。
	fallback, err := graph.ResolveWorktreeFallback(ctx, target.root)
	if err != nil {
		return nil, nil, formatWorktreeQueryError(err, target.refreshCmd)
	}
	if fallback != nil {
		result, err := graph.QueryReadOnly(ctx, fallback.MainRoot, action, args, target.runtime)
		if err != nil {
			return nil, nil, err
		}
		return result, fallback, nil
	}

	if !target.allowLocalBuild || target.cfg == nil {
		return nil, nil, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	if _, _, err := navigation.Refresh(ctx, target.cfg, target.root); err != nil {
		return nil, nil, err
	}
	result, err := graph.Query(ctx, target.root, action, args, target.runtime)
	return result, nil, err
}

func formatWorktreeQueryError(err error, refreshCmd string) error {
	if err == nil {
		return nil
	}
	if strings.TrimSpace(refreshCmd) == "" {
		refreshCmd = defaultLocalRefreshCmd
	}
	var wtErr *graph.WorktreeIndexError
	if errors.Is(err, graph.ErrWorktreeMainIndexNotFound) {
		mainRoot := ""
		if errors.As(err, &wtErr) {
			mainRoot = wtErr.MainRoot
		}
		return fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorktreeMainIndexMissing", map[string]interface{}{
			"MainRoot":   mainRoot,
			"RefreshCmd": refreshCmd,
		}))
	}
	if errors.Is(err, graph.ErrWorktreeUnsafePath) {
		reason := err.Error()
		if errors.As(err, &wtErr) && strings.TrimSpace(wtErr.Detail) != "" {
			reason = wtErr.Detail
		}
		return fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorktreeUnsafeMainIndex", map[string]interface{}{
			"Reason": reason,
		}))
	}
	return err
}

func formatWorktreeFallbackNotice(fallback *graph.WorktreeFallback, refreshCmd string) string {
	if fallback == nil {
		return ""
	}
	if strings.TrimSpace(refreshCmd) == "" {
		refreshCmd = defaultLocalRefreshCmd
	}
	params := map[string]interface{}{
		"MainRoot":   fallback.MainRoot,
		"RefreshCmd": refreshCmd,
		"Count":      fallback.DirtyCount,
	}
	switch {
	case fallback.HeadDiverged && fallback.DirtyCount > 0:
		return i18n.GetWithParams("CodeGraphWorktreeFallbackNoticeDivergedAndDirty", params)
	case fallback.HeadDiverged:
		return i18n.GetWithParams("CodeGraphWorktreeFallbackNoticeDiverged", params)
	case fallback.DirtyCount > 0:
		return i18n.GetWithParams("CodeGraphWorktreeFallbackNoticeDirty", params)
	default:
		return i18n.GetWithParams("CodeGraphWorktreeFallbackNotice", params)
	}
}

func resolveCodeGraphTarget(ctx context.Context, cont *container.Container, projectFlag string) (codeGraphTarget, error) {
	if cont == nil || cont.ConfigRepo == nil || !cont.ConfigRepo.HasConfigFile() {
		return resolveUninitializedWorktreeTarget(ctx, projectFlag)
	}
	projectCfg := cont.ConfigRepo.GetProjectConfig()
	root := strings.TrimSpace(projectCfg.RootPath)
	if root == "" && strings.TrimSpace(cont.SeedPath) != "" {
		root = filepath.Dir(cont.SeedPath)
	}

	target := strings.TrimSpace(projectFlag)
	if projectCfg.Mode != domain.ModeWorkspace {
		if target != "" {
			return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("CodeGraphProjectRequiresWorkspace"))
		}
		return codeGraphTarget{
			root:            root,
			cfg:             cont.ConfigRepo,
			runtime:         cont.ConfigRepo.GetCodeGraphConfig().EffectiveRuntime(),
			refreshCmd:      defaultLocalRefreshCmd,
			allowLocalBuild: true,
		}, nil
	}

	projects := cont.ConfigRepo.GetWorkspaceConfig().Projects
	matched, err := resolveWorkspaceChildConfig(projects, target)
	if err != nil {
		return codeGraphTarget{}, err
	}

	childRoot, err := workspacediscovery.ResolveProjectRoot(root, matched)
	if err != nil {
		return codeGraphTarget{}, err
	}

	childCfg := config.Reader(cont.ConfigRepo)
	// 使用非跟随软链的只读沙箱校验读取子项目配置，拦截软链逃逸且绝不隐式创建默认 config.yaml。
	if _, hasChildCfg, loadErr := loadReadOnlySeedConfig(childRoot); loadErr != nil {
		return codeGraphTarget{}, formatWorktreeQueryError(loadErr, defaultLocalRefreshCmd)
	} else if hasChildCfg {
		childSeedPath := filepath.Join(childRoot, ".skills-seed")
		if childRepo, repoErr := config.OpenReadOnlyRepository(childSeedPath, cont.ConfigRepo.GetToolLocale()); repoErr == nil && childRepo.HasConfigFile() {
			childCfg = childRepo
		}
	}
	return codeGraphTarget{
		root:            childRoot,
		cfg:             childCfg,
		runtime:         childCfg.GetCodeGraphConfig().EffectiveRuntime(),
		refreshCmd:      defaultLocalRefreshCmd,
		allowLocalBuild: true,
	}, nil
}

// resolveUninitializedWorktreeTarget 处理隔离 Git worktree 因 .skills-seed 被 gitignore 而尚未初始化本地容器的场景，
// 仅以绝对只读方式读取主工作树配置（如存在）并定位当前 worktree 或其 --project 子项目。
func resolveUninitializedWorktreeTarget(ctx context.Context, projectFlag string) (codeGraphTarget, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	link, err := graph.ResolveWorktreeLink(ctx, cwd)
	if err != nil {
		return codeGraphTarget{}, formatWorktreeQueryError(err, defaultLocalRefreshCmd)
	}
	if link == nil {
		return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}

	target := strings.TrimSpace(projectFlag)
	if target == "" && !sameCleanPath(link.MainRoot, link.MainTop) {
		// 从当前子目录对应的主仓位置逐级向上到主工作树顶层查找最近的子项目配置（兼容进入 <wt>/services/api/pkg 等深层子目录）。
		subMainRoot, childCfg, hasChildCfg, childErr := findReadOnlySeedConfigUpTo(link.MainRoot, link.MainTop)
		if childErr != nil {
			return codeGraphTarget{}, formatWorktreeQueryError(childErr, defaultLocalRefreshCmd)
		}
		if hasChildCfg && childCfg.Project.Mode != domain.ModeWorkspace && !sameCleanPath(subMainRoot, link.MainTop) {
			rel, relErr := filepath.Rel(link.MainTop, subMainRoot)
			if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
				return codeGraphTarget{}, formatWorktreeQueryError(&graph.WorktreeIndexError{
					Kind:     graph.ErrWorktreeUnsafePath,
					MainRoot: subMainRoot,
					Detail:   fmt.Sprintf("subproject root %q escapes main top %q", subMainRoot, link.MainTop),
				}, defaultLocalRefreshCmd)
			}
			subWorktreeRoot := filepath.Join(link.WorktreeTop, rel)
			if _, canonErr := projectpath.CanonicalWithinRoot(link.WorktreeTop, subWorktreeRoot); canonErr != nil {
				return codeGraphTarget{}, formatWorktreeQueryError(&graph.WorktreeIndexError{
					Kind:     graph.ErrWorktreeUnsafePath,
					MainRoot: subMainRoot,
					Detail:   canonErr.Error(),
				}, defaultLocalRefreshCmd)
			}
			return codeGraphTarget{
				root:            filepath.Clean(subWorktreeRoot),
				runtime:         childCfg.CodeGraph.EffectiveRuntime(),
				refreshCmd:      defaultLocalRefreshCmd,
				allowLocalBuild: false,
			}, nil
		}
	}

	mainCfg, hasMainCfg, err := loadReadOnlySeedConfig(link.MainTop)
	if err != nil {
		return codeGraphTarget{}, formatWorktreeQueryError(err, defaultLocalRefreshCmd)
	}

	if hasMainCfg && mainCfg.Project.Mode == domain.ModeWorkspace {
		matched, err := resolveWorkspaceChildConfig(mainCfg.Workspace.Projects, target)
		if err != nil {
			return codeGraphTarget{}, err
		}
		childWorktreeRoot, err := workspacediscovery.ResolveProjectRoot(link.WorktreeTop, matched)
		if err != nil {
			return codeGraphTarget{}, err
		}
		rt := mainCfg.CodeGraph.EffectiveRuntime()
		if childMainRoot, childErr := workspacediscovery.ResolveProjectRoot(link.MainTop, matched); childErr == nil {
			childCfg, ok, loadErr := loadReadOnlySeedConfig(childMainRoot)
			if loadErr != nil {
				return codeGraphTarget{}, formatWorktreeQueryError(loadErr, defaultLocalRefreshCmd)
			}
			if ok {
				rt = childCfg.CodeGraph.EffectiveRuntime()
			}
		}
		return codeGraphTarget{
			root:            childWorktreeRoot,
			runtime:         rt,
			refreshCmd:      defaultLocalRefreshCmd,
			allowLocalBuild: false,
		}, nil
	}

	if hasMainCfg {
		if target != "" {
			return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("CodeGraphProjectRequiresWorkspace"))
		}
		return codeGraphTarget{
			root:            link.WorktreeTop,
			runtime:         mainCfg.CodeGraph.EffectiveRuntime(),
			refreshCmd:      defaultLocalRefreshCmd,
			allowLocalBuild: false,
		}, nil
	}

	if target != "" {
		return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	// 若主仓既无 .skills-seed 配置，又无 .codegraph/codegraph.db，则维持未初始化语义。
	if _, fbErr := graph.ResolveWorktreeFallback(ctx, link.WorktreeTop); fbErr != nil {
		if errors.Is(fbErr, graph.ErrWorktreeMainIndexNotFound) {
			return codeGraphTarget{}, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
		}
		return codeGraphTarget{}, formatWorktreeQueryError(fbErr, defaultLocalRefreshCmd)
	}
	return codeGraphTarget{
		root:            link.WorktreeTop,
		runtime:         graph.DefaultRuntime,
		refreshCmd:      defaultLocalRefreshCmd,
		allowLocalBuild: false,
	}, nil
}

// loadReadOnlySeedConfig 复用 projectpath 只读沙箱原语加载配置，并将安全路径异常统一映射为 WorktreeIndexError。
func loadReadOnlySeedConfig(projectRoot string) (*config.Config, bool, error) {
	cfg, ok, err := projectpath.LoadReadOnlySeedConfig(projectRoot)
	if err != nil {
		if errors.Is(err, projectpath.ErrUnsafeSeedPath) {
			return nil, false, &graph.WorktreeIndexError{
				Kind:     graph.ErrWorktreeUnsafePath,
				MainRoot: projectRoot,
				Detail:   err.Error(),
			}
		}
		return nil, false, err
	}
	return cfg, ok, nil
}

func findReadOnlySeedConfigUpTo(startDir, stopDir string) (string, *config.Config, bool, error) {
	foundRoot, cfg, ok, err := projectpath.FindReadOnlySeedConfigUpTo(startDir, stopDir)
	if err != nil {
		if errors.Is(err, projectpath.ErrUnsafeSeedPath) {
			return foundRoot, nil, false, &graph.WorktreeIndexError{
				Kind:     graph.ErrWorktreeUnsafePath,
				MainRoot: foundRoot,
				Detail:   err.Error(),
			}
		}
		return foundRoot, nil, false, err
	}
	return foundRoot, cfg, ok, nil
}

func resolveWorkspaceChildConfig(projects []config.WorkspaceProjectConfig, target string) (config.WorkspaceProjectConfig, error) {
	if len(projects) == 0 {
		return config.WorkspaceProjectConfig{}, fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	available := formatAvailableWorkspaceProjects(projects)
	if target == "" {
		return config.WorkspaceProjectConfig{}, fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorkspaceProjectRequired", map[string]interface{}{
			"Projects": available,
		}))
	}

	matched, ok := findWorkspaceChildProject(projects, target)
	if !ok {
		return config.WorkspaceProjectConfig{}, fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorkspaceProjectNotFound", map[string]interface{}{
			"Project":  target,
			"Projects": available,
		}))
	}
	return matched, nil
}

func findWorkspaceChildProject(projects []config.WorkspaceProjectConfig, target string) (config.WorkspaceProjectConfig, bool) {
	normalized := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(filepath.FromSlash(target))), "./")
	for _, project := range projects {
		cleanPath := filepath.ToSlash(filepath.Clean(filepath.FromSlash(project.Path)))
		if project.ID == target || project.ID == normalized || cleanPath == normalized || filepath.Base(cleanPath) == normalized {
			return project, true
		}
	}
	return config.WorkspaceProjectConfig{}, false
}

func formatAvailableWorkspaceProjects(projects []config.WorkspaceProjectConfig) string {
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		id := strings.TrimSpace(project.ID)
		if id == "" {
			id = strings.TrimSpace(project.Path)
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, ", ")
}

func sameCleanPath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}
