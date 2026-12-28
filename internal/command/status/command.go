// Package status 提供只读的项目/工作区状态概览命令，替代原 profile 与 log 命令。
package status

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	workspacediscovery "github.com/silaswei-io/skills-seed/internal/workspace"
	"github.com/spf13/cobra"
)

type codeGraphStatus struct {
	Ready     bool
	Files     int
	Nodes     int
	Edges     int
	UpdatedAt string
	Err       error
}

type semanticBaselineStatus struct {
	Ready     bool
	Files     int
	Nodes     int
	UpdatedAt string
	Err       error
}

type patternOverview struct {
	Total  int
	Active int
	Stale  int
	Locked bool
	Err    error
}

type childProjectStatus struct {
	ID          string
	Path        string
	Language    string
	Initialized bool
	CodeGraph   codeGraphStatus
	Baseline    semanticBaselineStatus
	Patterns    patternOverview
}

// Cmd 返回 status 只读状态命令。
func Cmd(cont *container.Container) *cobra.Command {
	return &cobra.Command{
		Use:     "status",
		Short:   i18n.Get("StatusShort"),
		Long:    i18n.Get("StatusLongDesc"),
		Example: i18n.Get("StatusExample"),
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cont == nil {
				return fmt.Errorf("%s", i18n.Get("ErrNotInitialized"))
			}
			return renderStatus(cmd.Context(), cmd.OutOrStdout(), cont)
		},
	}
}

func renderStatus(ctx context.Context, out io.Writer, cont *container.Container) error {
	projectCfg := cont.ConfigRepo.GetProjectConfig()
	projectRoot := projectCfg.RootPath
	if strings.TrimSpace(projectRoot) == "" {
		projectRoot = filepath.Dir(cont.SeedPath)
	}
	projectName := projectCfg.Name
	if strings.TrimSpace(projectName) == "" {
		projectName = filepath.Base(projectRoot)
	}
	mode := projectCfg.Mode
	if strings.TrimSpace(mode) == "" {
		mode = domain.ModeProject
	}

	rulesCount := 0
	if cont.RuleRepo != nil {
		if items, err := cont.RuleRepo.List(); err == nil {
			rulesCount = len(items)
		}
	}
	workflowsCount := 0
	if cont.WorkflowRepo != nil {
		if items, err := cont.WorkflowRepo.List(); err == nil {
			workflowsCount = len(items)
		}
	}

	if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusHeader", map[string]interface{}{
		"Name": projectName,
		"Mode": mode,
	})); err != nil {
		return err
	}
	llmLabel := i18n.Get("AuthStatusUnconfigured")
	if resolved, err := config.ResolveCurrentLLMConfig(cont.ConfigRepo.GetLLMConfig()); err == nil && resolved.Provider != "" {
		llmLabel = resolved.Provider
		if resolved.Model != "" {
			llmLabel += "/" + resolved.Model
		}
	}
	skillsDisplay := cont.ConfigRepo.GetEffectiveSkillsPath()
	if links := cont.ConfigRepo.GetEffectiveSkillsLinks(); len(links) > 0 {
		skillsDisplay = fmt.Sprintf("%s (links: %s)", skillsDisplay, strings.Join(links, ", "))
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusRootLine", map[string]interface{}{
		"Root":       projectRoot,
		"Agent":      llmLabel,
		"SkillsPath": skillsDisplay,
	})); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusGuidanceLine", map[string]interface{}{
		"Rules":     rulesCount,
		"Workflows": workflowsCount,
	})); err != nil {
		return err
	}

	if mode == domain.ModeWorkspace {
		return renderWorkspaceStatus(ctx, out, cont, projectRoot)
	}
	return renderProjectStatus(ctx, out, cont, projectRoot)
}

func renderProjectStatus(ctx context.Context, out io.Writer, cont *container.Container, projectRoot string) error {
	cg := inspectCodeGraph(projectRoot)
	sb := inspectSemanticBaseline(cont.SeedPath)
	patterns := inspectPatternsReadOnly(ctx, cont.SeedPath)

	if err := printCodeGraphLine(out, "", cg); err != nil {
		return err
	}
	if err := printSemanticBaselineLine(out, "", sb); err != nil {
		return err
	}
	if err := printPatternsLine(out, "", patterns); err != nil {
		return err
	}
	if cont.ProfileRepo != nil {
		if profile, err := cont.ProfileRepo.Get(ctx); err == nil && profile != nil {
			if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusProfileLine", map[string]interface{}{
				"Language":   profile.Language,
				"Modules":    len(profile.KeyModules),
				"Methods":    len(profile.BusinessMethods),
				"Frameworks": len(profile.Frameworks),
			})); err != nil {
				return err
			}
		}
	}
	return nil
}

func renderWorkspaceStatus(ctx context.Context, out io.Writer, cont *container.Container, workspaceRoot string) error {
	projects := cont.ConfigRepo.GetWorkspaceConfig().Projects
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusWorkspaceProjectsHeader", map[string]interface{}{
		"Count": len(projects),
	})); err != nil {
		return err
	}
	if len(projects) == 0 {
		_, err := fmt.Fprintln(out, i18n.Get("StatusWorkspaceProjectsEmpty"))
		return err
	}
	for _, project := range projects {
		item := inspectWorkspaceChild(ctx, workspaceRoot, project)
		if err := printChildStatus(out, item); err != nil {
			return err
		}
	}
	return nil
}

func inspectWorkspaceChild(ctx context.Context, workspaceRoot string, project config.WorkspaceProjectConfig) childProjectStatus {
	childRoot := workspacediscovery.ProjectRoot(workspaceRoot, project)
	childSeed := filepath.Join(childRoot, ".skills-seed")
	item := childProjectStatus{
		ID:       project.ID,
		Path:     project.Path,
		Language: project.Language,
	}
	if _, err := os.Stat(layout.New(childSeed).Config()); err == nil {
		item.Initialized = true
	}
	item.CodeGraph = inspectCodeGraph(childRoot)
	item.Baseline = inspectSemanticBaseline(childSeed)
	item.Patterns = inspectPatternsReadOnly(ctx, childSeed)
	return item
}

func printChildStatus(out io.Writer, item childProjectStatus) error {
	initState := i18n.Get("StatusStateMissing")
	if item.Initialized {
		initState = i18n.Get("StatusStateReady")
	}
	var diagnostics []string

	cgState := i18n.Get("StatusStateMissing")
	if item.CodeGraph.Err != nil {
		cgState = i18n.Get("StatusStateError")
		diagnostics = append(diagnostics, "CodeGraph: "+item.CodeGraph.Err.Error())
	} else if item.CodeGraph.Ready {
		cgState = fmt.Sprintf("%d/%d", item.CodeGraph.Files, item.CodeGraph.Nodes)
	}

	sbState := i18n.Get("StatusStateMissing")
	if item.Baseline.Err != nil {
		sbState = i18n.Get("StatusStateError")
		diagnostics = append(diagnostics, "semantic-baseline.json: "+item.Baseline.Err.Error())
	} else if item.Baseline.Ready {
		sbState = fmt.Sprintf("%d/%d", item.Baseline.Files, item.Baseline.Nodes)
	}

	var patternsState any = item.Patterns.Total
	if item.Patterns.Locked {
		patternsState = i18n.Get("StatusStateLocked")
		diagnostics = append(diagnostics, i18n.Get("StatusPatternsLocked"))
	} else if item.Patterns.Err != nil {
		patternsState = i18n.Get("StatusStateError")
		diagnostics = append(diagnostics, "project.db: "+item.Patterns.Err.Error())
	}

	lang := item.Language
	if strings.TrimSpace(lang) == "" {
		lang = "-"
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusWorkspaceProjectLine", map[string]interface{}{
		"ID":          item.ID,
		"Path":        item.Path,
		"Language":    lang,
		"Initialized": initState,
		"CodeGraph":   cgState,
		"Baseline":    sbState,
		"Patterns":    patternsState,
	})); err != nil {
		return err
	}
	for _, detail := range diagnostics {
		if _, err := fmt.Fprintln(out, i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": detail,
		})); err != nil {
			return err
		}
	}
	return nil
}

func printCodeGraphLine(out io.Writer, prefix string, cg codeGraphStatus) error {
	if cg.Err != nil {
		_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusCodeGraphError", map[string]interface{}{
			"Error": cg.Err.Error(),
		}))
		return err
	}
	if !cg.Ready {
		_, err := fmt.Fprintln(out, prefix+i18n.Get("StatusCodeGraphMissing"))
		return err
	}
	_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusCodeGraphReady", map[string]interface{}{
		"Files":     cg.Files,
		"Nodes":     cg.Nodes,
		"Edges":     cg.Edges,
		"UpdatedAt": cg.UpdatedAt,
	}))
	return err
}

func printSemanticBaselineLine(out io.Writer, prefix string, sb semanticBaselineStatus) error {
	if sb.Err != nil {
		_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusSemanticBaselineError", map[string]interface{}{
			"Error": sb.Err.Error(),
		}))
		return err
	}
	if !sb.Ready {
		_, err := fmt.Fprintln(out, prefix+i18n.Get("StatusSemanticBaselineMissing"))
		return err
	}
	_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusSemanticBaselineReady", map[string]interface{}{
		"Files":     sb.Files,
		"Nodes":     sb.Nodes,
		"UpdatedAt": sb.UpdatedAt,
	}))
	return err
}

func printPatternsLine(out io.Writer, prefix string, patterns patternOverview) error {
	if patterns.Locked {
		_, err := fmt.Fprintln(out, prefix+i18n.Get("StatusPatternsLocked"))
		return err
	}
	if patterns.Err != nil {
		_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusPatternsError", map[string]interface{}{
			"Error": patterns.Err.Error(),
		}))
		return err
	}
	_, err := fmt.Fprintln(out, prefix+i18n.GetWithParams("StatusPatternsLine", map[string]interface{}{
		"Total":  patterns.Total,
		"Active": patterns.Active,
		"Stale":  patterns.Stale,
	}))
	return err
}

func inspectCodeGraph(projectRoot string) codeGraphStatus {
	snapshotPath := navigation.SnapshotPath(projectRoot)
	info, err := os.Stat(snapshotPath)
	if err != nil {
		if os.IsNotExist(err) {
			return codeGraphStatus{}
		}
		return codeGraphStatus{Err: err}
	}
	if info.IsDir() {
		return codeGraphStatus{Err: errors.New("navigation.json is a directory")}
	}
	data, err := os.ReadFile(snapshotPath)
	if err != nil {
		return codeGraphStatus{Err: err}
	}
	var index codegraph.Index
	if err := json.Unmarshal(data, &index); err != nil {
		return codeGraphStatus{Err: err}
	}
	return codeGraphStatus{
		Ready:     true,
		Files:     len(index.Files),
		Nodes:     len(index.Nodes),
		Edges:     len(index.Calls) + len(index.Dependencies),
		UpdatedAt: info.ModTime().Format(time.RFC3339),
	}
}

func inspectSemanticBaseline(seedPath string) semanticBaselineStatus {
	baselinePath := layout.New(seedPath).SemanticBaseline()
	info, err := os.Stat(baselinePath)
	if err != nil {
		if os.IsNotExist(err) {
			return semanticBaselineStatus{}
		}
		return semanticBaselineStatus{Err: err}
	}
	if info.IsDir() {
		return semanticBaselineStatus{Err: errors.New("semantic-baseline.json is a directory")}
	}
	data, err := os.ReadFile(baselinePath)
	if err != nil {
		return semanticBaselineStatus{Err: err}
	}
	var baseline struct {
		Version int `json:"version"`
		Entries map[string]struct {
			Symbols []json.RawMessage `json:"sym"`
		} `json:"entries"`
		Files      []json.RawMessage `json:"files"`
		Nodes      []json.RawMessage `json:"nodes"`
		FileHashes map[string]string `json:"file_hashes"`
	}
	if err := json.Unmarshal(data, &baseline); err != nil {
		return semanticBaselineStatus{Err: err}
	}
	if len(baseline.Entries) > 0 || (baseline.Version >= 2 && len(baseline.Files) == 0 && len(baseline.Nodes) == 0 && len(baseline.FileHashes) == 0) {
		nodes := 0
		for _, entry := range baseline.Entries {
			nodes += len(entry.Symbols)
		}
		return semanticBaselineStatus{
			Ready:     true,
			Files:     len(baseline.Entries),
			Nodes:     nodes,
			UpdatedAt: info.ModTime().Format(time.RFC3339),
		}
	}
	files := len(baseline.Files)
	if len(baseline.FileHashes) > files {
		files = len(baseline.FileHashes)
	}
	return semanticBaselineStatus{
		Ready:     true,
		Files:     files,
		Nodes:     len(baseline.Nodes),
		UpdatedAt: info.ModTime().Format(time.RFC3339),
	}
}

func inspectPatternsReadOnly(ctx context.Context, seedPath string) patternOverview {
	if strings.TrimSpace(seedPath) == "" {
		return patternOverview{}
	}
	dbPath := layout.New(seedPath).ProjectDB()
	info, err := os.Stat(dbPath)
	if err != nil {
		if os.IsNotExist(err) {
			return patternOverview{}
		}
		return patternOverview{Err: err}
	}
	if info.IsDir() {
		return patternOverview{Err: errors.New("project.db is a directory")}
	}
	repo, err := boltdb.NewReadOnlyPatternRepository(dbPath)
	if err != nil {
		return patternOverview{
			Locked: boltdb.IsLockTimeout(err),
			Err:    err,
		}
	}
	defer repo.Close()
	patterns, err := repo.GetAll(ctx)
	if err != nil {
		return patternOverview{Err: err}
	}
	return summarizePatterns(patterns)
}

func summarizePatterns(patterns []domain.Pattern) patternOverview {
	overview := patternOverview{Total: len(patterns)}
	for _, p := range patterns {
		switch domain.NormalizePatternStatus(p.Status) {
		case domain.PatternStatusStale:
			overview.Stale++
		default:
			overview.Active++
		}
	}
	return overview
}
