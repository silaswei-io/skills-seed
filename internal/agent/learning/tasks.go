package learning

import (
	"context"
	"fmt"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/aicontract"
	"github.com/silaswei-io/skills-seed/internal/agent/parser"
	"github.com/silaswei-io/skills-seed/internal/domain"
)

// NormalizePatterns 归并当前学习候选模式。
func NormalizePatterns(ctx context.Context, rt Runtime, req *agent.NormalizePatternsRequest) (*agent.NormalizePatternsResult, error) {
	task := agent.NewRuntimeTask(agent.RuntimeSlug("learning-pattern-normalize", ""))
	task.PromptOnly = true
	output, _, err := call(ctx, rt, "LearningPatternNormalize", "learning-supplement", "skills-seed-learning-pattern-normalize", aicontract.ContractNormalizePatterns, task, agent.Conversation{}, func(_ *agent.PromptInputSession) (map[string]interface{}, error) {
		return supplementPromptData(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	return parser.ParseNormalizePatternsResult(output)
}

// AnalyzeCurrentFocusBatch 按 Mode 分发到 full 或 delta 分析实现。
func AnalyzeCurrentFocusBatch(ctx context.Context, rt Runtime, req *agent.AnalyzeCurrentFocusBatchRequest) (*agent.AnalyzeCurrentFocusBatchResult, error) {
	if req == nil {
		return nil, fmt.Errorf("AnalyzeCurrentFocusBatch request is nil")
	}
	mode := req.Mode
	if mode == "" {
		mode = agent.FocusAnalysisModeFull
	}
	switch mode {
	case agent.FocusAnalysisModeDelta:
		deltaReq := &agent.AnalyzeCurrentDeltaBatchRequest{
			ProjectName:           req.ProjectName,
			RootPath:              req.RootPath,
			Language:              req.Language,
			RuntimeLabel:          req.RuntimeLabel,
			SharedContextPath:     req.SharedContextPath,
			Structure:             req.Structure,
			StructurePath:         req.StructurePath,
			StructuralContext:     req.StructuralContext,
			StructuralContextPath: req.StructuralContextPath,
			UserContext:           req.UserContext,
			UserContextPath:       req.UserContextPath,
			MaintainedGuidance:    req.MaintainedGuidance,
			LearningMode:          req.LearningMode,
			ChangeProfile:         req.ChangeProfile,
			Focuses:               make([]agent.AnalyzeCurrentDeltaFocus, 0, len(req.Focuses)),
		}
		for _, focus := range req.Focuses {
			deltaReq.Focuses = append(deltaReq.Focuses, agent.AnalyzeCurrentDeltaFocus{
				EvidenceFocus:   focus.EvidenceFocus,
				FocusPaths:      append([]string(nil), focus.FocusPaths...),
				ContextFiles:    append([]agent.SampleFile(nil), focus.SampleFiles...),
				RelatedPatterns: append([]domain.Pattern(nil), focus.RelatedPatterns...),
			})
		}
		result, err := AnalyzeCurrentDeltaBatch(ctx, rt, deltaReq)
		if err != nil {
			return nil, err
		}
		out := &agent.AnalyzeCurrentFocusBatchResult{Mode: agent.FocusAnalysisModeDelta}
		if result != nil {
			out.Changes = result.Changes
			out.ProfileRefreshRecommended = result.ProfileRefreshRecommended
		}
		return out, nil
	default:
		fullReq := &agent.AnalyzeCurrentCodebaseBatchRequest{
			ProjectName:           req.ProjectName,
			RootPath:              req.RootPath,
			Language:              req.Language,
			RuntimeLabel:          req.RuntimeLabel,
			SharedContextPath:     req.SharedContextPath,
			Structure:             req.Structure,
			StructurePath:         req.StructurePath,
			StructuralContext:     req.StructuralContext,
			StructuralContextPath: req.StructuralContextPath,
			MainFiles:             append([]string(nil), req.MainFiles...),
			UserContext:           req.UserContext,
			UserContextPath:       req.UserContextPath,
			MaintainedGuidance:    req.MaintainedGuidance,
			LearningMode:          req.LearningMode,
			ChangeProfile:         req.ChangeProfile,
			Focuses:               make([]agent.AnalyzeCurrentEvidenceFocus, 0, len(req.Focuses)),
		}
		for _, focus := range req.Focuses {
			fullReq.Focuses = append(fullReq.Focuses, agent.AnalyzeCurrentEvidenceFocus{
				EvidenceFocus: focus.EvidenceFocus,
				FocusPaths:    append([]string(nil), focus.FocusPaths...),
				SampleFiles:   append([]agent.SampleFile(nil), focus.SampleFiles...),
			})
		}
		result, err := AnalyzeCurrentCodebaseBatch(ctx, rt, fullReq)
		if err != nil {
			return nil, err
		}
		out := &agent.AnalyzeCurrentFocusBatchResult{Mode: agent.FocusAnalysisModeFull}
		if result != nil {
			out.Focuses = result.Focuses
			out.Conversation = result.Conversation
			for _, focus := range result.Focuses {
				if focus.ProfileRefreshRecommended.Needed {
					out.ProfileRefreshRecommended = focus.ProfileRefreshRecommended
					break
				}
			}
		}
		return out, nil
	}
}

// AnalyzeCurrentCodebaseBatch 批量分析当前代码学习焦点。
func AnalyzeCurrentCodebaseBatch(ctx context.Context, rt Runtime, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
	task := agent.NewRuntimeTask(agent.RuntimeSlug("learning-pack-analyze", req.RuntimeLabel))
	task.PromptOnly = true
	output, conversation, err := callWithOptions(ctx, rt, agent.AnalyzeCurrentCodebaseBatchOperation(req), "learning-supplement", agent.RuntimePromptInputPrefix("skills-seed-learning-pack-analyze", req.RuntimeLabel), aicontract.ContractAnalyzeCurrentCodebaseBatch, aicontract.StructuredOutputOptions{FocusIDs: req.FocusIDs()}, task, agent.Conversation{}, func(_ *agent.PromptInputSession) (map[string]interface{}, error) {
		return supplementPromptData(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	result, err := parser.ParseAnalyzeCurrentCodebaseBatchResult(output)
	if err != nil {
		return nil, err
	}
	result.Conversation = conversation
	return result, agent.RequireResult(result, "AnalyzeCurrentCodebaseBatch")
}

// AnalyzeCurrentDeltaBatch 基于当前源码和已有知识判断变化。
func AnalyzeCurrentDeltaBatch(ctx context.Context, rt Runtime, req *agent.AnalyzeCurrentDeltaBatchRequest) (*agent.AnalyzeCurrentDeltaBatchResult, error) {
	task := agent.NewRuntimeTask(agent.RuntimeSlug("learning-delta-pack-analyze", req.RuntimeLabel))
	task.PromptOnly = true
	output, _, err := callWithOptions(ctx, rt, agent.AnalyzeCurrentDeltaBatchOperation(req), "learning-supplement", agent.RuntimePromptInputPrefix("skills-seed-learning-delta-pack-analyze", req.RuntimeLabel), aicontract.ContractAnalyzeCurrentDeltaBatch, aicontract.StructuredOutputOptions{FocusIDs: req.FocusIDs()}, task, agent.Conversation{}, func(_ *agent.PromptInputSession) (map[string]interface{}, error) {
		return supplementPromptData(ctx, req)
	})
	if err != nil {
		return nil, err
	}
	result, err := parser.ParseAnalyzeCurrentDeltaBatchResult(output)
	if err != nil {
		return nil, err
	}
	return result, agent.RequireResult(result, "AnalyzeCurrentDeltaBatch")
}
