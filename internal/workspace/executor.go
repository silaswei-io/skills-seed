package workspace

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

const defaultWorkspaceParallelismCap = 6

// EffectiveParallelism 计算实际并发数
func EffectiveParallelism(mode string, configured, projectCount int) int {
	if configured > 0 {
		return configured
	}
	if mode != domain.ModeWorkspace {
		return 1
	}
	if projectCount <= 0 {
		return 1
	}
	if projectCount > defaultWorkspaceParallelismCap {
		return defaultWorkspaceParallelismCap
	}
	return projectCount
}

// EffectiveProjectParallelism 计算工作区子项目学习/扫描并发上限（与 LLM 并发完全解耦）。
// configured > 0 时严格尊重配置值（如 1 表示串行）；configured <= 0 时使用默认值 4，并按实际子项目数封顶。
func EffectiveProjectParallelism(mode string, configured, projectCount int) int {
	if mode != domain.ModeWorkspace || projectCount <= 0 {
		return 1
	}
	limit := configured
	if limit <= 0 {
		limit = config.DefaultWorkspaceParallelism
	}
	if projectCount < limit {
		return projectCount
	}
	return limit
}

// EffectiveLocalParallelism 计算纯本地静态并发数（按 CPU 核数），与 Agent 调用并发预算解耦。
func EffectiveLocalParallelism(mode string, projectCount int) int {
	if mode != domain.ModeWorkspace || projectCount <= 0 {
		return 1
	}
	cpu := runtime.NumCPU()
	if cpu < 1 {
		cpu = 1
	}
	if projectCount < cpu {
		return projectCount
	}
	return cpu
}

// ProjectTask 是一个子项目并发任务
type ProjectTask func(ctx context.Context, project config.WorkspaceProjectConfig) error

type projectTaskError struct {
	project config.WorkspaceProjectConfig
	err     error
}

// RunProjectTasks 按并发上限执行子项目任务
func RunProjectTasks(ctx context.Context, projects []config.WorkspaceProjectConfig, parallelism int, task ProjectTask) error {
	if len(projects) == 0 {
		return nil
	}
	if parallelism <= 0 {
		parallelism = 1
	}
	if parallelism > len(projects) {
		parallelism = len(projects)
	}

	ordered := append([]config.WorkspaceProjectConfig(nil), projects...)
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].Path < ordered[j].Path
	})

	parentCtx := ctx
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	jobs := make(chan config.WorkspaceProjectConfig)
	errs := make(chan projectTaskError, len(ordered))
	var wg sync.WaitGroup

	for i := 0; i < parallelism; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for project := range jobs {
				if err := task(ctx, project); err != nil {
					errs <- projectTaskError{project: project, err: err}
					cancel(err)
					return
				}
			}
		}()
	}

	for _, project := range ordered {
		select {
		case <-ctx.Done():
			close(jobs)
			wg.Wait()
			close(errs)
			return firstProjectTaskError(errs, parentCtx.Err())
		case jobs <- project:
		}
	}
	close(jobs)
	wg.Wait()
	close(errs)

	return firstProjectTaskError(errs, parentCtx.Err())
}

func firstProjectTaskError(errs <-chan projectTaskError, parentErr error) error {
	var first *projectTaskError
	for taskErr := range errs {
		if taskErr.err != nil && first == nil {
			item := taskErr
			first = &item
		}
	}
	if parentErr != nil {
		return parentErr
	}
	if first != nil {
		return formatProjectTaskError(*first)
	}
	return nil
}

func formatProjectTaskError(taskErr projectTaskError) error {
	projectName := taskErr.project.ID
	if projectName == "" {
		projectName = taskErr.project.Path
	}
	return fmt.Errorf("%s: %w", projectName, taskErr.err)
}

// ProjectRoot 返回子项目绝对路径
func ProjectRoot(workspaceRoot string, project config.WorkspaceProjectConfig) string {
	return filepath.Join(workspaceRoot, filepath.FromSlash(project.Path))
}

// ResolveProjectRoot 返回子项目绝对路径，并确保配置路径没有逃逸工作区根目录。
func ResolveProjectRoot(workspaceRoot string, project config.WorkspaceProjectConfig) (string, error) {
	rootAbs, err := filepath.Abs(workspaceRoot)
	if err != nil {
		return "", err
	}
	projectAbs, err := filepath.Abs(ProjectRoot(rootAbs, project))
	if err != nil {
		return "", err
	}
	rootAbs = filepath.Clean(rootAbs)
	projectAbs = filepath.Clean(projectAbs)

	relPath, err := filepath.Rel(rootAbs, projectAbs)
	if err != nil {
		return "", err
	}
	if relPath == ".." || strings.HasPrefix(relPath, ".."+string(filepath.Separator)) || filepath.IsAbs(relPath) {
		return "", fmt.Errorf("%s", i18n.GetWithParams("WorkspaceProjectPathOutsideRoot", map[string]interface{}{
			"Path": project.Path,
			"Root": workspaceRoot,
		}))
	}
	return projectAbs, nil
}
