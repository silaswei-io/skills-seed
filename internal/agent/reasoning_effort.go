package agent

import (
	"context"

	"github.com/silaswei-io/skills-seed/internal/infra/config"
)

type minReasoningEffortKey struct{}

// WithMinimumReasoningEffort 为定向质量自愈重试在上下文中声明最低推理强度。
// 当原配置为 off 时临时抬升至该档位（如 low）；若用户已显式配置更高档位（low/medium/high/auto）则保持原档位。
func WithMinimumReasoningEffort(ctx context.Context, minEffort string) context.Context {
	normalized := config.NormalizeLLMReasoningEffort(minEffort)
	if !config.IsSupportedLLMReasoningEffort(normalized) {
		return ctx
	}
	return context.WithValue(ctx, minReasoningEffortKey{}, normalized)
}

// MinimumReasoningEffortFromContext 返回上下文中声明的最低推理强度覆盖（未设置时返回空字符串）。
func MinimumReasoningEffortFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	v, _ := ctx.Value(minReasoningEffortKey{}).(string)
	return v
}

// EffectiveReasoningEffort 结合静态配置与上下文定向自愈档位，计算本次 LLM 调用的有效推理强度。
// 仅在静态配置解析为 off 时按上下文最低档位抬升（如 off -> low），绝不降级或改写用户已显式配置的档位。
func EffectiveReasoningEffort(ctx context.Context, configured string) string {
	base := config.NormalizeLLMReasoningEffort(configured)
	if !config.IsSupportedLLMReasoningEffort(base) {
		base = config.DefaultLLMReasoningEffort
	}
	minEffort := MinimumReasoningEffortFromContext(ctx)
	if minEffort == "" {
		return base
	}
	if base == config.ReasoningEffortOff && minEffort != config.ReasoningEffortOff {
		return minEffort
	}
	return base
}
