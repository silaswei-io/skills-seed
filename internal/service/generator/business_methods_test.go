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
