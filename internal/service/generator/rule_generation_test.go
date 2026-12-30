package generator

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	rulestore "github.com/silaswei-io/skills-seed/internal/infra/storage/rule"
	ruleoutput "github.com/silaswei-io/skills-seed/internal/service/rule"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestGenerateSkillsProjectsRuleFromSeedIntoSkillRoot(t *testing.T) {
	seedPath := t.TempDir()
	ruleRepo := rulestore.NewRepository(seedPath)
	content := "# 底座代码保护\n\n未经明确授权不得修改 `internal/platform/**`。"
	require.NoError(t, ruleRepo.Save(domain.Rule{ID: "foundation", Name: "底座代码保护", Content: content, Paths: []string{"internal/platform/**"}}))
	profileRepo := &mocks.MockProjectProfileRepository{GetFn: func(context.Context) (*domain.ProjectProfile, error) {
		return nil, profilestore.ErrProfileNotFound
	}}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"},
	}, nil, ruleRepo)
	output := t.TempDir()

	require.NoError(t, svc.GenerateSkills(context.Background(), output))

	skill := readGeneratedFile(t, output, "SKILL.md")
	require.Contains(t, skill, "## 用户规则")
	require.Contains(t, skill, "./rules/foundation.md")
	require.Contains(t, skill, "internal/platform/**")
	require.Equal(t, content+"\n", readGeneratedFile(t, output, "rules", "foundation.md"))
	require.FileExists(t, filepath.Join(seedPath, "rules", "foundation", "RULE.md"))
}

func TestReferenceRelativeRuleLinksResolveFromReferencesDirectory(t *testing.T) {
	refs := []RuleReference{{Path: "./rules/foundation.md"}}

	got := referenceRelativeRuleLinks(refs)

	require.Equal(t, "../rules/foundation.md", got[0].Path)
	require.Equal(t, "./rules/foundation.md", refs[0].Path)
}

func TestGenerateSkillsRejectsDuplicateLocalAndProjectedRuleID(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	seedPath := t.TempDir()
	ruleRepo := rulestore.NewRepository(seedPath)
	require.NoError(t, ruleRepo.Save(domain.Rule{ID: "foundation", Name: "本地规则", Content: "遵守本地边界。"}))
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, &mocks.MockProjectProfileRepository{}, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Language: "go"},
	}, nil, ruleRepo)

	err := svc.GenerateSkillsWithOptions(context.Background(), t.TempDir(), GenerateOptions{
		ProjectedRules: []domain.Rule{{ID: "foundation", Name: "工作区规则", Content: "遵守工作区边界。"}},
	})

	require.ErrorContains(t, err, "当前项目规则与工作区投影规则使用了相同 ID：foundation")
}

func TestGenerateSkillsLinksApplicableWorkspaceRulesBackToWorkspaceRootSkill(t *testing.T) {
	wsRoot := t.TempDir()
	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "commerce-workspace-dev")
	wsRule := domain.Rule{
		ID:               "storage-layer-boundary",
		Name:             "存储层边界红线",
		Summary:          "仓储生成目录禁止手改扩展",
		Content:          "# 存储层边界红线\n\n严禁手改自动生成的仓储代码。",
		AffectedProjects: []string{"billing"},
		Paths:            []string{"services/billing/internal/storage/**", "services/catalog/internal/storage/**"},
		RouteTerms:       []string{"仓储", "模型"},
	}
	require.NoError(t, ruleoutput.Write([]domain.Rule{wsRule}, wsSkillOut))

	childRoot := filepath.Join(wsRoot, "services", "billing")
	require.NoError(t, os.MkdirAll(childRoot, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(childRoot, "AGENTS.md"), []byte("# AGENTS\n\nRun unit tests before merge.\n"), 0o644))
	childSkillOut := filepath.Join(childRoot, ".agents", "skills", "billing-dev")

	profileRepo := &mocks.MockProjectProfileRepository{GetFn: func(context.Context) (*domain.ProjectProfile, error) {
		return &domain.ProjectProfile{
			ProjectName:  "billing",
			Language:     "go",
			Summary:      "负责账单结算与出账任务编排",
			Architecture: "Layered billing service",
			Frameworks:   []string{"gRPC", "cobra"},
			EngineeringRules: []domain.EngineeringRule{
				{Title: "Verify", Rule: "Run unit tests before merge", Source: "AGENTS.md", Evidence: []string{"AGENTS.md"}},
			},
			AuthorityCoverage: []domain.AuthorityCoverage{
				{Source: "AGENTS.md", Sections: []string{"Testing"}},
			},
			KeyModules: []domain.ModuleInfo{
				{Name: "billing", Path: "internal/billing", Description: "billing orchestration"},
			},
		}, nil
	}}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoader("zh-CN"), &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "billing", Language: "go"},
	}, nil, nil)

	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), childSkillOut, GenerateOptions{
		WorkspaceRules:           []domain.Rule{wsRule},
		WorkspaceSkillOutputPath: wsSkillOut,
		WorkspaceProjectPath:     "services/billing",
	}))

	wantRelFromSkill := "../../../../../.agents/skills/commerce-workspace-dev/rules/storage-layer-boundary.md"
	skillDoc := readGeneratedFile(t, childSkillOut, "SKILL.md")
	require.Contains(t, skillDoc, "## 用户规则")
	require.Contains(t, skillDoc, "[存储层边界红线]("+wantRelFromSkill+")")
	require.Contains(t, skillDoc, "`internal/storage/**`")
	require.NotContains(t, skillDoc, "services/catalog")

	archDoc := readGeneratedFile(t, childSkillOut, "references", "architecture.md")
	require.Contains(t, archDoc, "../"+wantRelFromSkill)
	require.NoFileExists(t, filepath.Join(childSkillOut, "references", "reference.md"))
	require.NoFileExists(t, filepath.Join(childSkillOut, "references", "project-spec.md"))

	// 子项目自身技能目录下不冗余复制工作区规则文件，且回链物理文件真实可读。
	require.NoFileExists(t, filepath.Join(childSkillOut, "rules", "storage-layer-boundary.md"))
	resolvedBacklink := filepath.Clean(filepath.Join(childSkillOut, filepath.FromSlash(wantRelFromSkill)))
	require.FileExists(t, resolvedBacklink)
}

func TestGenerateSkillsAutoDiscoversEnclosingWorkspaceRuleBacklinks(t *testing.T) {
	wsRoot := t.TempDir()
	wsSeedDir := filepath.Join(wsRoot, ".skills-seed")
	wsCfgRepo, err := config.NewRepository(wsSeedDir, "en-US")
	require.NoError(t, err)
	wsCfg := wsCfgRepo.Get()
	wsCfg.Project.Name = "suite"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "scheduler", Path: "apps/scheduler", Type: "backend", Language: "go"},
		{ID: "docs", Path: "apps/docs", Type: "docs", Language: "markdown"},
	}
	require.NoError(t, wsCfgRepo.Update(wsCfg))

	wsRuleRepo := rulestore.NewRepository(wsSeedDir)
	sharedRule := domain.Rule{
		ID:               "contract-generation",
		Name:             "Contract Generation Policy",
		Summary:          "Regenerate transport stubs from schema definitions",
		Content:          "# Contract Generation Policy\n\nNever hand-edit generated transport stubs.",
		AffectedProjects: []string{"scheduler"},
	}
	otherRule := domain.Rule{
		ID:               "docs-style",
		Name:             "Docs Style Policy",
		Content:          "# Docs Style\n\nFollow docs style.",
		AffectedProjects: []string{"docs"},
	}
	require.NoError(t, wsRuleRepo.Save(sharedRule))
	require.NoError(t, wsRuleRepo.Save(otherRule))

	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	require.NoError(t, ruleoutput.Write([]domain.Rule{sharedRule, otherRule}, wsSkillOut))

	childRoot := filepath.Join(wsRoot, "apps", "scheduler")
	require.NoError(t, os.MkdirAll(childRoot, 0o755))
	childCfgRepo, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "en-US")
	require.NoError(t, err)
	childCfg := childCfgRepo.Get()
	childCfg.Project.Name = "scheduler"
	childCfg.Project.RootPath = childRoot
	require.NoError(t, childCfgRepo.Update(childCfg))

	profileRepo := &mocks.MockProjectProfileRepository{GetFn: func(context.Context) (*domain.ProjectProfile, error) {
		return nil, profilestore.ErrProfileNotFound
	}}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoader("en-US"), childCfgRepo, nil, nil)
	childOut := filepath.Join(childRoot, ".agents", "skills", "scheduler-dev")
	require.NoError(t, svc.GenerateSkills(context.Background(), childOut))

	skillDoc := readGeneratedFile(t, childOut, "SKILL.md")
	require.Contains(t, skillDoc, "Contract Generation Policy")
	require.Contains(t, skillDoc, "../../../../../.agents/skills/suite-workspace-dev/rules/contract-generation.md")
	require.NotContains(t, skillDoc, "docs-style.md")
}

func TestGenerateSkillsLinksWorkspaceRulesToLibraryRepoViaGlobalGlobAndRouteTerm(t *testing.T) {
	wsRoot := t.TempDir()
	wsSeedDir := filepath.Join(wsRoot, ".skills-seed")
	wsCfgRepo, err := config.NewRepository(wsSeedDir, "zh-CN")
	require.NoError(t, err)
	wsCfg := wsCfgRepo.Get()
	wsCfg.Project.Name = "suite"
	wsCfg.Project.Mode = domain.ModeWorkspace
	wsCfg.Project.RootPath = wsRoot
	wsCfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "web-app", Path: "web-app", Type: "backend", Language: "go"},
		{ID: "shared-sdk", Path: "shared-sdk", Type: "library", Language: "go"},
	}
	require.NoError(t, wsCfgRepo.Update(wsCfg))

	wsRuleRepo := rulestore.NewRepository(wsSeedDir)
	coreLockRule := domain.Rule{
		ID:               "core-lock",
		Name:             "共享库版本锁定规范",
		Summary:          "保护共享库边界与依赖版本锁定",
		Content:          "# 共享库版本锁定规范\n\n通过统一脚本升级共享库版本。",
		AffectedProjects: []string{"web-app"},
		RouteTerms:       []string{"shared-sdk", "gomod.sh"},
	}
	globalRule := domain.Rule{
		ID:      "workspace-security",
		Name:    "工作区安全底线",
		Summary: "所有子仓禁止硬编码密钥",
		Content: "# 工作区安全底线\n\n严禁提交明文密钥。",
	}
	appOnlyRule := domain.Rule{
		ID:               "web-only",
		Name:             "仅 Web 端规则",
		Content:          "# 仅 Web 端规则\n\n仅约束 web-app。",
		AffectedProjects: []string{"web-app"},
	}
	require.NoError(t, wsRuleRepo.Save(coreLockRule))
	require.NoError(t, wsRuleRepo.Save(globalRule))
	require.NoError(t, wsRuleRepo.Save(appOnlyRule))

	wsSkillOut := filepath.Join(wsRoot, ".agents", "skills", "suite-workspace-dev")
	require.NoError(t, ruleoutput.Write([]domain.Rule{coreLockRule, globalRule, appOnlyRule}, wsSkillOut))

	libRoot := filepath.Join(wsRoot, "shared-sdk")
	require.NoError(t, os.MkdirAll(libRoot, 0o755))
	libCfgRepo, err := config.NewRepository(filepath.Join(libRoot, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	libCfg := libCfgRepo.Get()
	libCfg.Project.Name = "shared-sdk"
	libCfg.Project.RootPath = libRoot
	require.NoError(t, libCfgRepo.Update(libCfg))

	profileRepo := &mocks.MockProjectProfileRepository{GetFn: func(context.Context) (*domain.ProjectProfile, error) {
		return nil, profilestore.ErrProfileNotFound
	}}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", "zh-CN"), libCfgRepo, nil, nil)
	libOut := filepath.Join(libRoot, ".agents", "skills", "shared-sdk-dev")
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), libOut, GenerateOptions{
		NavigationIndex: &codegraph.Index{},
		NavigationHash:  "lib-nav-hash",
	}))

	skillDoc := readGeneratedFile(t, libOut, "SKILL.md")
	require.Contains(t, skillDoc, "## 用户规则")
	require.Contains(t, skillDoc, "rules/core-lock.md")
	require.Contains(t, skillDoc, "rules/workspace-security.md")
	require.NotContains(t, skillDoc, "rules/web-only.md")
	assertNoBrokenMarkdownLinks(t, libOut)
}
