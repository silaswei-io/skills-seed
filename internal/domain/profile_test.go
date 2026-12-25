package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsRouteableBusinessMethodRejectsMissingEvidenceAdmissionsAndConstructorTautologies(t *testing.T) {
	valid := BusinessMethod{
		Name:          "ArchiveOrder",
		CodeLocation:  CodeLocation{CurrentLocation: "internal/orders/archive.go:24"},
		Function:      "func (s *OrderService) ArchiveOrder(ctx context.Context, orderID string) (bool, error)",
		Description:   "将已结算订单归档并更新索引状态。",
		Usage:         "订单完成结算后执行冷归档时复用。",
		Prerequisites: "调用方已校验租户归属，且订单处于 settled 状态。",
		Returns:       "首个布尔值表示是否实际触发状态变更，error 表示持久化失败原因。",
		Type:          "domain",
	}
	require.True(t, IsRouteableBusinessMethod(valid))

	mixedWithRealPrecondition := valid
	mixedWithRealPrecondition.Prerequisites = "通过 NewOrderService(svcCtx) 构造实例，且目标订单已通过租户风控审批。"
	require.True(t, IsRouteableBusinessMethod(mixedWithRealPrecondition), "substantive domain precondition alongside constructor mention must remain routeable")

	badSamples := []struct {
		name   string
		mutate func(m *BusinessMethod)
	}{
		{
			name: "missing struct evidence admission in returns",
			mutate: func(m *BusinessMethod) {
				m.Returns = "返回 bool 与 error；bool 的具体含义未在结构证据中说明。"
			},
		},
		{
			name: "function body not provided admission in prerequisites",
			mutate: func(m *BusinessMethod) {
				m.Prerequisites = "已初始化配置；函数体未提供，具体校验未知。"
			},
		},
		{
			name: "package detail omitted admission",
			mutate: func(m *BusinessMethod) {
				m.Description = "执行状态同步，具体语义未给出，包内未给出细节。"
			},
		},
		{
			name: "english missing body admission",
			mutate: func(m *BusinessMethod) {
				m.Returns = "Returns status code; function body not provided so failure behavior is unknown."
			},
		},
		{
			name: "pure NewXxx constructor tautology",
			mutate: func(m *BusinessMethod) {
				m.Prerequisites = "通过 NewOrderService(svcCtx) 构造的 OrderService 实例"
			},
		},
		{
			name: "pure New() initialized tautology",
			mutate: func(m *BusinessMethod) {
				m.Prerequisites = "持有实例（已通过 New() 构造）"
			},
		},
		{
			name: "structural pack not provided admission",
			mutate: func(m *BusinessMethod) {
				m.Description = "校验配额并返回结果，具体规则结构包未提供。"
			},
		},
		{
			name: "no return value evidence admission",
			mutate: func(m *BusinessMethod) {
				m.Returns = "无返回值证据，仅保留签名。"
			},
		},
		{
			name: "refer to source code admission",
			mutate: func(m *BusinessMethod) {
				m.Prerequisites = "具体前置校验以源码为准。"
			},
		},
		{
			name: "refer to function body admission",
			mutate: func(m *BusinessMethod) {
				m.Returns = "错误码语义以函数体为准。"
			},
		},
	}

	for _, tc := range badSamples {
		t.Run(tc.name, func(t *testing.T) {
			candidate := valid
			tc.mutate(&candidate)
			require.False(t, IsRouteableBusinessMethod(candidate))
		})
	}
}
