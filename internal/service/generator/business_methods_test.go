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
