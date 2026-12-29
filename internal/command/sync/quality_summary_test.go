package sync

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/stretchr/testify/require"
)

func TestSyncQualitySummaryI18NAndWorkspaceMerge(t *testing.T) {
	var total domain.LearnCurrentSummary
	mergeProjectLearnSummary(&total, domain.LearnCurrentSummary{
		FilteredDeadModules:   4,
		FilteredDeadFiles:     9,
		QualityRetries:        1,
		QualityRetryRecovered: 1,
	})
	mergeProjectLearnSummary(&total, domain.LearnCurrentSummary{
		FilteredDeadModules:   3,
		FilteredDeadFiles:     6,
		QualityRetries:        2,
		QualityRetryRecovered: 1,
	})
	require.Equal(t, 7, total.FilteredDeadModules)
	require.Equal(t, 15, total.FilteredDeadFiles)
	require.Equal(t, 3, total.QualityRetries)
	require.Equal(t, 2, total.QualityRetryRecovered)

	audit := skilloutput.QualityAudit{
		SkillFiles:            12,
		ReferenceFiles:        10,
		MicroFiles:            1,
		BrokenLinks:           0,
		BrokenAnchors:         0,
		Patterns:              8,
		EvidencePatterns:      6,
		SourcePrimaryPatterns: 6,
	}
	params := map[string]interface{}{
		"Files":                 audit.SkillFiles,
		"RefFiles":              audit.ReferenceFiles,
		"MicroRatio":            audit.MicroFileRatioText(),
		"Patterns":              audit.Patterns,
		"SourcePrimaryRatio":    audit.SourcePrimaryRatioText(),
		"BrokenLinks":           audit.BrokenLinks,
		"BrokenAnchors":         audit.BrokenAnchors,
		"FilteredDeadModules":   total.FilteredDeadModules,
		"QualityRetries":        total.QualityRetries,
		"QualityRetryRecovered": total.QualityRetryRecovered,
	}

	zh := i18n.GetForLocaleWithParams(i18n.LocaleChinese, "SyncQualitySummary", params)
	require.Contains(t, zh, "产物文件 12 个")
	require.Contains(t, zh, "微文件占比 10.0% (1/10)")
	require.Contains(t, zh, "源码主证据占比 100.0% (6/6)")
	require.Contains(t, zh, "断链/断锚 0/0")
	require.Contains(t, zh, "过滤死模块 7 个")
	require.Contains(t, zh, "质量自愈重试 3 次（恢复 2 次）")

	en := i18n.GetForLocaleWithParams(i18n.LocaleEnglish, "SyncQualitySummary", params)
	require.Contains(t, en, "12 generated files")
	require.Contains(t, en, "micro-file ratio 10.0% (1/10)")
	require.Contains(t, en, "primary source evidence 100.0% (6/6)")
	require.Contains(t, en, "broken links/anchors 0/0")
	require.Contains(t, en, "filtered dead modules 7")
	require.Contains(t, en, "quality self-heal retries 3 (recovered 2)")
}
