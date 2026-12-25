package rule

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/generator"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestRuleCommandStoresWorkspaceRuleWithExplicitTargets(t *testing.T) {
	cont := newWorkspaceContainer(t)
	defer cont.Close()
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"--name", "shared-contract", "--content", "修改公共契约前必须确认两个消费者。", "--project", "backend,frontend"})

	require.NoError(t, cmd.Execute())

	rule, err := cont.RuleRepo.Get("shared-contract")
	require.NoError(t, err)
	require.Equal(t, []string{"backend", "frontend"}, rule.AffectedProjects)
	require.FileExists(t, filepath.Join(cont.SeedPath, "rules", "shared-contract", "RULE.md"))
}

func TestRuleCommandStoresWorkspaceRootRuleWithoutExplicitScope(t *testing.T) {
	cont := newWorkspaceContainer(t)
	defer cont.Close()
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"--name", "foundation", "--content", "底座代码不能修改。"})

	require.NoError(t, cmd.Execute())

	saved, err := cont.RuleRepo.Get("foundation")
	require.NoError(t, err)
	require.Empty(t, saved.AffectedProjects)
	require.Empty(t, saved.Paths)
	require.Equal(t, "底座代码不能修改。", saved.Content)
}

func TestRuleCommandStoresSingleChildRuleInChildSeed(t *testing.T) {
	cont := newWorkspaceContainer(t)
	defer cont.Close()
	cmd := Cmd(cont)
	cmd.SetArgs([]string{"--name", "backend-boundary", "--content", "不得直接依赖存储实现。", "--child", "backend"})

	require.NoError(t, cmd.Execute())

	require.FileExists(t, filepath.Join(cont.ConfigRepo.GetProjectConfig().RootPath, "backend", ".skills-seed", "rules", "backend-boundary", "RULE.md"))
	require.NoFileExists(t, filepath.Join(cont.SeedPath, "rules", "backend-boundary", "RULE.md"))
}

func newWorkspaceContainer(t *testing.T) *container.Container {
	t.Helper()
	require.NoError(t, i18n.Init("zh-CN"))
	restore := container.RegisterAgentFactoryForTest("mock-rule", func(container.AgentFactoryOptions) agent.Agent {
		return &mocks.MockAgent{NameVal: "mock-rule", AvailableVal: true}
	})
	t.Cleanup(restore)
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git"), 0o755))
	projects := []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Language: "go"},
		{ID: "frontend", Path: "frontend", Language: "typescript"},
	}
	for _, project := range projects {
		childRoot := filepath.Join(root, project.Path)
		require.NoError(t, os.MkdirAll(filepath.Join(childRoot, ".git"), 0o755))
		childConfig, err := config.NewRepository(filepath.Join(childRoot, ".skills-seed"), "zh-CN")
		require.NoError(t, err)
		cfg := childConfig.Get()
		cfg.Project = config.ProjectConfig{Name: project.ID, Mode: domain.ModeProject, Language: project.Language, RootPath: childRoot, Locale: "zh-CN"}
		cfg.Agent.Engine = "mock-rule"
		cfg.Agent.Commands = map[string]string{"mock-rule": "mock-rule"}
		require.NoError(t, childConfig.Update(cfg))
	}
	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project = config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: root, Locale: "zh-CN"}
	cfg.Workspace.Projects = projects
	cfg.Agent.Engine = "mock-rule"
	cfg.Agent.Commands = map[string]string{"mock-rule": "mock-rule"}
	require.NoError(t, repo.Update(cfg))
	cont, err := container.NewContainer(context.Background(), seedPath)
	require.NoError(t, err)
	return cont
}

func TestRuleCommandSupportsFileFlagRejectsConflictAndRemovesWithSkillCleanup(t *testing.T) {
	cont := newWorkspaceContainer(t)
	defer cont.Close()

	wsRoot := cont.ConfigRepo.GetProjectConfig().RootPath
	ruleFile := filepath.Join(t.TempDir(), "foundation.md")
	require.NoError(t, os.WriteFile(ruleFile, []byte("核心签名校验模块未经审批不得修改。"), 0o644))

	// --content 与 --file 同时传必须报错。
	conflictCmd := Cmd(cont)
	conflictCmd.SetArgs([]string{"--name", "foundation", "--content", "inline", "--file", ruleFile})
	require.Error(t, conflictCmd.Execute())

	// --file 正常导入保存。
	saveCmd := Cmd(cont)
	saveCmd.SetArgs([]string{"--name", "foundation", "--file", ruleFile, "--project", "backend"})
	require.NoError(t, saveCmd.Execute())
	require.FileExists(t, filepath.Join(cont.SeedPath, "rules", "foundation", "RULE.md"))

	// 生成工作区根 Skill，确认投影出 rules/foundation.md。
	require.NoError(t, cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkills(context.Background()))
	rootOut, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(struct{ RootOutputPath string }{})
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(rootOut, "rules", "foundation.md"))

	// 执行 rule remove foundation，确认 .skills-seed/rules/foundation 与已投影的 rules/foundation.md 一并清理。
	rmCmd := Cmd(cont)
	rmCmd.SetArgs([]string{"remove", "foundation"})
	require.NoError(t, rmCmd.Execute())
	require.NoDirExists(t, filepath.Join(cont.SeedPath, "rules", "foundation"))
	require.NoFileExists(t, filepath.Join(rootOut, "rules", "foundation.md"))
	_ = wsRoot

	// 删除不存在的规则应明确报错。
	rmMissing := Cmd(cont)
	rmMissing.SetArgs([]string{"remove", "foundation"})
	require.Error(t, rmMissing.Execute())
}

func TestRuleCommandOverwriteScopeShrinkAndRemoveLeavesZeroDeadLinksInChildSkills(t *testing.T) {
	cont := newWorkspaceContainer(t)
	defer cont.Close()

	wsRoot := cont.ConfigRepo.GetProjectConfig().RootPath
	ctx := context.Background()

	// 1. 新增同时作用于 backend 与 frontend 的工作区规则，并生成根与两子项目 Skills。
	addCmd := Cmd(cont)
	addCmd.SetArgs([]string{"--name", "shared-contract", "--content", "共享接口契约变更须先更新协议定义。", "--project", "backend,frontend"})
	require.NoError(t, addCmd.Execute())

	require.NoError(t, cont.WorkspaceGeneratorSvc.GenerateWorkspaceSkills(ctx))
	rootOut, err := cont.WorkspaceGeneratorSvc.ResolveWorkspaceRootOutputPath(struct{ RootOutputPath string }{})
	require.NoError(t, err)
	wsRules, err := cont.RuleRepo.List()
	require.NoError(t, err)
	require.Len(t, wsRules, 1)

	childSkillPaths := make(map[string]string, 2)
	for _, childID := range []string{"backend", "frontend"} {
		childRoot := filepath.Join(wsRoot, childID)
		childCont, openErr := container.NewContainer(ctx, filepath.Join(childRoot, ".skills-seed"))
		require.NoError(t, openErr)
		childOut := filepath.Join(childRoot, filepath.FromSlash(childCont.ConfigRepo.GetEffectiveSkillsPath()))
		require.NoError(t, childCont.GeneratorSvc.GenerateSkillsWithOptions(ctx, childOut, generator.GenerateOptions{
			WorkspaceRules:           wsRules,
			WorkspaceSkillOutputPath: rootOut,
			WorkspaceProjectPath:     childID,
			NavigationIndex:          &codegraph.Index{},
			NavigationHash:           "empty-nav",
		}))
		skillPath := filepath.Join(childOut, "SKILL.md")
		childSkillPaths[childID] = skillPath
		skillBytes, readErr := os.ReadFile(skillPath)
		require.NoError(t, readErr)
		require.Contains(t, string(skillBytes), "rules/shared-contract.md")
		require.NoError(t, childCont.Close())
	}

	// 2. 执行 --overwrite 将 frontend 移出作用域（仅保留 backend），验证 frontend SKILL.md 立即移除旧回链。
	shrinkCmd := Cmd(cont)
	shrinkCmd.SetArgs([]string{"--name", "shared-contract", "--content", "共享接口契约变更仅约束后端。", "--project", "backend", "--overwrite"})
	require.NoError(t, shrinkCmd.Execute())

	frontendSkill, err := os.ReadFile(childSkillPaths["frontend"])
	require.NoError(t, err)
	require.NotContains(t, string(frontendSkill), "rules/shared-contract.md")

	// 3. 执行 rule remove shared-contract，确认根规则删除且 backend 与 frontend 均无任何残留死链。
	rmCmd := Cmd(cont)
	rmCmd.SetArgs([]string{"remove", "shared-contract"})
	require.NoError(t, rmCmd.Execute())
	require.NoFileExists(t, filepath.Join(rootOut, "rules", "shared-contract.md"))

	backendSkill, err := os.ReadFile(childSkillPaths["backend"])
	require.NoError(t, err)
	require.NotContains(t, string(backendSkill), "rules/shared-contract.md")
}
