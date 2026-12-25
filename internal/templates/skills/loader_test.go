package skills

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoader_Render 测试主模板渲染
func TestLoader_Render(t *testing.T) {
	loader := NewLoader("zh-CN")

	data := map[string]interface{}{
		"ProgramVersion":      "v0.0.1",
		"SkillsTemplatesHash": "test-hash",
		"ProjectName":         "test-project",
		"SkillName":           "test-project-dev",
		"SkillDescription":    "修改 test-project go 代码且涉及项目约定时使用",
		"Language":            "go",
		"HasNavigation":       false,
		"HasKnowledge":        true,
		"HasPatterns":         true,
		"PatternCount":        10,
		"AvgConfidence":       85.5,
		"Categories":          3,
		"LastUpdated":         "2026-03-25 15:00:00",
		"CategorySummaries": map[string]interface{}{
			"api": map[string]interface{}{
				"Category":    "api",
				"Summary":     "API 相关模式",
				"Patterns":    []string{"模式1", "模式2"},
				"UsageScenes": []string{"场景1", "场景2"},
				"Priority":    2,
			},
		},
		"KeyPatterns":    []string{"关键模式1", "关键模式2"},
		"BusinessRules":  []string{"业务规则1", "业务规则2"},
		"BestPractices":  []string{"最佳实践1", "最佳实践2"},
		"CommonPatterns": []string{"通用模式1", "通用模式2"},
		"ImprovementSuggestions": []string{
			"为外部调用补充超时测试",
		},
		"OverviewReferences": []ReferenceItem{
			{Title: "业务方法", Path: "./references/business-methods.md", Description: "常用业务入口和可复用方法索引"},
		},
		"WorkflowReferences": []map[string]interface{}{
			{"Name": "部署工作流", "Path": "./workflows/deploy.md", "Description": "发布前后检查", "Summary": "发布前后检查", "RouteTerms": []string{"发布", "验证"}},
		},
		"RuleReferences": []map[string]string{},
		"CommandRules":   []domain.EngineeringRule{},
		"References":     fullReferenceAvailability(),
		"ReferenceGroups": []ReferenceGroup{
			{
				Title: "业务与领域",
				Items: []ReferenceItem{
					{
						Title:       "API 模式",
						Path:        "./references/patterns/api.md",
						Description: "API 相关模式",
					},
				},
			},
		},
	}

	content, err := loader.Render("project-skill", data)

	assert.NoError(t, err)
	assert.NotEmpty(t, content)
	// 验证关键内容是否存在
	assert.Contains(t, content, "test-project")
	assert.Contains(t, content, "go")
	assert.Contains(t, content, "10")
	assert.Contains(t, content, "generated-by: skills-seed v0.0.1")
	assert.Contains(t, content, "skills-template-sha256: test-hash")
	assert.Contains(t, content, "项目入口 skill")
	assert.Contains(t, content, "显式权威规则优先于当前代码")
	assert.Contains(t, content, "不得从现有代码推断可直接编辑")
	assert.Contains(t, content, "业务模式地图")
	assert.NotContains(t, content, "常用工作流")
	assert.Contains(t, content, "部署工作流")
	assert.Contains(t, content, "适用任务信号")
	assert.Contains(t, content, "发布")
	assert.NotContains(t, content, "验证策略")
	assert.NotContains(t, content, "task verify")
	assert.NotContains(t, content, "错误处理是跨层一致性核心")
	assert.NotContains(t, content, "为外部调用补充超时测试")
	assert.NotContains(t, content, "references 与当前代码冲突时，以当前代码为准")
}

// TestLoader_Render_English 测试英文模板渲染
func TestLoader_Render_English(t *testing.T) {
	loader := NewLoader("en-US")

	data := map[string]interface{}{
		"ProgramVersion":      "v0.0.1",
		"SkillsTemplatesHash": "test-hash",
		"ProjectName":         "test-project",
		"SkillName":           "test-project-dev",
		"SkillDescription":    "Use when modifying test-project go code involving project conventions",
		"Language":            "go",
		"HasNavigation":       false,
		"HasKnowledge":        true,
		"HasPatterns":         true,
		"PatternCount":        10,
		"AvgConfidence":       85.5,
		"Categories":          3,
		"LastUpdated":         "2026-03-25 15:00:00",
		"CategorySummaries":   map[string]interface{}{},
		"KeyPatterns":         []string{},
		"BusinessRules":       []string{},
		"BestPractices":       []string{},
		"CommonPatterns":      []string{},
		"ImprovementSuggestions": []string{
			"Add timeout tests for external calls",
		},
		"OverviewReferences": []ReferenceItem{},
		"WorkflowReferences": []map[string]string{},
		"RuleReferences":     []map[string]string{},
		"CommandRules":       []domain.EngineeringRule{},
		"References":         fullReferenceAvailability(),
		"ReferenceGroups":    []ReferenceGroup{},
	}

	content, err := loader.Render("project-skill", data)

	assert.NoError(t, err)
	assert.NotEmpty(t, content)
	assert.Contains(t, content, "test-project")
	assert.Contains(t, content, "skills-template-sha256: test-hash")
	assert.Contains(t, content, "project entry skill")
	assert.NotContains(t, content, "Common Workflows")
	assert.NotContains(t, content, "Validation Strategy")
	assert.NotContains(t, content, "task verify")
	assert.NotContains(t, content, "Error handling is a cross-layer consistency concern")
	assert.NotContains(t, content, "Add timeout tests for external calls")
}

func TestLoader_RenderZhSkillFrontmatterDescriptionIsLocalized(t *testing.T) {
	for _, agentName := range []string{"common", "claude", "codex"} {
		t.Run(agentName, func(t *testing.T) {
			loader := NewLoaderForAgent(agentName, "zh-CN")

			content, err := loader.Render("project-skill", fullSkillData())
			require.NoError(t, err)

			require.Contains(t, content, `description: "修改、审查或扩展 demo go 代码且涉及项目特定约定时使用"`)
			require.NotContains(t, content, `description: "Use when`)
		})
	}
}

func TestLoader_DefaultLocaleRendersEnglishSkill(t *testing.T) {
	loader := NewLoaderForAgent("codex", "")
	data := fullSkillData()
	data["SkillDescription"] = "Use when modifying, reviewing, or extending demo go code involving project-specific conventions"

	content, err := loader.Render("project-skill", data)

	require.NoError(t, err)
	require.Contains(t, content, `description: "Use when modifying, reviewing, or extending demo go code involving project-specific conventions"`)
	require.NotContains(t, content, `description: "修改、审查或扩展`)
}

func TestLoader_RenderWorkspaceSkillFromEmbedTemplate(t *testing.T) {
	loader := NewLoaderForAgent("codex", "zh-CN")
	data := map[string]interface{}{
		"ProgramVersion":      "v0.0.4",
		"SkillsTemplatesHash": "hash",
		"SkillName":           "demo-workspace-dev",
		"WorkspaceName":       "demo",
		"ProjectCount":        1,
		"Projects": []map[string]interface{}{
			{
				"ID":              "backend",
				"Path":            "backend",
				"Type":            "backend",
				"Language":        "go",
				"SkillName":       "backend-dev",
				"SkillPath":       "backend/.agents/skills/backend-dev/SKILL.md",
				"ProjectSpecPath": "backend/.agents/skills/backend-dev/references/project-spec.md",
				"SelfManaged":     false,
			},
		},
		"Shared":               []map[string]string{},
		"Contracts":            []map[string]string{{"Path": "proto"}},
		"Infra":                []map[string]string{},
		"HasShared":            false,
		"HasContracts":         true,
		"HasInfra":             false,
		"HasCrossProjectRules": true,
		"WorkflowReferences":   []map[string]string{},
		"RuleReferences":       []map[string]string{},
	}

	content, err := loader.Render("workspace-skill", data)
	require.NoError(t, err)

	require.Contains(t, content, `description: "处理 demo 工作区中的需求、问题排查、修改、测试或审查时使用`)
	require.Contains(t, content, "[工作区概览](./references/workspace-overview.md)")
	require.Contains(t, content, "[跨项目规则](./references/cross-project-rules.md)")
	require.NotContains(t, content, "backend/.agents/skills/backend-dev/SKILL.md")
	require.NotContains(t, content, "影响范围判断")
	require.NotContains(t, content, "Use when modifying")
}

func TestLoader_RenderEnglishWorkspaceSkillHasBroadTriggerDescription(t *testing.T) {
	loader := NewLoaderForAgent("codex", "en-US")
	data := map[string]interface{}{
		"ProgramVersion":       "v0.0.4",
		"SkillsTemplatesHash":  "hash",
		"SkillName":            "demo-workspace-dev",
		"WorkspaceName":        "demo",
		"Projects":             []map[string]interface{}{},
		"HasCrossProjectRules": false,
		"WorkflowReferences":   []map[string]string{},
		"RuleReferences":       []map[string]string{},
	}

	content, err := loader.Render("workspace-skill", data)
	require.NoError(t, err)

	require.Contains(t, content, `description: "Use for requirements, debugging, changes, testing, or review in the demo workspace`)
	require.Contains(t, content, "cross-project interfaces, shared resources, configuration, rules, workflows, or impact analysis")
}

func TestLoader_OmitsVisibleSkillsSeedGeneratedNoticeByDefault(t *testing.T) {
	loader := NewLoader("zh-CN")

	content, err := loader.RenderRelative("project/references/patterns/business-index", map[string]interface{}{
		"PatternCount": 1,
		"LastUpdated":  "2026-06-08 12:00:00",
		"Modules": []map[string]any{{
			"Title":         "internal/service",
			"ReferencePath": "../modules/internal-service.md",
			"Items":         []map[string]any{{"Name": "业务规则", "ReferencePath": "../modules/internal-service.md#业务规则", "EvidenceLocations": []domain.PatternEvidenceLocation{}}},
		}},
		"RelatedReferences": []interface{}{},
	})
	require.NoError(t, err)

	require.NotContains(t, content, "此文档由 skills-seed 从")
	require.NotContains(t, content, "自动生成")
}

// TestLoader_RenderReference 测试分类模板渲染
func TestLoader_RenderReference(t *testing.T) {
	loader := NewLoader("zh-CN")

	data := map[string]interface{}{
		"Category":          "api",
		"Summary":           "API 相关的编码模式",
		"Patterns":          []string{"API 路由命名规范", "错误处理模式"},
		"PatternObjects":    []domain.Pattern{*domain.NewPattern("p1", "API 路由命名规范", domain.CategoryAPI)},
		"UsageScenes":       []string{"创建新 API 端点时", "重构 API 路由时"},
		"Priority":          4,
		"PatternCount":      2,
		"Confidence":        87.5,
		"LastUpdated":       "2026-03-25 15:00:00",
		"BusinessMethods":   []interface{}{}, // 添加业务方法
		"CodeFenceLanguage": "go",
		"RelatedReferences": []interface{}{},
		"ClaimGroups":       []interface{}{},
	}

	content, err := loader.RenderPattern("api", data)

	assert.NoError(t, err)
	assert.NotEmpty(t, content)
	assert.Contains(t, content, "api")
	assert.NotContains(t, content, "API 相关的编码模式")
	assert.Contains(t, content, "本页用于定位 api 分类下的 2 个源码证据模式")
	assert.Contains(t, content, "API 路由命名规范")
}

func TestLoader_AddsTableOfContentsForLongPatternReference(t *testing.T) {
	loader := NewLoader("zh-CN")
	patterns := make([]domain.Pattern, 0, 6)
	for i := 1; i <= 6; i++ {
		pattern := domain.NewPattern(fmt.Sprintf("p%d", i), fmt.Sprintf("模式 %d", i), domain.Category("custom-domain"))
		patterns = append(patterns, *pattern)
	}

	content, err := loader.RenderPattern("custom-domain", map[string]interface{}{
		"Category":          "custom-domain",
		"Summary":           "自定义分类模式",
		"PatternObjects":    patterns,
		"UsageScenes":       []string{},
		"Priority":          3,
		"PatternCount":      len(patterns),
		"LastUpdated":       "2026-07-21 00:00:00",
		"CodeFenceLanguage": "go",
		"RelatedReferences": []interface{}{},
		"ClaimGroups":       []interface{}{},
	})

	require.NoError(t, err)
	require.Contains(t, content, "## 目录")
	require.Contains(t, content, "[模式 6](#模式-6)")
}

// TestLoader_RenderReference_NotFound 测试不存在的模板
func TestLoader_RenderReference_NotFound(t *testing.T) {
	loader := NewLoader("zh-CN")

	data := map[string]interface{}{
		"Category": "unknown",
	}

	content, err := loader.RenderReference("unknown-category", "overview", data)

	assert.Error(t, err)
	assert.Empty(t, content)
}

func TestLoader_RenderReferenceFile(t *testing.T) {
	loader := NewLoader("zh-CN")

	content, err := loader.RenderReferenceFile("business-methods", projectOverviewData())

	require.NoError(t, err)
	assert.Contains(t, content, "Demo")
	assert.Contains(t, content, "./business-methods/demo.md")
	assert.NotContains(t, content, "func Demo()")
}

func TestLoader_RenderPatternReferencesDoNotExpandExamples(t *testing.T) {
	loader := NewLoader("zh-CN")
	pattern := domain.NewPattern("p1", "API Pattern", domain.CategoryAPI)
	pattern.SetExamples("function demo() {\n  return true\n}", "")

	data := categoryData("api")
	data["CodeFenceLanguage"] = "typescript"
	data["PatternObjects"] = []domain.Pattern{*pattern}

	content, err := loader.RenderPattern("api", data)

	require.NoError(t, err)
	require.Contains(t, content, "API Pattern")
	require.NotContains(t, content, "function demo()")
	require.NotContains(t, content, "```typescript")
	require.NotContains(t, content, "```go")
}

func TestLoader_RenderBusinessReferencesIncludeRequestLanguageRouting(t *testing.T) {
	tests := []struct {
		locale       string
		indexChecks  []string
		detailChecks []string
	}{
		{
			locale: "zh-CN",
			indexChecks: []string{
				"业务动作",
				"改动路径",
				"模块路由",
			},
			detailChecks: []string{
				"已审查的业务判断",
				"按证据定位并优先复用已有实现",
			},
		},
		{
			locale: "en-US",
			indexChecks: []string{
				"business action",
				"changed path",
				"Module Index",
			},
			detailChecks: []string{
				"reviewed business decision",
				"Use the evidence below to locate and prefer existing implementations",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.locale, func(t *testing.T) {
			loader := NewLoader(tt.locale)
			pattern := domain.NewPattern("resource-approval", "资源审批策略", domain.CategoryBusiness)
			pattern.Description = "需求提到审批、通过、拒绝或待处理状态时读取 internal/service/resource.go"
			pattern.Rule = "调整资源审批时先检查状态流转和外部依赖回调。"

			data := map[string]interface{}{
				"PatternCount":      1,
				"LastUpdated":       "2026-06-26 00:00:00",
				"Summary":           "",
				"Category":          "business",
				"CodeFenceLanguage": "go",
				"Modules": []map[string]interface{}{{
					"Title":         "internal/service",
					"ReferencePath": "../modules/internal-service.md",
					"Items":         []map[string]interface{}{{"Name": pattern.Name, "EvidenceLocations": []domain.PatternEvidenceLocation{}, "ReferencePath": "../modules/internal-service.md#资源审批策略"}},
				}},
				"GroupTitle":     "Resource",
				"PatternObjects": []domain.Pattern{*pattern},
				"RelatedReferences": []interface{}{
					map[string]string{
						"Title":  "API 模式",
						"Path":   "../api.md",
						"Reason": "接口字段跨边界时读取。",
					},
				},
			}

			index, err := loader.RenderRelative("project/references/patterns/business-index", data)
			require.NoError(t, err)
			for _, text := range tt.indexChecks {
				require.Contains(t, index, text)
			}

			detail, err := loader.RenderRelative("project/references/patterns/business-detail", data)
			require.NoError(t, err)
			for _, text := range tt.detailChecks {
				require.Contains(t, detail, text)
			}
		})
	}
}

func TestLoader_RenderPatternFallsBackToDefaultTemplate(t *testing.T) {
	loader := NewLoader("zh-CN")

	content, err := loader.RenderPattern("custom-domain", map[string]interface{}{
		"Category":          "custom-domain",
		"Summary":           "自定义分类模式",
		"Patterns":          []string{"Custom Pattern"},
		"PatternObjects":    []domain.Pattern{*domain.NewPattern("p1", "Custom Pattern", domain.Category("custom-domain"))},
		"UsageScenes":       []string{"自定义场景"},
		"Priority":          3,
		"PatternCount":      1,
		"Confidence":        80.0,
		"LastUpdated":       "2026-05-21 00:00:00",
		"BusinessMethods":   []*domain.BusinessMethod{},
		"CodeFenceLanguage": "go",
		"RelatedReferences": []interface{}{},
		"ClaimGroups":       []interface{}{},
	})

	require.NoError(t, err)
	assert.Contains(t, content, "custom-domain")
	assert.Contains(t, content, "Custom Pattern")
}

// TestLoader_TemplateExists 测试模板存在性检查
func TestLoader_TemplateExists(t *testing.T) {
	loader := NewLoader("zh-CN")

	// 测试存在的模板
	exists := loader.TemplateExists("project-skill")
	assert.True(t, exists)

	exists = loader.TemplateExists("skill")
	assert.False(t, exists)

	// 测试不存在的模板
	exists = loader.TemplateExists("nonexistent")
	assert.False(t, exists)
}

// TestLoader_GetLocale 测试语言设置
func TestLoader_GetLocale(t *testing.T) {
	loaderZh := NewLoader("zh-CN")
	assert.Equal(t, "zh-CN", loaderZh.GetLocale())

	loaderEn := NewLoader("en-US")
	assert.Equal(t, "en-US", loaderEn.GetLocale())
}

func TestLoader_RenderAllSkillTemplates(t *testing.T) {
	categories := []string{
		"api",
		"concurrency",
		"config",
		"database",
		"error-handling",
		"middleware",
		"naming",
		"structure",
		"utils",
	}

	for _, agentName := range []string{"claude", "codex"} {
		t.Run(agentName, func(t *testing.T) {
			for _, locale := range []string{"en-US", "zh-CN"} {
				t.Run(locale, func(t *testing.T) {
					loader := NewLoaderForAgent(agentName, locale)

					mainContent, err := loader.Render("project-skill", fullSkillData())
					require.NoError(t, err)
					require.NotEmpty(t, mainContent)
					require.NotContains(t, mainContent, "skills-seed learn history")
					require.NotContains(t, mainContent, "skills-seed generate skills")
					require.NotContains(t, mainContent, "skills-seed generate-skills")
					require.NotContains(t, mainContent, "task verify")
					overview, err := loader.Render("project-reference-overview", projectOverviewData())
					require.NoError(t, err)
					require.NotEmpty(t, overview)

					for _, reference := range []string{"business-methods", "modules", "project-spec"} {
						referenceContent, err := loader.Render("project-reference-"+reference, projectOverviewData())
						require.NoError(t, err)
						require.NotEmpty(t, referenceContent)
						require.NotContains(t, referenceContent, "skills-seed learn current")
						require.NotContains(t, referenceContent, "skills-seed generate skills")
						require.NotContains(t, referenceContent, "skills-seed generate-skills")
					}

					for _, category := range categories {
						t.Run(category, func(t *testing.T) {
							patternContent, err := loader.RenderPattern(category, categoryData(category))
							require.NoError(t, err)
							require.NotEmpty(t, patternContent)
						})
					}
				})
			}
		})
	}
}

func TestLoader_RenderAgentMetadata(t *testing.T) {
	loader := NewLoaderForAgent("codex", "en-US")

	files, err := loader.RenderAgentMetadataFiles(fullSkillData())
	require.NoError(t, err)
	require.Len(t, files, 1)
	content := files[0].Content
	require.Equal(t, "agents/openai.yaml", files[0].Path)
	require.Contains(t, content, "display_name")
	require.Contains(t, content, "$demo-dev")

	claudeLoader := NewLoaderForAgent("claude", "en-US")
	files, err = claudeLoader.RenderAgentMetadataFiles(fullSkillData())
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestSkillTemplates_DoNotKeepDuplicateOrRetiredReferenceTemplates(t *testing.T) {
	for _, path := range []string{
		"../../../embedfs/templates/skills/common/references/examples",
		"../../../embedfs/templates/skills/common/workflow",
		"../../../embedfs/templates/skills/common/project/references/validation.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/validation.en-US.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/testing.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/testing.en-US.md.tmpl",
		"../../../embedfs/templates/skills/claude/references/project-overview.md.tmpl",
		"../../../embedfs/templates/skills/claude/references/project-overview.md.tmpl",
		"../../../embedfs/templates/skills/claude/references/patterns",
		"../../../embedfs/templates/skills/claude/references/examples",
		"../../../embedfs/templates/skills/codex/references/project-overview.md.tmpl",
		"../../../embedfs/templates/skills/codex/references/project-overview.md.tmpl",
		"../../../embedfs/templates/skills/codex/references/patterns",
		"../../../embedfs/templates/skills/codex/references/examples",
		"../../../embedfs/templates/skills/codex/project/skill.md.tmpl",
		"../../../embedfs/templates/skills/codex/project/skill.en-US.md.tmpl",
		"../../../embedfs/templates/skills/claude/project/skill.md.tmpl",
		"../../../embedfs/templates/skills/claude/project/skill.en-US.md.tmpl",
	} {
		_, err := os.Stat(path)
		require.ErrorIs(t, err, os.ErrNotExist, path)
	}
}

func TestSkillTemplates_DoNotKeepEmptyDirectories(t *testing.T) {
	root := filepath.Clean("../../../embedfs/templates/skills")
	var emptyDirs []string
	require.NoError(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			emptyDirs = append(emptyDirs, path)
		}
		return nil
	}))
	require.Empty(t, emptyDirs)
}

func TestLoader_RenderMissingMapKeyFails(t *testing.T) {
	loader := NewLoader("en-US")

	_, err := loader.Render("project-skill", map[string]interface{}{
		"ProgramVersion":      "v0.0.1",
		"SkillsTemplatesHash": "test-hash",
		"ProjectName":         "demo",
	})

	require.Error(t, err)
	require.Contains(t, err.Error(), "SkillName")
}

func TestSkillTemplateCatalogMapsLogicalIDsToNormalizedOutputs(t *testing.T) {
	projectSkill, ok := TemplateCatalogEntry("project-skill")
	require.True(t, ok)
	require.Equal(t, "project/skill", projectSkill.RelativeName)
	require.Equal(t, "SKILL.md", projectSkill.OutputPath)
	require.ElementsMatch(t, []string{"common", "claude", "codex"}, projectSkill.Providers)

	workspaceSkill, ok := TemplateCatalogEntry("workspace-skill")
	require.True(t, ok)
	require.Equal(t, "workspace/skill", workspaceSkill.RelativeName)
	require.Equal(t, "SKILL.md", workspaceSkill.OutputPath)
	require.ElementsMatch(t, []string{"common"}, workspaceSkill.Providers)

	openAI, ok := TemplateCatalogEntry("codex-agent-openai")
	require.True(t, ok)
	require.Equal(t, "project/agents/codex-agent-openai", openAI.RelativeName)
	require.Equal(t, "agents/openai.yaml", openAI.OutputPath)
	require.Equal(t, ".yaml.tmpl", openAI.Ext)
}

func TestSkillTemplateCatalogFilesExistAndUsePrefixNames(t *testing.T) {
	kebabID := regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	entries := SkillTemplateCatalog()
	require.NotEmpty(t, entries)

	for _, entry := range entries {
		t.Run(entry.ID, func(t *testing.T) {
			require.Regexp(t, kebabID, entry.ID)
			require.NotContains(t, entry.RelativeName, "_")
			require.NotContains(t, entry.OutputPath, "_")
			require.NotContains(t, entry.RelativeName, "SKILL")
			require.NotContains(t, entry.RelativeName, ".")

			for _, provider := range entry.Providers {
				loader := NewLoaderForAgent(provider, "zh-CN")
				path, err := loader.catalogTemplatePath(entry)
				require.NoError(t, err, path)
				require.NotContains(t, path, "_")

				enLoader := NewLoaderForAgent(provider, "en-US")
				enPath, err := enLoader.catalogTemplatePath(entry)
				require.NoError(t, err, enPath)
				require.NotContains(t, enPath, "_")
			}
		})
	}
}

func TestSkillTemplateTreeUsesChineseDefaultsAndNoZhCNFilenames(t *testing.T) {
	err := fs.WalkDir(embedfs.FS, metadata.SkillsTemplatesRoot, func(path string, entry fs.DirEntry, err error) error {
		require.NoError(t, err)
		if entry.IsDir() {
			return nil
		}
		require.NotContains(t, path, ".zh-CN.")
		require.False(t, strings.Contains(filepath.Base(path), "_"), path)
		return nil
	})
	require.NoError(t, err)
}

func fullSkillData() map[string]interface{} {
	return map[string]interface{}{
		"ProgramVersion":        "v0.0.1",
		"SkillsTemplatesHash":   "test-hash",
		"ProjectName":           "demo",
		"SkillName":             "demo-dev",
		"SkillDescription":      "修改、审查或扩展 demo go 代码且涉及项目特定约定时使用",
		"SkillShortDescription": "按 demo 已学习约定与模块边界开发",
		"Language":              "go",
		"HasNavigation":         false,
		"HasKnowledge":          true,
		"HasPatterns":           true,
		"PatternCount":          1,
		"AvgConfidence":         90.0,
		"Categories":            1,
		"LastUpdated":           "2026-05-19 00:00:00",
		"CategorySummaries":     map[string]interface{}{},
		"KeyPatterns":           []map[string]interface{}{},
		"BusinessRules":         []string{"business rule"},
		"BestPractices":         []string{"best practice"},
		"CommonPatterns":        []string{"common pattern"},
		"ImprovementSuggestions": []string{
			"improvement suggestion",
		},
		"OverviewReferences": []ReferenceItem{
			{Title: "业务方法", Path: "./references/business-methods.md", Description: "完整业务方法清单"},
		},
		"WorkflowReferences": []map[string]string{},
		"RuleReferences":     []map[string]string{},
		"CommandRules":       []domain.EngineeringRule{},
		"References":         fullReferenceAvailability(),
		"ReferenceGroups": []ReferenceGroup{
			{
				Title: "业务与领域",
				Items: []ReferenceItem{
					{
						Title:       "业务模式",
						Path:        "./references/patterns/business.md",
						Description: "业务逻辑模式",
					},
				},
			},
		},
	}
}

func categoryData(category string) map[string]interface{} {
	pattern := domain.NewPattern("p1", "Demo Pattern", domain.CategoryAPI)
	pattern.SetDescription("demo description")
	pattern.SetRule("demo rule")
	pattern.SetExamples("good()", "bad()")
	pattern.Confidence = 0.9
	pattern.Frequency = 2
	method := &domain.BusinessMethod{
		Name:          "DemoMethod",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/demo.go:10"},
		Description:   "demo business method",
		Usage:         "use in demo flow",
		Type:          "domain",
		Function:      "func DemoMethod(ctx context.Context) error",
		Prerequisites: "initialized service",
		Returns:       "error when demo fails",
	}
	pattern.BusinessMethod = method

	return map[string]interface{}{
		"Category":          category,
		"Summary":           "demo summary",
		"Patterns":          []string{"Demo Pattern"},
		"PatternObjects":    []domain.Pattern{*pattern},
		"UsageScenes":       []string{"demo usage"},
		"Priority":          4,
		"PatternCount":      1,
		"Confidence":        90.0,
		"LastUpdated":       "2026-05-19 00:00:00",
		"BusinessMethods":   []*domain.BusinessMethod{method},
		"SamplePatterns":    []string{"Demo Pattern"},
		"CodeFenceLanguage": "go",
		"RelatedReferences": []interface{}{},
		"ClaimGroups":       []interface{}{},
	}
}

func projectOverviewData() map[string]interface{} {
	return map[string]interface{}{
		"ProjectName":         "demo",
		"Language":            "go",
		"GeneratedAt":         "2026-05-19 00:00:00",
		"Summary":             "demo summary",
		"Architecture":        "layered",
		"OverviewSummary":     "demo summary",
		"ArchitectureSummary": "layered",
		"Layers":              []domain.ArchitectureLayer{{Name: "service", Description: "business", Responsibilities: []string{"orchestrate"}, Files: []string{"internal/service/demo.go"}}},
		"DependencyGraph":     "command -> service -> domain",
		"DataFlow":            "request -> service -> repository",
		"Frameworks":          []string{"cobra"},
		"Dependencies":        []string{"bbolt"},
		"FrameworkPatterns":   []string{"cobra commands"},
		"Structure":           "internal/",
		"OverviewReferences": []ReferenceItem{
			{Title: "业务方法", Path: "./business-methods.md", Description: "完整业务方法清单"},
			{Title: "关键模块", Path: "./modules.md", Description: "完整模块清单"},
		},
		"References":          fullReferenceAvailability(),
		"KeyModules":          []domain.ModuleInfo{{Name: "service", Path: "internal/service", Description: "business layer", Responsibilities: []string{"orchestrate"}, Dependencies: []string{"domain"}, Dependents: []string{"command"}, KeyMethods: []string{"Run()"}}},
		"BusinessMethods":     []domain.BusinessMethod{{Name: "Demo", CodeLocation: domain.CodeLocation{CurrentLocation: "internal/demo.go:10"}, Description: "demo", Function: "func Demo()", Usage: "demo", Type: "domain"}},
		"CommonUtils":         []domain.UtilityFunction{{Name: "DemoUtil", File: "internal/utils/demo.go", Signature: "func DemoUtil()", Description: "demo util", Usage: "demo"}},
		"ConfigPatterns":      []string{"yaml config"},
		"CodeFenceLanguage":   "go",
		"ProjectID":           "demo",
		"ScopePath":           "demo",
		"WorkspaceRole":       "backend",
		"HasBusinessPatterns": true,
		"EngineeringRules": []domain.EngineeringRule{
			{Title: "Validation", Rule: "Run task verify", Source: "AGENTS.md", Evidence: []string{"AGENTS.md"}},
		},
		"AuthorityCoverage": []domain.AuthorityCoverage{},
		"AuthorityPaths":    []string{"AGENTS.md"},
		"RuleReferences":    []map[string]string{},
		"BusinessMethodIndex": map[string]interface{}{
			"Total": 1,
			"Sections": []map[string]interface{}{
				{
					"ID":          "business",
					"Title":       "业务与编排入口",
					"Description": "业务入口",
					"Groups": []map[string]interface{}{
						{
							"ID":      "demo",
							"Title":   "Demo",
							"Summary": "demo entry points",
							"Methods": []map[string]interface{}{
								{
									"DisplayName":               "Demo",
									"Anchor":                    "demo",
									"Module":                    "demo",
									"Name":                      "Demo",
									"DisplayLocation":           "internal/demo.go:10",
									"LocationStatus":            "",
									"HistoricalDisplayLocation": "",
									"Type":                      "domain",
									"Description":               "demo",
									"Function":                  "func Demo()",
									"Prerequisites":             "",
									"Returns":                   "",
									"Usage":                     "demo",
								},
							},
						},
					},
				},
			},
			"Groups": []map[string]interface{}{
				{
					"ID":      "demo",
					"Title":   "Demo",
					"Summary": "demo entry points",
					"Methods": []map[string]interface{}{
						{
							"DisplayName":               "Demo",
							"ReferencePath":             "./business-methods/demo.md",
							"Anchor":                    "demo",
							"Module":                    "demo",
							"Name":                      "Demo",
							"DisplayLocation":           "internal/demo.go:10",
							"LocationStatus":            "",
							"HistoricalDisplayLocation": "",
							"Type":                      "domain",
							"Description":               "demo",
							"Function":                  "func Demo()",
							"Prerequisites":             "",
							"Returns":                   "",
							"Usage":                     "demo",
						},
					},
				},
			},
		},
	}
}

func fullReferenceAvailability() map[string]bool {
	return map[string]bool{
		"Enabled":          true,
		"ProjectSpec":      true,
		"ProjectOverview":  true,
		"BusinessMethods":  true,
		"KeyModules":       true,
		"BusinessPatterns": true,
	}
}

func TestLoader_AnchorFunctionsFollowStrictGFMAndDeduplicateCollisions(t *testing.T) {
	require.Equal(t, "foo_bar", markdownAnchor("Foo_Bar"))
	require.Equal(t, "pkginterface", markdownAnchor("pkg.Interface"))
	require.Equal(t, "clientcall_v2", markdownAnchor("(*Client).Call_V2"))
	require.Equal(t, "resultt", markdownAnchor("Result<T>"))
	require.Equal(t, "中文_标题v1", markdownAnchor("中文_标题.v1"))

	loader := NewLoader("zh-CN")
	titles := []string{
		"Foo_Bar",
		"Foo_Bar",
		"Foo_Bar-1",
		"pkg.Interface",
		"Result<T>",
		"中文_模块.v1",
	}
	patterns := make([]domain.Pattern, 0, len(titles))
	for i, title := range titles {
		patterns = append(patterns, *domain.NewPattern(fmt.Sprintf("p%d", i), title, domain.Category("custom")))
	}

	rendered, err := loader.RenderPattern("custom", map[string]interface{}{
		"Category":          "custom",
		"Summary":           "strict gfm anchor test",
		"PatternObjects":    patterns,
		"PatternCount":      len(patterns),
		"LastUpdated":       "2026-12-25 00:00:00",
		"CodeFenceLanguage": "go",
		"RelatedReferences": []interface{}{},
		"ClaimGroups":       []interface{}{},
	})
	require.NoError(t, err)
	require.Contains(t, rendered, "- [Foo_Bar](#foo_bar)\n")
	require.Contains(t, rendered, "- [Foo_Bar](#foo_bar-1)\n")
	require.Contains(t, rendered, "- [Foo_Bar-1](#foo_bar-1-1)\n")
	require.Contains(t, rendered, "- [pkg.Interface](#pkginterface)\n")
	require.Contains(t, rendered, "- [Result<T>](#resultt)\n")
	require.Contains(t, rendered, "- [中文_模块.v1](#中文_模块v1)\n")

	// 端到端通过 skilloutput.AuditReadiness 校验：生成 TOC 与 AST 解析 100% 一致。
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("---\nname: demo-dev\ndescription: demo\n---\n\n[Custom](./references/custom.md)\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "references", "custom.md"), []byte(rendered), 0o644))
	require.NoError(t, skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
		ExpectedFiles: []string{"SKILL.md", "references/custom.md"},
	}))
}
