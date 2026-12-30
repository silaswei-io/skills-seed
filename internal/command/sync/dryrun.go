package sync

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/learncurrent"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
)

type dryRunProjectSummary struct {
	Name             string
	Changed          []string
	Deleted          []string
	SemanticEnabled  bool
	SemanticModules  []learncurrent.SemanticModulePreview
	SkippedDocuments int
	SkippedOther     int
	OutputMissing    bool
}

// runSyncDryRun 只读预览 sync 将要处理的变更文件与生成范围，不写入任何持久化状态或输出文件。
func runSyncDryRun(ctx context.Context, out io.Writer, cont *container.Container, focusPaths []string, force bool, semanticMode config.SemanticMode, explicitSemantic bool) error {
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	projectRoot, err := resolveProjectRoot(cont)
	if err != nil {
		return err
	}
	mode := i18n.Get("SyncDryRunModeIncremental")
	if force {
		mode = i18n.Get("SyncDryRunModeFull")
	}

	if projectConfig.Mode == domain.ModeWorkspace {
		return runWorkspaceSyncDryRun(ctx, out, cont, projectRoot, focusPaths, force, mode, semanticMode, explicitSemantic)
	}
	summary, err := collectDryRunProjectSummary(ctx, cont, projectRoot, focusPaths, force, semanticMode, explicitSemantic)
	if err != nil {
		return err
	}
	return printDryRunProjectSummary(out, mode, summary)
}

func runWorkspaceSyncDryRun(ctx context.Context, out io.Writer, cont *container.Container, workspaceRoot string, focusPaths []string, force bool, mode string, semanticMode config.SemanticMode, explicitSemantic bool) error {
	workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
	if len(workspaceConfig.Projects) == 0 {
		return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	focusTargets, err := resolveWorkspaceFocusPlan(workspaceRoot, workspaceConfig.Projects, focusPaths)
	if err != nil {
		return err
	}
	totalChanged := 0
	totalDeleted := 0
	totalSkipped := 0
	summaries := make([]dryRunProjectSummary, 0, len(focusTargets))
	for _, target := range focusTargets {
		project := target.Project
		childCont, err := syncOpenWorkspaceChildWithOptions(ctx, workspaceRoot, project, container.Options{ReadOnly: true})
		if err != nil {
			return err
		}
		childRoot, rootErr := resolveProjectRoot(childCont)
		if rootErr != nil {
			_ = childCont.Close()
			return rootErr
		}
		summary, collectErr := collectDryRunProjectSummary(ctx, childCont, childRoot, target.FocusPaths, force, semanticMode, explicitSemantic)
		_ = childCont.Close()
		if collectErr != nil {
			return collectErr
		}
		summary.Name = project.ID
		summaries = append(summaries, summary)
		totalChanged += len(summary.Changed)
		totalDeleted += len(summary.Deleted)
		totalSkipped += summary.SkippedDocuments + summary.SkippedOther
	}

	p := ui.NewPalette(out)
	if err := ui.WriteHeader(out, i18n.GetWithParams("SyncDryRunHeader", map[string]interface{}{
		"Mode": mode,
	}), ""); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunWorkspaceTotals", map[string]interface{}{
		"Projects": len(summaries),
		"Changed":  totalChanged,
		"Deleted":  totalDeleted,
		"Skipped":  totalSkipped,
	})); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out); err != nil {
		return err
	}
	tableRows := make([][]string, 0, len(summaries))
	for _, item := range summaries {
		outputState := p.Success(i18n.Get("SyncDryRunOutputStateReady"))
		if item.OutputMissing {
			outputState = p.Warn(i18n.Get("SyncDryRunOutputStateMissing"))
		}
		semanticCell := p.Dim("—")
		if item.SemanticEnabled {
			semanticCell = i18n.GetWithParams("SyncDryRunSemanticModuleCount", map[string]interface{}{
				"Count": len(item.SemanticModules),
			})
		}
		tableRows = append(tableRows, []string{
			item.Name,
			fmt.Sprintf("%d", len(item.Changed)),
			fmt.Sprintf("%d", len(item.Deleted)),
			fmt.Sprintf("%d", item.SkippedDocuments+item.SkippedOther),
			outputState,
			semanticCell,
		})
	}
	return (ui.Table{
		Indent: "  ",
		Gap:    2,
		Headers: []string{
			i18n.Get("StatusTableColProject"),
			i18n.Get("SyncDryRunColChanged"),
			i18n.Get("SyncDryRunColDeleted"),
			i18n.Get("SyncDryRunColSkipped"),
			i18n.Get("SyncDryRunColOutput"),
			i18n.Get("SyncDryRunColSemantic"),
		},
		Rows: tableRows,
	}).Render(out)
}

type emptyFileTracker struct{}

func (emptyFileTracker) GetAnalyzedFile(context.Context, domain.FileAnalysisScope, string) (*domain.FileAnalysisRecord, error) {
	return nil, nil
}
func (emptyFileTracker) ListAnalyzedFiles(context.Context, domain.FileAnalysisScope) ([]domain.FileAnalysisRecord, error) {
	return nil, nil
}
func (emptyFileTracker) SaveAnalyzedFiles(context.Context, []domain.FileAnalysisRecord) error {
	return nil
}
func (emptyFileTracker) DeleteAnalyzedFiles(context.Context, domain.FileAnalysisScope, []string) error {
	return nil
}

func collectDryRunProjectSummary(ctx context.Context, cont *container.Container, projectRoot string, focusPaths []string, force bool, semanticMode config.SemanticMode, explicitSemantic bool) (dryRunProjectSummary, error) {
	focusAbsPaths, err := resolveProjectFocusPaths(projectRoot, focusPaths)
	if err != nil {
		return dryRunProjectSummary{}, err
	}
	hasDB := hasExistingPatternDB(cont.SeedPath)
	tracker := cont.FileTracker
	if tracker == nil || !hasDB {
		tracker = emptyFileTracker{}
	}
	changes, err := fileanalysis.PrepareCurrentChangesWithOptions(
		ctx,
		tracker,
		cont.ConfigRepo,
		projectRoot,
		projectRoot,
		domain.FileAnalysisScope{},
		focusAbsPaths,
		fileanalysis.CurrentChangeOptions{Force: force},
	)
	if err != nil {
		return dryRunProjectSummary{}, err
	}

	semanticPreview, err := learncurrent.PreviewSemanticDryRun(
		ctx,
		cont,
		projectRoot,
		focusPaths,
		force,
		semanticMode,
		explicitSemantic,
		changes,
		hasDB,
	)
	if err != nil {
		return dryRunProjectSummary{}, err
	}

	changedSet := make(map[string]bool, len(changes.AddedOrModified)+len(semanticPreview.ChangedFiles))
	for _, p := range changes.AddedOrModified {
		if p != "" {
			changedSet[p] = true
		}
	}
	if semanticPreview.Enabled {
		for _, p := range semanticPreview.ChangedFiles {
			if p != "" {
				changedSet[p] = true
			}
		}
	}
	changed := make([]string, 0, len(changedSet))
	for p := range changedSet {
		changed = append(changed, p)
	}
	deleted := append([]string(nil), changes.Deleted...)
	sort.Strings(changed)
	sort.Strings(deleted)
	skippedDocs := changes.SkippedCount(fileanalysis.SkipReasonDocument)
	return dryRunProjectSummary{
		Name:             cont.ConfigRepo.GetProjectConfig().Name,
		Changed:          changed,
		Deleted:          deleted,
		SemanticEnabled:  semanticPreview.Enabled,
		SemanticModules:  semanticPreview.SelectedModules,
		SkippedDocuments: skippedDocs,
		SkippedOther:     len(changes.Skipped) - skippedDocs,
		OutputMissing:    syncGeneratedSkillMissing(cont),
	}, nil
}

func hasExistingPatternDB(seedPath string) bool {
	if strings.TrimSpace(seedPath) == "" {
		return false
	}
	info, err := os.Stat(layout.New(seedPath).ProjectDB())
	return err == nil && !info.IsDir()
}

func printDryRunProjectSummary(out io.Writer, mode string, summary dryRunProjectSummary) error {
	p := ui.NewPalette(out)
	if err := ui.WriteHeader(out, i18n.GetWithParams("SyncDryRunHeader", map[string]interface{}{
		"Mode": mode,
	}), ""); err != nil {
		return err
	}
	outputState := i18n.Get("SyncDryRunOutputStateReady")
	if summary.OutputMissing {
		outputState = i18n.Get("SyncDryRunOutputStateMissing")
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunProjectTotals", map[string]interface{}{
		"Changed":          len(summary.Changed),
		"Deleted":          len(summary.Deleted),
		"SkippedDocuments": summary.SkippedDocuments,
		"SkippedOther":     summary.SkippedOther,
		"OutputMissing":    outputState,
	})); err != nil {
		return err
	}
	if summary.SemanticEnabled {
		if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunSemanticModules", map[string]interface{}{
			"Modules": len(summary.SemanticModules),
		})); err != nil {
			return err
		}
		for _, mod := range summary.SemanticModules {
			line := i18n.GetWithParams("SyncDryRunSemanticModuleLine", map[string]interface{}{
				"Path":  mod.Path,
				"Count": mod.FileCount,
			})
			if _, err := fmt.Fprintf(out, "  %s %s\n", p.Accent("*"), line); err != nil {
				return err
			}
		}
	}
	const maxList = 30
	for i, path := range summary.Changed {
		if i >= maxList {
			if _, err := fmt.Fprintln(out, "  "+p.Dim(i18n.GetWithParams("SyncDryRunMoreFiles", map[string]interface{}{
				"Count": len(summary.Changed) - maxList,
			}))); err != nil {
				return err
			}
			break
		}
		if _, err := fmt.Fprintf(out, "  %s %s\n", p.Success("+"), path); err != nil {
			return err
		}
	}
	for i, path := range summary.Deleted {
		if i >= maxList {
			if _, err := fmt.Fprintln(out, "  "+p.Dim(i18n.GetWithParams("SyncDryRunMoreFiles", map[string]interface{}{
				"Count": len(summary.Deleted) - maxList,
			}))); err != nil {
				return err
			}
			break
		}
		if _, err := fmt.Fprintf(out, "  %s %s\n", p.Error("-"), path); err != nil {
			return err
		}
	}
	return nil
}
