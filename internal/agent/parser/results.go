package parser

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/utils/stringx"
)

// ParseOptimizeContentResult 解析用户维护资源的优化结果。
func ParseOptimizeContentResult(output string) (*agent.OptimizeContentResult, error) {
	var result aicontract.OptimizedContentOutput
	if err := parseJSONPayload(output, &result); err != nil {
		return nil, err
	}
	return &agent.OptimizeContentResult{
		Content:    strings.TrimSpace(result.Content),
		Summary:    strings.TrimSpace(result.Summary),
		RouteTerms: stringx.UniqueNonBlank(result.RouteTerms),
	}, nil
}

// ParseNormalizePatternsResult 解析当前学习模式合并优化结果。
func ParseNormalizePatternsResult(output string) (*agent.NormalizePatternsResult, error) {
	var payload aicontract.NormalizePatternsOutput
	if err := parseJSONPayload(output, &payload); err != nil {
		return nil, err
	}
	result := &agent.NormalizePatternsResult{Patterns: make([]agent.PatternNormalization, 0, len(payload.Patterns)), Dropped: make([]agent.PatternDrop, 0, len(payload.Dropped))}
	for _, pattern := range payload.Patterns {
		result.Patterns = append(result.Patterns, agent.PatternNormalization{ID: pattern.ID, Name: pattern.Name, Category: pattern.Category, Description: pattern.Description, Rule: pattern.Rule, Confidence: pattern.Confidence, SourceIDs: stringsOrEmpty(pattern.SourceIDs)})
	}
	for _, dropped := range payload.Dropped {
		result.Dropped = append(result.Dropped, agent.PatternDrop{ID: dropped.ID, ReasonCode: dropped.ReasonCode, Reason: dropped.Reason})
	}
	return result, nil
}

// ParseAnalyzeProjectResult 解析项目分析结果。
func ParseAnalyzeProjectResult(output string) (*agent.AnalyzeProjectResult, error) {
	var result aicontract.ProjectProfileOutput
	if err := parseJSONPayload(output, &result); err != nil {
		return nil, err
	}

	return projectProfileToAnalyzeProjectResult(result), nil
}

// ParseExtractAuthorityResult 解析独立权威知识提取结果。
func ParseExtractAuthorityResult(output string) (*agent.ExtractAuthorityResult, error) {
	var result aicontract.AuthorityExtractionOutput
	if err := parseJSONPayload(output, &result); err != nil {
		return nil, err
	}
	return authorityExtractionToResult(result), nil
}

// ParseAnalyzeCurrentCodebaseBatchResult 解析当前代码库批量分析结果。
func ParseAnalyzeCurrentCodebaseBatchResult(output string) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
	var payload aicontract.AnalyzeCurrentCodebaseBatchOutput
	if err := parseJSONPayload(output, &payload); err != nil {
		return nil, err
	}
	if payload.Focuses == nil {
		return nil, missingRequiredOutputField("focuses")
	}

	now := time.Now()
	focuses := make([]agent.AnalyzeCurrentEvidenceResult, 0, len(payload.Focuses))
	for _, unit := range payload.Focuses {
		if strings.TrimSpace(unit.FocusID) == "" {
			return nil, missingRequiredOutputField("focuses[].focus_id")
		}
		if strings.TrimSpace(unit.FocusName) == "" {
			return nil, missingRequiredOutputField("focuses[].focus_name")
		}
		if unit.Patterns == nil {
			return nil, missingRequiredOutputField("focuses[].patterns")
		}
		if unit.ProfileRefreshRecommended == nil {
			return nil, missingRequiredOutputField("focuses[].profile_refresh_recommended")
		}
		for _, pattern := range unit.Patterns {
			if err := validatePatternOutput(pattern, "focuses[].patterns[]"); err != nil {
				return nil, err
			}
		}
		focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{
			FocusID:                   strings.TrimSpace(unit.FocusID),
			FocusName:                 strings.TrimSpace(unit.FocusName),
			Patterns:                  patternsToDomain(unit.Patterns, domain.SourceLearnedCurrent, now),
			ProfileRefreshRecommended: profileRefreshRecommendationToAgent(*unit.ProfileRefreshRecommended),
		})
	}
	return &agent.AnalyzeCurrentCodebaseBatchResult{Focuses: focuses, Assessment: payload.Assessment}, nil
}

// ParseAnalyzeCurrentDeltaBatchResult 解析 diff 锚定增量学习结果。
func ParseAnalyzeCurrentDeltaBatchResult(output string) (*agent.AnalyzeCurrentDeltaBatchResult, error) {
	var payload aicontract.AnalyzeCurrentDeltaBatchOutput
	if err := parseJSONPayload(output, &payload); err != nil {
		return nil, err
	}
	if payload.KnowledgeChanges == nil {
		return nil, missingRequiredOutputField("knowledge_changes")
	}
	if payload.ProfileRefreshRecommended == nil {
		return nil, missingRequiredOutputField("profile_refresh_recommended")
	}
	for _, change := range payload.KnowledgeChanges {
		if strings.TrimSpace(change.FocusID) == "" {
			return nil, missingRequiredOutputField("knowledge_changes[].focus_id")
		}
		if change.Proposal != nil {
			if err := validatePatternOutput(*change.Proposal, "knowledge_changes[].proposal"); err != nil {
				return nil, err
			}
		}
	}

	now := time.Now()
	return &agent.AnalyzeCurrentDeltaBatchResult{
		Assessment:                payload.Assessment,
		Changes:                   knowledgeChangesToDomain(payload.KnowledgeChanges, now),
		ProfileRefreshRecommended: profileRefreshRecommendationToAgent(*payload.ProfileRefreshRecommended),
	}, nil
}

func profileRefreshRecommendationToAgent(in aicontract.ProfileRefreshRecommendationOutput) agent.ProfileRefreshRecommendation {
	return agent.ProfileRefreshRecommendation{
		Needed: in.Needed,
		Reason: in.Reason,
	}
}

func missingRequiredOutputField(field string) error {
	return errors.New(i18n.GetWithParams("AgentRequiredOutputFieldMissing", map[string]interface{}{"Field": field}))
}

// validatePatternOutput 校验所有模式学习入口共用的候选模式契约。
func validatePatternOutput(pattern aicontract.PatternOutput, field string) error {
	if strings.TrimSpace(pattern.ID) == "" {
		return missingRequiredOutputField(field + ".id")
	}
	if strings.TrimSpace(pattern.Name) == "" {
		return missingRequiredOutputField(field + ".name")
	}
	if !domain.IsValidPatternCategory(domain.Category(strings.TrimSpace(pattern.Category))) {
		return fmt.Errorf("%s has invalid category %q", field, pattern.Category)
	}
	if strings.TrimSpace(pattern.Description) == "" {
		return missingRequiredOutputField(field + ".description")
	}
	if strings.TrimSpace(pattern.Rule) == "" {
		return missingRequiredOutputField(field + ".rule")
	}
	if pattern.Confidence < 0 || pattern.Confidence > 1 {
		return fmt.Errorf("%s has confidence outside [0,1]", field)
	}
	if pattern.Frequency < 1 {
		return fmt.Errorf("%s has frequency below 1", field)
	}
	if !domain.ValidKnowledgeFlags(pattern.KnowledgeFlags) {
		return fmt.Errorf("%s has invalid knowledge flags", field)
	}
	return nil
}
