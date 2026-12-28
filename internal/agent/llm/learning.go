package llm

import (
	"context"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/agent/learning"
)

func (a *Agent) NormalizePatterns(ctx context.Context, req *agent.NormalizePatternsRequest) (*agent.NormalizePatternsResult, error) {
	return learning.NormalizePatterns(ctx, a, req)
}

func (a *Agent) AnalyzeCurrentFocusBatch(ctx context.Context, req *agent.AnalyzeCurrentFocusBatchRequest) (*agent.AnalyzeCurrentFocusBatchResult, error) {
	return learning.AnalyzeCurrentFocusBatch(ctx, a, req)
}

func (a *Agent) AnalyzeCurrentCodebaseBatch(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
	return learning.AnalyzeCurrentCodebaseBatch(ctx, a, req)
}

func (a *Agent) AnalyzeCurrentDeltaBatch(ctx context.Context, req *agent.AnalyzeCurrentDeltaBatchRequest) (*agent.AnalyzeCurrentDeltaBatchResult, error) {
	return learning.AnalyzeCurrentDeltaBatch(ctx, a, req)
}
