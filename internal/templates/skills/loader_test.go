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
			refMD, err := loader.Render("project-reference", fullReferenceData())
			require.NoError(t, err)

			// 1 跳见干货核心内容检查
			require.Contains(t, skillMD, `name: "demo-dev"`)
			require.Contains(t, skillMD, "internal/service")
			require.Contains(t, skillMD, "SyncWithinRoot")
			require.Contains(t, skillMD, "internal/service/skilloutput/output.go:26")
			require.Contains(t, skillMD, "skills-seed codegraph query")
			require.Contains(t, skillMD, "./rules/no-push.md")
			require.Contains(t, skillMD, "./workflows/release.md")
			require.Contains(t, skillMD, "./references/reference.md")
			require.NotContains(t, skillMD, "./references/code-navigation.md")
			require.NotContains(t, skillMD, "./references/patterns/")
			require.NotContains(t, skillMD, "./references/modules/")
			require.NotContains(t, skillMD, "./references/business-methods.md")

			// 表格单元格中的管道符与换行符已被安全转义，不破坏 Markdown 表格
			require.Contains(t, skillMD, `A \| B`)

			// 精简按需参考页包含剩余入口、契约、剩余约束、权威规则与工程文档
			require.Contains(t, refMD, "OverflowEntry")
			require.Contains(t, refMD, "func SyncWithinRoot")
			require.Contains(t, refMD, "RemainingPattern")
			require.Contains(t, refMD, "Never skip validation")
			require.Contains(t, refMD, "docs/testing.md")

			// 端到端通过 AuditReadiness（含所有 #anchor 校验）
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "references"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "rules"), 0o755))
			require.NoError(t, os.MkdirAll(filepath.Join(root, "workflows"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, "SKILL.md"), []byte(skillMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "reference.md"), []byte(refMD), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "references", "idl-contracts.md"), []byte("# IDL\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "rules", "no-push.md"), []byte("# No Push\n"), 0o644))
			require.NoError(t, os.WriteFile(filepath.Join(root, "workflows", "release.md"), []byte("# Release\n"), 0o644))

			err = skilloutput.AuditReadiness(root, skilloutput.ReadinessRequirements{
				ExpectedFiles: []string{"SKILL.md", "references/reference.md", "references/idl-contracts.md"},
				RequiredContent: map[string][]string{
					"SKILL.md":                {"Deploy Command", "forbidden"},
					"references/reference.md": {"Never skip validation", "AGENTS.md"},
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
			data["HasReferenceReusableSection"] = false
			data["HasReferenceConstraintsSection"] = false

			content, err := loader.Render("project-skill", data)
			require.NoError(t, err)
			require.Contains(t, content, "./rules/no-push.md")
			require.Contains(t, content, "./workflows/release.md")
			require.NotContains(t, content, "skills-seed codegraph")
			require.NotContains(t, content, "./references/reference.md")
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
			require.Contains(t, overviewMD, "backend/.agents/skills/backend-dev/references/reference.md")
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

	projectRef, ok := TemplateCatalogEntry("project-reference")
	require.True(t, ok)
	require.Equal(t, "project/references/reference", projectRef.RelativeName)
	require.Equal(t, "references/reference.md", projectRef.OutputPath)
	require.ElementsMatch(t, []string{"common"}, projectRef.Providers)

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
		"ProgramVersion":                 "v1.0.1",
		"SkillsTemplatesHash":            "test-hash",
		"ProjectName":                    "demo",
		"SkillName":                      "demo-dev",
		"SkillDescription":               "Use for demo changes and debugging",
		"Language":                       "go",
		"LastUpdated":                    "2026-12-30 12:00:00",
		"PatternCount":                   12,
		"HasKnowledge":                   true,
		"ProjectPositioning":             "demo is a go repository spanning internal/service.",
		"CommandRules":                   []map[string]interface{}{{"Title": "Deploy Command", "CommandPolicy": "forbidden", "Rule": "Never run deploy directly", "AppliesTo": []string{"scripts/**"}, "Source": "AGENTS.md", "Section": "Safety"}},
		"RuleReferences":                 []map[string]interface{}{{"Name": "No Push", "Path": "./rules/no-push.md", "Summary": "Do not push automatically", "Paths": []string{"internal/**"}, "RouteTerms": []string{"git"}}},
		"WorkflowReferences":             []map[string]interface{}{{"Name": "Release", "Path": "./workflows/release.md", "Summary": "Release checklist", "Description": "Release checklist", "RouteTerms": []string{"release"}}},
		"AuthorityPaths":                 []string{"AGENTS.md"},
		"DirectoryOverview":              []map[string]interface{}{{"Path": "internal/service", "FileCount": 14, "Summary": "SyncWithinRoot | A | B"}},
		"HasDirectoryFileCounts":         true,
		"ReusableEntries":                []map[string]interface{}{{"Name": "SyncWithinRoot", "Location": "internal/service/skilloutput/output.go:26", "Guidance": "Reuse SyncWithinRoot for A | B\noutputs"}},
		"RemainingReusableCount":         3,
		"HasReferenceReusableSection":    true,
		"Constraints":                    []map[string]interface{}{{"Title": "Path Sandbox", "Badge": "High-Risk", "Summary": "Output paths must stay within project root.", "Anchors": []string{"internal/projectpath/projectpath.go:210"}}},
		"RemainingConstraintCount":       4,
		"HasReferenceConstraintsSection": true,
		"HasNavigation":                  true,
		"IndexedFiles":                   42,
		"UnindexedFiles":                 2,
		"IndexedSymbols":                 180,
		"SkippedBindingFiles":            0,
		"HasBindingsSummary":             false,
		"References": []ReferenceItem{
			{Title: "On-Demand Reference", Description: "Remaining entries and constraints", Path: "./references/reference.md"},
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

func fullReferenceData() map[string]interface{} {
	return map[string]interface{}{
		"ProjectName":       "demo",
		"Language":          "go",
		"LastUpdated":       "2026-12-30 12:00:00",
		"CodeFenceLanguage": "go",
		"OverflowReusableEntries": []map[string]interface{}{
			{"Name": "OverflowEntry", "Location": "internal/extra/helper.go:18", "Guidance": "Use for extra processing"},
		},
		"AllEntryContracts": []map[string]interface{}{
			{"Name": "SyncWithinRoot", "Location": "internal/service/skilloutput/output.go:26", "Module": "internal/service/skilloutput", "Function": "func SyncWithinRoot(root, out, manifest string, build func(string) error) error", "Prerequisites": "root is valid", "Returns": "error on escape"},
		},
		"PatternGroups": []map[string]interface{}{
			{
				"Title": "Business",
				"Items": []map[string]interface{}{
					{"Title": "RemainingPattern", "Badge": "", "Statement": "Keep state updates transactional.", "Rule": "", "GoodExample": "", "BadExample": "", "Scope": "internal/service", "Locations": []string{"internal/service/tx.go:12"}, "HardConstraint": false},
				},
			},
		},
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
		"ProgramVersion":       "v1.0.1",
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
				"ID":               "backend",
				"Path":             "backend",
				"Type":             "backend",
				"Language":         "go",
				"SkillPath":        "backend/.agents/skills/backend-dev/SKILL.md",
				"ReferencePath":    "backend/.agents/skills/backend-dev/references/reference.md",
				"IDLContractsPath": "backend/.agents/skills/backend-dev/references/idl-contracts.md",
				"HasReference":     true,
				"HasIDLContracts":  true,
			},
		},
	}
}
