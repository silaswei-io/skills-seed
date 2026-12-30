package llm

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

const (
	defaultProbeTimeout = 15 * time.Second
	// defaultProbeMaxOutputTokens 为推理/思考模型预留充足输出预算，避免 16 tokens 被思考过程耗尽触发 MAX_TOKENS。
	defaultProbeMaxOutputTokens int64 = 512
)

// ProbeResult 描述轻量连通性探针的执行结果。
type ProbeResult struct {
	Provider string
	Model    string
	Duration time.Duration
	Usage    TokenUsage
}

// Probe 使用极短文本发起一次最小 token 消耗的连通性探测，验证厂商、API Key、Base URL 与模型可用。
func Probe(ctx context.Context, cfg config.ResolvedLLMConfig) (ProbeResult, error) {
	return ProbeWithHTTPClient(ctx, cfg, nil)
}

// ProbeWithHTTPClient 允许注入自定义 http.Client 执行轻量连通性探测（便于单测）。
func ProbeWithHTTPClient(ctx context.Context, cfg config.ResolvedLLMConfig, httpClient *http.Client) (ProbeResult, error) {
	cfg.Provider = config.NormalizeLLMProvider(cfg.Provider)
	if err := config.ValidateLLMProvider(cfg.Provider); err != nil {
		return ProbeResult{}, err
	}
	if err := config.ValidateLLMBaseURL(cfg.BaseURL); err != nil {
		return ProbeResult{}, err
	}
	if !cfg.HasCredentials() {
		if credErr := cfg.CredentialError(); credErr != nil {
			return ProbeResult{}, credErr
		}
		return ProbeResult{}, fmt.Errorf("missing API key for provider %q", cfg.Provider)
	}
	// 探针显式关闭推理思考，避免推理模型在最小连通性校验中浪费 token 或因长度截断失败。
	cfg.ReasoningEffort = config.ReasoningEffortOff

	probeCtx, cancel := context.WithTimeout(ctx, defaultProbeTimeout)
	defer cancel()
	probeCtx = agent.WithMinimumReasoningEffort(probeCtx, config.ReasoningEffortOff)

	a := NewWithHTTPClient(cfg, nil, httpClient)
	start := time.Now()
	resp, err := a.callProvider(probeCtx, "Reply with OK.", "", "", "", defaultProbeMaxOutputTokens)
	duration := time.Since(start)
	if err != nil {
		return ProbeResult{
			Provider: a.Name(),
			Model:    a.effectiveModel(),
			Duration: duration,
		}, a.redactError(err)
	}
	return ProbeResult{
		Provider: a.Name(),
		Model:    a.effectiveModel(),
		Duration: duration,
		Usage:    resp.Usage,
	}, nil
}
