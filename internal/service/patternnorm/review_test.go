package patternnorm

import (
	"context"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestReviewCurrentKnowledgeUsesLocalValidator(t *testing.T) {
	valid := currentPattern("valid-rule", 0.9, "src/valid.go")
	valid.BusinessMethod = &domain.BusinessMethod{
		Name: "IncompleteOnly",
	}
	placeholder := currentPattern("placeholder-rule", 0.9, "src/placeholder.go")
	placeholder.GoodExample = "..."

	service := NewService(&mocks.MockPatternRepository{})
	reviewed, err := service.ReviewCurrentKnowledge(context.Background(), ReviewRequest{
		Candidates: []domain.Pattern{valid, placeholder},
	})
	require.NoError(t, err)
	require.Len(t, reviewed, 1)
	require.Equal(t, "valid-rule", reviewed[0].ID)
	require.Nil(t, reviewed[0].BusinessMethod, "local validator must strip incomplete business methods")
}

func TestReviewCurrentKnowledgePreservesValidBusinessMethod(t *testing.T) {
	candidate := currentPattern("state-transition", 0.95, "src/state.ext")
	candidate.BusinessMethod = &domain.BusinessMethod{
		Name:          "State.Transition",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "src/state.ext:24"},
		Description:   "Validates and applies a state transition.",
		Usage:         "Use when changing the resource state.",
		Type:          "domain",
		Function:      "Transition(next State) error",
		Prerequisites: "The current and next states must form an allowed transition.",
		Returns:       "Returns nil after applying the transition or a validation error.",
	}

	reviewed, err := NewService(&mocks.MockPatternRepository{}).ReviewCurrentKnowledge(context.Background(), ReviewRequest{
		Candidates: []domain.Pattern{candidate},
	})
	require.NoError(t, err)
	require.Len(t, reviewed, 1)
	require.NotNil(t, reviewed[0].BusinessMethod)
	require.Equal(t, candidate.BusinessMethod.Name, reviewed[0].BusinessMethod.Name)
}

func TestReviewCurrentKnowledgeDropsUnsafeBusinessMethodLocation(t *testing.T) {
	candidate := currentPattern("state-transition", 0.95, "src/state.ext")
	candidate.BusinessMethod = &domain.BusinessMethod{
		Name:          "State.Transition",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "/outside/project/state.ext:24"},
		Description:   "Validates and applies a state transition.",
		Usage:         "Use when changing the resource state.",
		Type:          "domain",
		Function:      "Transition(next State) error",
		Prerequisites: "The current and next states must form an allowed transition.",
		Returns:       "Returns nil after applying the transition or a validation error.",
	}

	reviewed, err := NewService(&mocks.MockPatternRepository{}).ReviewCurrentKnowledge(context.Background(), ReviewRequest{
		Candidates: []domain.Pattern{candidate},
	})
	require.NoError(t, err)
	require.Len(t, reviewed, 1)
	require.Nil(t, reviewed[0].BusinessMethod)
}

func TestReviewCurrentKnowledgeResetsInheritedSources(t *testing.T) {
	candidate := currentPattern("config-driven-resource-initialization", 0.9, "internal/config/bootstrap.go")
	candidate.Merged = true
	candidate.MergedFrom = []string{"runconfiguredhealthchecks", "registerconfiguredresources"}

	reviewed, err := NewService(&mocks.MockPatternRepository{}).ReviewCurrentKnowledge(context.Background(), ReviewRequest{
		Candidates: []domain.Pattern{candidate},
	})

	require.NoError(t, err)
	require.Len(t, reviewed, 1)
	require.False(t, reviewed[0].Merged)
	require.Equal(t, []string{candidate.ID}, reviewed[0].MergedFrom)
}
