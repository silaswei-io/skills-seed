package sync

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
)

type dryRunProjectSummary struct {
	Name             string
	Changed          []string
	Deleted          []string
	SkippedDocuments int
	SkippedOther     int
	OutputMissing    bool
}

// runSyncDryRun 只读预览 sync 将要处理的变更文件与生成范围，不写入任何持久化状态或输出文件。
func runSyncDryRun(ctx context.Context, out io.Writer, cont *container.Container, focusPaths []string, force bool) error {
	projectConfig := cont.ConfigRepo.GetProjectConfig()
	projectRoot, err := resolveProjectRoot(cont)
	if err != nil {
		return err
	}
	mode := "incremental"
	if force {
		mode = "full"
	}

	if projectConfig.Mode == domain.ModeWorkspace {
		return runWorkspaceSyncDryRun(ctx, out, cont, projectRoot, focusPaths, force, mode)
	}
	summary, err := collectDryRunProjectSummary(ctx, cont, projectRoot, focusPaths, force)
	if err != nil {
		return err
	}
	return printDryRunProjectSummary(out, mode, summary)
}

func runWorkspaceSyncDryRun(ctx context.Context, out io.Writer, cont *container.Container, workspaceRoot string, focusPaths []string, force bool, mode string) error {
	workspaceConfig := cont.ConfigRepo.GetWorkspaceConfig()
	if len(workspaceConfig.Projects) == 0 {
		return fmt.Errorf("%s", i18n.Get("WorkspaceProjectsMissing"))
	}
	totalChanged := 0
	totalDeleted := 0
	totalSkipped := 0
	summaries := make([]dryRunProjectSummary, 0, len(workspaceConfig.Projects))
	for _, project := range workspaceConfig.Projects {
		childCont, err := syncOpenWorkspaceChild(ctx, workspaceRoot, project)
		if err != nil {
			return err
		}
		childRoot, rootErr := resolveProjectRoot(childCont)
		if rootErr != nil {
			_ = childCont.Close()
			return rootErr
		}
		summary, collectErr := collectDryRunProjectSummary(ctx, childCont, childRoot, focusPaths, force)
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

	if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunHeader", map[string]interface{}{
		"Mode": mode,
	})); err != nil {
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
	for _, item := range summaries {
		if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunWorkspaceProjectLine", map[string]interface{}{
			"Project":       item.Name,
			"Changed":       len(item.Changed),
			"Deleted":       len(item.Deleted),
			"Skipped":       item.SkippedDocuments + item.SkippedOther,
			"OutputMissing": item.OutputMissing,
		})); err != nil {
			return err
		}
	}
	return nil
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

func collectDryRunProjectSummary(ctx context.Context, cont *container.Container, projectRoot string, focusPaths []string, force bool) (dryRunProjectSummary, error) {
	focusAbsPaths := resolveDryRunFocusPaths(projectRoot, focusPaths)
	tracker := cont.FileTracker
	if tracker == nil || !hasExistingPatternDB(cont.SeedPath) {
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
	changed := append([]string(nil), changes.AddedOrModified...)
	deleted := append([]string(nil), changes.Deleted...)
	sort.Strings(changed)
	sort.Strings(deleted)
	skippedDocs := changes.SkippedCount(fileanalysis.SkipReasonDocument)
	return dryRunProjectSummary{
		Name:             cont.ConfigRepo.GetProjectConfig().Name,
		Changed:          changed,
		Deleted:          deleted,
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

func resolveDryRunFocusPaths(projectRoot string, focusPaths []string) []string {
	if len(focusPaths) == 0 {
		return nil
	}
	resolved := make([]string, 0, len(focusPaths))
	for _, raw := range focusPaths {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if filepath.IsAbs(trimmed) {
			resolved = append(resolved, filepath.Clean(trimmed))
		} else {
			resolved = append(resolved, filepath.Join(projectRoot, filepath.FromSlash(trimmed)))
		}
	}
	return resolved
}

func printDryRunProjectSummary(out io.Writer, mode string, summary dryRunProjectSummary) error {
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunHeader", map[string]interface{}{
		"Mode": mode,
	})); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunProjectTotals", map[string]interface{}{
		"Changed":          len(summary.Changed),
		"Deleted":          len(summary.Deleted),
		"SkippedDocuments": summary.SkippedDocuments,
		"SkippedOther":     summary.SkippedOther,
		"OutputMissing":    summary.OutputMissing,
	})); err != nil {
		return err
	}
	const maxList = 30
	for i, path := range summary.Changed {
		if i >= maxList {
			if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunMoreFiles", map[string]interface{}{
				"Count": len(summary.Changed) - maxList,
			})); err != nil {
				return err
			}
			break
		}
		if _, err := fmt.Fprintf(out, "  + %s\n", path); err != nil {
			return err
		}
	}
	for i, path := range summary.Deleted {
		if i >= maxList {
			if _, err := fmt.Fprintln(out, i18n.GetWithParams("SyncDryRunMoreFiles", map[string]interface{}{
				"Count": len(summary.Deleted) - maxList,
			})); err != nil {
				return err
			}
			break
		}
		if _, err := fmt.Fprintf(out, "  - %s\n", path); err != nil {
			return err
		}
	}
	return nil
}
