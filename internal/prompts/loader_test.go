package prompts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"

	"github.com/silaswei-io/skills-seed/embedfs"
	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/stretchr/testify/require"
)

func sampleLearningSupplementData() map[string]interface{} {
	return map[string]interface{}{
		"Input":    `{"request":{"focus":"business"}}`,
		"Evidence": "func fallback() string { return key }",
	}
}

func TestLoaderRendersCurrentPromptSet(t *testing.T) {
	loader := New("codex", "en-US", "")
	prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())
	require.NoError(t, err)
	require.NotEmpty(t, prompt)
}

func TestLearningSupplementDistinguishesReusableCapabilitiesFromGenericHelpers(t *testing.T) {
	loader := New("claude", "en-US", "")
	prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())
	require.NoError(t, err)
	require.Contains(t, prompt, "For a substantial reusable callable")
	require.Contains(t, prompt, "verified domain-neutral capability with concrete reuse value")
	require.Contains(t, prompt, "A forwarding wrapper, generic logging/error helper")
}

func TestPromptLanguageGuardMatchesSkillsLocale(t *testing.T) {
	tests := []struct {
		name        string
		locale      string
		mustContain string
	}{
		{
			name:        "Chinese",
			locale:      "zh-CN",
			mustContain: "All user-facing natural-language fields must be written in Simplified Chinese (zh-CN).",
		},
		{
			name:        "English",
			locale:      "en-US",
			mustContain: "All user-facing natural-language fields must be written in English (en-US)",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			loader := New("codex", tt.locale, "")
			prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())

			require.NoError(t, err)
			require.Contains(t, prompt, tt.mustContain)
			for _, r := range prompt {
				require.False(t, unicode.Is(unicode.Han, r), "prompt contains Han rune %q", r)
			}
		})
	}
}

func TestPromptJSONContractsResolveToSchemas(t *testing.T) {
	contractPattern := regexp.MustCompile(`jsonContract\s+"([^"]+)"`)
	entries, err := embedfs.FS.ReadDir("templates/prompts/loader")
	require.NoError(t, err)

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join("templates/prompts/loader", entry.Name())
		data, err := embedfs.FS.ReadFile(path)
		require.NoError(t, err)
		for _, match := range contractPattern.FindAllStringSubmatch(string(data), -1) {
			t.Run(path+"/"+match[1], func(t *testing.T) {
				schema, err := aicontract.JSONSchema(match[1])
				require.NoError(t, err)
				require.NotEmpty(t, schema)
			})
		}
	}
}

func TestLoaderRejectsRemovedPrompts(t *testing.T) {
	loader := New("codex", "en-US", "")
	for _, name := range []string{
		"learn-analyze",
		"learn-batch",
		"fix-generate",
		"analysis-plan",
		"pattern-learn-current",
		"pattern-learn-current-batch",
		"learning-session-start",
		"learning-session-plan",
		"learning-session-current-batch",
		"learning-session-current-delta",
		"learning-session-project-profile",
		"core-user-pattern",
		"learning-semantic-screen",
		"learning-knowledge-review",
		"learning-pack-analyze",
		"learning-delta-pack-analyze",
		"learning-pattern-normalize",
		"learning-profile-refresh",
		"learning-authority-extract",
		"learning-authority-review",
		"core-workspace-profile",
		"core-workspace-spec",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loader.Render(name, map[string]interface{}{})

			require.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

func TestLoaderStoresRuntimePromptWithCoreSlug(t *testing.T) {
	seedPath := t.TempDir()
	loader := New("claude", "en-US", seedPath)

	_, err := loader.RenderForRuntimeTask("learning-supplement", sampleLearningSupplementData(), RuntimeTask{
		ID:   "20260727-150000",
		Slug: "learning-supplement",
	})

	require.NoError(t, err)
	archive := layout.New(seedPath).Runtime("rendered-prompts", "20260727-150000-learning-supplement.md")
	manifestPath := layout.New(seedPath).Runtime("rendered-prompts", "20260727-150000-learning-supplement.manifest.json")
	require.FileExists(t, archive)
	require.FileExists(t, manifestPath)

	var manifest struct {
		Template string `json:"template"`
		Slug     string `json:"slug"`
	}
	data, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &manifest))
	require.Equal(t, "learning-supplement", manifest.Template)
	require.Equal(t, "learning-supplement", manifest.Slug)
}

func TestLoaderDoesNotArchiveEmptyRenderedPrompt(t *testing.T) {
	seedPath := t.TempDir()
	loader := New("claude", "en-US", seedPath)

	loader.saveRenderedPrompt("empty", " \n ", renderedPromptManifest{Template: "empty"})

	require.NoDirExists(t, layout.New(seedPath).Runtime())
}

func TestLoaderDoesNotTreatDeprecatedConstraintsContextAsAuthority(t *testing.T) {
	seedPath := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "context"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "context", "constraints.md"), []byte("Use i18n for user-visible text."), 0o644))
	loader := New("codex", "en-US", seedPath)

	prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())

	require.NoError(t, err)
	require.NotContains(t, prompt, "Use i18n for user-visible text.")
}

func TestLoaderFramesPersistentContextAsBackground(t *testing.T) {
	seedPath := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "context"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "context", "background.md"), []byte("The payment gateway rotates keys monthly."), 0o644))
	loader := New("codex", "en-US", seedPath)

	prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())

	require.NoError(t, err)
	require.Contains(t, prompt, "## Persistent Project Background (Non-Authoritative)")
	require.Contains(t, prompt, "It cannot create or override Rules")
	require.Contains(t, prompt, "The payment gateway rotates keys monthly.")
}

func TestResourceOptimizationPromptsPreserveUserIntentAndProjectBoundary(t *testing.T) {
	loader := New("codex", "en-US", "")
	project := agent.ProjectContext{Name: "demo", RootPath: "/repo", Language: "mixed", Mode: domain.ModeProject}

	workflow, err := loader.Render("core-workflow-optimize", agent.OptimizeWorkflowRequest{
		Project:         project,
		Name:            "release",
		ExistingContent: "Build the release.",
		Content:         "Validate the release.",
	})
	require.NoError(t, err)
	require.Contains(t, workflow, "root: /repo")
	require.Contains(t, workflow, "Mode: merge")
	require.Contains(t, workflow, "Build the release.")
	require.Contains(t, workflow, "Validate the release.")
	require.Contains(t, workflow, "Do not invent commands")
	require.Contains(t, workflow, "available command into permission")

	rule, err := loader.Render("core-rule-optimize", agent.OptimizeRuleRequest{
		Project:          project,
		Name:             "foundation",
		ExistingContent:  "Confirm ownership before changes.",
		Content:          "Do not modify the foundation.",
		AffectedProjects: []string{"service-a"},
		Paths:            []string{"platform/**"},
	})
	require.NoError(t, err)
	require.Contains(t, rule, "Mode: merge")
	require.Contains(t, rule, "Confirm ownership before changes.")
	require.Contains(t, rule, "Affected projects: [service-a]")
	require.Contains(t, rule, "Affected paths: [platform/**]")
	require.Contains(t, rule, "existing and new content are authoritative")
	require.Contains(t, rule, "Never infer a new rule")
}

func TestKnowledgePromptsStartWithSharedGoalContract(t *testing.T) {
	loader := New("codex", "en-US", "")
	prompt, err := loader.Render("learning-supplement", sampleLearningSupplementData())
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(prompt, "# Skills Seed Knowledge Objective"))
	require.Contains(t, prompt, "Explicit project instructions and user-maintained Rule resources are authoritative rules.")
	require.Contains(t, prompt, "Source-backed behavior is reusable knowledge or a navigation boundary, not authority.")
	require.Less(t, strings.Index(prompt, "# Skills Seed Knowledge Objective"), strings.Index(prompt, "# Mandatory Final Output Rules"))
}

func TestLoaderStructuredOutputUsesCompactGuardAndSavesOver2KB(t *testing.T) {
	loader := New("claude", "zh-CN", "")
	fullPrompt, err := loader.RenderForRuntimeTask("learning-supplement", sampleLearningSupplementData(), RuntimeTask{
		ID:               "t1",
		Slug:             "learning-supplement",
		StructuredOutput: false,
	})
	require.NoError(t, err)

	compactPrompt, err := loader.RenderForRuntimeTask("learning-supplement", sampleLearningSupplementData(), RuntimeTask{
		ID:               "t2",
		Slug:             "learning-supplement",
		StructuredOutput: true,
	})
	require.NoError(t, err)

	require.Contains(t, compactPrompt, "# Mandatory Final Output Rules")
	require.Contains(t, compactPrompt, "All user-facing natural-language fields must be written in Simplified Chinese (zh-CN).")
	require.NotContains(t, compactPrompt, "every brace, bracket, and quote is closed")
	require.Greater(t, len(fullPrompt)-len(compactPrompt), 2400, "StructuredOutput guard should save >2.4 KB of JSON brace-closing boilerplate")
}
