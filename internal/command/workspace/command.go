package workspace

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

// Dependencies 描述 workspace 命令需要调用的应用用例。
type Dependencies struct {
	EnsureChildInitialized func(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfigRepo *config.Repository, locale string) error
}

// Cmd 返回 workspace 命令
func Cmd(cont *container.Container, deps ...Dependencies) *cobra.Command {
	dependencies := Dependencies{}
	if len(deps) > 0 {
		dependencies = deps[0]
	}
	workspaceCmd := &cobra.Command{
		Use:     "workspace",
		Short:   i18n.Get("WorkspaceShort"),
		Long:    i18n.Get("WorkspaceLongDesc"),
		Example: i18n.Get("WorkspaceExample"),
	}
	workspaceCmd.AddCommand(addCmd(cont, dependencies))
	workspaceCmd.AddCommand(removeCmd(cont))
	return workspaceCmd
}

func addCmd(cont *container.Container, deps Dependencies) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "add .|project-id-or-path...",
		Short:   i18n.Get("WorkspaceAddShort"),
		Long:    i18n.Get("WorkspaceAddLongDesc"),
		Example: i18n.Get("WorkspaceAddExample"),
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			workspaceRoot := cont.ConfigRepo.GetProjectConfig().RootPath
			if workspaceRoot == "" {
				var err error
				workspaceRoot, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), err)
				}
			}
			return runAddWorkspaceProjects(cmd.Context(), workspaceRoot, cont.ConfigRepo, args, deps)
		},
	}
	return cmd
}

func removeCmd(cont *container.Container) *cobra.Command {
	return &cobra.Command{
		Use:     "remove <project-id-or-path>...",
		Short:   i18n.Get("WorkspaceRemoveShort"),
		Long:    i18n.Get("WorkspaceRemoveLongDesc"),
		Example: i18n.Get("WorkspaceRemoveExample"),
		Args:    cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil || cont.ConfigRepo == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			workspaceRoot := cont.ConfigRepo.GetProjectConfig().RootPath
			if workspaceRoot == "" {
				var err error
				workspaceRoot, err = os.Getwd()
				if err != nil {
					return fmt.Errorf("%s: %w", i18n.Get("InitGetCurrentDirFailed"), err)
				}
			}
			removedIDs, err := runRemoveWorkspaceProjects(cmd.Context(), workspaceRoot, cont.ConfigRepo, args)
			if err != nil {
				return err
			}
			if err := refreshWorkspaceArtifactsAfterRemove(cmd.Context(), cont, workspaceRoot); err != nil {
				return err
			}
			logger.Info(i18n.GetWithParams("WorkspaceRemoveComplete", map[string]interface{}{
				"Projects": strings.Join(removedIDs, ", "),
			}))
			return nil
		},
	}
}

func runRemoveWorkspaceProjects(ctx context.Context, workspaceRoot string, rootConfigRepo *config.Repository, targets []string) ([]string, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	if rootConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return nil, fmt.Errorf("%s", i18n.Get("WorkspaceRemoveRequireWorkspaceMode"))
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s", i18n.Get("WorkspaceRemoveTargetRequired"))
	}

	workspaceConfig := rootConfigRepo.GetWorkspaceConfig()
	existing := workspaceConfig.Projects
	removeIdx := make(map[int]bool, len(targets))
	removedIDs := make([]string, 0, len(targets))
	seenID := make(map[string]bool, len(targets))

	for _, rawTarget := range targets {
		normalizedTarget := normalizeProjectTarget(rawTarget)
		if normalizedTarget == "" || normalizedTarget == "." {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("WorkspaceRemoveProjectNotFound", map[string]interface{}{"ProjectName": rawTarget}))
		}
		matchedIndex := -1
		for idx, project := range existing {
			cleanPath := normalizeProjectTarget(project.Path)
			if project.ID == strings.TrimSpace(rawTarget) || project.ID == normalizedTarget || cleanPath == normalizedTarget || path.Base(cleanPath) == normalizedTarget {
				matchedIndex = idx
				break
			}
		}
		if matchedIndex < 0 {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("WorkspaceRemoveProjectNotFound", map[string]interface{}{"ProjectName": rawTarget}))
		}
		removeIdx[matchedIndex] = true
		id := existing[matchedIndex].ID
		if !seenID[id] {
			seenID[id] = true
			removedIDs = append(removedIDs, id)
		}
	}

	remaining := make([]config.WorkspaceProjectConfig, 0, len(existing)-len(removeIdx))
	for idx, project := range existing {
		if !removeIdx[idx] {
			remaining = append(remaining, project)
		}
	}
	workspaceConfig.Projects = remaining
	if err := rootConfigRepo.SetWorkspaceConfig(workspaceConfig); err != nil {
		return nil, err
	}
	_ = workspaceRoot
	return removedIDs, nil
}

func refreshWorkspaceArtifactsAfterRemove(ctx context.Context, cont *container.Container, workspaceRoot string) error {
	if cont == nil || cont.ConfigRepo == nil {
		return nil
	}
	projectCfg := cont.ConfigRepo.GetProjectConfig()
	wsCfg := cont.ConfigRepo.GetWorkspaceConfig()
	name := strings.TrimSpace(projectCfg.Name)
	if name == "" {
		name = "workspace"
	}
	locale := cont.ConfigRepo.GetSkillsLocale()
	baseProfile := workspacediscovery.ProfileFromConfig(name, workspaceRoot, wsCfg)
	workspacediscovery.EnrichProfileWithStaticDependencies(baseProfile, locale)

	var mergedProfile *domain.WorkspaceProfile
	if cont.WorkspaceProfileRepo != nil {
		if storedProfile, err := cont.WorkspaceProfileRepo.Get(ctx); err == nil && storedProfile != nil {
			baseProfile.GeneratedAt = storedProfile.GeneratedAt
			mergedProfile = workspacediscovery.MergeStoredWorkspaceProfile(baseProfile, storedProfile)
			_ = cont.WorkspaceProfileRepo.Save(ctx, mergedProfile)
		}
	}
	if mergedProfile == nil {
		mergedProfile = baseProfile
	}
	if cont.WorkspaceSpecRepo != nil {
		if storedSpec, err := cont.WorkspaceSpecRepo.Get(ctx); err == nil && storedSpec != nil {
			baseSpec := workspacediscovery.SpecFromProfile(mergedProfile, locale)
			baseSpec.GeneratedAt = storedSpec.GeneratedAt
			mergedSpec := workspacediscovery.MergeStoredWorkspaceSpec(baseSpec, storedSpec, mergedProfile)
			_ = cont.WorkspaceSpecRepo.Save(ctx, mergedSpec)
		}
	}

	if cont.WorkspaceGeneratorSvc != nil {
		scopedCtx := runtimecontext.WithSeedPath(ctx, cont.SeedPath)
		if len(wsCfg.Projects) == 0 {
			// 移除最后一个子项目时无法重建工作区根技能，但必须主动清理残留的受管子仓软链。
			return cont.WorkspaceGeneratorSvc.CleanupChildSymlinks(scopedCtx)
		}
		outPath, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(ws.WorkspaceGenerateOptions{})
		if err == nil {
			if info, statErr := os.Stat(filepath.Join(outPath, "SKILL.md")); statErr == nil && !info.IsDir() {
				return cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkills(scopedCtx)
			}
		}
	}
	return nil
}

func runAddWorkspaceProjects(ctx context.Context, workspaceRoot string, rootConfigRepo *config.Repository, targets []string, deps ...Dependencies) error {
	dependencies := Dependencies{}
	if len(deps) > 0 {
		dependencies = deps[0]
	}
	if dependencies.EnsureChildInitialized == nil {
		return fmt.Errorf("workspace child initializer dependency is not configured")
	}

	if rootConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return fmt.Errorf("%s", i18n.Get("AddRequireWorkspaceMode"))
	}

	detected := workspacediscovery.DiscoverProjects(workspaceRoot)
	if len(detected) == 0 {
		return fmt.Errorf("%s", i18n.Get("AddProjectsMissing"))
	}

	selected, err := selectWorkspaceProjects(detected, targets)
	if err != nil {
		return err
	}
	if len(selected) == 0 {
		return fmt.Errorf("%s", i18n.Get("AddProjectsMissing"))
	}

	locale := rootConfigRepo.GetToolLocale()
	for _, project := range selected {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		if err := dependencies.EnsureChildInitialized(workspaceRoot, project, rootConfigRepo, locale); err != nil {
			return err
		}
	}

	workspaceConfig := rootConfigRepo.GetWorkspaceConfig()
	workspaceConfig.Projects = mergeWorkspaceProjects(workspaceConfig.Projects, selected)
	if err := rootConfigRepo.SetWorkspaceConfig(workspaceConfig); err != nil {
		return err
	}

	logger.Info(i18n.Get("AddComplete"))
	return nil
}

func selectWorkspaceProjects(detected []config.WorkspaceProjectConfig, targets []string) ([]config.WorkspaceProjectConfig, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("%s", i18n.Get("AddTargetRequired"))
	}
	if selectsAllDetectedProjects(targets) {
		return detected, nil
	}

	byID := make(map[string]config.WorkspaceProjectConfig, len(detected))
	byPath := make(map[string]config.WorkspaceProjectConfig, len(detected))
	for _, project := range detected {
		byID[project.ID] = project
		byPath[project.Path] = project
	}

	selected := make([]config.WorkspaceProjectConfig, 0, len(targets))
	seen := map[string]bool{}
	for _, target := range targets {
		normalizedTarget := normalizeProjectTarget(target)
		project, ok := byID[normalizedTarget]
		if !ok {
			project, ok = byPath[normalizedTarget]
		}
		if !ok {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("AddProjectNotFound", map[string]interface{}{"ProjectName": target}))
		}
		if seen[project.Path] {
			continue
		}
		seen[project.Path] = true
		selected = append(selected, project)
	}
	return selected, nil
}

func selectsAllDetectedProjects(targets []string) bool {
	return len(targets) == 1 && normalizeProjectTarget(targets[0]) == "."
}

func normalizeProjectTarget(target string) string {
	normalized := strings.TrimSpace(strings.ReplaceAll(target, "\\", "/"))
	if normalized == "" {
		return normalized
	}
	normalized = path.Clean(normalized)
	if normalized == "/" {
		return normalized
	}
	return strings.TrimPrefix(normalized, "./")
}

func mergeWorkspaceProjects(existing, additions []config.WorkspaceProjectConfig) []config.WorkspaceProjectConfig {
	merged := make([]config.WorkspaceProjectConfig, 0, len(existing)+len(additions))
	indexByPath := map[string]int{}
	for _, project := range existing {
		indexByPath[project.Path] = len(merged)
		merged = append(merged, project)
	}
	for _, project := range additions {
		if idx, ok := indexByPath[project.Path]; ok {
			merged[idx] = project
			continue
		}
		indexByPath[project.Path] = len(merged)
		merged = append(merged, project)
	}
	return merged
}
