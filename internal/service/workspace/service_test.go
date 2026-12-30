package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	workflowstore "github.com/silaswei-io/skills-seed/internal/infra/storage/workflow"
	workspacestore "github.com/silaswei-io/skills-seed/internal/infra/storage/workspace"
	"github.com/silaswei-io/skills-seed/internal/runtimecontext"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	workflowsvc "github.com/silaswei-io/skills-seed/internal/service/workflow"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestGenerateWorkspaceSkills_RendersOnlyWorkspaceRoot(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	require.FileExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md"))
	require.FileExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".agents", "skills", "skills-seed-skills", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".agents", "skills", "skills-seed-skills", "references", "project-spec.md"))
}

func TestGenerateWorkspaceSkillsUsesRootAndChildNames(t *testing.T) {
	root := t.TempDir()
	childRepo, err := config.NewRepository(filepath.Join(root, "backend", ".skills-seed"), "en-US")
	require.NoError(t, err)
	childCfg := childRepo.Get()
	childCfg.Project.Name = "actual-backend"
	childCfg.Skills = config.SkillsConfig{Name: "backend-guide"}
	require.NoError(t, childRepo.Update(childCfg))
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "actual-workspace", Mode: domain.ModeWorkspace, RootPath: root},
		WorkspaceCfg: config.WorkspaceConfig{Projects: []config.WorkspaceProjectConfig{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
		}},
		SkillsCfg: config.SkillsConfig{Name: "team-guide", Dir: ".agents/skills"},
	}
	svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", "en-US"), cfg, nil, nil, nil, nil)
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	content, err := os.ReadFile(filepath.Join(root, ".agents", "skills", "team-guide", "SKILL.md"))
	require.NoError(t, err)
	require.Contains(t, string(content), "\nname: \"team-guide\"\n")
	require.Contains(t, string(content), "actual-workspace")
	overview, err := os.ReadFile(filepath.Join(root, ".agents", "skills", "team-guide", "references", "workspace-overview.md"))
	require.NoError(t, err)
	require.Contains(t, string(overview), "backend/.agents/skills/backend-guide/SKILL.md")
	require.NotContains(t, string(overview), "backend-dev/SKILL.md")
	data, err := svc.workspaceTemplateData(context.Background(), cfg.ProjectCfg, cfg.WorkspaceCfg, nil, nil, WorkspaceGenerateOptions{})
	require.NoError(t, err)
	require.Equal(t, "backend-guide", data.Projects[0].SkillName)
}

func TestGenerateWorkspaceSkillsWithOptionsUsesRootOutputOverride(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkillsWithOptions(context.Background(), WorkspaceGenerateOptions{
		RootOutputPath: "custom/root-skill",
	}))

	require.FileExists(t, filepath.Join(projectRoot, "custom", "root-skill", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md"))
}

func TestGenerateWorkspaceSkillsRebuildsGeneratedOutput(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	patternRepo, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)
	defer patternRepo.Close()

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev")
	skillPath := filepath.Join(outputPath, "SKILL.md")
	oldTime := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	require.NoError(t, os.Chtimes(skillPath, oldTime, oldTime))

	// 内容完全一致时增量同步保留原文件不无谓重写。
	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))
	stat, err := os.Stat(skillPath)
	require.NoError(t, err)
	require.Equal(t, oldTime.UnixNano(), stat.ModTime().UnixNano())

	// 内容被篡改或过期时重新生成并覆盖为最新内容。
	require.NoError(t, os.WriteFile(skillPath, []byte("stale content\n"), 0o644))
	require.NoError(t, os.Chtimes(skillPath, oldTime, oldTime))
	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))
	stat, err = os.Stat(skillPath)
	require.NoError(t, err)
	require.NotEqual(t, oldTime.UnixNano(), stat.ModTime().UnixNano())
	rebuilt, err := os.ReadFile(skillPath)
	require.NoError(t, err)
	require.NotEqual(t, "stale content\n", string(rebuilt))
}

func TestGenerateWorkspaceSkillsDoesNotSkipWhenReferenceOutputIsIncomplete(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	patternRepo, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)
	defer patternRepo.Close()

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev")
	missingPath := filepath.Join(outputPath, "references", "workspace-overview.md")
	require.NoError(t, os.Remove(missingPath))

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))
	require.FileExists(t, missingPath)
}

func TestGenerateWorkspaceSkillsDoesNotUseRootPatternsAsWorkspaceRules(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "hsmwebapi"), 0755))

	dbPath := filepath.Join(t.TempDir(), "workspace.db")
	patternRepo, err := boltdb.NewPatternRepository(dbPath)
	require.NoError(t, err)
	defer patternRepo.Close()

	pattern := domain.NewPattern("plugin-source-editing-rule", "插件源码修改规范", domain.CategoryConfig)
	pattern.SetDescription("hsmwebapi 的 plugins 由 plugins_custom.sh 定义并拉取。")
	pattern.SetRule("改代码时应该改源插件代码，而不是改 hsmwebapi/plugins 中的拉取副本。")
	pattern.ProjectID = "hsmwebapi"
	pattern.ScopePath = "hsmwebapi"
	pattern.WorkspaceRole = "backend"
	pattern.Confidence = 0.9
	require.NoError(t, patternRepo.Save(ctx, pattern))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "hsm-workspace", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "hsmwebapi", Path: "hsmwebapi", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	// 无真实跨项目规则与依赖时不应生成空壳 cross-project-rules.md，也不得把单仓模式提升为工作区内容。
	require.NoFileExists(t, filepath.Join(projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "cross-project-rules.md"))
	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "插件源码修改规范")
	require.NotContains(t, overview, "改代码时应该改源插件代码")
}

func TestGenerateWorkspaceSkillsWritesWorkspaceWorkflows(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	seedPath := filepath.Join(projectRoot, ".skills-seed")
	workflowRepo := workflowstore.NewRepository(seedPath)
	workflowSvc := workflowsvc.NewService(workflowRepo, &mocks.MockAgent{}, agent.ProjectContext{})
	_, err := workflowSvc.UpsertWorkflow(ctx, workflowsvc.UpsertRequest{
		Name:    "release",
		Content: "# Release\n\n发布前确认 backend 和部署脚本的兼容性",
	})
	require.NoError(t, err)

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, workflowRepo, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	outputPath := filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev")
	skill := readGeneratedFile(t, outputPath, "SKILL.md")
	require.Contains(t, skill, "[release](./workflows/release.md)")
	require.FileExists(t, filepath.Join(outputPath, "workflows", "release.md"))
	require.Contains(t, readGeneratedFile(t, outputPath, "workflows", "release.md"), "发布前确认 backend")
}

func TestGenerateWorkspaceSkillsUsesPersistedWorkspaceArtifacts(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "shared"), 0755))

	profileRepo := &memoryWorkspaceProfileRepo{profile: &domain.WorkspaceProfile{
		Name:     "demo",
		RootPath: projectRoot,
		Summary:  "学习阶段沉淀：backend 是私有化部署主后端，不是 SaaS。",
		Projects: []domain.WorkspaceProject{
			{
				ID:             "backend",
				Path:           "backend",
				Type:           "backend",
				Language:       "go",
				Responsibility: "学习阶段沉淀：负责离线安装包的管理 API。",
			},
		},
		Shared: []domain.WorkspacePath{
			{Path: "shared", Description: "学习阶段沉淀：离线包共享配置", Consumers: []string{"backend"}},
		},
	}}
	specRepo := &memoryWorkspaceSpecRepo{spec: &domain.WorkspaceSpec{
		Rules: []domain.WorkspaceRule{
			{
				Title:       "离线交付边界",
				Description: "学习阶段沉淀：变更 backend 时必须保留离线安装包验证。",
				AppliesTo:   []domain.WorkspaceReference{{Kind: domain.WorkspaceReferenceProject, Value: "backend"}},
				Source:      "system",
			},
		},
		Routing: []domain.WorkspaceRoute{
			{PathPattern: "backend/**", ProjectIDs: []string{"backend"}, Reason: "学习阶段沉淀：backend 变更读取 backend skill"},
		},
	}}

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, profileRepo, specRepo, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	require.Contains(t, overview, "学习阶段沉淀：backend 是私有化部署主后端，不是 SaaS。")
	require.Contains(t, overview, "学习阶段沉淀：负责离线安装包的管理 API。")
	require.Contains(t, overview, "`shared` - 学习阶段沉淀：离线包共享配置")

	rules := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "cross-project-rules.md")
	require.Contains(t, rules, "离线交付边界")
	require.Contains(t, rules, "学习阶段沉淀：变更 backend 时必须保留离线安装包验证。")
}

func TestGenerateWorkspaceSkillsRejectsUnknownWorkspaceProjects(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "front"), 0755))

	profileRepo := &memoryWorkspaceProfileRepo{profile: &domain.WorkspaceProfile{
		Name:     "demo",
		RootPath: projectRoot,
		Summary:  "backend 与 front 组成当前工作区。",
		Projects: []domain.WorkspaceProject{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
			{ID: "front", Path: "front", Type: "frontend", Language: "typescript"},
		},
		Dependencies: []domain.WorkspaceDependency{
			{FromProjectID: "front", To: domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "backend"}, Reason: "前端调用后端 API"},
			{FromProjectID: "backend", To: domain.WorkspaceReference{Kind: domain.WorkspaceReferenceProject, Value: "ai-rpc"}, Reason: "不存在的 RPC 服务"},
		},
		ImpactRoutes: []domain.WorkspaceRoute{
			{PathPattern: "backend/**", ProjectIDs: []string{"backend"}, Reason: "后端内部变更"},
			{PathPattern: "services/**", ProjectIDs: []string{"ai-rpc", "backend"}, Reason: "不存在服务目录"},
		},
	}}
	specRepo := &memoryWorkspaceSpecRepo{spec: &domain.WorkspaceSpec{
		Routing: []domain.WorkspaceRoute{
			{PathPattern: "backend/**", ProjectIDs: []string{"backend"}, Reason: "后端路径"},
			{PathPattern: "services/ai-rpc/**/*.proto", ProjectIDs: []string{"ai-rpc", "backend"}, Reason: "不存在 RPC 契约"},
		},
		Rules: []domain.WorkspaceRule{
			{Title: "接口一致性", Description: "backend 和 front 需要保持接口一致。", AppliesTo: []domain.WorkspaceReference{{Kind: domain.WorkspaceReferenceProject, Value: "backend"}, {Kind: domain.WorkspaceReferenceProject, Value: "front"}}, Source: "system"},
			{Title: "RPC 同步", Description: "ai-rpc 变更后同步 backend。", AppliesTo: []domain.WorkspaceReference{{Kind: domain.WorkspaceReferenceProject, Value: "ai-rpc"}, {Kind: domain.WorkspaceReferenceProject, Value: "backend"}}, Source: "system"},
		},
		LoadMultipleSkillsWhen: []domain.WorkspaceLoadMultipleSkill{
			{Condition: "修改 API", ProjectIDs: []string{"backend", "front"}, Reason: "前后端同步"},
			{Condition: "修改 ai-rpc", ProjectIDs: []string{"ai-rpc", "backend"}, Reason: "RPC 同步"},
		},
	}}

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{
				{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
				{ID: "front", Path: "front", Type: "frontend", Language: "typescript"},
			},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, profileRepo, specRepo, nil, nil)

	err := svc.GenerateWorkspaceSkills(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), `unknown project "ai-rpc"`)
	require.NoDirExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev"))
}

func TestGenerateWorkspaceSkillsRejectsChildOutputOutsideChildRoot(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend", ".skills-seed"), 0755))

	childConfig := strings.TrimSpace(`
profile:
  name: backend
  mode: project
  root_path: ` + filepath.Join(projectRoot, "backend") + `
  language: go
skills:
  dir: "../escaped-skill"
`)
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "backend", ".skills-seed", "config.yaml"), []byte(childConfig), 0644))

	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	err := svc.GenerateWorkspaceSkills(context.Background())

	require.Error(t, err)
	assert.Contains(t, err.Error(), "skills.dir")
	require.NoFileExists(t, filepath.Join(projectRoot, "escaped-skill", "SKILL.md"))
}

func TestGenerateWorkspaceSkillsDoesNotPersistRuntimeContextInWorkspaceReferences(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "hsmwebapi"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "core-engine"), 0755))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "hsm-workspace", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{
				{ID: "hsmwebapi", Path: "hsmwebapi", Type: "backend", Language: "go"},
				{ID: "core-engine", Path: "core-engine", Type: "library", Language: "go"},
			},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)
	ctx := runtimecontext.WithUserContext(context.Background(), strings.TrimSpace(`
HSM 工作区用于管理密码设备、密钥服务、KMIP 接入和日志/网络组件。
hsmwebapi 是管理 API 入口，core-engine 是核心能力库。
产品是私有化部署，交付物是离线安装包；不要建议 SaaS 化。
常见任务：改管理端接口先进入 hsmwebapi，改核心密码能力先进入 core-engine。
验证管道：先运行 go test ./...，再按受影响模块补充集成验证。
`))

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "HSM 工作区用于管理密码设备")
	require.NotContains(t, overview, "hsmwebapi 是管理 API 入口")
	require.NotContains(t, overview, "私有化部署")
	require.NotContains(t, overview, "go test ./...")
	require.NotContains(t, overview, "用户提供的工作区说明")
}

func TestGenerateWorkspaceSkills_DoesNotCallWorkspaceAIInGenerate(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "hsmwebapi"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "kmip-go"), 0755))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "hsm-workspace", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{
				{ID: "hsmwebapi", Path: "hsmwebapi", Type: "backend", Language: "go"},
				{ID: "kmip-go", Path: "kmip-go", Type: "backend", Language: "go"},
			},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)
	ctx := runtimecontext.WithUserContext(context.Background(), "hsmwebapi 为主后端，它调用 kmip-go 实现 KMIP 的能力。")

	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "workspace-overview.md")
	require.Contains(t, overview, "hsmwebapi")
	require.Contains(t, overview, "kmip-go")
	require.NotContains(t, overview, "HSM 工作区负责私有化密码设备管理")
	require.NotContains(t, overview, "hsmwebapi 调用 kmip-go 实现 KMIP 能力")

	// 无静态跨仓依赖或跨项目规则时不生成空壳 cross-project-rules.md。
	require.NoFileExists(t, filepath.Join(projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "cross-project-rules.md"))
}

func TestGenerateWorkspaceSkills_RootSkillStaysConciseAndRoutesViaOverview(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend", ".skills-seed"), 0755))
	childConfig := `
profile:
  name: "backend"
  mode: "project"
  language: "go"
  locale: "zh-CN"
  root_path: ""
skills:
  name: "custom-child-skill"
  dir: ".agents/skills"
`
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "backend", ".skills-seed", "config.yaml"), []byte(childConfig), 0644))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	rootSkill := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md")
	require.NotContains(t, rootSkill, "## 工作区地图")
	require.NotContains(t, rootSkill, "## 路由规则")
	require.NotContains(t, rootSkill, "## 影响范围判断")
	require.NotContains(t, rootSkill, "## 跨项目执行顺序")
	require.NotContains(t, rootSkill, "## 并发边界")
	// 扁平化工作区根 SKILL.md 直接内联紧凑的子项目快速路由表（1 跳定位子仓 SKILL.md）。
	require.Contains(t, rootSkill, "## 子项目快速路由")
	require.Contains(t, rootSkill, "backend/.agents/skills/custom-child-skill/SKILL.md")
	require.Contains(t, rootSkill, "[工作区概览](./references/workspace-overview.md)")
	require.NotContains(t, rootSkill, "./references/cross-project-rules.md")

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "backend/.skills-seed/config.yaml")
	require.Contains(t, overview, "backend/.agents/skills/custom-child-skill/SKILL.md")
}

func TestGenerateWorkspaceSkills_RoutingTableHasNoBlankLines(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "frontend"), 0755))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{
				{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
				{ID: "frontend", Path: "frontend", Type: "frontend", Language: "typescript"},
			},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	assertMarkdownTableHasNoBlankLines(t, overview, "## 路由表")
}

func TestGenerateWorkspaceSkills_DoesNotPersistRuntimeUserContext(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	ctx := runtimecontext.WithUserContext(context.Background(), "本次运行的一次性原文不能进入 workspace skill")
	require.NoError(t, svc.GenerateWorkspaceSkills(ctx))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "本次运行的一次性原文不能进入 workspace skill")
}

func TestGenerateWorkspaceSkills_UsesConfiguredTargetOnly(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend"), 0755))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{
			Dir: ".claude/skills",
		},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	require.FileExists(t, filepath.Join(projectRoot, ".claude", "skills", "demo-workspace-dev", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".claude", "skills", "skills-seed-skills", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".agents", "skills", "skills-seed-skills", "SKILL.md"))

	rootSkill := readGeneratedFile(t, projectRoot, ".claude", "skills", "demo-workspace-dev", "SKILL.md")
	require.Contains(t, rootSkill, "[工作区概览](./references/workspace-overview.md)")
	require.NotContains(t, rootSkill, "./references/cross-project-rules.md")
	require.NotContains(t, rootSkill, "backend/.claude/skills/skills-seed-skills/SKILL.md")

	overview := readGeneratedFile(t, projectRoot, ".claude", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	require.Contains(t, overview, "未分析出明确契约路径")
	require.Contains(t, overview, "默认写入边界")
}

func TestGenerateWorkspaceSkills_NormalizesLegacyChildSkillPath(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "hsmwebapi"), 0755))
	loader := skills.NewLoaderForAgent("codex", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg:   config.ProjectConfig{Name: "hsm-workspace", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{Projects: []config.WorkspaceProjectConfig{{ID: "hsmwebapi", Path: "hsmwebapi", Type: "backend", Language: "go"}}},
		SkillsCfg: config.SkillsConfig{
			Dir: ".agents/skills",
		},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "hsm-workspace-dev", "references", "workspace-overview.md")
	require.Contains(t, overview, "hsmwebapi/.agents/skills/hsmwebapi-dev/SKILL.md")
	require.NotContains(t, overview, "hsmwebapi/.agents/skills/skills-seed-skills/SKILL.md")
}

func TestGenerateWorkspaceSkills_UsesChildProjectConfigPath(t *testing.T) {
	projectRoot := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(projectRoot, "backend", ".skills-seed"), 0755))
	childConfig := `
profile:
  name: "backend"
  mode: "project"
  language: "go"
  locale: "zh-CN"
  root_path: ""
skills:
  name: "custom-child-skill"
  dir: ".agents/skills"
`
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "backend", ".skills-seed", "config.yaml"), []byte(childConfig), 0644))

	loader := skills.NewLoaderForAgent("claude", "zh-CN")
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: projectRoot, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
		},
		SkillsCfg: config.SkillsConfig{},
	}
	svc := NewWorkspaceGenerator(loader, cfg, nil, nil, nil, nil)

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	require.FileExists(t, filepath.Join(projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".agents", "skills", "custom-child-skill", "SKILL.md"))
	require.NoFileExists(t, filepath.Join(projectRoot, "backend", ".claude", "skills", "skills-seed-skills", "SKILL.md"))

	rootSkill := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "SKILL.md")
	assert.NotContains(t, rootSkill, "子项目自带 skills-seed")
	assert.NotContains(t, rootSkill, "backend/.skills-seed/config.yaml")
	assert.Contains(t, rootSkill, "backend/.agents/skills/custom-child-skill/SKILL.md")

	overview := readGeneratedFile(t, projectRoot, ".agents", "skills", "demo-workspace-dev", "references", "workspace-overview.md")
	assert.NotContains(t, overview, "backend/.skills-seed/config.yaml")
	assert.NotContains(t, overview, "子项目自带 skills-seed")
	assert.Contains(t, overview, "backend/.agents/skills/custom-child-skill/SKILL.md")
}

func TestGenerateWorkspaceSkillsWritesManifestAndCleansExpiredWorkflowAcrossMovedRoot(t *testing.T) {
	ctx := context.Background()
	originRoot := filepath.Join(t.TempDir(), "ws-origin")
	require.NoError(t, os.MkdirAll(filepath.Join(originRoot, "backend"), 0o755))

	wfSeed := filepath.Join(originRoot, ".skills-seed")
	wfRepo := workflowstore.NewRepository(wfSeed)
	wfSvc := workflowsvc.NewService(wfRepo, &mocks.MockAgent{}, agent.ProjectContext{})
	_, err := wfSvc.UpsertWorkflow(ctx, workflowsvc.UpsertRequest{
		Name:    "deploy-all",
		Content: "# Deploy All\n\n1. Run deploy across backend.\n",
	})
	require.NoError(t, err)

	makeSvc := func(root string, repo domain.WorkflowRepository) *WorkspaceGenerator {
		cfg := &mocks.MockConfigReader{
			ProjectCfg: config.ProjectConfig{Name: "demo", Mode: domain.ModeWorkspace, RootPath: root, Language: "go"},
			WorkspaceCfg: config.WorkspaceConfig{
				Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
			},
			SkillsCfg: config.SkillsConfig{},
		}
		return NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", "zh-CN"), cfg, nil, nil, repo, nil)
	}

	require.NoError(t, makeSvc(originRoot, wfRepo).GenerateWorkspaceSkills(ctx))
	originManifest := filepath.Join(originRoot, ".skills-seed", "cache", "generated-skills", config.DefaultSkillsTarget, "manifest.json")
	require.FileExists(t, originManifest)
	originOut := filepath.Join(originRoot, ".agents", "skills", "demo-workspace-dev")
	require.FileExists(t, filepath.Join(originOut, "workflows", "deploy-all.md"))
	require.NoError(t, os.WriteFile(filepath.Join(originOut, "workflows", "user-note.md"), []byte("keep\n"), 0o644))

	// 移动整个工作区目录并删除已沉淀工作流，重新生成后应依托 cache/generated-skills 清单删除过期工作流文件且保留用户文件。
	movedRoot := filepath.Join(t.TempDir(), "ws-moved")
	require.NoError(t, os.Rename(originRoot, movedRoot))
	require.NoError(t, os.RemoveAll(filepath.Join(movedRoot, ".skills-seed", "workflows")))
	movedWfRepo := workflowstore.NewRepository(filepath.Join(movedRoot, ".skills-seed"))

	require.NoError(t, makeSvc(movedRoot, movedWfRepo).GenerateWorkspaceSkills(ctx))
	movedOut := filepath.Join(movedRoot, ".agents", "skills", "demo-workspace-dev")
	require.NoFileExists(t, filepath.Join(movedOut, "workflows", "deploy-all.md"))
	require.FileExists(t, filepath.Join(movedOut, "workflows", "user-note.md"))
}

func TestGenerateWorkspaceSkillsRendersOnlyExistingChildReferenceLinks(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			// 1. api: 常规子项目，存在 SKILL.md 与 project-spec.md / business-methods.md；已退役扁平文件 entries.md/reference.md 不应再探测。
			apiSkillDir := filepath.Join(root, "api", ".agents", "skills", "api-dev")
			require.NoError(t, os.MkdirAll(filepath.Join(apiSkillDir, "references"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(apiSkillDir, "SKILL.md"), []byte("# API Skill\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(apiSkillDir, "references", "project-spec.md"), []byte("# Spec\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(apiSkillDir, "references", "business-methods.md"), []byte("# Business Methods\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(apiSkillDir, "references", "entries.md"), []byte("# Retired Flat\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(apiSkillDir, "references", "reference.md"), []byte("# Old Transitional\n"), 0o644))

			// 2. templates: ResourceOnly 子项目，仅存在 SKILL.md，不存在任何 references/*.md。
			tplSkillDir := filepath.Join(root, "templates", ".agents", "skills", "templates-dev")
			require.NoError(t, os.MkdirAll(tplSkillDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(tplSkillDir, "SKILL.md"), []byte("# Templates Skill\n"), 0o644))

			// 3. full: 同时存在全部 6 个经典分层参考页。
			fullSkillDir := filepath.Join(root, "full", ".agents", "skills", "full-dev")
			require.NoError(t, os.MkdirAll(filepath.Join(fullSkillDir, "references"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "SKILL.md"), []byte("# Full Skill\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "project-spec.md"), []byte("# Spec\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "project-overview.md"), []byte("# Overview\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "business-methods.md"), []byte("# Business Methods\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "modules.md"), []byte("# Modules\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "idl-contracts.md"), []byte("# IDL\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(fullSkillDir, "references", "bindings-summary.md"), []byte("# Bindings\n"), 0o644))

			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "ca-ws", Mode: domain.ModeWorkspace, RootPath: root, Language: "go"},
				WorkspaceCfg: config.WorkspaceConfig{
					Projects: []config.WorkspaceProjectConfig{
						{ID: "api", Path: "api", Type: "backend", Language: "go"},
						{ID: "templates", Path: "templates", Type: "project", Language: "unknown"},
						{ID: "full", Path: "full", Type: "backend", Language: "go"},
					},
				},
				SkillsCfg: config.SkillsConfig{},
			}
			svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", locale), cfg, nil, nil, nil, nil)
			require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

			rootSkill := readGeneratedFile(t, root, ".agents", "skills", "ca-ws-workspace-dev", "SKILL.md")
			overview := readGeneratedFile(t, root, ".agents", "skills", "ca-ws-workspace-dev", "references", "workspace-overview.md")

			// 不再探测已退役的扁平文件 entries.md / constraints.md / architecture.md / reference.md。
			require.NotContains(t, rootSkill, "references/entries.md")
			require.NotContains(t, rootSkill, "references/constraints.md")
			require.NotContains(t, rootSkill, "references/architecture.md")
			require.NotContains(t, rootSkill, "references/reference.md")
			require.NotContains(t, overview, "references/entries.md")
			require.NotContains(t, overview, "references/reference.md")
			require.NotContains(t, overview, "api/.agents/skills/api-dev/references/project-overview.md")
			require.NotContains(t, overview, "api/.agents/skills/api-dev/references/idl-contracts.md")
			require.NotContains(t, overview, "templates/.agents/skills/templates-dev/references/")

			// 真实存在的经典分层参考链接必须准确按稳定顺序渲染。
			require.Contains(t, overview, "api/.agents/skills/api-dev/SKILL.md")
			require.Contains(t, overview, "api/.agents/skills/api-dev/references/project-spec.md")
			require.Contains(t, overview, "api/.agents/skills/api-dev/references/business-methods.md")
			require.Contains(t, overview, "templates/.agents/skills/templates-dev/SKILL.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/project-spec.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/project-overview.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/business-methods.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/modules.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/idl-contracts.md")
			require.Contains(t, overview, "full/.agents/skills/full-dev/references/bindings-summary.md")

			heading := "## 路由表"
			if locale == "en-US" {
				heading = "## Routing Table"
			}
			assertMarkdownTableHasNoBlankLines(t, overview, heading)
		})
	}
}

// --- test helpers ---

func readGeneratedFile(t *testing.T, root string, parts ...string) string {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(append([]string{root}, parts...)...))
	require.NoError(t, err)
	return string(content)
}

func assertMarkdownTableHasNoBlankLines(t *testing.T, content, heading string) {
	t.Helper()

	start := strings.Index(content, heading)
	require.NotEqual(t, -1, start)
	section := content[start+len(heading):]
	if next := strings.Index(section, "\n## "); next >= 0 {
		section = section[:next]
	}
	lines := strings.Split(section, "\n")
	firstTableLine := -1
	lastTableLine := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "|") {
			if firstTableLine < 0 {
				firstTableLine = i
			}
			lastTableLine = i
		}
	}
	require.GreaterOrEqual(t, firstTableLine, 0)
	require.GreaterOrEqual(t, lastTableLine, firstTableLine)
	for i := firstTableLine; i <= lastTableLine; i++ {
		require.NotEmpty(t, strings.TrimSpace(lines[i]), "blank line inside markdown table under %s", heading)
	}
}

type memoryWorkspaceProfileRepo struct {
	profile *domain.WorkspaceProfile
}

func (r *memoryWorkspaceProfileRepo) Get(ctx context.Context) (*domain.WorkspaceProfile, error) {
	if r.profile == nil {
		return nil, errors.New("workspace profile not found")
	}
	return r.profile, nil
}

func (r *memoryWorkspaceProfileRepo) Save(ctx context.Context, profile *domain.WorkspaceProfile) error {
	r.profile = profile
	return nil
}

type memoryWorkspaceSpecRepo struct {
	spec *domain.WorkspaceSpec
}

func (r *memoryWorkspaceSpecRepo) Get(ctx context.Context) (*domain.WorkspaceSpec, error) {
	if r.spec == nil {
		return nil, errors.New("workspace spec not found")
	}
	return r.spec, nil
}

func (r *memoryWorkspaceSpecRepo) Save(ctx context.Context, spec *domain.WorkspaceSpec) error {
	r.spec = spec
	return nil
}

func TestGenerateWorkspaceSkillsExtractsStaticDependenciesAndDeduplicatesOverviewAndCrossProjectRoutes(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}

	write("core-engine/go.mod", "module example.com/org/core-engine\n\ngo 1.26\n")
	write("ca_admin/go.mod", "module ca_admin\n\ngo 1.26\n\nrequire example.com/org/core-engine v1.0.0\n")
	write("ra_admin/go.mod", "module ra_admin\n\ngo 1.26\n\nrequire example.com/org/core-engine v1.0.0\n")
	write("ui-shared/package.json", `{"name":"@org/ui-shared","version":"1.0.0"}`)
	write("admin-web/package.json", `{"name":"admin-web","dependencies":{"@org/ui-shared":"workspace:*"}}`)

	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "ca-ws", Mode: domain.ModeWorkspace, RootPath: root, Language: "go"},
		WorkspaceCfg: config.WorkspaceConfig{
			Projects: []config.WorkspaceProjectConfig{
				{ID: "ca_admin", Path: "ca_admin", Type: "backend", Language: "go"},
				{ID: "ra_admin", Path: "ra_admin", Type: "backend", Language: "go"},
				{ID: "core-engine", Path: "core-engine", Type: "library", Language: "go"},
				{ID: "ui-shared", Path: "ui-shared", Type: "library", Language: "typescript"},
				{ID: "admin-web", Path: "admin-web", Type: "frontend", Language: "typescript"},
			},
		},
		SkillsCfg: config.SkillsConfig{},
	}

	svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", "zh-CN"), cfg, nil, nil, nil, nil)
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	outDir := filepath.Join(root, ".agents", "skills", "ca-ws-workspace-dev")
	skillMD := readGeneratedFile(t, outDir, "SKILL.md")
	overview := readGeneratedFile(t, outDir, "references", "workspace-overview.md")
	crossRules := readGeneratedFile(t, outDir, "references", "cross-project-rules.md")

	require.Contains(t, skillMD, "[跨项目规则](./references/cross-project-rules.md)")
	require.NotContains(t, overview, ".skills-seed/config.yaml")
	require.NotContains(t, overview, "## 子项目\n")
	require.Contains(t, overview, "`ca_admin` -> `core-engine`")
	require.Contains(t, overview, "`ra_admin` -> `core-engine`")
	require.Contains(t, overview, "`admin-web` -> `ui-shared`")
	// core-engine 被 ca_admin 与 ra_admin 多方依赖，应自动出现在共享路径中。
	require.Contains(t, overview, "### 共享路径\n\n- `core-engine`")

	// cross-project-rules.md 呈现真实依赖边界与多项目共享路由，但不重复罗列单子项目自路由。
	require.Contains(t, crossRules, "## 子项目依赖边界")
	require.Contains(t, crossRules, "`core-engine/**`：读取 `core-engine`、`ca_admin`、`ra_admin`")
	require.NotContains(t, crossRules, "`ca_admin/**`")
	require.NotContains(t, crossRules, "`admin-web/**`")
}

func TestGenerateWorkspaceSkillsQuotesWorkspaceNameInFrontmatterWithoutYAMLTruncation(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: `suite: core "alpha" ## v2`, Mode: domain.ModeWorkspace, RootPath: root},
				WorkspaceCfg: config.WorkspaceConfig{
					Projects: []config.WorkspaceProjectConfig{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
				},
				SkillsCfg: config.SkillsConfig{Name: "suite-workspace-dev"},
			}
			svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", locale), cfg, nil, nil, nil, nil)
			outDir := filepath.Join(root, "out-"+locale)
			require.NoError(t, svc.GenerateWorkspaceSkillsWithOptions(context.Background(), WorkspaceGenerateOptions{
				RootOutputPath: outDir,
			}))

			skillText := readGeneratedFile(t, outDir, "SKILL.md")
			end := strings.Index(skillText[4:], "\n---\n")
			require.Greater(t, end, 0)
			var meta map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(skillText[4:4+end]), &meta))
			desc, _ := meta["description"].(string)
			require.Contains(t, desc, `suite: core "alpha" ## v2`)
			if locale == "zh-CN" {
				require.Contains(t, desc, "并行边界")
			} else {
				require.Contains(t, desc, "parallel boundaries")
			}
		})
	}
}

func TestGenerateWorkspaceSkillsAutoHealsStaleUnknownLanguagesAcrossEcosystems(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	root := t.TempDir()
	seedDir := filepath.Join(root, ".skills-seed")
	require.NoError(t, os.MkdirAll(seedDir, 0o755))

	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}
	write("py-svc/pyproject.toml", "[project]\nname = \"py-svc\"\n")
	write("vue-app/src/App.vue", "<template><div/></template>\n")
	write("tpl-pack/templates/api.tpl", "package {{.Pkg}}\n")
	write("cpp-lib/src/core.cpp", "int run() { return 0; }\n")
	write("cs-api/Suite.Api.csproj", "<Project Sdk=\"Microsoft.NET.Sdk\" />\n")
	write("rust-core/Cargo.toml", "[package]\nname = \"rust_core\"\n")

	repo, err := config.NewRepository(seedDir, "zh-CN")
	require.NoError(t, err)
	cfgData := repo.Get()
	cfgData.Project = config.ProjectConfig{
		Name:     "polyglot-ws",
		Mode:     domain.ModeWorkspace,
		RootPath: root,
		Locale:   "zh-CN",
	}
	cfgData.Workspace = config.WorkspaceConfig{
		Projects: []config.WorkspaceProjectConfig{
			{ID: "py-svc", Path: "py-svc", Type: "backend", Language: "unknown"},
			{ID: "vue-app", Path: "vue-app", Type: "frontend", Language: ""},
			{ID: "tpl-pack", Path: "tpl-pack", Type: "library", Language: "unknown"},
			{ID: "cpp-lib", Path: "cpp-lib", Type: "library", Language: "unknown"},
			{ID: "cs-api", Path: "cs-api", Type: "backend", Language: "unknown"},
			{ID: "rust-core", Path: "rust-core", Type: "service", Language: "rust"},
		},
	}
	require.NoError(t, repo.Update(cfgData))

	profileRepo := &memoryWorkspaceProfileRepo{
		profile: &domain.WorkspaceProfile{
			Name:     "polyglot-ws",
			RootPath: root,
			Summary:  "multi-language workspace",
			Projects: []domain.WorkspaceProject{
				{ID: "py-svc", Path: "py-svc", Type: "backend", Language: "unknown", Responsibility: "python service"},
				{ID: "vue-app", Path: "vue-app", Type: "frontend", Language: "", Responsibility: "vue ui"},
				{ID: "tpl-pack", Path: "tpl-pack", Type: "library", Language: "unknown", Responsibility: "templates"},
				{ID: "cpp-lib", Path: "cpp-lib", Type: "library", Language: "unknown", Responsibility: "cpp core"},
				{ID: "cs-api", Path: "cs-api", Type: "backend", Language: "unknown", Responsibility: "dotnet api"},
				{ID: "rust-core", Path: "rust-core", Type: "service", Language: "rust", Responsibility: "rust core"},
			},
		},
	}

	svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", "zh-CN"), repo, profileRepo, nil, nil, nil)
	outDir := filepath.Join(root, ".agents", "skills", "polyglot-ws-workspace-dev")
	require.NoError(t, svc.GenerateWorkspaceSkillsWithOptions(context.Background(), WorkspaceGenerateOptions{
		RootOutputPath: outDir,
	}))

	// 重新从磁盘加载根 .skills-seed/config.yaml，验证已原子写回自愈后的具体语言。
	reloaded, err := config.NewRepository(seedDir, "zh-CN")
	require.NoError(t, err)
	langByID := make(map[string]string)
	for _, p := range reloaded.GetWorkspaceConfig().Projects {
		langByID[p.ID] = p.Language
	}
	require.Equal(t, map[string]string{
		"py-svc":    "python",
		"vue-app":   "vue",
		"tpl-pack":  "template",
		"cpp-lib":   "cpp",
		"cs-api":    "csharp",
		"rust-core": "rust",
	}, langByID)

	// 持久化工作区画像同步刷新。
	for _, p := range profileRepo.profile.Projects {
		require.Equal(t, langByID[p.ID], p.Language)
	}

	// 根 workspace-overview.md 彻底消除过时的 unknown。
	overview := readGeneratedFile(t, outDir, "references", "workspace-overview.md")
	require.NotContains(t, overview, "`unknown`")
	require.Contains(t, overview, "`backend` / `python`")
	require.Contains(t, overview, "`frontend` / `vue`")
	require.Contains(t, overview, "`library` / `template`")
	require.Contains(t, overview, "`library` / `cpp`")
	require.Contains(t, overview, "`backend` / `csharp`")
	require.Contains(t, overview, "`service` / `rust`")
}

func TestGenerateWorkspaceSkillsDiscoversAndRoutesSiblingHandAuthoredRootSkills(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "backend", "go.mod"), []byte("module example.com/backend\n\ngo 1.22\n"), 0o644))

			// 在 .agents/skills/ 下放置同级手写根技能（含相对 Markdown 链接与图片，验证清洗后通过 AuditReadiness）与另一份旧自动生成技能。
			manualSkillDir := filepath.Join(root, ".agents", "skills", "deploy-checklist")
			require.NoError(t, os.MkdirAll(manualSkillDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(manualSkillDir, "SKILL.md"), []byte("---\nname: \"deploy-checklist\"\ndescription: \"Release validation [runbook](./runbook.md) and ![badge](./badge.png) rollback checklist\"\n---\n# Deploy Checklist\n"), 0o644))

			crossLinkSkillDir := filepath.Join(root, ".agents", "skills", "incident-ops")
			require.NoError(t, os.MkdirAll(crossLinkSkillDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(crossLinkSkillDir, "SKILL.md"), []byte("---\nname: \"[incident-ops](../ops/index.md)\"\ndescription: \"See [escalation](../../docs/missing.md) and <img src=\\\"./logo.png\\\"/>\"\n---\n# Incident Ops\n"), 0o644))

			staleGeneratedDir := filepath.Join(root, ".agents", "skills", "old-auto-ws")
			require.NoError(t, os.MkdirAll(staleGeneratedDir, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(staleGeneratedDir, "SKILL.md"), []byte("---\nname: old-auto-ws\ndescription: stale auto skill\n---\n<!-- generated-by: skills-seed 0.20.0 -->\n"), 0o644))

			seedDir := filepath.Join(root, ".skills-seed")
			repo, err := config.NewRepository(seedDir, locale)
			require.NoError(t, err)
			cfg := repo.Get()
			cfg.Project = config.ProjectConfig{Name: "acme", Mode: domain.ModeWorkspace, RootPath: root, Locale: locale}
			cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
				{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
			}
			require.NoError(t, repo.Update(cfg))

			svc := NewWorkspaceGenerator(skills.NewLoaderForAgent("codex", locale), repo, nil, nil, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "acme-workspace-dev")
			require.NoError(t, svc.GenerateWorkspaceSkillsWithOptions(context.Background(), WorkspaceGenerateOptions{
				RootOutputPath: outDir,
			}))

			overview := readGeneratedFile(t, outDir, "references", "workspace-overview.md")
			require.Contains(t, overview, "deploy-checklist")
			require.Contains(t, overview, ".agents/skills/deploy-checklist/SKILL.md")
			require.Contains(t, overview, "Release validation runbook and badge rollback checklist")
			require.Contains(t, overview, "incident-ops")
			require.NotContains(t, overview, "./runbook.md")
			require.NotContains(t, overview, "./badge.png")
			require.NotContains(t, overview, "../ops/index.md")
			require.NotContains(t, overview, "../../docs/missing.md")
			require.NotContains(t, overview, "<img")
			require.NotContains(t, overview, "acme-workspace-dev/SKILL.md")
			require.NotContains(t, overview, "old-auto-ws")
			if locale == "zh-CN" {
				require.Contains(t, overview, "## 同级根技能")
			} else {
				require.Contains(t, overview, "## Sibling Root Skills")
			}
		})
	}
}

func TestGenerateWorkspaceSkillsSymlinkMirrorNotDuplicatedAsSiblingSkill(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))

	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.Name = "acme"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills"}
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	svc := NewWorkspaceGenerator(skills.NewLoader("en-US"), repo, nil, nil, nil, nil)
	// 首次生成建立主目录与 .claude/skills 相对软链。
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	mirrorPath := filepath.Join(root, ".claude", "skills", "acme-workspace-dev")
	target, err := os.Readlink(mirrorPath)
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(target))
	require.Equal(t, "../../.agents/skills/acme-workspace-dev", filepath.ToSlash(target))

	// 二次生成时 .claude/skills/acme-workspace-dev 已存在且指向主目录，绝不得被重复发现为同级手写根技能。
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	overview := readGeneratedFile(t, root, ".agents", "skills", "acme-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "## Sibling Root Skills")
	require.NotContains(t, overview, ".claude/skills/acme-workspace-dev")

	// 3. 工作区侧对抗迁移：将 skills.dir 迁移至原本挂载受管软链的 .claude/skills 并清空 links。
	cfg = repo.Get()
	cfg.Skills.Dir = ".claude/skills"
	cfg.Skills.Links = []string{}
	require.NoError(t, repo.Update(cfg))

	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	migratedInfo, err := os.Lstat(mirrorPath)
	require.NoError(t, err)
	require.Zero(t, migratedInfo.Mode()&os.ModeSymlink, "migrated workspace root skill must be a real directory")
	require.True(t, migratedInfo.IsDir())
	require.FileExists(t, filepath.Join(mirrorPath, "SKILL.md"))
	require.FileExists(t, filepath.Join(mirrorPath, "references", "workspace-overview.md"))
}

func TestResolveWorkspaceRootOutputPathRejectsSymlinkWhenProfileNameEmpty(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "ws")
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".agents", "skills"), 0o755))
	require.NoError(t, os.MkdirAll(outside, 0o755))
	// 空 profile.name 改名后（project-workspace-dev），若该路径指向仓库外软链必须被 ResolveCanonicalOutput 拦截。
	require.NoError(t, os.Symlink(outside, filepath.Join(root, ".agents", "skills", "project-workspace-dev")))

	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.Name = ""
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Skills.Dir = ".agents/skills"
	require.NoError(t, repo.Update(cfg))

	svc := NewWorkspaceGenerator(skills.NewLoader("en-US"), repo, nil, nil, nil, nil)
	_, err = svc.ResolveWorkspaceRootOutputPath(WorkspaceGenerateOptions{})
	require.Error(t, err)
}

func TestGenerateWorkspaceSkillsExposeChildSkillsOptInAndCleanup(t *testing.T) {
	root := t.TempDir()
	backendSkill := filepath.Join(root, "backend", ".agents", "skills", "backend-dev")
	require.NoError(t, os.MkdirAll(backendSkill, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backendSkill, "SKILL.md"), []byte("---\nname: \"backend-dev\"\ndescription: \"backend\"\n---\n\n<!-- generated-by: skills-seed v1.0.1 -->\n# Backend\n"), 0o644))

	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "zh-CN")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.Name = "suite"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Links = []string{".claude/skills"}
	cfg.Workspace.ExposeChildSkills = false
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	svc := NewWorkspaceGenerator(skills.NewLoader("zh-CN"), repo, nil, nil, nil, nil)
	// 1. 默认 expose_child_skills=false：不在工作区根 .agents/skills/ 创建子仓软链，根 SKILL.md 直接提供 1 跳路由表。
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	childLinkInAgents := filepath.Join(root, ".agents", "skills", "backend-dev")
	_, err = os.Lstat(childLinkInAgents)
	require.True(t, os.IsNotExist(err))
	rootSkill := readGeneratedFile(t, root, ".agents", "skills", "suite-workspace-dev", "SKILL.md")
	require.Contains(t, rootSkill, "backend/.agents/skills/backend-dev/SKILL.md")

	// 2. 显式开启 expose_child_skills=true：创建受管相对软链并镜像至 .claude/skills，且不被误识别为手写同级根技能。
	cfg = repo.Get()
	cfg.Workspace.ExposeChildSkills = true
	require.NoError(t, repo.Update(cfg))
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	target, err := os.Readlink(childLinkInAgents)
	require.NoError(t, err)
	require.False(t, filepath.IsAbs(target))
	require.Equal(t, "../../backend/.agents/skills/backend-dev", filepath.ToSlash(target))
	require.FileExists(t, filepath.Join(root, ".claude", "skills", "backend-dev", "SKILL.md"))

	// 二次生成时，暴露出的子仓软链包含 generated-by 标记，绝不会污染“同级根技能”清单。
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	overview := readGeneratedFile(t, root, ".agents", "skills", "suite-workspace-dev", "references", "workspace-overview.md")
	require.NotContains(t, overview, "## 同级根技能")

	// 3. 关闭 expose_child_skills=false 后，安全回收受管子仓软链且保留子仓真实目录。
	cfg = repo.Get()
	cfg.Workspace.ExposeChildSkills = false
	require.NoError(t, repo.Update(cfg))
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	_, err = os.Lstat(childLinkInAgents)
	require.True(t, os.IsNotExist(err))
	_, err = os.Lstat(filepath.Join(root, ".claude", "skills", "backend-dev"))
	require.True(t, os.IsNotExist(err))
	require.FileExists(t, filepath.Join(backendSkill, "SKILL.md"))
}

func TestGenerateWorkspaceSkillsCrossProjectRulesMicroGuardrailAndImpactRoutesExcluded(t *testing.T) {
	t.Run("impact routes alone do not generate empty cross-project-rules.md", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "backend", "api"), 0o755))
		seedPath := filepath.Join(root, ".skills-seed")
		repo, err := config.NewRepository(seedPath, "zh-CN")
		require.NoError(t, err)
		cfg := repo.Get()
		cfg.Project.Name = "suite"
		cfg.Project.Mode = domain.ModeWorkspace
		cfg.Project.RootPath = root
		cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
		}
		require.NoError(t, repo.Update(cfg))

		profileRepo := workspacestore.NewProfileRepository(seedPath)
		require.NoError(t, profileRepo.Save(context.Background(), &domain.WorkspaceProfile{
			Name:     "suite",
			RootPath: root,
			Projects: []domain.WorkspaceProject{{ID: "backend", Path: "backend", Type: "backend", Language: "go"}},
			ImpactRoutes: []domain.WorkspaceRoute{
				{PathPattern: "backend/api/**", ProjectIDs: []string{"backend"}, Reason: "API surface"},
			},
		}))

		svc := NewWorkspaceGenerator(skills.NewLoader("zh-CN"), repo, profileRepo, nil, nil, nil)
		require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

		rootSkillDir := filepath.Join(root, ".agents", "skills", "suite-workspace-dev")
		require.NoFileExists(t, filepath.Join(rootSkillDir, "references", "cross-project-rules.md"))
		skillMD := readGeneratedFile(t, rootSkillDir, "SKILL.md")
		require.NotContains(t, skillMD, "./references/cross-project-rules.md")
		overviewMD := readGeneratedFile(t, rootSkillDir, "references", "workspace-overview.md")
		require.Contains(t, overviewMD, "backend/api/**")
		require.Zero(t, skilloutput.AuditGeneratedQuality(rootSkillDir, nil, nil).MicroFiles)
	})

	t.Run("explicit cross-project rules emit standalone cross-project-rules.md cleanly", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "backend"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Rules\n"), 0o644))
		seedPath := filepath.Join(root, ".skills-seed")
		repo, err := config.NewRepository(seedPath, "en-US")
		require.NoError(t, err)
		cfg := repo.Get()
		cfg.Project.Name = "suite"
		cfg.Project.Mode = domain.ModeWorkspace
		cfg.Project.RootPath = root
		cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
			{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
		}
		require.NoError(t, repo.Update(cfg))

		specRepo := workspacestore.NewSpecRepository(seedPath)
		require.NoError(t, specRepo.Save(context.Background(), &domain.WorkspaceSpec{
			Rules: []domain.WorkspaceRule{
				{
					Title:       "Contract First",
					Description: "Update shared schema before consumer adapters.",
					Source:      "AGENTS.md",
					Evidence:    []string{"AGENTS.md"},
					Authority:   domain.WorkspaceRuleAuthorityRepository,
				},
			},
		}))

		svc := NewWorkspaceGenerator(skills.NewLoader("en-US"), repo, nil, specRepo, nil, nil)
		require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

		rootSkillDir := filepath.Join(root, ".agents", "skills", "suite-workspace-dev")
		crossRules := readGeneratedFile(t, rootSkillDir, "references", "cross-project-rules.md")
		skillMD := readGeneratedFile(t, rootSkillDir, "SKILL.md")
		require.Contains(t, skillMD, "./references/cross-project-rules.md")
		require.Contains(t, crossRules, "Contract First")
		require.Contains(t, crossRules, "Update shared schema before consumer adapters.")
		audit := skilloutput.AuditGeneratedQuality(rootSkillDir, nil, nil)
		require.Zero(t, audit.BrokenLinks)
		require.Zero(t, audit.BrokenAnchors)
	})
}

func TestWorkspaceReverseRenameRootAndChildSymlinksTwoPhase(t *testing.T) {
	root := t.TempDir()
	backendSkill := filepath.Join(root, "backend", ".agents", "skills", "backend-dev")
	require.NoError(t, os.MkdirAll(backendSkill, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backendSkill, "SKILL.md"), []byte("---\nname: \"backend-dev\"\ndescription: \"backend\"\n---\n\n<!-- generated-by: skills-seed v1.0.1 -->\n# Backend\n"), 0o644))

	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.Name = "suite"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Skills.Dir = ".agents/skills"
	cfg.Skills.Name = "backend-dev" // 初始与子仓技能同名
	cfg.Skills.Links = []string{".claude/skills"}
	cfg.Workspace.ExposeChildSkills = true
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	svc := NewWorkspaceGenerator(skills.NewLoader("en-US"), repo, nil, nil, nil, nil)
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	claudeBackend := filepath.Join(root, ".claude", "skills", "backend-dev")
	targetBefore, err := os.Readlink(claudeBackend)
	require.NoError(t, err)
	require.Equal(t, "../../.agents/skills/backend-dev", filepath.ToSlash(targetBefore))

	// P2-5: 根技能改回 suite-workspace-dev 时，两阶段同步应在同一轮内先清理旧根镜像 .claude/skills/backend-dev，
	// 再一次性创建 .claude/skills/suite-workspace-dev 与子仓暴露软链 .claude/skills/backend-dev，无首轮缺链。
	cfg = repo.Get()
	cfg.Skills.Name = "suite-workspace-dev"
	require.NoError(t, repo.Update(cfg))
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))

	targetRoot, err := os.Readlink(filepath.Join(root, ".claude", "skills", "suite-workspace-dev"))
	require.NoError(t, err)
	require.Equal(t, "../../.agents/skills/suite-workspace-dev", filepath.ToSlash(targetRoot))

	targetChild, err := os.Readlink(claudeBackend)
	require.NoError(t, err)
	require.Equal(t, "../../backend/.agents/skills/backend-dev", filepath.ToSlash(targetChild))
}

func TestWorkspaceOverviewChildReferencesDriftedScopesRoutingTableAndDetectsRename(t *testing.T) {
	root := t.TempDir()
	backendSkill := filepath.Join(root, "backend", ".agents", "skills", "backend-dev")
	require.NoError(t, os.MkdirAll(filepath.Join(backendSkill, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(backendSkill, "SKILL.md"), []byte("---\nname: \"backend-dev\"\ndescription: \"backend\"\n---\n\n# Backend\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(backendSkill, "references", "project-spec.md"), []byte("# Spec\n"), 0o644))

	seedPath := filepath.Join(root, ".skills-seed")
	repo, err := config.NewRepository(seedPath, "en-US")
	require.NoError(t, err)
	cfg := repo.Get()
	cfg.Project.Name = "suite"
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "backend", Path: "backend", Type: "backend", Language: "go"},
	}
	require.NoError(t, repo.Update(cfg))

	svc := NewWorkspaceGenerator(skills.NewLoader("en-US"), repo, nil, nil, nil, nil)
	require.NoError(t, svc.GenerateWorkspaceSkills(context.Background()))
	rootOut := filepath.Join(root, ".agents", "skills", "suite-workspace-dev")

	// 初始对齐 -> 无漂移。
	require.False(t, WorkspaceOverviewChildReferencesDrifted(root, rootOut, cfg.Workspace.Projects, repo))

	// 正文其他章节出现类似路径不会干扰路由表判定。
	overviewPath := filepath.Join(rootOut, "references", "workspace-overview.md")
	origOverview, err := os.ReadFile(overviewPath)
	require.NoError(t, err)
	extraBody := string(origOverview) + "\n## Notes\n\nMentioned `backend/.agents/skills/backend-dev/references/project-overview.md` in prose.\n"
	require.NoError(t, os.WriteFile(overviewPath, []byte(extraBody), 0o644))
	require.False(t, WorkspaceOverviewChildReferencesDrifted(root, rootOut, cfg.Workspace.Projects, repo), "prose outside routing table must not trigger false drift")

	// 子仓独立修改 skills.name 改名后，路由表中的 SKILL.md 路径失步必须被检测到。
	childCfgRepo, err := config.NewRepository(filepath.Join(root, "backend", ".skills-seed"), "en-US")
	require.NoError(t, err)
	childCfg := childCfgRepo.Get()
	childCfg.Project.Name = "backend"
	childCfg.Skills.Name = "backend-v2"
	require.NoError(t, childCfgRepo.Update(childCfg))
	require.True(t, WorkspaceOverviewChildReferencesDrifted(root, rootOut, cfg.Workspace.Projects, repo), "child SKILL.md rename must be detected as drift")
}
