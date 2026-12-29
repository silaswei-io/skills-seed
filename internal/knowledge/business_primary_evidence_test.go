package knowledge

import (
	"context"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/repositoryscope"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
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

	// 6. 纯手写 OpenAPI YAML 契约无源码实现时，降级归口至 api 分类（与纯 .proto 仓一致）。
	openAPIYAML := domain.Pattern{
		ID:       "openapi-contract",
		Name:     "订单 REST OpenAPI 契约",
		Category: domain.CategoryBusiness,
		Source:   domain.SourceLearnedCurrent,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "contracts/openapi.yaml", Line: 8, Symbol: "listOrders", Kind: "route"},
		},
	}
	demotedOpenAPI, keep := EnforceBusinessPrimaryEvidence(openAPIYAML, nil)
	require.True(t, keep)
	require.Equal(t, domain.CategoryAPI, demotedOpenAPI.Category)

	// 7. 纯模板/迁移 SQL 仓的声明式业务模式不受误杀。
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

func TestVerifyProjectKnowledgePreservesPureExampleRepoAndCoreReferencedDemo(t *testing.T) {
	// 1. 纯示例/教程仓：全部模块与模式均位于 examples/ 下，VerifyProjectKnowledge 必须保持上下游一致，绝不清空。
	pureRoot := t.TempDir()
	writeKnowledgeFile(t, pureRoot, "examples/quickstart/server.go", "package quickstart\n\nfunc StartServer() error { return nil }\n")
	pureIdx := &codegraph.Index{
		Files: []codegraph.File{{Path: "examples/quickstart/server.go", Language: "go"}},
		Nodes: []codegraph.Node{{ID: "fn:start", Path: "examples/quickstart/server.go", Name: "StartServer", Kind: "function", Exported: true, Line: 3}},
	}
	pureProfile := &domain.ProjectProfile{
		ProjectName: "sdk-examples",
		Language:    "go",
		KeyModules:  []domain.ModuleInfo{{Name: "quickstart", Path: "examples/quickstart"}},
	}
	purePatterns := []domain.Pattern{{
		ID:          "quickstart-server",
		Name:        "快速启动示例服务",
		Category:    domain.CategoryBusiness,
		Source:      domain.SourceLearnedCurrent,
		Description: "StartServer 演示最小服务初始化流程。",
		Rule:        "示例入口统一调用 StartServer。",
		ScopePath:   "examples/quickstart",
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "examples/quickstart/server.go", Line: 3, Symbol: "StartServer", Kind: "function"},
		},
	}}
	gotPureProfile, gotPurePatterns, err := VerifyProjectKnowledge(
		sourcecode.WithIndex(context.Background(), pureIdx),
		pureProfile,
		purePatterns,
		pureRoot,
		sourcecode.NewResolver("embedded"),
		repositoryscope.New(nil),
	)
	require.NoError(t, err)
	require.Len(t, gotPureProfile.KeyModules, 1, "pure example repo KeyModules must be preserved")
	require.Len(t, gotPurePatterns, 1, "pure example repo business pattern must be preserved")

	// 2. 混合仓：core 业务代码显式依赖 examples/shared_demo/helper.go -> 放行；无外部引用的 plugins/hello -> 剔除。
	mixedRoot := t.TempDir()
	writeKnowledgeFile(t, mixedRoot, "internal/core/app.go", "package core\n\nfunc RunCore() error { return nil }\n")
	writeKnowledgeFile(t, mixedRoot, "examples/shared_demo/helper.go", "package shareddemo\n\nfunc BuildDemoConfig() string { return \"ok\" }\n")
	writeKnowledgeFile(t, mixedRoot, "plugins/hello/routes.go", "package hello\n\nfunc AddRoutes() {}\n")
	mixedIdx := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/core/app.go", Language: "go"},
			{Path: "examples/shared_demo/helper.go", Language: "go"},
			{Path: "plugins/hello/routes.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Path: "internal/core/app.go", Name: "RunCore", Kind: "function", Exported: true, Line: 3},
			{ID: "n2", Path: "examples/shared_demo/helper.go", Name: "BuildDemoConfig", Kind: "function", Exported: true, Line: 3},
			{ID: "n3", Path: "plugins/hello/routes.go", Name: "AddRoutes", Kind: "function", Exported: true, Line: 3},
		},
		Dependencies: []codegraph.Dependency{
			{Source: "internal/core/app.go", Target: "examples/shared_demo/helper.go"},
		},
	}
	mixedProfile := &domain.ProjectProfile{
		ProjectName: "app",
		Language:    "go",
		KeyModules: []domain.ModuleInfo{
			{Name: "core", Path: "internal/core"},
			{Name: "shared_demo", Path: "examples/shared_demo"},
			{Name: "hello", Path: "plugins/hello"},
		},
	}
	mixedPatterns := []domain.Pattern{
		{
			ID:        "ref-demo",
			Name:      "核心引用的示例配置构造",
			Category:  domain.CategoryBusiness,
			Source:    domain.SourceLearnedCurrent,
			ScopePath: "examples/shared_demo",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "examples/shared_demo/helper.go", Line: 3, Symbol: "BuildDemoConfig", Kind: "function"},
			},
		},
		{
			ID:        "unused-hello",
			Name:      "未引用占位插件",
			Category:  domain.CategoryBusiness,
			Source:    domain.SourceLearnedCurrent,
			ScopePath: "plugins/hello",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "plugins/hello/routes.go", Line: 3, Symbol: "AddRoutes", Kind: "function"},
			},
		},
	}
	gotMixedProfile, gotMixedPatterns, err := VerifyProjectKnowledge(
		sourcecode.WithIndex(context.Background(), mixedIdx),
		mixedProfile,
		mixedPatterns,
		mixedRoot,
		sourcecode.NewResolver("embedded"),
		repositoryscope.New(nil),
	)
	require.NoError(t, err)
	modPaths := make([]string, 0, len(gotMixedProfile.KeyModules))
	for _, m := range gotMixedProfile.KeyModules {
		modPaths = append(modPaths, m.Path)
	}
	require.ElementsMatch(t, []string{"internal/core", "examples/shared_demo"}, modPaths)
	require.Len(t, gotMixedPatterns, 1)
	require.Equal(t, "ref-demo", gotMixedPatterns[0].ID)
}
