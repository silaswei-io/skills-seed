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

func TestLoader_RenderFlattenedProjectSkill_BothLocalesAndAuditReadiness(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			skillMD, err := loader.Render("project-skill", fullFlattenedSkillData())
			require.NoError(t, err)
			entriesMD, err := loader.Render("project-reference-entries", fullEntriesData())
			require.NoError(t, err)
			constraintsMD, err := loader.Render("project-reference-constraints", fullConstraintsData())
			require.NoError(t, err)
			archMD, err := loader.Render("project-reference-architecture", fullArchitectureData())
			require.NoError(t, err)

			// 1 跳见干货核心内容检查
			require.Contains(t, skillMD, `name: "demo-dev"`)
			require.Contains(t, skillMD, "internal/service")
			require.Contains(t, skillMD, "SyncWithinRoot")
			require.Contains(t, skillMD, "internal/service/skilloutput/output.go:26")
			require.Contains(t, skillMD, "skills-seed codegraph query")
			require.Contains(t, skillMD, "./rules/no-push.md")
			require.Contains(t, skillMD, "./workflows/release.md")
			require.Contains(t, skillMD, "./references/entries.md")
			require.Contains(t, skillMD, "./references/constraints.md")
			require.Contains(t, skillMD, "./references/architecture.md")
			require.NotContains(t, skillMD, "./references/reference.md")
			require.NotContains(t, skillMD, "./references/code-navigation.md")
			require.NotContains(t, skillMD, "./references/patterns/")
			require.NotContains(t, skillMD, "./references/modules/")
			require.NotContains(t, skillMD, "./references/business-methods.md")

			// 表格单元格中的管道符与换行符已被安全转义，不破坏 Markdown 表格
			require.Contains(t, skillMD, `A \| B`)

			// 三个单一主题参考页各司其职
			require.Contains(t, entriesMD, "OverflowEntry")
			require.Contains(t, entriesMD, "func SyncWithinRoot")
			require.Contains(t, constraintsMD, "RemainingPattern")
			require.Contains(t, constraintsMD, "Never skip validation")
			require.Contains(t, archMD, "Never skip validation")
			require.Contains(t, archMD, "docs/testing.md")

			// 端到端通过 AuditReadiness（含全部链接与锚点校验）
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "rules"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "workflows"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skillMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "entries.md"), []byte(entriesMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "constraints.md"), []byte(constraintsMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "architecture.md"), []byte(archMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "idl-contracts.md"), []byte("# IDL\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "rules", "no-push.md"), []byte("# No Push\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "workflows", "release.md"), []byte("# Release\n"), 0o644))

			err = skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/entries.md", "references/constraints.md", "references/architecture.md", "references/idl-contracts.md"},
				RequiredContent: map[string][]string{
					"SKILL.md":                   {"Deploy Command", "forbidden"},
					"references/architecture.md": {"Never skip validation", "AGENTS.md"},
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
			data := fullFlattenedSkillData()
			data["HasKnowledge"] = false
			data["HasNavigation"] = false
			data["DirectoryOverview"] = nil
			data["ReusableEntries"] = nil
			data["Constraints"] = nil
			data["References"] = nil
			data["HasEntriesDoc"] = false
			data["HasConstraintsDoc"] = false
			data["InlineEntriesBody"] = ""
			data["InlineArchitectureBody"] = ""
			data["InlineIDLContracts"] = ""
			data["InlineBindingsSummary"] = ""

			content, err := loader.Render("project-skill", data)
			require.NoError(t, err)
			require.Contains(t, content, "./rules/no-push.md")
			require.Contains(t, content, "./workflows/release.md")
			require.NotContains(t, content, "skills-seed codegraph")
			require.NotContains(t, content, "./references/entries.md")
			require.NotContains(t, content, "./references/constraints.md")
			require.NotContains(t, content, "./references/architecture.md")
		})
	}
}

func TestLoader_RenderUnindexedProjectSkillHidesCodeGraphCommands(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			loader := NewLoader(locale)
			data := fullFlattenedSkillData()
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
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/entries.md")
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/constraints.md")
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/architecture.md")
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

func TestSkillTemplates_DoNotKeepDuplicateOrRetiredReferenceTemplates(t *testing.T) {
	for _, retiredPath := range []string{
		"../../../embedfs/templates/skills/common/references/examples",
		"../../../embedfs/templates/skills/common/workflow",
		"../../../embedfs/templates/skills/common/project/references/patterns",
		"../../../embedfs/templates/skills/common/project/references/code-navigation.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/code-navigation.en-US.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/code-navigation-unindexed.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/code-navigation-bindings.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/project-overview.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/project-spec.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/modules.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/business-methods.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/business-method-detail.md.tmpl",
		"../../../embedfs/templates/skills/common/project/references/project-docs.md.tmpl",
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

	_, retired := TemplateCatalogEntry("project-reference")
	require.False(t, retired)

	projectEntries, ok := TemplateCatalogEntry("project-reference-entries")
	require.True(t, ok)
	require.Equal(t, "project/references/entries", projectEntries.RelativeName)
	require.Equal(t, "references/entries.md", projectEntries.OutputPath)
	require.ElementsMatch(t, []string{"common"}, projectEntries.Providers)

	projectConstraints, ok := TemplateCatalogEntry("project-reference-constraints")
	require.True(t, ok)
	require.Equal(t, "project/references/constraints", projectConstraints.RelativeName)
	require.Equal(t, "references/constraints.md", projectConstraints.OutputPath)
	require.ElementsMatch(t, []string{"common"}, projectConstraints.Providers)

	projectArch, ok := TemplateCatalogEntry("project-reference-architecture")
	require.True(t, ok)
	require.Equal(t, "project/references/architecture", projectArch.RelativeName)
	require.Equal(t, "references/architecture.md", projectArch.OutputPath)
	require.ElementsMatch(t, []string{"common"}, projectArch.Providers)

	workspaceSkill, ok := TemplateCatalogEntry("workspace-skill")
	require.True(t, ok)
	require.Equal(t, "workspace/skill", workspaceSkill.RelativeName)
	require.Equal(t, "SKILL.md", workspaceSkill.OutputPath)
	require.ElementsMatch(t, []string{"common"}, workspaceSkill.Providers)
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

func fullFlattenedSkillData() map[string]interface{} {
	return map[string]interface{}{
		"ProgramVersion":           "v1.0.1",
		"SkillsTemplatesHash":      "test-hash",
		"ProjectName":              "demo",
		"SkillName":                "demo-dev",
		"SkillDescription":         "Use for demo changes and debugging",
		"Language":                 "go",
		"LastUpdated":              "2026-12-30 12:00:00",
		"PatternCount":             12,
		"HasKnowledge":             true,
		"ProjectPositioning":       "demo is a go repository spanning internal/service.",
		"CommandRules":             []map[string]interface{}{{"Title": "Deploy Command", "CommandPolicy": "forbidden", "Rule": "Never run deploy directly", "AppliesTo": []string{"scripts/**"}, "Source": "AGENTS.md", "Section": "Safety"}},
		"RuleReferences":           []map[string]interface{}{{"Name": "No Push", "Path": "./rules/no-push.md", "Summary": "Do not push automatically", "Paths": []string{"internal/**"}, "RouteTerms": []string{"git"}}},
		"WorkflowReferences":       []map[string]interface{}{{"Name": "Release", "Path": "./workflows/release.md", "Summary": "Release checklist", "Description": "Release checklist", "RouteTerms": []string{"release"}}},
		"AuthorityPaths":           []string{"AGENTS.md"},
		"DirectoryOverview":        []map[string]interface{}{{"Path": "internal/service", "FileCount": 14, "Summary": "SyncWithinRoot | A | B"}},
		"HasDirectoryFileCounts":   true,
		"ReusableEntries":          []map[string]interface{}{{"Name": "SyncWithinRoot", "Location": "internal/service/skilloutput/output.go:26", "Guidance": "Reuse SyncWithinRoot for A | B\noutputs"}},
		"RemainingReusableCount":   3,
		"HasEntriesDoc":            true,
		"InlineEntriesBody":        "",
		"Constraints":              []map[string]interface{}{{"Title": "Path Sandbox", "Badge": "High-Risk", "Summary": "Output paths must stay within project root.", "Description": "", "Scope": "", "Anchors": []map[string]interface{}{{"Location": "internal/projectpath/projectpath.go:210", "Symbol": "ResolveOutput"}}, "Rule": "", "BadExample": "", "HardConstraint": false}},
		"RemainingConstraintCount": 4,
		"HasConstraintsDoc":        true,
		"InlineArchitectureBody":   "",
		"InlineIDLContracts":       "",
		"InlineBindingsSummary":    "",
		"HasNavigation":            true,
		"IndexedFiles":             42,
		"UnindexedFiles":           2,
		"IndexedSymbols":           180,
		"SkippedBindingFiles":      0,
		"HasBindingsSummary":       false,
		"References": []ReferenceItem{
			{Title: "Reusable Entries & Contracts", Description: "Remaining entries and full contracts", Path: "./references/entries.md"},
			{Title: "Business Constraints & Pattern Details", Description: "All constraints and categorized patterns", Path: "./references/constraints.md"},
			{Title: "Architecture, Authoritative Rules & Engineering Docs", Description: "Authoritative rules, architecture, and docs", Path: "./references/architecture.md"},
			{Title: "IDL Contracts", Description: "Protobuf services and types", Path: "./references/idl-contracts.md"},
		},
	}
}

type testRepoDocs struct {
	TestingDocs            []map[string]interface{}
	EngineeringDocs        []map[string]interface{}
	StaleNotes             []map[string]interface{}
	OmittedTestingDocs     int
	OmittedEngineeringDocs int
	OmittedTestingNote     string
	OmittedEngineeringNote string
}

func (r testRepoDocs) Empty() bool {
	return len(r.TestingDocs) == 0 && len(r.EngineeringDocs) == 0 && len(r.StaleNotes) == 0
}

func fullEntriesData() map[string]interface{} {
	return map[string]interface{}{
		"ProjectName": "demo",
		"Language":    "go",
		"LastUpdated": "2026-12-30 12:00:00",
		"Inlined":     false,
		"OverflowReusableEntries": []map[string]interface{}{
			{"Name": "OverflowEntry", "Location": "internal/extra/helper.go:18", "Guidance": "Use for extra processing"},
		},
		"AllEntryContracts": []map[string]interface{}{
			{"Name": "SyncWithinRoot", "Location": "internal/service/skilloutput/output.go:26", "Module": "internal/service/skilloutput", "Function": "func SyncWithinRoot(root, out, manifest string, build func(string) error) error", "Description": "Safely syncs staged skill output within project root", "HasExtraUsage": false, "Usage": "Reuse SyncWithinRoot", "Prerequisites": "root is valid", "Returns": "error on escape"},
		},
	}
}

func fullConstraintsData() map[string]interface{} {
	return map[string]interface{}{
		"ProjectName": "demo",
		"Language":    "go",
		"LastUpdated": "2026-12-30 12:00:00",
		"PatternGroups": []map[string]interface{}{
			{
				"Title": "Business",
				"Items": []map[string]interface{}{
					{"Title": "RemainingPattern", "Badge": "", "Statement": "Keep state updates transactional.", "Description": "Ensures atomicity across writes.", "Rule": "Never skip validation", "BadExample": "db.WriteRaw()", "Scope": "internal/service", "Locations": []map[string]interface{}{{"Location": "internal/service/tx.go:12", "Symbol": "UpdateState"}}, "HardConstraint": true},
				},
			},
		},
	}
}

func fullArchitectureData() map[string]interface{} {
	return map[string]interface{}{
		"ProjectName":       "demo",
		"Language":          "go",
		"LastUpdated":       "2026-12-30 12:00:00",
		"Inlined":           false,
		"EngineeringRules":  []map[string]interface{}{{"Title": "Validation", "Rule": "Never skip validation", "Source": "AGENTS.md", "Evidence": []string{"internal/validate.go"}}},
		"AuthorityCoverage": []map[string]interface{}{{"Source": "AGENTS.md", "Sections": []string{"Rules"}}},
		"AuthorityPaths":    []string{"AGENTS.md"},
		"RuleReferences":    []map[string]interface{}{{"Name": "No Push", "Path": "../rules/no-push.md", "Paths": []string{"internal/**"}}},
		"ProfileOverview":   nil,
		"RepoDocs": testRepoDocs{
			TestingDocs: []map[string]interface{}{{"Path": "docs/testing.md", "Title": "Testing Guide"}},
		},
	}
}

func workspaceTemplateData() map[string]interface{} {
	return map[string]interface{}{
		"ProgramVersion":          "v1.0.1",
		"SkillsTemplatesHash":     "ws-hash",
		"SkillName":               "demo-workspace-dev",
		"ProjectName":             "demo",
		"WorkspaceName":           "demo",
		"WorkspaceFacts":          "Multi-repo demo workspace.",
		"ProjectCount":            1,
		"HasWorkspaceFacts":       true,
		"HasProjectNotes":         false,
		"HasCrossProjectRules":    true,
		"InlineCrossProjectRules": "",
		"HasShared":               false,
		"HasContracts":            false,
		"HasInfra":                false,
		"HasDependencies":         false,
		"HasImpactRoutes":         false,
		"HasRouting":              false,
		"HasRules":                false,
		"HasGuidance":             false,
		"HasChangeOrder":          false,
		"HasParallelGuidance":     false,
		"HasLoadMultipleWhen":     false,
		"HasWorkflowRefs":         false,
		"HasRuleRefs":             false,
		"HasSiblingSkills":        false,
		"WorkflowReferences":      nil,
		"RuleReferences":          nil,
		"SiblingSkills":           nil,
		"ProjectsWithNotes":       nil,
		"Shared":                  nil,
		"Contracts":               nil,
		"Infra":                   nil,
		"Dependencies":            nil,
		"ImpactRoutes":            nil,
		"Routing":                 nil,
		"Rules":                   nil,
		"Guidance":                nil,
		"ChangeOrder":             nil,
		"ParallelGuidance":        nil,
		"LoadMultipleWhen":        nil,
		"Projects": []map[string]interface{}{
			{
				"ID":        "backend",
				"Path":      "backend",
				"Type":      "backend",
				"Language":  "go",
				"SkillPath": "backend/.agents/skills/backend-dev/SKILL.md",
				"ReferencePaths": []string{
					"backend/.agents/skills/backend-dev/references/entries.md",
					"backend/.agents/skills/backend-dev/references/constraints.md",
					"backend/.agents/skills/backend-dev/references/architecture.md",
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

	t.Run("normalizeMarkdown follows CommonMark fence rules", func(t *testing.T) {
		// 4 反引号块内的 3 反引号不得提前闭合外层块，且 4 空格缩进的 ``` 不得开启围栏。
		raw := "````text\n```mermaid\n\n\nA -> B\n```\n````\n\n\n    ```not-fence\n\n\nafter\n"
		got := normalizeMarkdown(raw)
		require.Contains(t, got, "```mermaid\n\n\nA -> B\n```", "blank lines inside 4-backtick fence must be preserved")
		require.Contains(t, got, "    ```not-fence\n\nafter\n", "4-space indented backticks must not open a fence")
	})
}
