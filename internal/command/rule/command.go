package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	rulestore "github.com/silaswei-io/skills-seed/internal/infra/storage/rule"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	ruleservice "github.com/silaswei-io/skills-seed/internal/service/rule"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type options struct {
	name      string
	content   string
	file      string
	overwrite bool
	child     string
	projects  []string
	paths     []string
}

type scope struct {
	projects []string
	paths    []string
}

// Cmd 返回 rule 命令。
func Cmd(cont *container.Container) *cobra.Command {
	opts := options{}
	cmd := &cobra.Command{
		Use:     "rule",
		Short:   i18n.Get("RuleShort"),
		Long:    i18n.Get("RuleLongDesc"),
		Example: i18n.Get("RuleExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cont == nil || cont.RuleSvc == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			content, err := resolveRuleContent(opts.content, opts.file)
			if err != nil {
				return err
			}
			target, closeTarget, targetName, err := resolveTarget(cmd.Context(), cont, opts.child)
			if err != nil {
				return err
			}
			if closeTarget != nil {
				defer closeTarget()
			}
			ruleScope, err := resolveScope(cont, target, opts)
			if err != nil {
				return err
			}
			beforeByID := make(map[string]domain.Rule)
			if target.RuleRepo != nil {
				if existingRules, listErr := target.RuleRepo.List(); listErr == nil {
					for _, r := range existingRules {
						beforeByID[r.ID] = r
					}
				}
			}
			tracker := progress.New(1)
			retryProgress := agent.NewRetryProgressBinder(tracker.UpdateStep)
			ctx := retryProgress.WithContext(runtimecontext.WithSeedPath(cmd.Context(), target.SeedPath))
			label := i18n.Get("ProgressOptimizeRuleAI")
			var saved *domain.Rule
			if err := tracker.RunStep(label, func() error {
				retryProgress.StartStep(label)
				var callErr error
				saved, callErr = target.RuleSvc.UpsertRule(ctx, ruleservice.UpsertRequest{
					Name:             opts.name,
					Content:          content,
					AffectedProjects: ruleScope.projects,
					Paths:            ruleScope.paths,
					Overwrite:        opts.overwrite,
				})
				retryProgress.FinishStep(label, callErr == nil)
				return callErr
			}); err != nil {
				return err
			}
			if saved != nil {
				affectedRules := []domain.Rule{*saved}
				if prev, hadPrev := beforeByID[saved.ID]; hadPrev {
					affectedRules = append(affectedRules, prev)
				}
				if err := refreshTargetSkillsIfGenerated(cmd.Context(), target, affectedRules...); err != nil {
					return err
				}
			}
			logger.Info(i18n.GetWithParams("RuleSaved", map[string]interface{}{"Name": saved.Name, "ID": saved.ID, "Target": targetLabel(targetName)}))
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.name, "name", "", i18n.Get("RuleFlagName"))
	cmd.Flags().StringVar(&opts.content, "content", "", i18n.Get("RuleFlagContent"))
	cmd.Flags().StringVar(&opts.file, "file", "", i18n.Get("RuleFlagFile"))
	cmd.Flags().BoolVar(&opts.overwrite, "overwrite", false, i18n.Get("RuleFlagOverwrite"))
	cmd.Flags().StringVar(&opts.child, "child", "", i18n.Get("RuleFlagChild"))
	cmd.Flags().StringSliceVar(&opts.projects, "project", nil, i18n.Get("RuleFlagProject"))
	cmd.Flags().StringSliceVar(&opts.paths, "path", nil, i18n.Get("RuleFlagPath"))
	cmd.AddCommand(showCmd(cont))
	cmd.AddCommand(removeCmd(cont))
	return cmd
}

func resolveRuleContent(inlineContent, filePath string) (string, error) {
	hasContent := strings.TrimSpace(inlineContent) != ""
	trimmedFile := strings.TrimSpace(filePath)
	if hasContent && trimmedFile != "" {
		return "", fmt.Errorf("%s", i18n.Get("RuleContentFileConflict"))
	}
	if trimmedFile == "" {
		return inlineContent, nil
	}
	data, err := os.ReadFile(trimmedFile)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.GetWithParams("RuleFileReadFailed", map[string]interface{}{"Path": trimmedFile}), err)
	}
	return string(data), nil
}

func removeCmd(cont *container.Container) *cobra.Command {
	var child string
	cmd := &cobra.Command{
		Use:     "remove <rule-id>",
		Short:   i18n.Get("RuleRemoveShort"),
		Long:    i18n.Get("RuleRemoveLongDesc"),
		Example: i18n.Get("RuleRemoveExample"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil || cont.ConfigRepo == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			target, closeTarget, targetName, err := resolveTarget(cmd.Context(), cont, child)
			if err != nil {
				return err
			}
			if closeTarget != nil {
				defer closeTarget()
			}
			if target == nil || target.RuleRepo == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			existing, err := target.RuleRepo.Get(args[0])
			if errors.Is(err, rulestore.ErrNotFound) {
				return fmt.Errorf("%s", i18n.GetWithParams("RuleShowNotFound", map[string]interface{}{"ID": args[0]}))
			}
			if err != nil {
				return err
			}
			if err := target.RuleRepo.Delete(existing.ID); err != nil {
				return err
			}
			if err := refreshTargetSkillsIfGenerated(cmd.Context(), target, *existing); err != nil {
				return err
			}
			logger.Info(i18n.GetWithParams("RuleRemoved", map[string]interface{}{
				"Name":   existing.Name,
				"ID":     existing.ID,
				"Target": targetLabel(targetName),
			}))
			return nil
		},
	}
	cmd.Flags().StringVar(&child, "child", "", i18n.Get("RuleRemoveFlagChild"))
	return cmd
}

func refreshTargetSkillsIfGenerated(ctx context.Context, target *container.Container, rules ...domain.Rule) error {
	if target == nil || target.ConfigRepo == nil {
		return nil
	}
	projectCfg := target.ConfigRepo.GetProjectConfig()
	scopedCtx := runtimecontext.WithSeedPath(ctx, target.SeedPath)
	if projectCfg.Mode == domain.ModeWorkspace {
		var wsOutPath string
		if target.WorkspaceGeneratorSvc != nil && len(target.ConfigRepo.GetWorkspaceConfig().Projects) > 0 {
			outPath, err := target.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(ws.WorkspaceGenerateOptions{})
			if err == nil {
				wsOutPath = outPath
				if hasGeneratedSkillEntry(outPath) {
					if err := target.WorkspaceGeneratorSvc.GenerateWorkspaceSkills(scopedCtx); err != nil {
						return err
					}
				}
			}
		}
		for _, childID := range affectedWorkspaceChildIDs(target.ConfigRepo.GetWorkspaceConfig().Projects, rules...) {
			childTarget, closeChild, _, err := resolveTarget(ctx, target, childID)
			if err != nil {
				return err
			}
			refreshErr := refreshSingleProjectSkillIfGenerated(ctx, childTarget, target, wsOutPath)
			if closeChild != nil {
				closeChild()
			}
			if refreshErr != nil {
				return refreshErr
			}
		}
		return nil
	}
	return refreshSingleProjectSkillIfGenerated(ctx, target, nil, "")
}

func affectedWorkspaceChildIDs(projects []config.WorkspaceProjectConfig, rules ...domain.Rule) []string {
	if len(rules) == 0 {
		return nil
	}
	ids := make([]string, 0, len(projects))
	seen := make(map[string]bool, len(projects))
	for _, p := range projects {
		if len(ruleservice.ApplicableToProject(rules, p.ID, p.Path)) == 0 {
			continue
		}
		if !seen[p.ID] {
			seen[p.ID] = true
			ids = append(ids, p.ID)
		}
	}
	return ids
}

func refreshSingleProjectSkillIfGenerated(ctx context.Context, target, workspaceCont *container.Container, wsOutPath string) error {
	if target == nil || target.ConfigRepo == nil || target.GeneratorSvc == nil {
		return nil
	}
	projectCfg := target.ConfigRepo.GetProjectConfig()
	root := strings.TrimSpace(projectCfg.RootPath)
	if root == "" && strings.TrimSpace(target.SeedPath) != "" {
		root = filepath.Dir(target.SeedPath)
	}
	relOut := target.ConfigRepo.GetEffectiveSkillsPath()
	outPath, err := projectpath.ResolveOutput(root, relOut)
	if err != nil || !hasGeneratedSkillEntry(outPath) {
		return nil
	}
	opts := generator.GenerateOptions{}
	if navIdx, navHash, ok := loadExistingNavigationSnapshot(root); ok {
		opts.NavigationIndex = navIdx
		opts.NavigationHash = navHash
	}
	if workspaceCont != nil && workspaceCont.RuleRepo != nil {
		if wsRules, err := workspaceCont.RuleRepo.List(); err == nil {
			childID := strings.TrimSpace(projectCfg.Name)
			childPath := ""
			for _, p := range workspaceCont.ConfigRepo.GetWorkspaceConfig().Projects {
				if filepath.Clean(workspacediscovery.ProjectRoot(workspaceCont.ConfigRepo.GetProjectConfig().RootPath, p)) == filepath.Clean(root) {
					childID = p.ID
					childPath = p.Path
					break
				}
			}
			opts.WorkspaceRules = ruleservice.ApplicableToProject(wsRules, childID, childPath)
			opts.WorkspaceSkillOutputPath = wsOutPath
			opts.WorkspaceProjectPath = childPath
		}
	}
	scopedCtx := runtimecontext.WithSeedPath(ctx, target.SeedPath)
	return target.GeneratorSvc.GenerateSkillsWithOptions(scopedCtx, outPath, opts)
}

func loadExistingNavigationSnapshot(root string) (*codegraph.Index, string, bool) {
	if strings.TrimSpace(root) == "" {
		return nil, "", false
	}
	data, err := os.ReadFile(navigation.SnapshotPath(root))
	if err != nil {
		return nil, "", false
	}
	var idx codegraph.Index
	if err := json.Unmarshal(data, &idx); err != nil {
		return nil, "", false
	}
	codegraph.NormalizeIndex(&idx)
	hash, err := navigation.Hash(root)
	if err != nil {
		return nil, "", false
	}
	return &idx, hash, true
}

func hasGeneratedSkillEntry(outputPath string) bool {
	if strings.TrimSpace(outputPath) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(outputPath, "SKILL.md"))
	return err == nil && !info.IsDir()
}

func resolveScope(cont, target *container.Container, opts options) (scope, error) {
	ruleScope := scope{projects: stringx.UniqueNonBlank(opts.projects)}
	root := target.ConfigRepo.GetProjectConfig().RootPath
	paths, err := cleanPaths(root, opts.paths)
	if err != nil {
		return scope{}, err
	}
	ruleScope.paths = paths
	if err := validateScope(cont, opts.child, ruleScope); err != nil {
		return scope{}, err
	}
	return ruleScope, nil
}

func validateScope(cont *container.Container, child string, ruleScope scope) error {
	mode := cont.ConfigRepo.GetProjectConfig().Mode
	if strings.TrimSpace(child) != "" {
		if len(ruleScope.projects) > 0 {
			return fmt.Errorf("%s", i18n.Get("RuleChildProjectConflict"))
		}
		return nil
	}
	if mode != domain.ModeWorkspace {
		if len(ruleScope.projects) > 0 {
			return fmt.Errorf("%s", i18n.Get("RuleProjectRequiresWorkspace"))
		}
		return nil
	}
	known := make(map[string]config.WorkspaceProjectConfig)
	for _, project := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
		known[project.ID] = project
	}
	for _, id := range ruleScope.projects {
		if _, ok := known[id]; !ok {
			return fmt.Errorf("%s", i18n.GetWithParams("RuleProjectNotFound", map[string]interface{}{"Project": id}))
		}
	}
	return nil
}

func cleanPaths(root string, paths []string) ([]string, error) {
	normalized := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, path := range stringx.UniqueNonBlank(paths) {
		path = filepath.ToSlash(filepath.Clean(filepath.FromSlash(path)))
		if path == "." || path == ".." || strings.HasPrefix(path, "../") || filepath.IsAbs(filepath.FromSlash(path)) {
			return nil, fmt.Errorf("%s", i18n.GetWithParams("RulePathInvalid", map[string]interface{}{"Path": path}))
		}
		if strings.TrimSpace(root) != "" {
			if _, err := projectpath.CanonicalWithinRoot(root, filepath.Join(root, filepath.FromSlash(path))); err != nil {
				return nil, fmt.Errorf("%s", i18n.GetWithParams("RulePathInvalid", map[string]interface{}{"Path": path}))
			}
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		normalized = append(normalized, path)
	}
	return normalized, nil
}

func resolveTarget(ctx context.Context, cont *container.Container, child string) (*container.Container, func(), string, error) {
	child = strings.TrimSpace(child)
	if child == "" {
		return cont, nil, ruleTargetName(cont), nil
	}
	if cont.ConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return nil, nil, "", fmt.Errorf("%s", i18n.Get("RuleChildRequiresWorkspace"))
	}
	project, ok := findChild(cont, child)
	if !ok {
		return nil, nil, "", fmt.Errorf("%s", i18n.GetWithParams("RuleChildNotFound", map[string]interface{}{"Child": child}))
	}
	root := strings.TrimSpace(cont.ConfigRepo.GetProjectConfig().RootPath)
	if root == "" {
		var err error
		root, err = os.Getwd()
		if err != nil {
			return nil, nil, "", err
		}
	}
	projectRoot, err := workspacediscovery.ResolveProjectRoot(root, project)
	if err != nil {
		return nil, nil, "", err
	}
	childCont, err := commandutil.OpenWorkspaceChildContainer(ctx, projectRoot, project, commandutil.WorkspaceChildErrorKeys{
		NotInitialized: "RuleChildNotInitialized",
		NotGitRepo:     "RuleChildNotGitRepo",
		ModeInvalid:    "RuleChildModeInvalid",
	})
	if err != nil {
		return nil, nil, "", err
	}
	return childCont, func() { _ = childCont.Close() }, ruleProjectName(project), nil
}

func findChild(cont *container.Container, child string) (config.WorkspaceProjectConfig, bool) {
	for _, project := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
		if project.ID == child || project.Path == child || filepath.Base(filepath.Clean(project.Path)) == child {
			return project, true
		}
	}
	return config.WorkspaceProjectConfig{}, false
}

func ruleProjectName(project config.WorkspaceProjectConfig) string {
	if id := strings.TrimSpace(project.ID); id != "" {
		return id
	}
	return strings.TrimSpace(project.Path)
}

func ruleTargetName(cont *container.Container) string {
	project := cont.ConfigRepo.GetProjectConfig()
	if project.Mode == domain.ModeWorkspace {
		return domain.ModeWorkspace
	}
	if name := strings.TrimSpace(project.Name); name != "" {
		return name
	}
	return domain.ModeProject
}

func targetLabel(target string) string {
	switch target {
	case domain.ModeWorkspace:
		return i18n.Get("ResourceTargetWorkspace")
	case domain.ModeProject:
		return i18n.Get("ResourceTargetProject")
	default:
		return target
	}
}
