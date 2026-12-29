package sync

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/learncurrent"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/silaswei-io/skills-seed/internal/service/syncflow"
	"github.com/silaswei-io/skills-seed/internal/terminal/ui"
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

func TestCollectProjectQualityAuditAllowsEnclosingWorkspaceRuleBacklinks(t *testing.T) {
	wsRoot := t.TempDir()
	wsSeedDir := filepath.Join(wsRoot, ".skills-seed")
	childRoot := filepath.Join(wsRoot, "services", "billing")
	childSeedDir := filepath.Join(childRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(wsSeedDir, 0o755))
	require.NoError(t, os.MkdirAll(childSeedDir, 0o755))

	// 初始化外层工作区配置与工作区根技能规则目录
	wsCfgRepo, err := config.NewRepository(wsSeedDir, config.DefaultToolLocale)
	require.NoError(t, err)
	wsCfg := wsCfgRepo.Get()
	wsCfg.Project.Name = "acme-workspace"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Skills.Target = "codex"
	wsCfg.Skills.Paths = map[string]string{"codex": ".agents/skills/acme-workspace-dev"}
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "billing", Path: "services/billing", Language: "go"},
	}
	require.NoError(t, wsCfgRepo.Update(wsCfg))
	wsRuleFile := filepath.Join(wsRoot, ".agents", "skills", "acme-workspace-dev", filepath.FromSlash(ruleoutput.RuleOutputDir()), "shared-policy.md")
	require.NoError(t, os.MkdirAll(filepath.Dir(wsRuleFile), 0o755))
	require.NoError(t, os.WriteFile(wsRuleFile, []byte("# Shared Policy\n\nFollow workspace conventions.\n"), 0o644))

	// 子项目 skill 中的 SKILL.md 回链外层工作区规则文件
	childSkillDir := filepath.Join(childRoot, ".agents", "skills", "billing-dev")
	require.NoError(t, os.MkdirAll(childSkillDir, 0o755))
	relRuleLink, err := filepath.Rel(childSkillDir, wsRuleFile)
	require.NoError(t, err)
	skillMD := "---\nname: billing-dev\ndescription: billing skill\n---\n\n# Billing\n\n- [Shared Policy](" + filepath.ToSlash(relRuleLink) + ")\n"
	require.NoError(t, os.WriteFile(filepath.Join(childSkillDir, "SKILL.md"), []byte(skillMD), 0o644))

	childCfgRepo, err := config.NewRepository(childSeedDir, config.DefaultToolLocale)
	require.NoError(t, err)
	childCfg := childCfgRepo.Get()
	childCfg.Project.Name = "billing"
	childCfg.Project.Mode = domain.ModeProject
	childCfg.Project.RootPath = childRoot
	childCfg.Skills.Target = "codex"
	childCfg.Skills.Paths = map[string]string{"codex": ".agents/skills/billing-dev"}
	require.NoError(t, childCfgRepo.Update(childCfg))

	childCont := &container.Container{
		SeedPath:   childSeedDir,
		ConfigRepo: childCfgRepo,
	}

	// 单项目 sync（workspaceSkillOutputPath == ""）必须自动发现外层工作区规则目录，绝不误报 BrokenLinks。
	audit := collectProjectQualityAudit(context.Background(), childCont, "")
	require.Equal(t, 1, audit.SkillFiles)
	require.Equal(t, 0, audit.BrokenLinks, "legitimate enclosing workspace rule backlink must not be reported as broken link")
	require.Equal(t, 0, audit.BrokenAnchors)
}

func TestRenderSyncSummaryCardHidesZeroLLMNoiseAndShowsSemanticMetrics(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	// 1. 零 LLM 模式：隐藏无关 0 值（有效模式 0、源码主证据 N/A、过滤死模块 0、质量自愈 0）
	var localBuf bytes.Buffer
	renderSyncSummaryCard(&localBuf, syncSummaryInput{
		TargetName:   "my-service",
		OutputPath:   ".agents/skills/my-service",
		Duration:     1200 * time.Millisecond,
		SemanticMode: config.SemanticModeOff,
		Summary: domain.LearnCurrentSummary{
			ChangedFiles: 12,
			DeletedFiles: 0,
		},
		Audit: skilloutput.QualityAudit{
			SkillFiles:     8,
			ReferenceFiles: 7,
			MicroFiles:     0,
		},
	})
	localOut := localBuf.String()
	require.Contains(t, localOut, "同步完成")
	require.Contains(t, localOut, "1.2s")
	require.Contains(t, localOut, ".agents/skills/my-service")
	require.Contains(t, localOut, "产物 8 文件")
	require.NotContains(t, localOut, "有效模式 0")
	require.NotContains(t, localOut, "N/A")
	require.NotContains(t, localOut, "质量自愈")
	require.NotContains(t, localOut, "过滤死模块")
	require.Contains(t, localOut, "--semantic")

	// 2. Semantic 模式 + 自愈 + 挂起文件：展示部分完成、源码主证据、质量自愈与续跑建议
	var semBuf bytes.Buffer
	renderSyncSummaryCard(&semBuf, syncSummaryInput{
		TargetName:      "acme-ws",
		OutputPath:      ".agents/skills/acme-ws",
		Duration:        42 * time.Second,
		SemanticMode:    config.SemanticModeSignature,
		IsWorkspace:     true,
		ProjectsTotal:   4,
		ProjectsChanged: 3,
		Summary: domain.LearnCurrentSummary{
			ChangedFiles:          20,
			DeletedFiles:          1,
			PatternsFound:         10,
			PatternsSaved:         8,
			PendingFiles:          2,
			QualityRetries:        2,
			QualityRetryRecovered: 1,
		},
		Audit: skilloutput.QualityAudit{
			SkillFiles:            14,
			ReferenceFiles:        12,
			Patterns:              8,
			EvidencePatterns:      8,
			SourcePrimaryPatterns: 8,
		},
	})
	semOut := semBuf.String()
	require.Contains(t, semOut, "同步部分完成")
	require.Contains(t, semOut, "有效模式 8 条")
	require.Contains(t, semOut, "100.0% (8/8)")
	require.Contains(t, semOut, "质量自愈")
	require.Contains(t, semOut, "skills-seed sync --resume")
}

func TestDryRunOutputHasNoRawBooleansAndLocalizedMode(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	var buf bytes.Buffer
	err := printDryRunProjectSummary(&buf, i18n.Get("SyncDryRunModeIncremental"), dryRunProjectSummary{
		Name:            "demo",
		Changed:         []string{"main.go"},
		OutputMissing:   false,
		SemanticEnabled: true,
		SemanticModules: []learncurrent.SemanticModulePreview{{Path: "internal/auth", FileCount: 3}},
	})
	require.NoError(t, err)
	out := buf.String()
	require.Contains(t, out, "增量")
	require.Contains(t, out, "已就绪")
	require.Contains(t, out, "3 个文件")
	require.NotContains(t, out, "false")
	require.NotContains(t, out, "true")
	require.NotContains(t, out, "files)")
}

func TestSyncWorkspaceOpenChildFailureMarksFailedRepoWithoutMisattributingCancelledSibling(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	wsRoot := t.TempDir()
	wsSeedDir := filepath.Join(wsRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(wsSeedDir, 0o755))

	// 子项目 broken 缺少 .skills-seed，打开容器必败；子项目 healthy 已初始化但在学习中等待 ctx 取消。
	healthyRoot := filepath.Join(wsRoot, "healthy")
	healthySeedDir := filepath.Join(healthyRoot, ".skills-seed")
	require.NoError(t, os.MkdirAll(healthySeedDir, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(healthyRoot, ".git"), 0o755))
	healthyCfg, err := config.NewRepository(healthySeedDir, config.DefaultToolLocale)
	require.NoError(t, err)
	hCfg := healthyCfg.Get()
	hCfg.Project.Name = "healthy"
	hCfg.Project.Mode = domain.ModeProject
	hCfg.Project.RootPath = healthyRoot
	require.NoError(t, healthyCfg.Update(hCfg))

	brokenRoot := filepath.Join(wsRoot, "broken")
	require.NoError(t, os.MkdirAll(filepath.Join(brokenRoot, ".git"), 0o755))

	wsCfgRepo, err := config.NewRepository(wsSeedDir, config.DefaultToolLocale)
	require.NoError(t, err)
	wsCfg := wsCfgRepo.Get()
	wsCfg.Project.Name = "demo-ws"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "broken", Path: "broken", Language: "go"},
		{ID: "healthy", Path: "healthy", Language: "go"},
	}
	require.NoError(t, wsCfgRepo.Update(wsCfg))

	wsCont := &container.Container{SeedPath: wsSeedDir, ConfigRepo: wsCfgRepo}

	var outBuf, errBuf bytes.Buffer
	ui.SetWriters(&outBuf, &errBuf)
	defer ui.ResetWriters()

	_, err = syncWorkspaceLearn(context.Background(), wsCont, "sync", "", nil, syncRunAuto, config.SemanticModeOff, false, 2, Dependencies{
		LearnCurrent: func(ctx context.Context, _ *container.Container, _ syncflow.LearnCurrentRequest, _ LearnCurrentOptions) (domain.LearnCurrentResult, error) {
			<-ctx.Done()
			return domain.LearnCurrentResult{}, ctx.Err()
		},
		GenerateChild:               func(*container.Container, GenerateChildOptions) error { return nil },
		LearnWorkspaceRelationships: func(*container.Container, string) (bool, error) { return false, nil },
		GenerateWorkspaceRoot:       func(*container.Container) error { return nil },
	})
	require.Error(t, err)
	require.Empty(t, outBuf.String())
	stderr := errBuf.String()
	require.Contains(t, stderr, "broken", "failed child repo must be reported on stderr")
	require.Contains(t, stderr, i18n.Get("LearnWorkspaceProjectProgressFailed"))
	require.NotContains(t, stderr, "healthy", "cancelled sibling repo must not be misattributed as failed")
}
