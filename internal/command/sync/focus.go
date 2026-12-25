package sync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
)

// validateSyncFocusInputs 在 sync 命令及用例入口统一前置校验 project / workspace 的 --focus 路径合法性。
func validateSyncFocusInputs(cont *container.Container, focusPaths []string) error {
	if len(focusPaths) == 0 || cont == nil || cont.ConfigRepo == nil {
		return nil
	}
	projectRoot, err := resolveProjectRoot(cont)
	if err != nil {
		return err
	}
	if cont.ConfigRepo.GetProjectConfig().Mode == domain.ModeWorkspace {
		workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
		if len(workspaceConfig.Projects) == 0 {
			return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
		}
		_, err := resolveWorkspaceFocusPlan(projectRoot, workspaceConfig.Projects, focusPaths)
		return err
	}
	_, err = resolveProjectFocusPaths(projectRoot, focusPaths)
	return err
}

type workspaceFocusTarget struct {
	Project    config.WorkspaceProjectConfig
	FocusPaths []string
}

// resolveProjectFocusPaths 校验并解析项目内的 --focus 路径，阻止越界或不存在的路径。
func resolveProjectFocusPaths(projectRoot string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	rootAbs, err := filepath.Abs(projectRoot)
	if err != nil {
		return nil, err
	}
	rootAbs = filepath.Clean(rootAbs)

	resolved := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, raw := range paths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		target, err := projectpath.Resolve(rootAbs, raw)
		if err != nil {
			return nil, err
		}
		target, err = filepath.Abs(target)
		if err != nil {
			return nil, err
		}
		target = filepath.Clean(target)
		rel, err := filepath.Rel(rootAbs, target)
		if err != nil {
			return nil, err
		}
		if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("LearnCurrentFocusOutsideRoot", map[string]interface{}{"Path": raw}))
		}
		if _, err := os.Stat(target); err != nil {
			return nil, fmt.Errorf("%s: %w", i18n.GetWithParams("LearnCurrentFocusNotAccessible", map[string]interface{}{"Path": raw}), err)
		}
		if seen[target] {
			continue
		}
		seen[target] = true
		resolved = append(resolved, target)
	}
	return resolved, nil
}

// resolveWorkspaceFocusPlan 将 workspace 级 --focus 路径路由到命中的子项目，并转换为子项目相对路径。
func resolveWorkspaceFocusPlan(workspaceRoot string, projects []config.WorkspaceProjectConfig, focusPaths []string) ([]workspaceFocusTarget, error) {
	if len(focusPaths) == 0 {
		targets := make([]workspaceFocusTarget, 0, len(projects))
		for _, project := range projects {
			targets = append(targets, workspaceFocusTarget{Project: project})
		}
		return targets, nil
	}

	resolvedFocuses, err := resolveProjectFocusPaths(workspaceRoot, focusPaths)
	if err != nil {
		return nil, err
	}
	if len(resolvedFocuses) == 0 {
		targets := make([]workspaceFocusTarget, 0, len(projects))
		for _, project := range projects {
			targets = append(targets, workspaceFocusTarget{Project: project})
		}
		return targets, nil
	}

	targets := make([]workspaceFocusTarget, 0, len(projects))
	for _, project := range projects {
		childRoot, err := workspacediscovery.ResolveProjectRoot(workspaceRoot, project)
		if err != nil {
			return nil, err
		}
		childAbs, err := filepath.Abs(childRoot)
		if err != nil {
			return nil, err
		}
		childAbs = filepath.Clean(childAbs)

		matched := false
		fullChild := false
		childRelPaths := make([]string, 0)
		seenRel := make(map[string]bool)

		for _, focusAbs := range resolvedFocuses {
			// focus 覆盖整个子项目（focus == child 或 focus 是 child 的祖先目录，如 "."）
			if isSameOrAncestorPath(focusAbs, childAbs) {
				matched = true
				fullChild = true
				continue
			}
			// focus 位于子项目内部
			if isSameOrAncestorPath(childAbs, focusAbs) {
				matched = true
				rel, err := filepath.Rel(childAbs, focusAbs)
				if err != nil {
					return nil, err
				}
				rel = filepath.ToSlash(filepath.Clean(rel))
				if rel == "." {
					fullChild = true
					continue
				}
				if !seenRel[rel] {
					seenRel[rel] = true
					childRelPaths = append(childRelPaths, rel)
				}
			}
		}
		if !matched {
			continue
		}
		if fullChild {
			childRelPaths = nil
		}
		targets = append(targets, workspaceFocusTarget{
			Project:    project,
			FocusPaths: childRelPaths,
		})
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s", i18n.Get("SyncWorkspaceFocusNoMatch"))
	}
	return targets, nil
}

func isSameOrAncestorPath(ancestor, target string) bool {
	rel, err := filepath.Rel(ancestor, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}
