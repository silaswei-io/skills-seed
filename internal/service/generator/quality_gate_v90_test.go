package generator

import (
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/stretchr/testify/require"
)

func TestBusinessMethodHeadingDeduplicationChineseAndEnglish(t *testing.T) {
	methods := []domain.BusinessMethod{
		{
			Name:          "Bootstrap",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "main.go:10"},
			Description:   "starts application server",
			Usage:         "process startup",
			Function:      "func Bootstrap() error",
			Prerequisites: "loaded config",
			Returns:       "startup error",
		},
		{
			Name:          "IssueToken",
			CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/auth/token.go:22"},
			Description:   "issues signed token",
			Usage:         "login flow",
			Function:      "func IssueToken() string",
			Prerequisites: "valid credentials",
			Returns:       "signed token",
		},
	}

	// 中文模板：项目级分组不再拼出 "# 项目级能力入口 能力入口"
	zhIdx := buildBusinessMethodIndex(methods, "zh-CN")
	zhLoader := skills.NewLoaderForAgent("agent", "zh-CN")
	for _, grp := range zhIdx.Groups {
		rendered, err := zhLoader.RenderRelative("project/references/business-method-detail", struct {
			Group             businessMethodGroup
			CodeFenceLanguage string
		}{Group: grp, CodeFenceLanguage: "go"})
		require.NoError(t, err)
		if grp.ID == "project" {
			require.Contains(t, rendered, "# 项目级能力入口\n")
			require.NotContains(t, rendered, "项目级能力入口 能力入口")
		} else {
			require.Contains(t, rendered, " 能力入口\n")
			require.NotContains(t, rendered, "能力入口 能力入口")
		}
	}

	// 英文模板：项目级分组不再拼出 "# Project-Level Capability Entries Capability Entries"
	enIdx := buildBusinessMethodIndex(methods, "en-US")
	enLoader := skills.NewLoaderForAgent("agent", "en-US")
	for _, grp := range enIdx.Groups {
		rendered, err := enLoader.RenderRelative("project/references/business-method-detail", struct {
			Group             businessMethodGroup
			CodeFenceLanguage string
		}{Group: grp, CodeFenceLanguage: "go"})
		require.NoError(t, err)
		if grp.ID == "project" {
			require.Contains(t, rendered, "# Project-Level Capability Entries\n")
			require.NotContains(t, rendered, "Capability Entries Capability Entries")
		} else {
			require.Contains(t, rendered, " Capability Entries\n")
			require.NotContains(t, rendered, "Capability Entries Capability Entries")
		}
	}

	// 通用去重边界：对 "Entry Points" 等常见等价后缀同样不叠字。
	require.Equal(t, "Core Entry Points", formatGroupHeadingWithSuffix("Core Entry Points", "Entry Points"))
	require.Equal(t, "Auth Capability Entries", formatGroupHeadingWithSuffix("Auth", "Capability Entries"))
	require.Equal(t, "核心模块 能力入口", formatGroupHeadingWithSuffix("核心模块", "能力入口"))
}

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
