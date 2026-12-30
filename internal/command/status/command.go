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
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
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
	PathErr     error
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

	if err := ui.WriteHeader(out, projectName, "("+mode+")"); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return err
	}

	p := ui.NewPalette(out)
	llmLabel := p.Dim(i18n.Get("AuthStatusUnconfigured"))
	if resolved, err := config.ResolveCurrentLLMConfig(cont.ConfigRepo.GetLLMConfig()); err == nil && resolved.Provider != "" {
		llmLabel = resolved.Provider
		if resolved.Model != "" {
			llmLabel += "/" + resolved.Model
		}
	}
	skillsDisplay := cont.ConfigRepo.GetEffectiveSkillsPath()
	skillsMeta := ""
	if links := cont.ConfigRepo.GetEffectiveSkillsLinks(); len(links) > 0 {
		skillsMeta = i18n.GetWithParams("StatusSkillsLinksMeta", map[string]interface{}{
			"Links": strings.Join(links, ", "),
		})
	}
	guidanceValue := i18n.GetWithParams("StatusGuidanceValue", map[string]interface{}{
		"Rules":     rulesCount,
		"Workflows": workflowsCount,
	})

	rows := []ui.KVRow{
		{Key: i18n.Get("StatusFieldRoot"), Value: projectRoot},
		{Key: i18n.Get("StatusFieldLLM"), Value: llmLabel},
		{Key: i18n.Get("StatusFieldSkills"), Value: skillsDisplay, Meta: skillsMeta},
		{Key: i18n.Get("StatusFieldGuidance"), Value: guidanceValue},
	}

	if mode == domain.ModeWorkspace {
		if err := (ui.KVTable{Indent: "  ", Gap: 2, Rows: rows}).Render(out); err != nil {
			return err
		}
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
		return renderWorkspaceStatus(ctx, out, cont, projectRoot)
	}
	return renderProjectStatus(ctx, out, cont, projectRoot, rows)
}

func renderProjectStatus(ctx context.Context, out io.Writer, cont *container.Container, projectRoot string, rows []ui.KVRow) error {
	p := ui.NewPalette(out)
	cg := inspectCodeGraph(projectRoot)
	sb := inspectSemanticBaseline(cont.SeedPath)
	patterns := inspectPatternsReadOnly(ctx, cont.SeedPath)

	rows = append(rows,
		ui.KVRow{Key: i18n.Get("StatusFieldCodeGraph"), Value: formatCodeGraphValue(p, cg)},
		ui.KVRow{Key: i18n.Get("StatusFieldBaseline"), Value: formatSemanticBaselineValue(p, sb)},
		ui.KVRow{Key: i18n.Get("StatusFieldPatterns"), Value: formatPatternsValue(p, patterns)},
	)
	if cont.ProfileRepo != nil {
		if profile, err := cont.ProfileRepo.Get(ctx); err == nil && profile != nil {
			rows = append(rows, ui.KVRow{
				Key: i18n.Get("StatusFieldProfile"),
				Value: i18n.GetWithParams("StatusProfileValue", map[string]interface{}{
					"Language":   profile.Language,
					"Modules":    len(profile.KeyModules),
					"Methods":    len(profile.BusinessMethods),
					"Frameworks": len(profile.Frameworks),
				}),
			})
		}
	}
	return (ui.KVTable{Indent: "  ", Gap: 2, Rows: rows}).Render(out)
}

func renderWorkspaceStatus(ctx context.Context, out io.Writer, cont *container.Container, workspaceRoot string) error {
	p := ui.NewPalette(out)
	projects := cont.ConfigRepo.GetWorkspaceConfig().Projects
	if err := ui.WriteSection(out, i18n.GetWithParams("StatusWorkspaceProjectsHeader", map[string]interface{}{
		"Count": len(projects),
	})); err != nil {
		return err
	}
	if len(projects) == 0 {
		_, err := fmt.Fprintf(out, "  %s\n", p.Dim(i18n.Get("StatusWorkspaceProjectsEmpty")))
		return err
	}

	tableRows := make([][]string, 0, len(projects))
	var diagnostics []string
	for _, project := range projects {
		item := inspectWorkspaceChild(ctx, workspaceRoot, project)
		row, childDiags := buildChildStatusRow(p, item)
		tableRows = append(tableRows, row)
		diagnostics = append(diagnostics, childDiags...)
	}

	table := ui.Table{
		Indent: "  ",
		Gap:    2,
		Headers: []string{
			i18n.Get("StatusTableColProject"),
			i18n.Get("StatusTableColPath"),
			i18n.Get("StatusTableColLanguage"),
			i18n.Get("StatusTableColInit"),
			i18n.Get("StatusTableColCodeGraph"),
			i18n.Get("StatusTableColBaseline"),
			i18n.Get("StatusTableColPatterns"),
		},
		Rows: tableRows,
	}
	if err := table.Render(out); err != nil {
		return err
	}
	if len(diagnostics) > 0 {
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
		for _, diag := range diagnostics {
			if _, err := fmt.Fprintf(out, "  %s %s\n", p.IconWarn(), p.Warn(diag)); err != nil {
				return err
			}
		}
	}
	return nil
}

func inspectWorkspaceChild(ctx context.Context, workspaceRoot string, project config.WorkspaceProjectConfig) childProjectStatus {
	item := childProjectStatus{
		ID:       project.ID,
		Path:     project.Path,
		Language: project.Language,
	}
	childRoot, err := workspacediscovery.ResolveProjectRoot(workspaceRoot, project)
	if err != nil {
		item.PathErr = err
		return item
	}
	childSeed := filepath.Join(childRoot, ".skills-seed")
	if _, err := os.Stat(layout.New(childSeed).Config()); err == nil {
		item.Initialized = true
	}
	item.CodeGraph = inspectCodeGraph(childRoot)
	item.Baseline = inspectSemanticBaseline(childSeed)
	item.Patterns = inspectPatternsReadOnly(ctx, childSeed)
	return item
}

func buildChildStatusRow(p ui.Palette, item childProjectStatus) ([]string, []string) {
	lang := strings.TrimSpace(item.Language)
	if lang == "" {
		lang = "—"
	}
	if item.PathErr != nil {
		diagnostics := []string{i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": "path: " + item.PathErr.Error(),
		})}
		return []string{item.ID, item.Path, lang, p.Error(i18n.Get("StatusStateError")), p.Dim("—"), p.Dim("—"), p.Dim("—")}, diagnostics
	}
	initState := p.IconDot() + " " + p.Dim(i18n.Get("StatusStateMissing"))
	if item.Initialized {
		initState = p.IconOK() + " " + i18n.Get("StatusStateReady")
	}
	var diagnostics []string

	cgState := p.Dim("—")
	if item.CodeGraph.Err != nil {
		cgState = p.Error(i18n.Get("StatusStateError"))
		diagnostics = append(diagnostics, i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": "CodeGraph: " + item.CodeGraph.Err.Error(),
		}))
	} else if item.CodeGraph.Ready {
		cgState = fmt.Sprintf("%d/%d", item.CodeGraph.Files, item.CodeGraph.Nodes)
	}

	sbState := p.Dim("—")
	if item.Baseline.Err != nil {
		sbState = p.Error(i18n.Get("StatusStateError"))
		diagnostics = append(diagnostics, i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": "semantic-baseline.json: " + item.Baseline.Err.Error(),
		}))
	} else if item.Baseline.Ready {
		sbState = fmt.Sprintf("%d/%d", item.Baseline.Files, item.Baseline.Nodes)
	}

	patternsState := fmt.Sprintf("%d", item.Patterns.Total)
	if item.Patterns.Locked {
		patternsState = p.Warn(i18n.Get("StatusStateLocked"))
		diagnostics = append(diagnostics, i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": i18n.Get("StatusPatternsLocked"),
		}))
	} else if item.Patterns.Err != nil {
		patternsState = p.Error(i18n.Get("StatusStateError"))
		diagnostics = append(diagnostics, i18n.GetWithParams("StatusWorkspaceChildDiagnostic", map[string]interface{}{
			"ID":     item.ID,
			"Detail": "project.db: " + item.Patterns.Err.Error(),
		}))
	}

	return []string{item.ID, item.Path, lang, initState, cgState, sbState, patternsState}, diagnostics
}

func formatCodeGraphValue(p ui.Palette, cg codeGraphStatus) string {
	if cg.Err != nil {
		return p.Error(i18n.GetWithParams("StatusCodeGraphErrorValue", map[string]interface{}{
			"Error": cg.Err.Error(),
		}))
	}
	if !cg.Ready {
		return p.Dim(i18n.Get("StatusStateMissing"))
	}
	return i18n.GetWithParams("StatusCodeGraphReadyValue", map[string]interface{}{
		"Files":     cg.Files,
		"Nodes":     cg.Nodes,
		"Edges":     cg.Edges,
		"UpdatedAt": cg.UpdatedAt,
	})
}

func formatSemanticBaselineValue(p ui.Palette, sb semanticBaselineStatus) string {
	if sb.Err != nil {
		return p.Error(i18n.GetWithParams("StatusSemanticBaselineErrorValue", map[string]interface{}{
			"Error": sb.Err.Error(),
		}))
	}
	if !sb.Ready {
		return p.Dim(i18n.Get("StatusStateMissing"))
	}
	return i18n.GetWithParams("StatusSemanticBaselineReadyValue", map[string]interface{}{
		"Files":     sb.Files,
		"Nodes":     sb.Nodes,
		"UpdatedAt": sb.UpdatedAt,
	})
}

func formatPatternsValue(p ui.Palette, patterns patternOverview) string {
	if patterns.Locked {
		return p.Warn(i18n.Get("StatusPatternsLocked"))
	}
	if patterns.Err != nil {
		return p.Error(i18n.GetWithParams("StatusPatternsErrorValue", map[string]interface{}{
			"Error": patterns.Err.Error(),
		}))
	}
	return i18n.GetWithParams("StatusPatternsValue", map[string]interface{}{
		"Total":  patterns.Total,
		"Active": patterns.Active,
		"Stale":  patterns.Stale,
	})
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
