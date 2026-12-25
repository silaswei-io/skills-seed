// Package codegraph 提供已有能力检索入口，使用与本地扫描一致的索引和范围。
package codegraph

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	graph "github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type subcommandMeta struct {
	action   string
	usage    string
	argCount int
	shortKey string
	longKey  string
	exKey    string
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
				root, cfg, err := resolveCodeGraphTarget(cont, projectFlag)
				if err != nil {
					return err
				}
				if _, _, err := navigation.Refresh(cmd.Context(), cfg, root); err != nil {
					return err
				}
				result, err := graph.Query(cmd.Context(), root, subMeta.action, args, cfg.GetCodeGraphConfig().EffectiveRuntime())
				if err != nil {
					return err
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

func resolveCodeGraphTarget(cont *container.Container, projectFlag string) (string, config.Reader, error) {
	if cont == nil || cont.ConfigRepo == nil {
		return "", nil, fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
	}
	projectCfg := cont.ConfigRepo.GetProjectConfig()
	root := strings.TrimSpace(projectCfg.RootPath)
	if root == "" && strings.TrimSpace(cont.SeedPath) != "" {
		root = filepath.Dir(cont.SeedPath)
	}

	target := strings.TrimSpace(projectFlag)
	if projectCfg.Mode != domain.ModeWorkspace {
		if target != "" {
			return "", nil, fmt.Errorf("%s", i18n.Get("CodeGraphProjectRequiresWorkspace"))
		}
		return root, cont.ConfigRepo, nil
	}

	projects := cont.ConfigRepo.GetWorkspaceConfig().Projects
	if len(projects) == 0 {
		return "", nil, fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	available := formatAvailableWorkspaceProjects(projects)
	if target == "" {
		return "", nil, fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorkspaceProjectRequired", map[string]interface{}{
			"Projects": available,
		}))
	}

	matched, ok := findWorkspaceChildProject(projects, target)
	if !ok {
		return "", nil, fmt.Errorf("%s", i18n.GetWithParams("CodeGraphWorkspaceProjectNotFound", map[string]interface{}{
			"Project":  target,
			"Projects": available,
		}))
	}

	childRoot, err := workspacediscovery.ResolveProjectRoot(root, matched)
	if err != nil {
		return "", nil, err
	}

	childSeedPath := filepath.Join(childRoot, ".skills-seed")
	if info, err := os.Stat(layout.New(childSeedPath).Config()); err == nil && !info.IsDir() {
		childRepo, repoErr := config.NewRepository(childSeedPath, cont.ConfigRepo.GetToolLocale())
		if repoErr == nil {
			return childRoot, childRepo, nil
		}
	}
	return childRoot, cont.ConfigRepo, nil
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
