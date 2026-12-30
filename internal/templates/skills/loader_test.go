package skills

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/metadata"
	"github.com/silaswei-io/skills-seed/internal/service/skilloutput"
	"github.com/stretchr/testify/require"
)

func TestLoader_RenderLayeredRAGProjectSkill_BothLocalesAndAuditReadiness(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			skillMD, err := loader.Render("project-skill", fullLayeredRAGSkillData())
			require.NoError(t, err)

			// 轻量清爽外层 SKILL.md 核心结构校验：条件触发规则 + 模块直达检索表 + 分层参考书架 + 2 行 codegraph 查询提示
			require.Contains(t, skillMD, `name: "demo-dev"`)
			require.Contains(t, skillMD, "./rules/no-push.md")
			require.Contains(t, skillMD, "./workflows/release.md")
			require.Contains(t, skillMD, "AGENTS.md")
			require.Contains(t, skillMD, "internal/service")
			require.Contains(t, skillMD, "[view](./references/modules/internal-service.md)")
			require.Contains(t, skillMD, "./references/project-spec.md")
			require.Contains(t, skillMD, "./references/project-overview.md")
			require.Contains(t, skillMD, "./references/business-methods.md")
			require.Contains(t, skillMD, "./references/code-navigation.md")
			require.Contains(t, skillMD, "./references/patterns/business.md")
			require.Contains(t, skillMD, "skills-seed codegraph query")
			require.NotContains(t, skillMD, "./references/entries.md")
			require.NotContains(t, skillMD, "./references/constraints.md")
			require.NotContains(t, skillMD, "./references/architecture.md")
			require.NotContains(t, skillMD, "./references/reference.md")

			// 表格单元格中的管道符与换行符已被安全转义，不破坏 Markdown 表格
			require.Contains(t, skillMD, `A \| B`)

			// 端到端通过 AuditReadiness（含全部链接与锚点校验）
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references", "modules"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references", "patterns"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "rules"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "workflows"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skillMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "modules", "internal-service.md"), []byte("# internal/service\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "project-spec.md"), []byte("# Spec\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "project-overview.md"), []byte("# Overview\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "business-methods.md"), []byte("# Business Methods\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "code-navigation.md"), []byte("# Navigation\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "patterns", "business.md"), []byte("# Business\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "rules", "no-push.md"), []byte("# No Push\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "workflows", "release.md"), []byte("# Release\n"), 0o644))

			err = skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{
					"SKILL.md",
					"references/modules/internal-service.md",
					"references/project-spec.md",
					"references/project-overview.md",
					"references/business-methods.md",
					"references/code-navigation.md",
					"references/patterns/business.md",
				},
				RequiredContent: map[string][]string{
					"SKILL.md": {"Deploy Command", "forbidden"},
				},
			})
			require.NoError(t, err)
		})
	}
}

func TestLoader_RenderResourceOnlyProjectSkill(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			data := fullLayeredRAGSkillData()
			data["HasKnowledge"] = false
			data["HasNavigation"] = false
			data["ModuleIndex"] = nil
			data["ShelfCoreReferences"] = nil
			data["ShelfPatternReferences"] = nil

			content, err := loader.Render("project-skill", data)
			require.NoError(t, err)
			require.Contains(t, content, "./rules/no-push.md")
			require.Contains(t, content, "./workflows/release.md")
			require.NotContains(t, content, "skills-seed codegraph")
			require.NotContains(t, content, "./references/modules/")
			require.NotContains(t, content, "./references/entries.md")
		})
	}
}

func TestLoader_RenderUnindexedProjectSkillHidesCodeGraphCommands(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			data := fullLayeredRAGSkillData()
			data["IndexedSymbols"] = 0
			data["IndexedFiles"] = 0
			data["UnindexedFiles"] = 12

			content, err := loader.Render("project-skill", data)
			require.NoError(t, err)
			require.NotContains(t, content, "skills-seed codegraph query")
			require.NotContains(t, content, "skills-seed codegraph callers")
		})
	}
}

func TestLoader_RenderWorkspaceTemplates_BothLocales(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			wsData := workspaceTemplateData()

			skillMD, err := loader.Render("workspace-skill", wsData)
			require.NoError(t, err)
			overviewMD, err := loader.Render("workspace-reference-overview", wsData)
			require.NoError(t, err)
			rulesMD, err := loader.Render("workspace-reference-cross-project-rules", wsData)
			require.NoError(t, err)

			require.Contains(t, skillMD, "backend/.agents/skills/backend-dev/SKILL.md")
			require.Contains(t, skillMD, "./references/workspace-overview.md")
			require.Contains(t, skillMD, "./references/cross-project-rules.md")
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/project-spec.md")
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/project-overview.md")
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/idl-contracts.md")

			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skillMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "workspace-overview.md"), []byte(overviewMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "cross-project-rules.md"), []byte(rulesMD), 0o644))

			require.NoError(t, skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/workspace-overview.md", "references/cross-project-rules.md"},
			}))
		})
	}
}

func TestSkillTemplates_DoNotKeepRetiredFlattenedOrDuplicateTemplates(t *testing.T) {
	for _, retiredPath := range []string{
		"../../../embedfs/templates/skills/common/references/examples",
		"../../../embedfs/templates/skills/common/workflow",
		"../../../embedfs/templates/skills/common/project/references/entries.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/entries.en-US.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/constraints.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/constraints.en-US.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/architecture.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/architecture.en-US.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/reference.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/reference.en-US.md.tmpl",
		"../../../embedfs/templates/skills/codex/project/skill.md.tmpl",
		"../../../embedfs/templates/skills/claude/project/skill.md.tmpl",
	} {
		_, err := os.Stat(retiredPath)
		require.ErrorIs(t, err, os.ErrNotExist, retiredPath)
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
		"ProgramVersion":      "v1.0.1",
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

	for _, retiredID := range []string{
		"project-reference",
		"project-reference-entries",
		"project-reference-constraints",
		"project-reference-architecture",
	} {
		_, retired := TemplateCatalogEntry(retiredID)
		require.False(t, retired, "retired flattened template %s must not exist in catalog", retiredID)
	}

	expectedClassic := map[string]string{
		"project-reference-overview":              "references/project-overview.md",
		"project-reference-project-spec":          "references/project-spec.md",
		"project-reference-business-methods":      "references/business-methods.md",
		"project-reference-modules":               "references/modules.md",
		"project-pattern-default":                 "references/patterns/default.md",
		"project-pattern-utils":                   "references/patterns/utils.md",
		"workspace-skill":                         "SKILL.md",
		"workspace-reference-overview":            "references/workspace-overview.md",
		"workspace-reference-cross-project-rules": "references/cross-project-rules.md",
	}
	for id, wantPath := range expectedClassic {
		entry, ok := TemplateCatalogEntry(id)
		require.True(t, ok, "missing catalog entry %s", id)
		require.Equal(t, wantPath, entry.OutputPath)
		require.ElementsMatch(t, []string{"common"}, entry.Providers)
	}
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
		require.False(t, filepath.Base(path) != "" && regexp.MustCompile(`_`).MatchString(filepath.Base(path)), path)
		return nil
	})
	require.NoError(t, err)
}

func fullLayeredRAGSkillData() map[string]interface{} {
	return map[string]interface{}{
		"ProgramVersion":      "v1.1.0",
		"SkillsTemplatesHash": "test-hash",
		"ProjectName":         "demo",
		"SkillName":           "demo-dev",
		"SkillDescription":    "Use for demo changes and debugging",
		"ProjectPositioning":  "On-demand knowledge retrieval entry for demo (go).",
		"Language":            "go",
		"LastUpdated":         "2026-12-30 12:00:00",
		"PatternCount":        12,
		"HasKnowledge":        true,
		"HasNavigation":       true,
		"IndexedFiles":        42,
		"UnindexedFiles":      2,
		"IndexedSymbols":      180,
		"SkippedBindingFiles": 0,
		"HasBindingsSummary":  false,
		"CommandRules":        []map[string]interface{}{{"Title": "Deploy Command", "CommandPolicy": "forbidden", "Rule": "Never run deploy directly", "AppliesTo": []string{"scripts/**"}, "Source": "AGENTS.md", "Section": "Safety"}},
		"RuleReferences":      []map[string]interface{}{{"Name": "No Push", "Path": "./rules/no-push.md", "Summary": "Do not push automatically", "Paths": []string{"internal/**"}, "RouteTerms": []string{"git"}}},
		"WorkflowReferences":  []map[string]interface{}{{"Name": "Release", "Path": "./workflows/release.md", "Summary": "Release checklist", "Description": "Release checklist", "RouteTerms": []string{"release"}}},
		"AuthorityPaths":      []string{"AGENTS.md"},
		"References": map[string]interface{}{
			"Enabled":         true,
			"ProjectSpec":     true,
			"ProjectOverview": true,
			"BusinessMethods": true,
			"KeyModules":      true,
		},
		"ModuleIndex": []map[string]interface{}{
			{
				"Path":      "internal/service",
				"Signals":   "SyncWithinRoot | A | B",
				"LinkLabel": "view",
				"DocPath":   "./references/modules/internal-service.md",
			},
		},
		"ShelfCoreReferences": []ReferenceItem{
			{Title: "Project Spec", Description: "Authoritative rules", Path: "./references/project-spec.md"},
			{Title: "Project Overview", Description: "Architecture overview", Path: "./references/project-overview.md"},
			{Title: "Capability Entry Index", Description: "Reusable entries", Path: "./references/business-methods.md"},
			{Title: "Local Code Navigation", Description: "CodeGraph query guide", Path: "./references/code-navigation.md"},
		},
		"ShelfPatternReferences": []ReferenceItem{
			{Title: "Business Patterns", Description: "Domain behavior", Path: "./references/patterns/business.md"},
		},
	}
}

func workspaceTemplateData() map[string]interface{} {
	return map[string]interface{}{
		"ProgramVersion":       "v1.1.0",
		"SkillsTemplatesHash":  "ws-hash",
		"SkillName":            "demo-workspace-dev",
		"ProjectName":          "demo",
		"WorkspaceName":        "demo",
		"WorkspaceFacts":       "Multi-repo demo workspace.",
		"ProjectCount":         1,
		"HasWorkspaceFacts":    true,
		"HasProjectNotes":      false,
		"HasCrossProjectRules": true,
		"HasShared":            false,
		"HasContracts":         false,
		"HasInfra":             false,
		"HasDependencies":      false,
		"HasImpactRoutes":      false,
		"HasRouting":           false,
		"HasRules":             false,
		"HasGuidance":          false,
		"HasChangeOrder":       false,
		"HasParallelGuidance":  false,
		"HasLoadMultipleWhen":  false,
		"HasWorkflowRefs":      false,
		"HasRuleRefs":          false,
		"HasSiblingSkills":     false,
		"WorkflowReferences":   nil,
		"RuleReferences":       nil,
		"SiblingSkills":        nil,
		"ProjectsWithNotes":    nil,
		"Shared":               nil,
		"Contracts":            nil,
		"Infra":                nil,
		"Dependencies":         nil,
		"ImpactRoutes":         nil,
		"Routing":              nil,
		"Rules":                nil,
		"Guidance":             nil,
		"ChangeOrder":          nil,
		"ParallelGuidance":     nil,
		"LoadMultipleWhen":     nil,
		"Projects": []map[string]interface{}{
			{
				"ID":        "backend",
				"Path":      "backend",
				"Type":      "backend",
				"Language":  "go",
				"SkillPath": "backend/.agents/skills/backend-dev/SKILL.md",
				"ReferencePaths": []string{
					"backend/.agents/skills/backend-dev/references/project-spec.md",
					"backend/.agents/skills/backend-dev/references/project-overview.md",
					"backend/.agents/skills/backend-dev/references/idl-contracts.md",
				},
				"HasReferences": true,
			},
		},
	}
}

func TestMarkdownCodePrimitivesAndCommonMarkNormalize(t *testing.T) {
	t.Run("markdownInlineCode table cases", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{in: "", want: ""},
			{in: "func Foo() error", want: "`func Foo() error`"},
			{in: "tag `json:\"id\"` [a](b)", want: "``tag `json:\"id\"` [a](b)``"},
			{in: "`leading-and-trailing`", want: "`` `leading-and-trailing` ``"},
			{in: "has ``double`` ticks", want: "```has ``double`` ticks```"},
			{in: "line1\nline2", want: "`line1 line2`"},
		}
		for _, tc := range cases {
			require.Equal(t, tc.want, markdownInlineCode(tc.in), "input=%q", tc.in)
		}
	})

	t.Run("markdownCodeBlock uses dynamic fence longer than inner runs", func(t *testing.T) {
		plain := markdownCodeBlock("text", "A -> B\nB -> C")
		require.Equal(t, "```text\nA -> B\nB -> C\n```", plain)

		fenced := markdownCodeBlock("text", "```mermaid\ngraph TD\nA-->B\n```")
		require.Equal(t, "````text\n```mermaid\ngraph TD\nA-->B\n```\n````", fenced)

		quad := markdownCodeBlock("text", "````\ninner\n````")
		require.Equal(t, "`````text\n````\ninner\n````\n`````", quad)
	})

	t.Run("markdownLinkText escapes brackets and newlines", func(t *testing.T) {
		require.Equal(t, `See \[Docs\](https://example.com) Rule`, markdownLinkText("See [Docs](https://example.com)\nRule"))
		require.Equal(t, "internal/workspace", markdownLinkText("internal/workspace"))
	})

	t.Run("workspace table paths with backticks pipes and link fragments pass AuditReadiness", func(t *testing.T) {
		for _, locale := range []string{"zh-CN", "en-US"} {
			loader := NewLoader(locale)
			wsData := workspaceTemplateData()
			wsData["Projects"] = []map[string]interface{}{
				{
					"ID":        "a`b|c",
					"Path":      "apps/a`[evil](missing-ws.md)`b|c",
					"Type":      "backend",
					"Language":  "go",
					"SkillPath": "apps/a`[evil](missing-ws.md)`b|c/.agents/skills/dev/SKILL.md",
					"ReferencePaths": []string{
						"apps/a`[evil](missing-ws.md)`b|c/.agents/skills/dev/references/project-spec.md",
					},
					"HasReferences": true,
				},
			}
			skillMD, err := loader.Render("workspace-skill", wsData)
			require.NoError(t, err)
			overviewMD, err := loader.Render("workspace-reference-overview", wsData)
			require.NoError(t, err)
			rulesMD, err := loader.Render("workspace-reference-cross-project-rules", wsData)
			require.NoError(t, err)

			require.Contains(t, skillMD, `\|`)
			require.Contains(t, overviewMD, `\|`)

			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skillMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "workspace-overview.md"), []byte(overviewMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "cross-project-rules.md"), []byte(rulesMD), 0o644))
			require.NoError(t, skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/workspace-overview.md", "references/cross-project-rules.md"},
			}))
		}
	})

	t.Run("normalizeMarkdown follows CommonMark fence rules", func(t *testing.T) {
		// 4 反引号块内的 3 反引号不得提前闭合外层块，且 4 空格缩进的 ``` 不得开启围栏。
		raw := "````text\n```mermaid\n\n\nA -> B\n```\n````\n\n\n    ```not-fence\n\n\nafter\n"
		got := normalizeMarkdown(raw)
		require.Contains(t, got, "```mermaid\n\n\nA -> B\n```", "blank lines inside 4-backtick fence must be preserved")
		require.Contains(t, got, "    ```not-fence\n\nafter\n", "4-space indented backticks must not open a fence")
	})
}
