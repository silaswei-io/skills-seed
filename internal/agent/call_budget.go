package agent

import (
	"context"
	"sync"
)

// defaultAutoParallelism 在未显式配置并发数时使用保守稳健默认值 2，防止低并发 API Key 触发 429 限流。
const defaultAutoParallelism = 2

// EffectiveParallelism 统一解析配置值；正数为显式额度，非正数回落至保守默认值 2。
func EffectiveParallelism(configured int) int {
	if configured > 0 {
		return configured
	}
	return defaultAutoParallelism
}

type callBudgetKey struct{}

type callBudget struct {
	limit int
	calls chan struct{}
}

// WithCallBudget 为同一次运行及其子项目共享 Agent 调用上限；嵌套调用不扩大额度。
func WithCallBudget(ctx context.Context, parallelism int) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if budget, ok := ctx.Value(callBudgetKey{}).(*callBudget); ok && budget != nil {
		return ctx
	}
	limit := EffectiveParallelism(parallelism)
	return context.WithValue(ctx, callBudgetKey{}, &callBudget{
		limit: limit,
		calls: make(chan struct{}, limit),
	})
}

// CallBudgetLimit 返回上下文中绑定的调用并发上限；未设置时返回 0。
func CallBudgetLimit(ctx context.Context) int {
	if ctx == nil {
		return 0
	}
	if budget, ok := ctx.Value(callBudgetKey{}).(*callBudget); ok && budget != nil {
		return budget.limit
	}
	return 0
}

func acquireCall(ctx context.Context) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	budget, ok := ctx.Value(callBudgetKey{}).(*callBudget)
	if !ok || budget == nil || budget.calls == nil {
		return func() {}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case budget.calls <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() { <-budget.calls })
		}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
