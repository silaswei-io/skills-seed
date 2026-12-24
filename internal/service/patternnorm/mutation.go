package patternnorm

import (
	"context"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge/patternview"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

type mutationIntent int

const (
	storeCandidates mutationIntent = iota
	compactLibrary
)

type mutationPlan struct {
	Written  []domain.Pattern
	Mutation domain.PatternMutation
}

func applyNormalizedPatterns(ctx context.Context, repo patternStore, normalized []domain.Pattern, dropped []Drop, existing []domain.Pattern, retiredIDs []string, intent mutationIntent) ([]domain.Pattern, error) {
	plan := buildMutationPlan(normalized, dropped, existing, intent)
	plan.Mutation.DeleteIDs = stringx.UniqueNonEmpty(append(plan.Mutation.DeleteIDs, retiredIDs...))
	if err := repo.ApplyPatternMutation(ctx, plan.Mutation); err != nil {
		return nil, err
	}
	return plan.Written, nil
}

func buildMutationPlan(normalized []domain.Pattern, dropped []Drop, existing []domain.Pattern, intent mutationIntent) mutationPlan {
	plan := mutationPlan{Written: make([]domain.Pattern, 0, len(normalized))}
	outputIDs := make(map[string]struct{}, len(normalized))
	for _, pattern := range normalized {
		outputIDs[pattern.ID] = struct{}{}
	}
	existingIDs := patternIDSet(existing)
	deleteIDs := make([]string, 0)

	if intent == compactLibrary {
		for _, item := range dropped {
			if _, existed := existingIDs[item.ID]; !existed {
				continue
			}
			if _, isOutput := outputIDs[item.ID]; !isOutput {
				deleteIDs = append(deleteIDs, item.ID)
			}
		}
	}

	for _, pattern := range normalized {
		for _, sourceID := range pattern.MergedFrom {
			if sourceID == "" || sourceID == pattern.ID {
				continue
			}
			if _, existed := existingIDs[sourceID]; !existed {
				continue
			}
			if _, isOutput := outputIDs[sourceID]; !isOutput {
				deleteIDs = append(deleteIDs, sourceID)
			}
		}
		domainPattern := patternForSave(pattern)
		plan.Written = append(plan.Written, domainPattern)
		plan.Mutation.Save = append(plan.Mutation.Save, &plan.Written[len(plan.Written)-1])
	}
	plan.Mutation.DeleteIDs = stringx.UniqueNonEmpty(deleteIDs)
	return plan
}

func patternForSave(pattern domain.Pattern) domain.Pattern {
	pattern = patternview.Normalize(pattern)
	now := time.Now()
	// 经本轮重新学习或规范化写入的模式恢复为 active 状态，清除历史 stale 标记。
	pattern.Status = domain.PatternStatusActive
	pattern.StaleReason = ""
	pattern.LastSeenAt = now
	pattern.Merged = len(pattern.MergedFrom) > 1
	pattern.MergedFrom = append([]string(nil), pattern.MergedFrom...)
	pattern.KnowledgeFlags = append([]string(nil), pattern.KnowledgeFlags...)
	pattern.BusinessMethod = cloneBusinessMethod(pattern.BusinessMethod)
	pattern.EvidenceLocations = append([]domain.PatternEvidenceLocation(nil), pattern.EvidenceLocations...)
	pattern.CreatedAt = now
	pattern.UpdatedAt = now
	pattern.RefreshMetrics()
	return pattern
}

func patternsForSave(patterns []domain.Pattern) []domain.Pattern {
	result := make([]domain.Pattern, 0, len(patterns))
	for _, pattern := range patterns {
		result = append(result, patternForSave(pattern))
	}
	return result
}
