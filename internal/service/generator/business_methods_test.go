package generator

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestBuildBusinessMethodIndexKeepsEveryEntryAndGroupsBySource(t *testing.T) {
	index := buildBusinessMethodIndex([]domain.BusinessMethod{
		{
			Name:          "GenerateCurl",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "tools/gen_api_curl_test/main.go:20"},
			Description:   "generates API curl examples for tests",
			Usage:         "when producing API examples",
			Type:          "common",
			Function:      "func GenerateCurl() error",
			Prerequisites: "loaded API definitions",
			Returns:       "an error when generation fails",
		},
		{
			Name:          "ApplyTransition",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/order/transition.go:42"},
			Description:   "applies domain workflow state transition and persists the result",
			Usage:         "business flow orchestration",
			Type:          "domain",
			Function:      "func (s *OrderService) ApplyTransition(ctx context.Context, id string) error",
			Prerequisites: "loaded order and transition context",
			Returns:       "an error when validation or persistence fails",
		},
	}, "en-US")

	require.Equal(t, 2, index.Total)
	require.Len(t, index.Groups, 2)
	groups := make(map[string]string, len(index.Groups))
	for _, group := range index.Groups {
		require.Len(t, group.Methods, 1)
		groups[group.ID] = group.Methods[0].Name
	}
	require.Equal(t, "GenerateCurl", groups["tools/gen_api_curl_test"])
	require.Equal(t, "ApplyTransition", groups["internal/service/order"])
}

func TestBuildBusinessMethodIndexSeparatesSameLeafDirectoriesAcrossModules(t *testing.T) {
	index := buildBusinessMethodIndex([]domain.BusinessMethod{
		{
			Name:          "HandleOrder",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/handler/order/create.go:10"},
			Description:   "handles HTTP order creation",
			Usage:         "HTTP handler",
			Type:          "domain",
			Function:      "func HandleOrder()",
			Prerequisites: "HTTP context",
			Returns:       "HTTP response",
		},
		{
			Name:          "CreateOrder",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/order/create.go:20"},
			Description:   "executes order domain logic",
			Usage:         "service layer",
			Type:          "domain",
			Function:      "func CreateOrder() error",
			Prerequisites: "validated request",
			Returns:       "error on failure",
		},
	}, "en-US")

	require.Equal(t, 2, index.Total)
	require.Len(t, index.Groups, 2)
	slugs := map[string]string{}
	for _, g := range index.Groups {
		slugs[g.ID] = g.Slug
	}
	require.Equal(t, "internal-handler-order", slugs["internal/handler/order"])
	require.Equal(t, "internal-service-order", slugs["internal/service/order"])
}

func TestRouteableBusinessMethodsDropsIncompleteContracts(t *testing.T) {
	complete := domain.BusinessMethod{
		Name:          "BuildServiceDeps",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "plugins/demo/service/deps.go:20"},
		Description:   "builds plugin service dependencies",
		Usage:         "plugin initialization and service extension",
		Function:      "func BuildServiceDeps(ctx context.Context) (*ServiceDeps, error)",
		Prerequisites: "initialized plugin configuration",
		Returns:       "service dependencies or an initialization error",
	}
	incomplete := complete
	incomplete.Name = "ThinGeneratedWrapper"
	incomplete.CodeLocation.CurrentLocation = "internal/model/item_gen.go:10"
	incomplete.Prerequisites = ""

	methods := routeableBusinessMethods([]domain.BusinessMethod{complete, incomplete})

	require.Len(t, methods, 1)
	require.Equal(t, "BuildServiceDeps", methods[0].Name)
}

func TestBuildBusinessMethodIndexEliminatesRepeatedGroupBoilerplateAndKeepsRealModuleDescriptions(t *testing.T) {
	methods := []domain.BusinessMethod{
		{
			Name:          "IssueCert",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/ca/issue.go:12"},
			Description:   "issues X.509 certificates",
			Usage:         "certificate issuance",
			Function:      "func IssueCert() error",
			Prerequisites: "CA key loaded",
			Returns:       "error on failure",
		},
		{
			Name:          "RevokeCert",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/crl/revoke.go:25"},
			Description:   "revokes certificate and updates CRL",
			Usage:         "revocation flow",
			Function:      "func RevokeCert() error",
			Prerequisites: "serial validated",
			Returns:       "error on failure",
		},
	}
	modules := []domain.ModuleInfo{
		{Path: "internal/ca", Description: "负责证书签发与密钥生命周期编排"},
		{Path: "internal/crl", Description: "同一模块或相邻路径下的能力入口，优先按本组定位复用能力。"},
	}

	index := buildBusinessMethodIndex(methods, "zh-CN", modules...)
	require.Len(t, index.Groups, 2)
	summaryByID := make(map[string]string, 2)
	for _, g := range index.Groups {
		summaryByID[g.ID] = g.Summary
	}
	require.Equal(t, "负责证书签发与密钥生命周期编排", summaryByID["internal/ca"])
	require.Empty(t, summaryByID["internal/crl"], "default boilerplate must be stripped instead of repeated in every group")
}

func TestBuildBusinessMethodIndexAdaptivelyMergesSparseLeafDirectories(t *testing.T) {
	makeMethod := func(name, loc string) domain.BusinessMethod {
		return domain.BusinessMethod{
			Name:          name,
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   "executes " + name,
			Usage:         "when invoking " + name,
			Type:          "domain",
			Function:      "func " + name + "() error",
			Prerequisites: "validated domain state",
			Returns:       "error on failure",
		}
	}

	methods := []domain.BusinessMethod{
		// 同一父域下 3 个单函数稀疏叶子目录 -> 归并到 extensions/billing/internal/logic/invoice
		makeMethod("CreateInvoice", "extensions/billing/internal/logic/invoice/create/create.go:15"),
		makeMethod("VoidInvoice", "extensions/billing/internal/logic/invoice/void/void.go:20"),
		makeMethod("RefundInvoice", "extensions/billing/internal/logic/invoice/refund/refund.go:28"),
		// 同一父域下已达到 >=3 入口的充实子目录 -> 保持独立分组不继续向上吞并
		makeMethod("StartSubscription", "extensions/billing/internal/logic/subscription/start.go:10"),
		makeMethod("RenewSubscription", "extensions/billing/internal/logic/subscription/renew.go:30"),
		makeMethod("CancelSubscription", "extensions/billing/internal/logic/subscription/cancel.go:50"),
		// 非对称深度的稀疏兄弟目录 -> 在最近公共父域 internal/logic/account 归并
		makeMethod("AssignMemberRole", "internal/logic/account/member/role/assign.go:18"),
		makeMethod("SavePreference", "internal/logic/account/preference/save.go:22"),
		// 顶层目录已有直接入口 + 稀疏子目录 -> 归并到 cmd
		makeMethod("ServeApp", "cmd/serve.go:12"),
		makeMethod("SeedFixtures", "cmd/seedtool/seed.go:19"),
	}

	index := buildBusinessMethodIndex(methods, "zh-CN", domain.ModuleInfo{
		Path:        "extensions/billing/internal/logic/invoice",
		Description: "负责账单开具、作废与退款编排",
	})

	require.Equal(t, 10, index.Total)
	require.Len(t, index.Groups, 4)

	byID := make(map[string]businessMethodGroup, len(index.Groups))
	for _, g := range index.Groups {
		byID[g.ID] = g
	}
	require.Len(t, byID["extensions/billing/internal/logic/invoice"].Methods, 3)
	require.Equal(t, "负责账单开具、作废与退款编排", byID["extensions/billing/internal/logic/invoice"].Summary)
	require.Len(t, byID["extensions/billing/internal/logic/subscription"].Methods, 3)
	require.Len(t, byID["internal/logic/account"].Methods, 2)
	require.Len(t, byID["cmd"].Methods, 2)
}

func TestBuildBusinessMethodIndexCompactsTinyScatteredSingletons(t *testing.T) {
	methods := []domain.BusinessMethod{
		{
			Name:          "ParseHeader",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "alpha/header.go:10"},
			Description:   "parses wire header",
			Usage:         "packet decoding",
			Function:      "func ParseHeader() error",
			Prerequisites: "non-empty frame buffer",
			Returns:       "error on malformed header",
		},
		{
			Name:          "EncodePayload",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "beta/payload.go:14"},
			Description:   "encodes frame payload",
			Usage:         "packet encoding",
			Function:      "func EncodePayload() error",
			Prerequisites: "validated payload struct",
			Returns:       "error on buffer overflow",
		},
		{
			Name:          "VerifyChecksum",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "gamma/checksum.go:22"},
			Description:   "verifies frame checksum",
			Usage:         "frame integrity verification",
			Function:      "func VerifyChecksum() error",
			Prerequisites: "complete frame bytes",
			Returns:       "error on checksum mismatch",
		},
	}

	index := buildBusinessMethodIndex(methods, "en-US")
	require.Equal(t, 3, index.Total)
	require.Len(t, index.Groups, 1)
	require.Equal(t, "project", index.Groups[0].ID)
	require.Len(t, index.Groups[0].Methods, 3)
}

func TestBuildBusinessMethodIndexDisambiguatesCollidingMethodNamesInMergedGroup(t *testing.T) {
	makeValidate := func(loc, desc string) domain.BusinessMethod {
		return domain.BusinessMethod{
			Name:          "Validate",
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   desc,
			Usage:         desc,
			Type:          "domain",
			Function:      "func Validate() error",
			Prerequisites: "loaded invoice request",
			Returns:       "error when validation fails",
		}
	}

	methods := []domain.BusinessMethod{
		makeValidate("internal/logic/invoice/create/create.go:4", "invoice create precheck"),
		makeValidate("internal/logic/invoice/refund/refund.go:4", "invoice refund precheck"),
		makeValidate("internal/logic/invoice/void/void.go:4", "invoice void precheck"),
	}

	index := buildBusinessMethodIndex(methods, "en-US")
	require.Len(t, index.Groups, 1)
	grp := index.Groups[0]
	require.Equal(t, "internal/logic/invoice", grp.ID)
	require.Len(t, grp.Methods, 3)

	displayNames := []string{grp.Methods[0].DisplayName, grp.Methods[1].DisplayName, grp.Methods[2].DisplayName}
	require.Equal(t, []string{
		"Validate (create)",
		"Validate (refund)",
		"Validate (void)",
	}, displayNames)
	require.Equal(t, []string{
		"./business-methods/internal-logic-invoice.md#validate-create",
		"./business-methods/internal-logic-invoice.md#validate-refund",
		"./business-methods/internal-logic-invoice.md#validate-void",
	}, []string{grp.Methods[0].ReferencePath, grp.Methods[1].ReferencePath, grp.Methods[2].ReferencePath})
}

func TestBuildBusinessMethodIndexUsesStrictGFMAnchorsForUnderscoresDotsAndPointers(t *testing.T) {
	makeMethod := func(name, loc string) domain.BusinessMethod {
		return domain.BusinessMethod{
			Name:          name,
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   "executes " + name,
			Usage:         "when calling " + name,
			Type:          "domain",
			Function:      "func " + name + "() error",
			Prerequisites: "initialized state",
			Returns:       "error on failure",
		}
	}

	index := buildBusinessMethodIndex([]domain.BusinessMethod{
		makeMethod("Foo_Bar", "internal/service/api/foo.go:10"),
		makeMethod("pkg.Interface", "internal/service/api/iface.go:20"),
		makeMethod("(*Client).Call_V2", "internal/service/api/client.go:30"),
	}, "en-US")

	require.Len(t, index.Groups, 1)
	anchorByName := make(map[string]string, 3)
	for _, m := range index.Groups[0].Methods {
		anchorByName[m.Name] = m.ReferencePath
	}
	require.Equal(t, "./business-methods/internal-service-api.md#foo_bar", anchorByName["Foo_Bar"])
	require.Equal(t, "./business-methods/internal-service-api.md#pkginterface", anchorByName["pkg.Interface"])
	require.Equal(t, "./business-methods/internal-service-api.md#clientcall_v2", anchorByName["(*Client).Call_V2"])
}

func TestBuildBusinessMethodIndexReducesSingletonMicroFileRatioBelow15Percent(t *testing.T) {
	makeMethod := func(name, loc string) domain.BusinessMethod {
		return domain.BusinessMethod{
			Name:          name,
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   "executes " + name,
			Usage:         "when invoking " + name,
			Type:          "domain",
			Function:      "func " + name + "() error",
			Prerequisites: "validated context",
			Returns:       "error on failure",
		}
	}

	methods := []domain.BusinessMethod{
		// 2 个充实模块（>=3 入口），应保持独立分组。
		makeMethod("CreateOrder", "internal/logic/order/create.go:10"),
		makeMethod("CancelOrder", "internal/logic/order/cancel.go:20"),
		makeMethod("QueryOrder", "internal/logic/order/query.go:30"),
		makeMethod("DispatchEvent", "internal/logic/event/dispatch.go:10"),
		makeMethod("RetryEvent", "internal/logic/event/retry.go:20"),
		makeMethod("AckEvent", "internal/logic/event/ack.go:30"),

		// 同父域下多个被列入 KeyModules 的单函数/双函数叶子模块 -> 向上归并到 internal/logic。
		makeMethod("Validate", "internal/logic/audit/check.go:12"),
		makeMethod("Validate", "internal/logic/quota/check.go:15"),
		makeMethod("SyncLedger", "internal/logic/ledger/sync.go:18"),
		makeMethod("RotateToken", "internal/logic/token/rotate.go:22"),

		// 同父域下 4 个稀疏兄弟模块 -> 向上归并到 pkg（4 个方法收敛为 1 份文件）。
		makeMethod("SignPayload", "pkg/crypto_sign/sign.go:10"),
		makeMethod("VerifyPayload", "pkg/crypto_verify/verify.go:10"),
		makeMethod("FormatID", "pkg/idgen/id.go:10"),
		makeMethod("ParseClock", "pkg/clock/clock.go:10"),

		// 同顶层父域下仅 2 个同前缀稀疏兄弟模块 -> 触发同前缀归并（lib/crypto_sign + lib/crypto_verify -> lib/crypto）。
		makeMethod("EncryptBlock", "lib/crypto_encrypt/enc.go:10"),
		makeMethod("DecryptBlock", "lib/crypto_decrypt/dec.go:10"),

		// 跨无关顶层目录残余的零散单函数 -> 紧凑归并到 project 分组。
		makeMethod("RunMigration", "scripts/migrate/run.go:10"),
		makeMethod("DumpSchema", "tools/schema/dump.go:10"),
		makeMethod("LoadDefaults", "config/defaults/load.go:10"),
	}

	// 刻意将稀疏叶子也列入 KeyModules，验证不会把 1 函数叶子永久冻结为微文件。
	keyModules := []domain.ModuleInfo{
		{Path: "internal/logic/audit", Description: "audit module"},
		{Path: "internal/logic/quota", Description: "quota module"},
		{Path: "internal/logic/ledger", Description: "ledger module"},
		{Path: "internal/logic/token", Description: "token module"},
	}

	index := buildBusinessMethodIndex(methods, "en-US", keyModules...)
	require.Equal(t, len(methods), index.Total)

	singletonGroups := 0
	byID := make(map[string]businessMethodGroup, len(index.Groups))
	for _, g := range index.Groups {
		byID[g.ID] = g
		if len(g.Methods) == 1 {
			singletonGroups++
		}
		// 组内所有 ReferencePath 锚点必须严格唯一且非空。
		seenRefs := make(map[string]bool, len(g.Methods))
		for _, m := range g.Methods {
			require.NotEmpty(t, m.ReferencePath)
			require.False(t, seenRefs[m.ReferencePath], "duplicate anchor in group %s: %s", g.ID, m.ReferencePath)
			seenRefs[m.ReferencePath] = true
		}
	}

	ratio := float64(singletonGroups) / float64(len(index.Groups))
	require.Less(t, ratio, 0.15, "singleton micro-file ratio %.2f (%d/%d) must stay below 15%%", ratio, singletonGroups, len(index.Groups))
	require.Len(t, byID["internal/logic/order"].Methods, 3)
	require.Len(t, byID["internal/logic/event"].Methods, 3)
	require.Len(t, byID["internal/logic"].Methods, 4)
	require.Len(t, byID["pkg"].Methods, 4)
	require.Len(t, byID["lib/crypto"].Methods, 2)
	require.Len(t, byID["project"].Methods, 3)
}

func TestGroupBusinessPatternsByModuleUsesCollisionFreeStrictGFMAnchors(t *testing.T) {
	makePattern := func(id, name string) domain.Pattern {
		p := domain.NewPattern(id, name, domain.CategoryBusiness)
		p.ScopePath = "internal/service/billing"
		return *p
	}

	groups := groupBusinessPatternsByModule([]domain.Pattern{
		makePattern("p1", "Foo"),
		makePattern("p2", "Foo"),
		makePattern("p3", "Foo-1"),
		makePattern("p4", "Result<T>"),
		makePattern("p5", "pkg.Interface"),
	})
	require.Len(t, groups, 1)
	refs := make([]string, 0, len(groups[0].Items))
	for _, item := range groups[0].Items {
		refs = append(refs, item.ReferencePath)
	}
	// 按 Name 排序顺序为：Foo, Foo, Foo-1, Result<T>, pkg.Interface
	require.Equal(t, []string{
		"../modules/internal-service-billing.md#foo",
		"../modules/internal-service-billing.md#foo-1",
		"../modules/internal-service-billing.md#foo-1-1",
		"../modules/internal-service-billing.md#resultt",
		"../modules/internal-service-billing.md#pkginterface",
	}, refs)
}

func TestBuildBusinessMethodIndexFoldsIsolatedNonCoreRootSingletonsIntoProject(t *testing.T) {
	makeMethod := func(name, loc string) domain.BusinessMethod {
		return domain.BusinessMethod{
			Name:          name,
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   "executes " + name,
			Usage:         "when calling " + name,
			Type:          "domain",
			Function:      "func " + name + "() error",
			Prerequisites: "initialized context",
			Returns:       "error on failure",
		}
	}

	// 场景 1：2 个充实业务模块 + 1 个根目录孤立单文件（main.go） + 1 个顶层非核心单函数目录（scripts/seed.go）
	// + 1 个被声明为 KeyModules 的核心根模块（core/engine.go）。
	methods := []domain.BusinessMethod{
		makeMethod("CreateOrder", "internal/logic/order/create.go:10"),
		makeMethod("CancelOrder", "internal/logic/order/cancel.go:20"),
		makeMethod("QueryOrder", "internal/logic/order/query.go:30"),
		makeMethod("DispatchEvent", "internal/logic/event/dispatch.go:10"),
		makeMethod("RetryEvent", "internal/logic/event/retry.go:20"),
		makeMethod("AckEvent", "internal/logic/event/ack.go:30"),
		makeMethod("Bootstrap", "main.go:12"),
		makeMethod("SeedData", "scripts/seed.go:18"),
		makeMethod("StartEngine", "core/engine.go:25"),
	}
	index := buildBusinessMethodIndex(methods, "en-US", domain.ModuleInfo{
		Path:        "core",
		Description: "core runtime engine",
	})
	byID := make(map[string]businessMethodGroup, len(index.Groups))
	for _, g := range index.Groups {
		byID[g.ID] = g
	}
	require.Contains(t, byID, "project")
	require.Len(t, byID["project"].Methods, 2)
	require.NotContains(t, byID, "main")
	require.NotContains(t, byID, "scripts")
	require.Contains(t, byID, "core", "explicit KeyModules root module must not be folded away")

	// 场景 2：1 个充实业务模块 + 1 个根目录孤立单文件（version.go）-> version 平滑归入 project。
	twoGroupIndex := buildBusinessMethodIndex([]domain.BusinessMethod{
		makeMethod("CreateInvoice", "internal/service/billing/create.go:10"),
		makeMethod("VoidInvoice", "internal/service/billing/void.go:20"),
		makeMethod("RefundInvoice", "internal/service/billing/refund.go:30"),
		makeMethod("BuildVersion", "version.go:8"),
	}, "en-US")
	require.Len(t, twoGroupIndex.Groups, 2)
	twoByID := make(map[string]businessMethodGroup, 2)
	for _, g := range twoGroupIndex.Groups {
		twoByID[g.ID] = g
	}
	require.Contains(t, twoByID, "internal/service/billing")
	require.Contains(t, twoByID, "project")
	require.Len(t, twoByID["project"].Methods, 1)
	require.Equal(t, "BuildVersion", twoByID["project"].Methods[0].Name)
}
