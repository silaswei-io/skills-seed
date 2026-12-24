package learncurrent

import (
	"context"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/commandstate"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestReviewLearnedKnowledgeValidatesLocallyAndCheckpointsFocuses(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	focuses := []domain.EvidenceFocus{
		{ID: "auth", Name: "认证", EntryPaths: []string{"internal/auth.go"}},
		{ID: "key", Name: "密钥", EntryPaths: []string{"internal/key.go"}},
	}
	units := []commandstate.FocusKnowledgeCheckpoint{
		{Focus: focuses[0], Patterns: []domain.Pattern{*admittedLearnCurrentPatternForTest("auth-rule", "Auth", domain.CategoryBusiness, "internal/auth.go")}},
		{Focus: focuses[1], Patterns: []domain.Pattern{
			*admittedLearnCurrentPatternForTest("key-create", "Key Create", domain.CategoryBusiness, "internal/key.go"),
			*admittedLearnCurrentPatternForTest("key-rotate", "Key Rotate", domain.CategoryBusiness, "internal/key.go"),
		}},
	}

	var progressLabels []string
	run := newKnowledgeReviewTestRun(t, focuses, units, &mocks.MockAgent{}, func(label string) {
		progressLabels = append(progressLabels, label)
	})

	require.NoError(t, run.reviewRemainingKnowledge("analysis"))
	require.Contains(t, strings.Join(progressLabels, "\n"), "审查 认证 · 候选 1")
	require.Contains(t, strings.Join(progressLabels, "\n"), "审查 密钥 · 候选 2")
	state, err := run.stateRepo.Load(context.Background())
	require.NoError(t, err)
	require.Len(t, state.Analysis.FocusKnowledge, 2)
	require.True(t, state.Analysis.FocusKnowledge[0].Reviewed)
	require.True(t, state.Analysis.FocusKnowledge[1].Reviewed)
	require.Len(t, run.patterns, 3)
}

func TestSupplementReviewRejectsLineOutsideSuppliedSource(t *testing.T) {
	focus := domain.EvidenceFocus{ID: "flow", EntryPaths: []string{"flow.go"}}
	input := &agent.LearningSupplement{
		SourceHashes: map[string]string{"flow.go": "source-hash"},
		SourceRanges: map[string][]agent.SourceRange{"flow.go": {{Start: 5, End: 8}}},
	}
	run := &learnCurrentProjectRun{learnDeps: learnDeps{ctx: agent.WithLearningSupplement(context.Background(), input)}}
	outside := *admittedLearnCurrentPatternForTest("outside", "Outside", domain.CategoryBusiness, "flow.go")
	outside.EvidenceLocations[0].Line = 2
	inside := *admittedLearnCurrentPatternForTest("inside", "Inside", domain.CategoryBusiness, "flow.go")
	inside.EvidenceLocations[0].Line = 6
	run.applyKnowledgeReviewResult(knowledgeReviewTask{unit: commandstate.FocusKnowledgeCheckpoint{Focus: focus}}, []domain.Pattern{outside, inside})
	require.Len(t, run.patterns, 1)
	require.Equal(t, "inside", run.patterns[0].ID)
	require.Equal(t, "source-hash", run.patterns[0].EvidenceLocations[0].ContentHash)
}

func TestReviewLearnedKnowledgeCheckpointsEmptyFocus(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	focus := domain.EvidenceFocus{ID: "empty", Name: "无候选", EntryPaths: []string{"empty.ext"}}
	run := newKnowledgeReviewTestRun(t, []domain.EvidenceFocus{focus}, []commandstate.FocusKnowledgeCheckpoint{{Focus: focus}}, &mocks.MockAgent{}, nil)

	require.NoError(t, run.reviewRemainingKnowledge("analysis"))
	state, err := run.stateRepo.Load(context.Background())
	require.NoError(t, err)
	require.True(t, state.Analysis.FocusKnowledge[0].Reviewed)
}

func TestDerivedKnowledgeFollowsAgendaOrder(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))
	focuses := []domain.EvidenceFocus{
		{ID: "first", Name: "First", EntryPaths: []string{"first.ext"}},
		{ID: "second", Name: "Second", EntryPaths: []string{"second.ext"}},
	}
	units := []commandstate.FocusKnowledgeCheckpoint{
		{Focus: focuses[1], Patterns: []domain.Pattern{*admittedLearnCurrentPatternForTest("second-pattern", "Second", domain.CategoryBusiness, "second.ext")}, Reviewed: true},
		{Focus: focuses[0], Patterns: []domain.Pattern{*admittedLearnCurrentPatternForTest("first-pattern", "First", domain.CategoryBusiness, "first.ext")}, Reviewed: true},
	}
	run := newKnowledgeReviewTestRun(t, focuses, units, &mocks.MockAgent{}, nil)

	require.Equal(t, []string{"first", "second"}, []string{run.focusKnowledge[0].Focus.ID, run.focusKnowledge[1].Focus.ID})
	require.Equal(t, []string{"first-pattern", "second-pattern"}, []string{run.patterns[0].ID, run.patterns[1].ID})
}

func newKnowledgeReviewTestRun(t *testing.T, focuses []domain.EvidenceFocus, units []commandstate.FocusKnowledgeCheckpoint, normalizer *mocks.MockAgent, onUpdate func(string)) *learnCurrentProjectRun {
	t.Helper()
	stateRepo := commandstate.NewRepository(t.TempDir(), commandStateLearnCurrent)
	state := commandstate.NewState(commandStateLearnCurrent, "demo", "mixed", "", nil, nil, focuses)
	state.Analysis = &commandstate.AnalysisCheckpoint{FocusKnowledge: cloneFocusKnowledge(units)}
	require.NoError(t, stateRepo.Save(context.Background(), state))
	service := patternnorm.NewServiceWithNormalizer(&mocks.MockPatternRepository{}, normalizer)
	cfgRepo, err := config.NewRepository(t.TempDir(), "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Agent.Parallelism = 1
	require.NoError(t, cfgRepo.Update(cfg))
	run := &learnCurrentProjectRun{
		learnDeps: learnDeps{
			ctx:       context.Background(),
			cont:      &container.Container{ConfigRepo: cfgRepo, PatternNormSvc: service},
			stateRepo: stateRepo,
			steps: commandutil.NewConsoleStepRunner(commandutil.ConsoleStepRunnerOptions{
				TotalSteps:   1,
				OnStepUpdate: onUpdate,
			}),
		},
		learnProjectCtx: learnProjectCtx{
			projectName:     "demo",
			projectRoot:     t.TempDir(),
			currentLanguage: "mixed",
		},
		learnAgendaCtx: learnAgendaCtx{
			analysisState: state,
		},
		learnKnowledgeCtx: learnKnowledgeCtx{
			focusKnowledge: cloneFocusKnowledge(units),
		},
	}
	run.syncDerivedKnowledge()
	return run
}

func TestVerifiedSupplementMethodUsesCodeGraphSignature(t *testing.T) {
	input := &agent.LearningSupplement{Symbols: map[string][]agent.SupplementSymbol{
		"crypto/sm9.go": {{Name: "EncryptSM9", Line: 20, Signature: "func EncryptSM9(key, data []byte) ([]byte, error)"}},
	}}
	method := &domain.BusinessMethod{
		Name: "EncryptSM9", CodeLocation: domain.CodeLocation{CurrentLocation: "crypto/sm9.go:20"},
		Function: "invented signature",
	}
	verified := verifiedSupplementMethod(method, input)
	require.NotNil(t, verified)
	require.Equal(t, input.Symbols["crypto/sm9.go"][0].Signature, verified.Function)
	require.Nil(t, verifiedSupplementMethod(&domain.BusinessMethod{Name: "DecryptSM9", CodeLocation: method.CodeLocation}, input))
	require.Nil(t, verifiedSupplementMethod(&domain.BusinessMethod{Name: "EncryptSM9", CodeLocation: domain.CodeLocation{CurrentLocation: "crypto/sm9.go:21"}}, input))
}
