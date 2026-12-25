package knowledge

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestGroupsSeparateUserRulesAndReusableSolutions(t *testing.T) {
	solution := domain.NewPattern("existing-capability", "Existing Capability", domain.CategoryBusiness)
	solution.Source = domain.SourceLearnedCurrent
	solution.SetDescription("The existing entry implements the capability within a verified boundary.")
	solution.SetRule("Inspect and prefer ExistingEntry; extend only when its boundary does not fit.")
	solution.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "src/capability.ext", Line: 10, Symbol: "ExistingEntry", Kind: "function", Confidence: 0.89},
	}

	rule := domain.NewPattern("maintained-rule", "Maintained Rule", domain.CategoryStructure)
	rule.Source = domain.SourceUserDefined
	rule.SetRule("Preserve the maintained project boundary.")
	rule.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "src/boundary.ext", Line: 5, Symbol: "Boundary", Kind: "type", Confidence: 0.92},
	}

	groups := ClaimGroups([]domain.Pattern{*solution, *rule}, "zh-CN")

	require.Len(t, groups, 2)
	require.Equal(t, "用户规则", groups[0].Title)
	require.Len(t, groups[0].Claims, 1)
	require.Equal(t, ClaimStrengthRule, groups[0].Claims[0].Strength)
	require.Equal(t, rule.Rule, groups[0].Claims[0].Text)

	require.Equal(t, "可复用解决方案", groups[1].Title)
	require.Len(t, groups[1].Claims, 1)
	require.Equal(t, ClaimStrengthSolution, groups[1].Claims[0].Strength)
	require.Equal(t, solution.Description, groups[1].Claims[0].Text)
	require.Equal(t, []string{"src/capability.ext:10 - ExistingEntry"}, groups[1].Claims[0].Locations)
}

func TestFromPatternKeepsUnverifiedContentAsObservation(t *testing.T) {
	pattern := domain.NewPattern("unverified", "Unverified", domain.CategoryAPI)
	pattern.Description = "A possible local behavior."
	pattern.Rule = "Prefer a presumed entry."
	pattern.ScopePath = "src/component"

	item := ClaimFromPattern(*pattern, "en-US")

	require.Equal(t, ClaimStrengthObservation, item.Strength)
	require.Equal(t, pattern.Description, item.Text)
	require.Equal(t, "src/component", item.Scope)
	require.NotEmpty(t, item.Usage)
}

func TestClaimFromPatternDeduplicatesSameLocationAndSymbolPreferringDescription(t *testing.T) {
	pattern := domain.NewPattern("aggregate-store", "Aggregate Store Builder", domain.CategoryDatabase)
	pattern.Source = domain.SourceLearnedCurrent
	pattern.SetDescription("Constructs the aggregate store bundle from a shared database connection.")
	pattern.BusinessMethod = &domain.BusinessMethod{
		Name:          "NewStore",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/store/store.go:54"},
		Description:   "initializes table repositories under a single store handle",
		Usage:         "service bootstrap",
		Function:      "func NewStore(conn DBConn) *Store",
		Prerequisites: "active database connection pool",
		Returns:       "initialized Store pointer",
	}
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "./internal/store/store.go", Line: 54, Symbol: "NewStore", Kind: "function", Description: ""},
		{Path: "internal/store/orders.go", Line: 24, Symbol: "NewOrderRepo", Kind: "function", Description: ""},
		{Path: "internal/store/orders.go", Line: 24, Symbol: "NewOrderRepo", Kind: "function", Description: "constructs order repository"},
	}

	claim := ClaimFromPattern(*pattern, "en-US")

	require.Equal(t, []string{
		"internal/store/store.go:54 - NewStore: initializes table repositories under a single store handle",
		"internal/store/orders.go:24 - NewOrderRepo: constructs order repository",
	}, claim.Locations)
}

func TestClaimFromPatternUpgradesBareLocationWhenSymbolMatchesSameLine(t *testing.T) {
	pattern := domain.NewPattern("retry-backoff", "Retry Backoff", domain.CategoryUtils)
	pattern.Source = domain.SourceLearnedCurrent
	pattern.SetDescription("Applies bounded exponential backoff for transient transport errors.")
	pattern.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "pkg/retry/backoff.go", Line: 18},
		{Path: "pkg/retry/backoff.go", Line: 18, Symbol: "NextDelay", Description: "computes next retry delay"},
	}

	claim := ClaimFromPattern(*pattern, "zh-CN")

	require.Equal(t, []string{
		"pkg/retry/backoff.go:18 - NextDelay: computes next retry delay",
	}, claim.Locations)
}
