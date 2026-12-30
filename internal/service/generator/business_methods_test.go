package generator

import (
	"fmt"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestReviewedBusinessMethodsDeduplicatesAndPrefersLineLocations(t *testing.T) {
	noLine := domain.BusinessMethod{
		Name:          "SyncWithinRoot",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/service/skilloutput/output.go"},
		Description:   "syncs staged output",
		Usage:         "reuse for skill writes",
		Function:      "func SyncWithinRoot() error",
		Prerequisites: "valid root",
		Returns:       "error",
	}
	withLine := noLine
	withLine.CodeLocation = domain.CodeLocation{CurrentLocation: "internal/service/skilloutput/output.go:26"}

	pat := *domain.NewPattern("p1", "SyncWithinRoot", domain.CategoryBusiness)
	pat.BusinessMethod = &noLine

	got := reviewedBusinessMethods([]domain.BusinessMethod{withLine}, []domain.Pattern{pat})
	require.Len(t, got, 1)
	require.Equal(t, "internal/service/skilloutput/output.go:26", got[0].DisplayLocation())
}

func TestBuildDirectoryOverview_AdaptiveCompressionAndMultiLanguage(t *testing.T) {
	nav := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "cmd/app/main.go", Language: "go"},
			{Path: "internal/service/a.go", Language: "go"},
			{Path: "internal/service/b.go", Language: "go"},
			{Path: "internal/agent/c.go", Language: "go"},
			{Path: "internal/domain/d.go", Language: "go"},
			{Path: "src/main/java/com/acme/order/OrderService.java", Language: "java"},
		},
	}
	methods := []domain.BusinessMethod{
		{
			Name:          "PlaceOrder",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "src/main/java/com/acme/order/OrderService.java:42"},
			Description:   "places customer order",
			Usage:         "reuse for order creation",
			Function:      "Order placeOrder(OrderReq req)",
			Prerequisites: "validated cart",
			Returns:       "created order",
		},
	}

	rows, hasCounts := buildDirectoryOverview(nav, nil, nil, methods, "en-US")
	require.True(t, hasCounts)
	require.NotEmpty(t, rows)

	byPath := make(map[string]directoryOverviewRow, len(rows))
	for _, r := range rows {
		byPath[r.Path] = r
	}
	// 单子目录链被自动压缩，主导目录 internal 展开一层
	require.Contains(t, byPath, "cmd/app")
	require.Contains(t, byPath, "internal/service")
	require.Contains(t, byPath, "src/main/java/com/acme/order")
	require.Contains(t, byPath["src/main/java/com/acme/order"].Summary, "PlaceOrder")
}

func TestSelectReusableEntries_CapsTop15DemotesTestHelpersAndOverflowsRemainder(t *testing.T) {
	methods := make([]domain.BusinessMethod, 0, 20)
	patterns := make([]domain.Pattern, 0, 20)
	for i := 1; i <= 19; i++ {
		dir := fmt.Sprintf("internal/mod%02d", (i%6)+1)
		loc := fmt.Sprintf("%s/entry_%02d.go:%d", dir, i, i*10)
		m := domain.BusinessMethod{
			Name:          fmt.Sprintf("Entry%02d", i),
			CodeLocation:  domain.CodeLocation{CurrentLocation: loc},
			Description:   fmt.Sprintf("handles flow %d", i),
			Usage:         fmt.Sprintf("Reuse Entry%02d instead of rewriting", i),
			Type:          "domain",
			Function:      fmt.Sprintf("func Entry%02d() error", i),
			Prerequisites: "initialized context",
			Returns:       "error on failure",
		}
		methods = append(methods, m)
		p := *domain.NewPattern(fmt.Sprintf("p-%02d", i), m.Name, domain.CategoryBusiness)
		p.BusinessMethod = &m
		p.Confidence = 0.8 + float64(i)*0.005
		p.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: fmt.Sprintf("%s/entry_%02d.go", dir, i), Line: i * 10}}
		patterns = append(patterns, p)
	}
	// 加入一个测试专用辅助入口，应被压低权重不挤占生产 Top 15
	testHelper := domain.BusinessMethod{
		Name:          "RegisterFactoryForTest",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/container/container.go:86"},
		Description:   "replaces factory in tests",
		Usage:         "test override",
		Function:      "func RegisterFactoryForTest()",
		Prerequisites: "test only",
		Returns:       "restore func",
	}
	methods = append(methods, testHelper)

	inlined, overflow, contracts, keys := selectReusableEntries(methods, patterns, &codegraph.Index{
		Nodes: []codegraph.Node{
			{Name: "Entry01", Path: "internal/mod02/entry_01.go", CrossFileInDegree: 12},
		},
	})
	require.Len(t, inlined, maxInlineReusableEntries)
	require.Len(t, overflow, 5)
	require.Len(t, contracts, 20)
	require.Len(t, keys, maxInlineReusableEntries)
	// 高跨文件入度入口应排在前面，测试辅助入口应落入 overflow
	require.Equal(t, "Entry01", inlined[0].Name)
	for _, entry := range inlined {
		require.NotEqual(t, "RegisterFactoryForTest", entry.Name)
	}
}

func TestSelectConstraintsAndPatterns_PrioritizesHardAndOperationalRiskAndSplitsOverflow(t *testing.T) {
	patterns := make([]domain.Pattern, 0, 12)
	for i := 1; i <= 10; i++ {
		p := *domain.NewPattern(fmt.Sprintf("biz-%02d", i), fmt.Sprintf("BusinessRule%02d", i), domain.CategoryBusiness)
		p.Description = fmt.Sprintf("Business invariant %d", i)
		p.ScopePath = fmt.Sprintf("internal/mod%02d", i)
		p.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: fmt.Sprintf("internal/mod%02d/file.go", i), Line: 10 + i}}
		patterns = append(patterns, p)
	}
	risk := *domain.NewPattern("risk-1", "Path Sandbox Containment", domain.CategoryError)
	risk.Description = "Must enforce CanonicalWithinRoot before writing files."
	risk.KnowledgeFlags = []string{domain.KnowledgeFlagOperationalRisk}
	risk.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/projectpath/projectpath.go", Line: 210}}
	patterns = append(patterns, risk)

	hard := *domain.NewPattern("hard-1", "No Direct Push", domain.CategoryStructure)
	hard.Source = domain.SourceUserDefined
	hard.Rule = "Never push without explicit user instruction."
	hard.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "AGENTS.md", Line: 1}}
	patterns = append(patterns, hard)

	inlined, expanded, groups, remaining := selectConstraintsAndPatterns(patterns, nil, nil, "en-US", true)
	require.Len(t, inlined, maxInlineConstraints)
	require.Len(t, expanded, len(patterns), "inlinedExpanded must preserve all scored patterns without 8-item truncation")
	require.Equal(t, 4, remaining)
	require.NotEmpty(t, groups)
	totalGrouped := 0
	for _, g := range groups {
		totalGrouped += len(g.Items)
	}
	require.Equal(t, len(patterns), totalGrouped, "constraints.md groups must keep all patterns without dropping top-8 items")
	// 硬约束与高风险 operational_risk 必须排在 Top 2
	require.Equal(t, "No Direct Push", inlined[0].Title)
	require.Equal(t, "Authoritative", inlined[0].Badge)
	require.Equal(t, "Path Sandbox Containment", inlined[1].Title)
	require.Equal(t, "High-Risk", inlined[1].Badge)
	require.Contains(t, inlined[1].Anchors, patternAnchor{Location: "internal/projectpath/projectpath.go:210"})
}
