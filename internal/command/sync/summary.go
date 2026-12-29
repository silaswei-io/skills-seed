package sync

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
)

type syncSummaryInput struct {
	TargetName         string
	OutputPath         string
	Duration           time.Duration
	SemanticMode       config.SemanticMode
	IsWorkspace        bool
	ProjectsTotal      int
	ProjectsChanged    int
	ProjectsFailed     int
	SkippedGenerate    bool
	Summary            domain.LearnCurrentSummary
	Audit              skilloutput.QualityAudit
	ProjectParallelism int
	LLMParallelism     int
}

func renderSyncHeader(w io.Writer, targetName string, mode config.SemanticMode, isWorkspace bool, projectCount, projectParallelism, llmParallelism int) {
	if w == nil {
		return
	}
	modeLabel := syncModeDisplayLabel(mode)
	metaParts := []string{modeLabel}
	if isWorkspace && projectCount > 0 {
		metaParts = append(metaParts, i18n.GetWithParams("SyncHeaderWorkspaceMeta", map[string]interface{}{
			"Projects":           projectCount,
			"ProjectParallelism": projectParallelism,
			"LLMParallelism":     llmParallelism,
		}))
	}
	title := "skills-seed sync"
	if strings.TrimSpace(targetName) != "" {
		title += " · " + strings.TrimSpace(targetName)
	}
	_ = ui.WriteHeader(w, title, "("+strings.Join(metaParts, " · ")+")")
	_, _ = fmt.Fprintln(w)
}

// renderSyncSummaryCard 在质量体检完成后统一渲染最终结算卡（输出至 stderr）。
// 零 LLM 模式下自动隐藏无关的 0 值语义指标（有效模式 0、源码主证据 N/A、过滤死模块 0、质量自愈重试 0 次），
// 并按多行 KV 结构输出，杜绝 80~100 列终端的孤立尾字折行。
func renderSyncSummaryCard(w io.Writer, in syncSummaryInput) {
	if w == nil {
		return
	}
	p := ui.NewPalette(w)
	durText := ui.FormatDuration(in.Duration)
	isSemantic := in.SemanticMode != config.SemanticModeOff

	_, _ = fmt.Fprintln(w)
	switch {
	case in.ProjectsFailed > 0 || in.Summary.PendingFiles > 0:
		statusTitle := i18n.Get("SyncSummaryPartialTitle")
		extra := ""
		if in.ProjectsFailed > 0 && in.ProjectsTotal > 0 {
			succeeded := in.ProjectsTotal - in.ProjectsFailed
			extra = i18n.GetWithParams("SyncSummaryPartialWorkspaceMeta", map[string]interface{}{
				"Succeeded": succeeded,
				"Total":     in.ProjectsTotal,
				"Failed":    in.ProjectsFailed,
			})
		} else if in.Summary.PendingFiles > 0 {
			extra = i18n.GetWithParams("SyncSummaryPartialPendingMeta", map[string]interface{}{
				"Pending": in.Summary.PendingFiles,
			})
		}
		line := fmt.Sprintf("%s %s  %s", p.IconWarn(), p.Bold(statusTitle), p.Dim(durText))
		if extra != "" {
			line += "  " + p.Dim("("+extra+")")
		}
		_, _ = fmt.Fprintln(w, line)
	default:
		statusTitle := i18n.Get("SyncSummaryDoneTitle")
		if in.SkippedGenerate {
			statusTitle = i18n.Get("SyncSummaryUpToDateTitle")
		}
		_, _ = fmt.Fprintf(w, "%s %s  %s\n", p.IconOK(), p.Bold(statusTitle), p.Dim(durText))
	}

	var rows []ui.KVRow
	if strings.TrimSpace(in.OutputPath) != "" {
		rows = append(rows, ui.KVRow{
			Key:   i18n.Get("SyncSummaryLabelOutput"),
			Value: in.OutputPath,
		})
	}

	if in.IsWorkspace && in.ProjectsTotal > 0 {
		rows = append(rows, ui.KVRow{
			Key: i18n.Get("SyncSummaryLabelProjects"),
			Value: i18n.GetWithParams("SyncSummaryProjectsValue", map[string]interface{}{
				"Changed": in.ProjectsChanged,
				"Total":   in.ProjectsTotal,
			}),
		})
	}

	changeParts := []string{
		i18n.GetWithParams("SyncSummaryChangesFiles", map[string]interface{}{
			"Changed": in.Summary.ChangedFiles,
			"Deleted": in.Summary.DeletedFiles,
		}),
	}
	showPatternStats := isSemantic || in.Summary.PatternsFound > 0 || in.Summary.PatternsSaved > 0 || in.Summary.PatternsRetired > 0
	if showPatternStats {
		changeParts = append(changeParts, i18n.GetWithParams("SyncSummaryChangesPatterns", map[string]interface{}{
			"Found":   in.Summary.PatternsFound,
			"Saved":   in.Summary.PatternsSaved,
			"Retired": in.Summary.PatternsRetired,
		}))
	}
	rows = append(rows, ui.KVRow{
		Key:   i18n.Get("SyncSummaryLabelChanges"),
		Value: strings.Join(changeParts, " · "),
	})

	if in.Audit.SkillFiles > 0 || in.Audit.Patterns > 0 || in.Audit.BrokenLinks > 0 || in.Audit.BrokenAnchors > 0 {
		auditParts := make([]string, 0, 4)
		if in.Audit.SkillFiles > 0 {
			auditParts = append(auditParts, i18n.GetWithParams("SyncSummaryAuditFiles", map[string]interface{}{
				"Files":      in.Audit.SkillFiles,
				"RefFiles":   in.Audit.ReferenceFiles,
				"MicroRatio": in.Audit.MicroFileRatioText(),
			}))
		}
		if isSemantic || in.Audit.Patterns > 0 {
			patternText := i18n.GetWithParams("SyncSummaryAuditPatterns", map[string]interface{}{
				"Patterns": in.Audit.Patterns,
			})
			if in.Audit.EvidencePatterns > 0 {
				patternText += " · " + i18n.GetWithParams("SyncSummaryAuditEvidence", map[string]interface{}{
					"SourcePrimaryRatio": in.Audit.SourcePrimaryRatioText(),
				})
			}
			auditParts = append(auditParts, patternText)
		}
		linkText := i18n.GetWithParams("SyncSummaryAuditLinks", map[string]interface{}{
			"BrokenLinks":   in.Audit.BrokenLinks,
			"BrokenAnchors": in.Audit.BrokenAnchors,
		})
		if in.Audit.BrokenLinks > 0 || in.Audit.BrokenAnchors > 0 {
			linkText = p.Warn(linkText)
		}
		auditParts = append(auditParts, linkText)
		if in.Summary.FilteredDeadModules > 0 {
			auditParts = append(auditParts, i18n.GetWithParams("SyncSummaryAuditDeadModules", map[string]interface{}{
				"Count": in.Summary.FilteredDeadModules,
			}))
		}
		rows = append(rows, ui.KVRow{
			Key:   i18n.Get("SyncSummaryLabelQuality"),
			Value: strings.Join(auditParts, " · "),
		})
	}

	if in.Summary.QualityRetries > 0 {
		rows = append(rows, ui.KVRow{
			Key: i18n.Get("SyncSummaryLabelSelfHeal"),
			Value: i18n.GetWithParams("SyncSummarySelfHealValue", map[string]interface{}{
				"Retries":   in.Summary.QualityRetries,
				"Recovered": in.Summary.QualityRetryRecovered,
			}),
		})
	}

	if in.Summary.PendingFiles > 0 {
		rows = append(rows, ui.KVRow{
			Key: i18n.Get("SyncSummaryLabelPending"),
			Value: p.Warn(i18n.GetWithParams("SyncSummaryPendingValue", map[string]interface{}{
				"Pending": in.Summary.PendingFiles,
			})),
		})
	} else if !isSemantic {
		rows = append(rows, ui.KVRow{
			Key:   i18n.Get("SyncSummaryLabelHint"),
			Value: p.Dim(i18n.Get("SyncSummaryLocalOnlyHint")),
		})
	}

	_ = (ui.KVTable{Indent: "  ", Gap: 2, Rows: rows}).Render(w)
}

func syncModeDisplayLabel(mode config.SemanticMode) string {
	if mode == config.SemanticModeOff {
		return i18n.Get("SyncModeLabelLocalOnly")
	}
	return i18n.Get("SyncModeLabelSemantic")
}

func targetDisplayName(cont *container.Container) string {
	if cont == nil || cont.ConfigRepo == nil {
		return ""
	}
	if name := strings.TrimSpace(cont.ConfigRepo.GetProjectConfig().Name); name != "" {
		return name
	}
	return ""
}
