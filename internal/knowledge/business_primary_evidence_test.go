package knowledge

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestEnforceBusinessPrimaryEvidenceReordersAndReanchorsFromContractOrDemo(t *testing.T) {
	// 1. 同模式同时包含 swagger 与真实实现源码：自动将实现源码提拔为主证据（EvidenceLocations[0]）。
	mixed := domain.Pattern{
		ID:        "cert-lifecycle",
		Name:      "证书延期业务核心",
		Category:  domain.CategoryBusiness,
		Source:    domain.SourceLearnedCurrent,
		ScopePath: "plugins/ra_manage/internal/logic/ra_manage/certapplication",
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "plugins/ra_manage/internal/logic/ra_manage/certapplication/cert_application.swagger.json", Line: 784, Symbol: "ManageExtendCertificate", Kind: "route"},
			{Path: "plugins/ra_manage/internal/logic/ra_manage/certapplication/manage/extendcertificate.go", Line: 42, Symbol: "ExtendCertificate", Kind: "method"},
		},
		BusinessMethod: &domain.BusinessMethod{
			Name:         "ManageExtendCertificate",
			CodeLocation: domain.CodeLocation{CurrentLocation: "plugins/ra_manage/internal/logic/ra_manage/certapplication/cert_application.swagger.json:784"},
		},
	}
	reordered, keep := EnforceBusinessPrimaryEvidence(mixed, nil)
	require.True(t, keep)
	require.Equal(t, "plugins/ra_manage/internal/logic/ra_manage/certapplication/manage/extendcertificate.go", reordered.EvidenceLocations[0].Path)
	require.Nil(t, reordered.BusinessMethod, "swagger-backed BusinessMethod must be cleared on business pattern")

	// 2. 仅引用 swagger 契约，但同模块存在真实 Go 源码候选：自动重选同模块实现源码为主证据。
	swaggerOnlyWithFallback := domain.Pattern{
		ID:          "cert-extend",
		Name:        "证书延期与有效期重算",
		Category:    domain.CategoryBusiness,
		Source:      domain.SourceLearnedCurrent,
		Description: "通过 ExtendCertificate 执行证书延期并重算有效期。",
		ScopePath:   "plugins/ra_manage/internal/logic/ra_manage/certapplication",
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "plugins/ra_manage/internal/logic/ra_manage/certapplication/cert_application.swagger.json", Line: 784, Symbol: "ManageExtendCertificate", Kind: "route"},
		},
	}
	fallbacks := []domain.PatternEvidenceLocation{
		{Path: "plugins/ra_manage/internal/logic/ra_manage/certapplication/listcertapplication.go", Line: 18, Symbol: "ListCertApplication", Kind: "method"},
		{Path: "plugins/ra_manage/internal/logic/ra_manage/certapplication/manage/extendcertificate.go", Line: 42, Symbol: "ExtendCertificate", Kind: "method"},
	}
	reanchored, keep := EnforceBusinessPrimaryEvidence(swaggerOnlyWithFallback, fallbacks)
	require.True(t, keep)
	require.Equal(t, "plugins/ra_manage/internal/logic/ra_manage/certapplication/manage/extendcertificate.go", reanchored.EvidenceLocations[0].Path)
	require.Equal(t, "ExtendCertificate", reanchored.EvidenceLocations[0].Symbol)

	// 3. 纯生成/Swagger 支撑且无任何同模块源码候选：剔出 business 主模式（契约留给 idl-contracts.md）。
	pureSwagger := domain.Pattern{
		ID:       "pure-swagger",
		Name:     "OpenAPI 契约列表",
		Category: domain.CategoryBusiness,
		Source:   domain.SourceLearnedCurrent,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "desc/swagger/api.swagger.json", Line: 10, Symbol: "GetVersion", Kind: "route"},
			{Path: "desc/pb/service.pb.go", Line: 20, Symbol: "GetVersion", Kind: "method"},
		},
	}
	_, keep = EnforceBusinessPrimaryEvidence(pureSwagger, nil)
	require.False(t, keep, "pure swagger/generated business pattern with zero source anchor must be excluded from business")

	// 4. 仅演示目录插件支撑且无核心源码候选：剔出 business 主模式。
	demoOnly := domain.Pattern{
		ID:       "hello-demo",
		Name:     "hello 演示插件路由",
		Category: domain.CategoryBusiness,
		Source:   domain.SourceLearnedCurrent,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "plugins/hello/internal/custom/routes.go", Line: 8, Symbol: "AddRoutes", Kind: "function"},
		},
	}
	_, keep = EnforceBusinessPrimaryEvidence(demoOnly, nil)
	require.False(t, keep, "demo-only business pattern must be excluded from business")

	// 5. 纯手写 .proto 契约无源码实现时，降级归口至 api 分类。
	protoOnly := domain.Pattern{
		ID:       "proto-contract",
		Name:     "订单 gRPC 接口契约",
		Category: domain.CategoryBusiness,
		Source:   domain.SourceLearnedCurrent,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "contracts/order.proto", Line: 5, Symbol: "OrderService", Kind: "interface"},
		},
	}
	demoted, keep := EnforceBusinessPrimaryEvidence(protoOnly, nil)
	require.True(t, keep)
	require.Equal(t, domain.CategoryAPI, demoted.Category)

	// 6. 纯模板/迁移 SQL 仓的声明式业务模式不受误杀。
	templatePat := domain.Pattern{
		ID:       "tpl-scaffold",
		Name:     "服务脚手架模板约定",
		Category: domain.CategoryBusiness,
		Source:   domain.SourceLearnedCurrent,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "templates/service/main.go.tpl", Kind: "file"},
		},
	}
	keptTpl, keep := EnforceBusinessPrimaryEvidence(templatePat, nil)
	require.True(t, keep)
	require.Equal(t, domain.CategoryBusiness, keptTpl.Category)
}
