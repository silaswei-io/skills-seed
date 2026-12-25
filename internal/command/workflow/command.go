package workflow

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
	workflowstore "github.com/silaswei-io/skills-seed/internal/infra/storage/workflow"
	"github.com/silaswei-io/skills-seed/internal/projectpath"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	workflowservice "github.com/silaswei-io/skills-seed/internal/service/workflow"
	ws "github.com/silaswei-io/skills-seed/internal/service/workspace"
	"github.com/silaswei-io/skills-seed/internal/terminal/logger"
	"github.com/silaswei-io/skills-seed/internal/terminal/progress"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type options struct {
	name      string
	content   string
	file      string
	overwrite bool
	child     string
}

// Cmd 返回 workflow 命令。
func Cmd(cont *container.Container) *cobra.Command {
	opts := options{}
	cmd := &cobra.Command{
		Use:     "workflow",
		Short:   i18n.Get("WorkflowShort"),
		Long:    i18n.Get("WorkflowLongDesc"),
		Example: i18n.Get("WorkflowExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil || cont.WorkflowSvc == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			content, err := resolveWorkflowContent(opts.content, opts.file)
			if err != nil {
				return err
			}
			targetCont, closeTarget, targetName, err := resolveWorkflowTarget(cmd.Context(), cont, opts.child)
			if err != nil {
				return err
			}
			if closeTarget != nil {
				defer closeTarget()
			}
			tracker := progress.New(1)
			retryProgress := agent.NewRetryProgressBinder(tracker.UpdateStep)
			ctx := retryProgress.WithContext(runtimecontext.WithSeedPath(cmd.Context(), targetCont.SeedPath))
			label := i18n.Get("ProgressOptimizeWorkflowAI")
			var workflow *domain.Workflow
			err = tracker.RunStep(label, func() error {
				retryProgress.StartStep(label)
				var callErr error
				workflow, callErr = targetCont.WorkflowSvc.UpsertWorkflow(ctx, workflowservice.UpsertRequest{
					Name:      opts.name,
					Content:   content,
					Overwrite: opts.overwrite,
				})
				retryProgress.FinishStep(label, callErr == nil)
				return callErr
			})
			if err != nil {
				return err
			}
			logger.Info(i18n.GetWithParams("WorkflowSaved", map[string]interface{}{
				"Name":   workflow.Name,
				"ID":     workflow.ID,
				"Target": workflowTargetLabel(targetName),
			}))
			return nil
		},
	}
	cmd.Flags().StringVar(&opts.name, "name", "", i18n.Get("WorkflowFlagName"))
	cmd.Flags().StringVar(&opts.content, "content", "", i18n.Get("WorkflowFlagContent"))
	cmd.Flags().StringVar(&opts.file, "file", "", i18n.Get("WorkflowFlagFile"))
	cmd.Flags().BoolVar(&opts.overwrite, "overwrite", false, i18n.Get("WorkflowFlagOverwrite"))
	cmd.Flags().StringVar(&opts.child, "child", "", i18n.Get("WorkflowFlagChild"))
	cmd.AddCommand(showCmd(cont))
	cmd.AddCommand(removeCmd(cont))
	return cmd
}

func resolveWorkflowContent(inlineContent, filePath string) (string, error) {
	hasContent := strings.TrimSpace(inlineContent) != ""
	trimmedFile := strings.TrimSpace(filePath)
	if hasContent && trimmedFile != "" {
		return "", fmt.Errorf("%s", i18n.Get("WorkflowContentFileConflict"))
	}
	if trimmedFile == "" {
		return inlineContent, nil
	}
	data, err := os.ReadFile(trimmedFile)
	if err != nil {
		return "", fmt.Errorf("%s: %w", i18n.GetWithParams("WorkflowFileReadFailed", map[string]interface{}{"Path": trimmedFile}), err)
	}
	return string(data), nil
}

func removeCmd(cont *container.Container) *cobra.Command {
	var child string
	cmd := &cobra.Command{
		Use:     "remove <workflow-id>",
		Short:   i18n.Get("WorkflowRemoveShort"),
		Long:    i18n.Get("WorkflowRemoveLongDesc"),
		Example: i18n.Get("WorkflowRemoveExample"),
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil || cont.ConfigRepo == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			targetCont, closeTarget, targetName, err := resolveWorkflowTarget(cmd.Context(), cont, child)
			if err != nil {
				return err
			}
			if closeTarget != nil {
				defer closeTarget()
			}
			if targetCont == nil || targetCont.WorkflowRepo == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			existing, err := targetCont.WorkflowRepo.Get(args[0])
			if errors.Is(err, workflowstore.ErrNotFound) {
				return fmt.Errorf("%s", i18n.GetWithParams("WorkflowShowNotFound", map[string]interface{}{"ID": args[0]}))
			}
			if err != nil {
				return err
			}
			if err := targetCont.WorkflowRepo.Delete(existing.ID); err != nil {
				return err
			}
			if err := refreshWorkflowTargetSkillsIfGenerated(cmd.Context(), targetCont); err != nil {
				return err
			}
			logger.Info(i18n.GetWithParams("WorkflowRemoved", map[string]interface{}{
				"Name":   existing.Name,
				"ID":     existing.ID,
				"Target": workflowTargetLabel(targetName),
			}))
			return nil
		},
	}
	cmd.Flags().StringVar(&child, "child", "", i18n.Get("WorkflowRemoveFlagChild"))
	return cmd
}

func refreshWorkflowTargetSkillsIfGenerated(ctx context.Context, target *container.Container) error {
	if target == nil || target.ConfigRepo == nil {
		return nil
	}
	projectCfg := target.ConfigRepo.GetProjectConfig()
	scopedCtx := runtimecontext.WithSeedPath(ctx, target.SeedPath)
	if projectCfg.Mode == domain.ModeWorkspace {
		if target.WorkspaceGeneratorSvc == nil || len(target.ConfigRepo.GetWorkspaceConfig().Projects) == 0 {
			return nil
		}
		outPath, err := target.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(ws.WorkspaceGenerateOptions{})
		if err != nil || !hasGeneratedWorkflowSkillEntry(outPath) {
			return nil
		}
		return target.WorkspaceGeneratorSvc.GenerateWorkspaceSkills(scopedCtx)
	}
	if target.GeneratorSvc == nil {
		return nil
	}
	root := strings.TrimSpace(projectCfg.RootPath)
	if root == "" && strings.TrimSpace(target.SeedPath) != "" {
		root = filepath.Dir(target.SeedPath)
	}
	outPath, err := projectpath.ResolveOutput(root, target.ConfigRepo.GetEffectiveSkillsPath())
	if err != nil || !hasGeneratedWorkflowSkillEntry(outPath) {
		return nil
	}
	opts := generator.GenerateOptions{}
	if data, err := os.ReadFile(navigation.SnapshotPath(root)); err == nil {
		var idx codegraph.Index
		if json.Unmarshal(data, &idx) == nil {
			codegraph.NormalizeIndex(&idx)
			if hash, err := navigation.Hash(root); err == nil {
				opts.NavigationIndex = &idx
				opts.NavigationHash = hash
			}
		}
	}
	return target.GeneratorSvc.GenerateSkillsWithOptions(scopedCtx, outPath, opts)
}

func hasGeneratedWorkflowSkillEntry(outputPath string) bool {
	if strings.TrimSpace(outputPath) == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(outputPath, "SKILL.md"))
	return err == nil && !info.IsDir()
}

func resolveWorkflowTarget(ctx context.Context, cont *container.Container, child string) (*container.Container, func(), string, error) {
	child = strings.TrimSpace(child)
	if child == "" {
		return cont, nil, workflowTargetName(cont), nil
	}
	if cont.ConfigRepo.GetProjectConfig().Mode != domain.ModeWorkspace {
		return nil, nil, "", fmt.Errorf("%s", i18n.Get("WorkflowChildRequiresWorkspace"))
	}
	project, ok := findWorkflowChild(cont, child)
	if !ok {
		return nil, nil, "", fmt.Errorf("%s", i18n.GetWithParams("WorkflowChildNotFound", map[string]interface{}{"Child": child}))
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
		NotInitialized: "WorkflowChildNotInitialized",
		NotGitRepo:     "WorkflowChildNotGitRepo",
		ModeInvalid:    "WorkflowChildModeInvalid",
	})
	if err != nil {
		return nil, nil, "", err
	}
	return childCont, func() { _ = childCont.Close() }, workflowProjectName(project), nil
}

func findWorkflowChild(cont *container.Container, child string) (config.WorkspaceProjectConfig, bool) {
	for _, project := range cont.ConfigRepo.GetWorkspaceConfig().Projects {
		if project.ID == child || project.Path == child || filepath.Base(filepath.Clean(project.Path)) == child {
			return project, true
		}
	}
	return config.WorkspaceProjectConfig{}, false
}

func workflowProjectName(project config.WorkspaceProjectConfig) string {
	if id := strings.TrimSpace(project.ID); id != "" {
		return id
	}
	return strings.TrimSpace(project.Path)
}

func workflowTargetName(cont *container.Container) string {
	project := cont.ConfigRepo.GetProjectConfig()
	if project.Mode == domain.ModeWorkspace {
		return domain.ModeWorkspace
	}
	if name := strings.TrimSpace(project.Name); name != "" {
		return name
	}
	return domain.ModeProject
}

func workflowTargetLabel(target string) string {
	switch target {
	case domain.ModeWorkspace:
		return i18n.Get("ResourceTargetWorkspace")
	case domain.ModeProject:
		return i18n.Get("ResourceTargetProject")
	default:
		return target
	}
}
