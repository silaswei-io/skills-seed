package generator

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestYAMLTopicDenoisingBlocksDescBareIPDemoAndInactiveDeadDirs(t *testing.T) {
	profile := &domain.ProjectProfile{
		ProjectName: "pki-service",
		Language:    "go",
		KeyModules: []domain.ModuleInfo{
			{Name: "desc", Path: "desc"},
			{Name: "sqls", Path: "src/sqls"},
			{Name: "hello", Path: "plugins/hello"},
			{Name: "dead-legacy", Path: "src/modules/dead-legacy"},
			{Name: "orders copy", Path: "src/modules/orders copy"},
			{Name: "cert-audit", Path: "internal/logic/cert-audit"},
		},
	}
	pat := *domain.NewPattern("p1", "密码机多IP配置与OCSP证书吊销实时校验及状态聚合", domain.CategoryBusiness)
	pat.ScopePath = "internal/logic/cert-audit"
	pat.EvidenceLocations = []domain.PatternEvidenceLocation{
		{Path: "internal/logic/cert-audit/verify.go", Line: 15, Symbol: "VerifyRevocation", Kind: "function"},
	}

	topics := extractLearnedDomainTopics("pki-service", "go", profile, []domain.Pattern{pat}, 6)
	for _, noise := range []string{"desc", "sqls", "hello", "dead-legacy", "orders copy", "IP"} {
		require.NotContains(t, topics, noise, "noise or inactive dir %q must not leak into YAML topics", noise)
	}
	require.Contains(t, topics, "cert-audit")
	require.Contains(t, topics, "OCSP证书吊销实时校验")
}
