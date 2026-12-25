package learning

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge/maintained"
	"github.com/silaswei-io/skills-seed/internal/prompts"
	"github.com/stretchr/testify/require"
)

type supplementRuntime struct {
	fakeLearningRuntime
	seedPath string
}

func (r supplementRuntime) PromptRenderer() prompts.Renderer {
	return prompts.New("codex", "en-US", r.seedPath)
}

func TestSupplementUsesSelfContainedPromptAndIndependentSession(t *testing.T) {
	seedPath := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(seedPath, "context"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seedPath, "context", "background.md"), []byte("A reservation holds capacity until cancellation."), 0o644))
	calls := 0
	rt := supplementRuntime{seedPath: seedPath, fakeLearningRuntime: fakeLearningRuntime{name: "fake", invoke: func(ctx context.Context, in agent.StructuredInvoke) (agent.StructuredResult, error) {
		calls++
		require.True(t, in.Runtime.PromptOnly)
		require.False(t, in.Conversation.Valid())
		require.Contains(t, in.Prompt, "func ExistingCapability()")
		require.Contains(t, in.Prompt, "existing-id")
		require.Contains(t, in.Prompt, "A reservation holds capacity until cancellation.")
		require.Contains(t, in.Prompt, "Check cancellation ownership.")
		require.LessOrEqual(t, len(in.Prompt), agent.SupplementInputLimit)
		return agent.StructuredResult{Output: `{"focuses":[{"focus_id":"existing-id","focus_name":"Existing","patterns":[],"profile_refresh_recommended":{"needed":false}}]}`}, nil
	}}}
	ctx := agent.WithLearningSupplement(context.Background(), &agent.LearningSupplement{Evidence: `{"questions":[],"sources":{"existing.go":"func ExistingCapability() {}"},"calls":[]}`})
	_, err := AnalyzeCurrentCodebaseBatch(ctx, rt, &agent.AnalyzeCurrentCodebaseBatchRequest{
		Focuses:     []agent.AnalyzeCurrentEvidenceFocus{{EvidenceFocus: domain.EvidenceFocus{ID: "existing-id", Name: "Existing"}}},
		UserContext: "Check cancellation ownership.",
	})
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	oversizedEvidence, err := json.Marshal(map[string]interface{}{"sources": map[string]string{"large.go": strings.Repeat("x", agent.SupplementInputLimit+1)}})
	require.NoError(t, err)
	oversized := agent.WithLearningSupplement(context.Background(), &agent.LearningSupplement{Evidence: string(oversizedEvidence)})
	_, err = AnalyzeCurrentCodebaseBatch(oversized, rt, &agent.AnalyzeCurrentCodebaseBatchRequest{})
	require.ErrorIs(t, err, agent.ErrSupplementUnresolved)
	require.Equal(t, 1, calls, "oversized input must never reach AI")
}

func TestSupplementEvidenceKeepsAllSourcesWithoutJSONEscapeOverhead(t *testing.T) {
	source := strings.Repeat("func ExistingCapability() { return \"ready\" }\n", 3000)
	raw, err := json.Marshal(map[string]interface{}{
		"questions": []string{"check existing capability"},
		"sources":   map[string]string{"existing.go": source},
		"calls":     []string{"entry.go::Run -> existing.go::ExistingCapability"},
		"boundary":  "Do not infer omitted callers.",
	})
	require.NoError(t, err)
	formatted, err := formatSupplementEvidence(string(raw))
	require.NoError(t, err)
	require.Less(t, len(formatted), len(raw))
	require.Contains(t, formatted, source)
	require.Contains(t, formatted, "check existing capability")
	require.Contains(t, formatted, "entry.go::Run")
	require.Contains(t, formatted, "Do not infer omitted callers.")
}

func TestSupplementInjectsScopedWorkspaceAuthoritativeRulesIntoPrompt(t *testing.T) {
	seedPath := t.TempDir()
	projectRoot := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(projectRoot, "AGENTS.md"), []byte("<!-- CODEGRAPH_START -->ignored<!-- CODEGRAPH_END -->\n# Engineering Rules\n- Never edit generated storage adapters manually.\n"), 0o644))

	var capturedPrompt string
	rt := supplementRuntime{seedPath: seedPath, fakeLearningRuntime: fakeLearningRuntime{name: "fake", invoke: func(_ context.Context, in agent.StructuredInvoke) (agent.StructuredResult, error) {
		capturedPrompt = in.Prompt
		return agent.StructuredResult{Output: `{"focuses":[{"focus_id":"mod-orders","focus_name":"internal/orders","patterns":[],"profile_refresh_recommended":{"needed":false}}]}`}, nil
	}}}

	scopedWorkspaceRules := []domain.Rule{
		{
			ID:               "readonly-generated-layer",
			Name:             "Readonly Generated Layer",
			Summary:          "Files under internal/storage/model and transport route tables are codegen-owned.",
			Content:          "Never recommend editing internal/storage/model or route registration tables directly; update declarative schemas instead.",
			AffectedProjects: []string{"order-service"},
			Paths:            []string{"services/order-service/internal/storage/model"},
		},
	}

	ctx := maintained.WithScopedRules(context.Background(), scopedWorkspaceRules)
	ctx = agent.WithLearningSupplement(ctx, &agent.LearningSupplement{
		Evidence: `{"mode":"module_synthesis","modules":[],"sources":{"internal/orders":"## Module internal/orders"}}`,
	})
	_, err := AnalyzeCurrentCodebaseBatch(ctx, rt, &agent.AnalyzeCurrentCodebaseBatchRequest{
		ProjectName: "order-service",
		RootPath:    projectRoot,
		Language:    "go",
		Focuses:     []agent.AnalyzeCurrentEvidenceFocus{{EvidenceFocus: domain.EvidenceFocus{ID: "mod-orders", Name: "internal/orders"}}},
	})
	require.NoError(t, err)
	require.Contains(t, capturedPrompt, "Authoritative project & workspace rules")
	require.Contains(t, capturedPrompt, "readonly-generated-layer")
	require.Contains(t, capturedPrompt, "Never recommend editing internal/storage/model")
	require.Contains(t, capturedPrompt, "Never edit generated storage adapters manually.")
	require.NotContains(t, capturedPrompt, "CODEGRAPH_START")
}
