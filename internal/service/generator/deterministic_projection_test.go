package generator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/boltdb"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/templates/skills"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestGenerateSkillsDeterministicIDLContractSummaryZeroLLM(t *testing.T) {
	idlIndex := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "proto/order/v1/order.proto", Language: "protobuf", Hash: "h1"},
			{Path: "api/openapi.yaml", Language: "openapi", Hash: "h2"},
			{Path: "schema/catalog.graphql", Language: "graphql", Hash: "h3"},
		},
		Nodes: []codegraph.Node{
			{ID: "idl:protobuf:proto/order/v1/order.proto:namespace:order.v1:1", Name: "order.v1", Kind: "namespace", ParentKind: "file", Path: "proto/order/v1/order.proto", Line: 1, Signature: "package order.v1", Exported: true},
			{ID: "idl:protobuf:proto/order/v1/order.proto:interface:OrderService:5", Name: "OrderService", Kind: "interface", ParentKind: "file", Path: "proto/order/v1/order.proto", Line: 5, Signature: "service OrderService", Exported: true},
			{ID: "idl:protobuf:proto/order/v1/order.proto:method:OrderService.CreateOrder:6", Name: "CreateOrder", Kind: "method", Parent: "OrderService", ParentKind: "interface", Path: "proto/order/v1/order.proto", Line: 6, Signature: "rpc CreateOrder(CreateOrderRequest) returns (CreateOrderResponse)", Exported: true},
			{ID: "idl:protobuf:proto/order/v1/order.proto:struct:CreateOrderRequest:12", Name: "CreateOrderRequest", Kind: "struct", ParentKind: "file", Path: "proto/order/v1/order.proto", Line: 12, Signature: "message CreateOrderRequest", Exported: true},
			{ID: "idl:openapi:api/openapi.yaml:route:listOrders:10", Name: "listOrders", Kind: "route", ParentKind: "file", Path: "api/openapi.yaml", Line: 10, Signature: "GET /v1/orders (listOrders)", Exported: true},
			{ID: "idl:openapi:api/openapi.yaml:struct:OrderItem:30", Name: "OrderItem", Kind: "struct", ParentKind: "file", Path: "api/openapi.yaml", Line: 30, Signature: "schema OrderItem", Exported: true},
			{ID: "idl:graphql:schema/catalog.graphql:struct:Query:1", Name: "Query", Kind: "struct", ParentKind: "file", Path: "schema/catalog.graphql", Line: 1, Signature: "type Query", Exported: true},
			{ID: "idl:graphql:schema/catalog.graphql:interface:Node:8", Name: "Node", Kind: "interface", ParentKind: "file", Path: "schema/catalog.graphql", Line: 8, Signature: "interface Node", Exported: true},
			{ID: "idl:graphql:schema/catalog.graphql:struct:Product:14", Name: "Product", Kind: "struct", ParentKind: "file", Path: "schema/catalog.graphql", Line: 14, Signature: "type Product", Exported: true},
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "commerce-api", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)

			out1 := filepath.Join(root, ".agents", "skills", "commerce-api-1")
			out2 := filepath.Join(root, ".agents", "skills", "commerce-api-2")
			opts := GenerateOptions{NavigationIndex: idlIndex, NavigationHash: "idl-hash"}
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), out1, opts))
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), out2, opts))

			idlDoc1 := readGeneratedFile(t, out1, "references", "idl-contracts.md")
			idlDoc2 := readGeneratedFile(t, out2, "references", "idl-contracts.md")
			require.Equal(t, idlDoc1, idlDoc2, "zero-LLM IDL summary must be strictly deterministic")

			require.Contains(t, idlDoc1, "proto/order/v1/order.proto")
			require.Contains(t, idlDoc1, "OrderService")
			require.Contains(t, idlDoc1, "rpc CreateOrder(CreateOrderRequest) returns (CreateOrderResponse)")
			require.Contains(t, idlDoc1, "CreateOrderRequest")
			require.Contains(t, idlDoc1, "GET /v1/orders (listOrders)")
			require.Contains(t, idlDoc1, "OrderItem")
			require.Contains(t, idlDoc1, "type Query")
			require.Contains(t, idlDoc1, "interface Node")
			require.Contains(t, idlDoc1, "Product")

			skillDoc := readGeneratedFile(t, out1, "SKILL.md")
			require.Contains(t, skillDoc, "./references/idl-contracts.md")
			assertNoBrokenMarkdownLinks(t, out1)
		})
	}
}

func TestGenerateSkillsZeroIndexedSymbolsHidesCodeGraphCommandsAndOmitsBusinessMethodsInOpenAIYAML(t *testing.T) {
	zeroSymbolIndex := &codegraph.Index{
		Files:     []codegraph.File{{Path: "deploy/config.yaml", Language: "yaml", Hash: "h1"}},
		Unindexed: []string{"scripts/bootstrap.sh", "scripts/healthcheck.sh"},
		AuthorityPaths: []string{
			"AGENTS.md",
		},
	}

	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# Ops Rules\n"), 0o644))
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "ops-scripts", Language: "shell", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "ops-scripts-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: zeroSymbolIndex,
				NavigationHash:  "zero-sym-hash",
			}))

			navDoc := readGeneratedFile(t, outDir, "references", "code-navigation.md")
			require.NotContains(t, navDoc, "skills-seed codegraph query")
			require.NotContains(t, navDoc, "skills-seed codegraph callers")
			require.NotContains(t, navDoc, "skills-seed codegraph trace")
			require.Contains(t, navDoc, "AGENTS.md")
			require.NoFileExists(t, filepath.Join(outDir, "references", "business-methods.md"))

			rawOpenAI := readGeneratedFile(t, outDir, "agents", "openai.yaml")
			var parsed map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(rawOpenAI), &parsed))
			iface, ok := parsed["interface"].(map[string]any)
			require.True(t, ok)
			defaultPrompt, _ := iface["default_prompt"].(string)
			shortDesc, _ := iface["short_description"].(string)
			require.NotContains(t, defaultPrompt, "能力入口")
			require.NotContains(t, defaultPrompt, "business-methods")
			require.NotContains(t, defaultPrompt, "capability entries")
			require.NotContains(t, defaultPrompt, "已学习的模式")
			require.NotContains(t, defaultPrompt, "learned project patterns")
			require.NotContains(t, shortDesc, "已学习约定")
			require.NotContains(t, shortDesc, "learned")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestGenerateSkillsIndexesRepoEngineeringAndTestingDocsAndDemotesStaleRootClaudeMD(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, content string) {
				p := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
				require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
			}

			write("AGENTS.md", "# Repository Agent Guidelines\n")
			// 过时的根 CLAUDE.md：引用多处已不存在的旧路径。
			write("CLAUDE.md", "# Legacy Architecture Notes\n\nMain entry is `legacy/cmd/server.go` and config loader lives at `old_pkg/config/loader.go`.\n")
			write("docs/architecture.md", "# Service Architecture Guide\n")
			write("docs/testing-guide.md", "# Integration Testing Guide\n")
			write("tests/README.md", "# End-to-End Test Suite\n")
			write("internal/billing/README.md", "# Billing Module Notes\n")
			write("internal/billing/service.go", "package billing\nfunc Settle() {}\n")

			navIndex := &codegraph.Index{
				Files:          []codegraph.File{{Path: "internal/billing/service.go", Language: "go", Hash: "h1"}},
				Nodes:          []codegraph.Node{{ID: "settle", Name: "Settle", Kind: "function", Path: "internal/billing/service.go", Line: 2, EndLine: 2, Exported: true}},
				AuthorityPaths: []string{"AGENTS.md", "CLAUDE.md"},
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "billing-svc", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "billing-svc-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: navIndex,
				NavigationHash:  "docs-hash",
			}))

			skillDoc := readGeneratedFile(t, outDir, "SKILL.md")
			require.Contains(t, skillDoc, "./references/project-docs.md")
			require.NotContains(t, skillDoc, "当前没有用户维护的验证工作流")
			require.NotContains(t, skillDoc, "No user-maintained validation workflow is available")

			docsIndex := readGeneratedFile(t, outDir, "references", "project-docs.md")
			require.Contains(t, docsIndex, "docs/architecture.md")
			require.Contains(t, docsIndex, "Service Architecture Guide")
			require.Contains(t, docsIndex, "docs/testing-guide.md")
			require.Contains(t, docsIndex, "Integration Testing Guide")
			require.Contains(t, docsIndex, "tests/README.md")
			require.Contains(t, docsIndex, "End-to-End Test Suite")
			require.Contains(t, docsIndex, "internal/billing/README.md")
			require.Contains(t, docsIndex, "Billing Module Notes")
			require.Contains(t, docsIndex, "CLAUDE.md")

			// 过时根 CLAUDE.md 已从权威原文入口降级，不出现在 code-navigation.md 的指令来源列表里；AGENTS.md 保持保留。
			navDoc := readGeneratedFile(t, outDir, "references", "code-navigation.md")
			require.Contains(t, navDoc, "AGENTS.md")
			require.NotContains(t, navDoc, "CLAUDE.md")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestGenerateSkillsSanitizesMarkdownHeadingLinksAndPassesAuditReadiness(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, content string) {
				p := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
				require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
			}

			write("README.md", "# ![Logo](./assets/logo.png) [Portal](./docs/missing.md) <img src=\"./icon.png\"/> `Console`\n")
			write("docs/guide.md", "# [![Build](./badge.svg)](./ci.md) **Deployment** Guide\n")
			write("tests/README.md", "# ![Test](./test-icon.png) End-to-End Verification\n")
			write("internal/app/main.go", "package app\nfunc Run() {}\n")

			navIndex := &codegraph.Index{
				Files: []codegraph.File{{Path: "internal/app/main.go", Language: "go", Hash: "h1"}},
				Nodes: []codegraph.Node{{ID: "run", Name: "Run", Kind: "function", Path: "internal/app/main.go", Line: 2, EndLine: 2, Exported: true}},
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "portal", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "portal-dev")

			// GenerateSkillsWithOptions 内置 AuditReadiness 链接审计；H1 中相对图片/链接被彻底剥离后必须直接通过。
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: navIndex,
				NavigationHash:  "heading-hash",
			}))

			docsIndex := readGeneratedFile(t, outDir, "references", "project-docs.md")
			require.Contains(t, docsIndex, "Logo Portal Console")
			require.Contains(t, docsIndex, "Build Deployment Guide")
			require.Contains(t, docsIndex, "Test End-to-End Verification")
			require.NotContains(t, docsIndex, "./assets/logo.png")
			require.NotContains(t, docsIndex, "./docs/missing.md")
			require.NotContains(t, docsIndex, "./badge.svg")
			require.NotContains(t, docsIndex, "<img")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestGenerateSkillsDoesNotFalseDemoteUpToDateRootClaudeMD(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}

	write("internal/billing/service.go", "package billing\nfunc Settle() {}\n")
	write("CLAUDE.md", `# Current Repo Instructions

- Standard packages: `+"`net/http`"+`, `+"`encoding/json`"+`, `+"`github.com/acme/repo/pkg/foo`"+`, `+"`gopkg.in/yaml.v3`"+`.
- Pipeline and methods: `+"`CI/CD`"+`, `+"`GET/POST`"+`, `+"`HTTP/2`"+`, updated on `+"`2026/12/25`"+`.
- Active source: `+"`internal/billing/service.go`"+`.

`+"```markdown\nExample stale reference inside fenced block: `nonexistent/legacy/server.go` and `removed/old_pkg/init.go`\n```"+`
`)

	navIndex := &codegraph.Index{
		Files:          []codegraph.File{{Path: "internal/billing/service.go", Language: "go", Hash: "h1"}},
		Nodes:          []codegraph.Node{{ID: "settle", Name: "Settle", Kind: "function", Path: "internal/billing/service.go", Line: 2, EndLine: 2, Exported: true}},
		AuthorityPaths: []string{"CLAUDE.md"},
	}
	profileRepo := &mocks.MockProjectProfileRepository{
		GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
	}
	cfg := &mocks.MockConfigReader{
		ProjectCfg: config.ProjectConfig{Name: "billing-svc", Language: "go", RootPath: root},
		SkillsCfg:  config.SkillsConfig{Target: "codex"},
	}
	svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", "en-US"), cfg, nil, nil)
	outDir := filepath.Join(root, ".agents", "skills", "billing-svc-dev")
	require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
		NavigationIndex: navIndex,
		NavigationHash:  "fresh-claude-hash",
	}))

	navDoc := readGeneratedFile(t, outDir, "references", "code-navigation.md")
	require.Contains(t, navDoc, "CLAUDE.md", "up-to-date CLAUDE.md with stdlib/enum/domain/fenced tokens must not be demoted")
	require.NoFileExists(t, filepath.Join(outDir, "references", "project-docs.md"))
}

func TestGenerateSkillsReportsOmittedCountWhenRepoDocsExceedCap(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, content string) {
				p := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
				require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
			}

			for i := 1; i <= maxRepoTestingDocs+3; i++ {
				write(fmt.Sprintf("tests/case-%02d.md", i), fmt.Sprintf("# Test Case %02d\n", i))
			}
			for i := 1; i <= maxRepoEngineeringDocs+4; i++ {
				write(fmt.Sprintf("docs/guide-%02d.md", i), fmt.Sprintf("# Guide %02d\n", i))
			}
			write("main.go", "package main\nfunc Main() {}\n")

			navIndex := &codegraph.Index{
				Files: []codegraph.File{{Path: "main.go", Language: "go", Hash: "h1"}},
				Nodes: []codegraph.Node{{ID: "main", Name: "Main", Kind: "function", Path: "main.go", Line: 2, EndLine: 2, Exported: true}},
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "doc-heavy", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "doc-heavy-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: navIndex,
				NavigationHash:  "doc-cap-hash",
			}))

			docsIndex := readGeneratedFile(t, outDir, "references", "project-docs.md")
			if locale == "zh-CN" {
				require.Contains(t, docsIndex, "其余 3 篇测试与验证文档已省略")
				require.Contains(t, docsIndex, "其余 4 篇工程与模块文档已省略")
			} else {
				require.Contains(t, docsIndex, "3 additional testing and verification docs omitted")
				require.Contains(t, docsIndex, "4 additional engineering and module docs omitted")
			}
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestGenerateSkillsSynchronouslyDemotesStaleRootClaudeMDFromCodeNavigationAndProjectSpec(t *testing.T) {
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			write := func(rel, content string) {
				p := filepath.Join(root, filepath.FromSlash(rel))
				require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
				require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
			}

			write("AGENTS.md", "# Repository Guidelines\n\nFollow unit test gates.\n")
			// 含 2 段目录引用与 ./ 前缀及 markdown 链接的过时根 CLAUDE.md。
			write("CLAUDE.md", "# Outdated Guide\n\nLegacy layout: `internal/old_svc`, `./removed_entry.go`, and [Old Docs](docs/obsolete/guide.md).\n")
			write("internal/active/service.go", "package active\nfunc Serve() {}\n")

			revision, err := analyzer.EngineeringKnowledgeRevisionWithExcludes(root, nil)
			require.NoError(t, err)
			tracker, err := boltdb.NewPatternRepository(filepath.Join(t.TempDir(), "store.db"))
			require.NoError(t, err)
			defer tracker.Close()

			navIndex := &codegraph.Index{
				Files:          []codegraph.File{{Path: "internal/active/service.go", Language: "go", Hash: "h1"}},
				Nodes:          []codegraph.Node{{ID: "serve", Name: "Serve", Kind: "function", Path: "internal/active/service.go", Line: 2, EndLine: 2, Exported: true}},
				AuthorityPaths: []string{"AGENTS.md", "./CLAUDE.md"},
			}
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) {
					return &domain.ProjectProfile{
						ProjectName:       "payment-svc",
						Language:          "go",
						Summary:           "Payment processing service",
						AuthorityRevision: revision,
						EngineeringRules: []domain.EngineeringRule{
							{Title: "Tests", Rule: "Follow unit test gates.", Source: "AGENTS.md", Evidence: []string{"AGENTS.md"}},
						},
						AuthorityCoverage: []domain.AuthorityCoverage{
							{Source: "AGENTS.md"},
						},
					}, nil
				},
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "payment-svc", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, tracker, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "payment-svc-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: navIndex,
				NavigationHash:  "sync-demote-hash",
				FileChanges: &fileanalysis.FileChanges{
					PreviousAnalyzedCount: 1,
					Unchanged:             []string{"internal/active/service.go"},
				},
			}))

			navDoc := readGeneratedFile(t, outDir, "references", "code-navigation.md")
			require.Contains(t, navDoc, "AGENTS.md")
			require.NotContains(t, navDoc, "CLAUDE.md")

			specDoc := readGeneratedFile(t, outDir, "references", "project-spec.md")
			require.Contains(t, specDoc, "AGENTS.md")
			require.NotContains(t, specDoc, "CLAUDE.md")

			docsIndex := readGeneratedFile(t, outDir, "references", "project-docs.md")
			require.Contains(t, docsIndex, "CLAUDE.md")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestBuildIDLContractSummaryExcludesThirdPartySeparatesRefDocsAndDeduplicatesDerivedSwagger(t *testing.T) {
	idlIndex := &codegraph.Index{
		Files: []codegraph.File{
			// 第三方/测试夹具：必须永久排除。
			{Path: "third_party/google/api/annotations.proto", Language: "protobuf"},
			{Path: "vendor/acme/v1/ext.proto", Language: "protobuf"},
			{Path: "node_modules/pkg/openapi.json", Language: "openapi"},
			{Path: "testdata/mock.proto", Language: "protobuf"},
			// 参考文档目录下的外部 swagger：有现役契约时必须与现役分离，不计入总数。
			{Path: "docs/partner-api.swagger.json", Language: "openapi"},
			{Path: "doc/legacy/external.yaml", Language: "openapi"},
			// 仓内现役 .proto 契约。
			{Path: "desc/proto/order.proto", Language: "protobuf"},
			// 派生单服务 swagger 与聚合 all.swagger.json（重复同一组 RPC/路由）。
			{Path: "desc/swagger/order.swagger.json", Language: "openapi"},
			{Path: "desc/swagger/all.swagger.json", Language: "openapi"},
			// 独立手写 REST OpenAPI（不与 .proto 重叠，应保留）。
			{Path: "api/health.yaml", Language: "openapi"},
		},
		Nodes: []codegraph.Node{
			// third_party / vendor / node_modules / testdata
			{ID: "idl:protobuf:third_party/google/api/annotations.proto:struct:HttpRule:1", Name: "HttpRule", Kind: "struct", ParentKind: "file", Path: "third_party/google/api/annotations.proto", Line: 1},
			{ID: "idl:protobuf:vendor/acme/v1/ext.proto:interface:ExtSvc:1", Name: "ExtSvc", Kind: "interface", ParentKind: "file", Path: "vendor/acme/v1/ext.proto", Line: 1},
			{ID: "idl:protobuf:vendor/acme/v1/ext.proto:method:ExtSvc.Ping:2", Name: "Ping", Kind: "method", Parent: "ExtSvc", ParentKind: "interface", Path: "vendor/acme/v1/ext.proto", Line: 2},
			{ID: "idl:openapi:node_modules/pkg/openapi.json:route:pkgOp:1", Name: "pkgOp", Kind: "route", ParentKind: "file", Path: "node_modules/pkg/openapi.json", Line: 1, Signature: "GET /pkg (pkgOp)"},
			{ID: "idl:protobuf:testdata/mock.proto:struct:MockMsg:1", Name: "MockMsg", Kind: "struct", ParentKind: "file", Path: "testdata/mock.proto", Line: 1},

			// docs / doc 外部参考 swagger
			{ID: "idl:openapi:docs/partner-api.swagger.json:route:partnerSync:5", Name: "partnerSync", Kind: "route", ParentKind: "file", Path: "docs/partner-api.swagger.json", Line: 5, Signature: "POST /partner/sync (partnerSync)"},
			{ID: "idl:openapi:doc/legacy/external.yaml:route:oldHook:3", Name: "oldHook", Kind: "route", ParentKind: "file", Path: "doc/legacy/external.yaml", Line: 3, Signature: "GET /legacy/hook (oldHook)"},

			// 现役 order.proto: 1 service, 2 RPCs, 2 top types
			{ID: "idl:protobuf:desc/proto/order.proto:namespace:order.v1:1", Name: "order.v1", Kind: "namespace", ParentKind: "file", Path: "desc/proto/order.proto", Line: 1},
			{ID: "idl:protobuf:desc/proto/order.proto:interface:OrderService:5", Name: "OrderService", Kind: "interface", ParentKind: "file", Path: "desc/proto/order.proto", Line: 5},
			{ID: "idl:protobuf:desc/proto/order.proto:method:OrderService.CreateOrder:6", Name: "CreateOrder", Kind: "method", Parent: "OrderService", ParentKind: "interface", Path: "desc/proto/order.proto", Line: 6, Signature: "rpc CreateOrder(CreateOrderReq) returns (CreateOrderResp)"},
			{ID: "idl:protobuf:desc/proto/order.proto:method:OrderService.GetOrder:7", Name: "GetOrder", Kind: "method", Parent: "OrderService", ParentKind: "interface", Path: "desc/proto/order.proto", Line: 7, Signature: "rpc GetOrder(GetOrderReq) returns (GetOrderResp)"},
			{ID: "idl:protobuf:desc/proto/order.proto:struct:CreateOrderReq:12", Name: "CreateOrderReq", Kind: "struct", ParentKind: "file", Path: "desc/proto/order.proto", Line: 12},
			{ID: "idl:protobuf:desc/proto/order.proto:struct:GetOrderReq:20", Name: "GetOrderReq", Kind: "struct", ParentKind: "file", Path: "desc/proto/order.proto", Line: 20},

			// 派生单服务 order.swagger.json（与 order.proto 完全同源）
			{ID: "idl:openapi:desc/swagger/order.swagger.json:route:OrderService_CreateOrder:10", Name: "OrderService_CreateOrder", Kind: "route", ParentKind: "file", Path: "desc/swagger/order.swagger.json", Line: 10, Signature: "POST /v1/orders (OrderService_CreateOrder)"},
			{ID: "idl:openapi:desc/swagger/order.swagger.json:route:OrderService_GetOrder:20", Name: "OrderService_GetOrder", Kind: "route", ParentKind: "file", Path: "desc/swagger/order.swagger.json", Line: 20, Signature: "GET /v1/orders/{id} (OrderService_GetOrder)"},
			{ID: "idl:openapi:desc/swagger/order.swagger.json:struct:CreateOrderReq:40", Name: "CreateOrderReq", Kind: "struct", ParentKind: "file", Path: "desc/swagger/order.swagger.json", Line: 40},

			// 聚合 all.swagger.json（重复包含上述路由 + 独立 health 路由）
			{ID: "idl:openapi:desc/swagger/all.swagger.json:route:POST:/v1/orders:10", Name: "POST:/v1/orders", Kind: "route", ParentKind: "file", Path: "desc/swagger/all.swagger.json", Line: 10, Signature: "POST /v1/orders"},
			{ID: "idl:openapi:desc/swagger/all.swagger.json:route:GET:/v1/orders/{id}:20", Name: "GET:/v1/orders/{id}", Kind: "route", ParentKind: "file", Path: "desc/swagger/all.swagger.json", Line: 20, Signature: "GET /v1/orders/{id}"},
			{ID: "idl:openapi:desc/swagger/all.swagger.json:route:GET:/v1/health:30", Name: "GET:/v1/health", Kind: "route", ParentKind: "file", Path: "desc/swagger/all.swagger.json", Line: 30, Signature: "GET /v1/health"},

			// 独立手写 api/health.yaml（优先于聚合 all.swagger.json 保留）
			{ID: "idl:openapi:api/health.yaml:route:healthCheck:5", Name: "healthCheck", Kind: "route", ParentKind: "file", Path: "api/health.yaml", Line: 5, Signature: "GET /v1/health (healthCheck)"},
			{ID: "idl:openapi:api/health.yaml:struct:HealthStatus:20", Name: "HealthStatus", Kind: "struct", ParentKind: "file", Path: "api/health.yaml", Line: 20},
		},
	}

	summary := buildIDLContractSummary(idlIndex)
	// 仅保留 order.proto + api/health.yaml（2 个现役文件、1 个 service、3 个去重操作、3 个唯一顶层类型）。
	require.Equal(t, 2, summary.TotalFiles)
	require.Equal(t, 1, summary.ServiceCount)
	require.Equal(t, 3, summary.OperationCount)
	require.Equal(t, 3, summary.TypeCount)
	require.Equal(t, 2, summary.DeduplicatedFiles)
	require.Equal(t, []string{"doc/legacy/external.yaml", "docs/partner-api.swagger.json"}, summary.ExternalReferenceDocs)

	// 端到端验证中英模板渲染隔离外部参考且零第三方残留。
	for _, locale := range []string{"zh-CN", "en-US"} {
		t.Run(locale, func(t *testing.T) {
			root := t.TempDir()
			profileRepo := &mocks.MockProjectProfileRepository{
				GetFn: func(context.Context) (*domain.ProjectProfile, error) { return nil, profilestore.ErrProfileNotFound },
			}
			cfg := &mocks.MockConfigReader{
				ProjectCfg: config.ProjectConfig{Name: "order-svc", Language: "go", RootPath: root},
				SkillsCfg:  config.SkillsConfig{Target: "codex"},
			}
			svc := NewGeneratorService(&mocks.MockPatternRepository{}, nil, profileRepo, skills.NewLoaderForAgent("codex", locale), cfg, nil, nil)
			outDir := filepath.Join(root, ".agents", "skills", "order-svc-dev")
			require.NoError(t, svc.GenerateSkillsWithOptions(context.Background(), outDir, GenerateOptions{
				NavigationIndex: idlIndex,
				NavigationHash:  "idl-dedup-hash",
			}))

			idlDoc := readGeneratedFile(t, outDir, "references", "idl-contracts.md")
			require.Contains(t, idlDoc, "desc/proto/order.proto")
			require.Contains(t, idlDoc, "api/health.yaml")
			require.NotContains(t, idlDoc, "third_party/")
			require.NotContains(t, idlDoc, "vendor/")
			require.NotContains(t, idlDoc, "node_modules/")
			require.NotContains(t, idlDoc, "testdata/")
			require.NotContains(t, idlDoc, "desc/swagger/order.swagger.json")
			require.NotContains(t, idlDoc, "desc/swagger/all.swagger.json")
			// docs/ 外部参考仅出现在独立隔离说明区。
			require.Contains(t, idlDoc, "docs/partner-api.swagger.json")
			require.NotContains(t, idlDoc, "POST /partner/sync")
			assertNoBrokenMarkdownLinks(t, outDir)
		})
	}
}

func TestDiscoverRepoDocsPrioritizesShallowReadmesAndNewerDirsOrMtimeWhenTruncating(t *testing.T) {
	root := t.TempDir()
	baseTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	writeWithTime := func(rel, content string, mod time.Time) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
		require.NoError(t, os.Chtimes(p, mod, mod))
	}

	// 写入 35 篇较旧目录/较早 mtime 的文档（超过 30 篇上限）。
	for i := 1; i <= 35; i++ {
		writeWithTime(fmt.Sprintf("docs/2023/legacy-%02d.md", i), fmt.Sprintf("# Legacy %02d\n", i), baseTime)
	}
	// 同克隆时间下，较新版本目录应优先于旧版本目录。
	writeWithTime("docs/v1.0/arch.md", "# V1 Arch\n", baseTime.Add(2*time.Hour))
	writeWithTime("docs/v2.2/arch.md", "# V2.2 Arch\n", baseTime.Add(2*time.Hour))
	// 明显更新 mtime 的活跃文档应优先保留。
	writeWithTime("docs/zeta-fresh.md", "# Fresh Guide\n", baseTime.Add(48*time.Hour))
	// 根 README、docs/README 与浅层模块 README 无论 mtime 多早都必须优先保留，绝不被截断。
	writeWithTime("README.md", "# Repo Root\n", baseTime.Add(-24*time.Hour))
	writeWithTime("docs/README.md", "# Docs Index\n", baseTime.Add(-24*time.Hour))
	writeWithTime("internal/billing/README.md", "# Billing Module\n", baseTime.Add(-24*time.Hour))

	got := discoverRepoDocs(root, nil)
	require.Len(t, got.EngineeringDocs, maxRepoEngineeringDocs)
	require.Greater(t, got.OmittedEngineeringDocs, 0)

	paths := make([]string, 0, len(got.EngineeringDocs))
	indexOf := make(map[string]int, len(got.EngineeringDocs))
	for i, d := range got.EngineeringDocs {
		paths = append(paths, d.Path)
		indexOf[d.Path] = i
	}
	require.Equal(t, "README.md", paths[0], "root README must rank first")
	require.Contains(t, indexOf, "docs/README.md")
	require.Contains(t, indexOf, "internal/billing/README.md")
	require.Contains(t, indexOf, "docs/zeta-fresh.md")
	require.Contains(t, indexOf, "docs/v2.2/arch.md")
	require.Less(t, indexOf["docs/v2.2/arch.md"], indexOf["docs/v1.0/arch.md"], "newer version directory must outrank older version directory")
	require.Less(t, indexOf["docs/zeta-fresh.md"], indexOf["docs/v2.2/arch.md"], "fresher mtime must outrank older mtime")
}

func TestBuildIDLContractSummaryPreservesDistinctProtoPackagesAndDoesNotFalseKillUnrelatedSwagger(t *testing.T) {
	idlIndex := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "proto/v1/health.proto", Language: "protobuf"},
			{Path: "proto/v2/health.proto", Language: "protobuf"},
			{Path: "proto/order.proto", Language: "protobuf"},
			{Path: "swagger/order.swagger.json", Language: "openapi"},
			{Path: "swagger/billing.swagger.json", Language: "openapi"},
		},
		Nodes: []codegraph.Node{
			// acme.v1 HealthService.Check 与 acme.v2 HealthService.Check 属于不同 package，必须独立保留。
			{ID: "idl:protobuf:proto/v1/health.proto:namespace:acme.v1:1", Name: "acme.v1", Kind: "namespace", ParentKind: "file", Path: "proto/v1/health.proto", Line: 1},
			{ID: "idl:protobuf:proto/v1/health.proto:interface:HealthService:3", Name: "HealthService", Kind: "interface", ParentKind: "file", Path: "proto/v1/health.proto", Line: 3},
			{ID: "idl:protobuf:proto/v1/health.proto:method:HealthService.Check:4", Name: "Check", Kind: "method", Parent: "HealthService", ParentKind: "interface", Path: "proto/v1/health.proto", Line: 4, Signature: "rpc Check(CheckReq) returns (CheckResp)"},

			{ID: "idl:protobuf:proto/v2/health.proto:namespace:acme.v2:1", Name: "acme.v2", Kind: "namespace", ParentKind: "file", Path: "proto/v2/health.proto", Line: 1},
			{ID: "idl:protobuf:proto/v2/health.proto:interface:HealthService:3", Name: "HealthService", Kind: "interface", ParentKind: "file", Path: "proto/v2/health.proto", Line: 3},
			{ID: "idl:protobuf:proto/v2/health.proto:method:HealthService.Check:4", Name: "Check", Kind: "method", Parent: "HealthService", ParentKind: "interface", Path: "proto/v2/health.proto", Line: 4, Signature: "rpc Check(CheckV2Req) returns (CheckV2Resp)"},

			// order.proto 定义 OrderService.List
			{ID: "idl:protobuf:proto/order.proto:namespace:order.v1:1", Name: "order.v1", Kind: "namespace", ParentKind: "file", Path: "proto/order.proto", Line: 1},
			{ID: "idl:protobuf:proto/order.proto:interface:OrderService:3", Name: "OrderService", Kind: "interface", ParentKind: "file", Path: "proto/order.proto", Line: 3},
			{ID: "idl:protobuf:proto/order.proto:method:OrderService.List:4", Name: "List", Kind: "method", Parent: "OrderService", ParentKind: "interface", Path: "proto/order.proto", Line: 4, Signature: "rpc List(ListOrdersReq) returns (ListOrdersResp)"},

			// 同 stem 的 order.swagger.json（operationId 裸名 List）应被识别为 order.proto 派生并去重。
			{ID: "idl:openapi:swagger/order.swagger.json:route:List:10", Name: "List", Kind: "route", ParentKind: "file", Path: "swagger/order.swagger.json", Line: 10, Signature: "GET /v1/orders (List)"},

			// 无关的 billing.swagger.json（operationId 同样叫 List）绝不能被 order.proto 的 OrderService.List 误杀。
			{ID: "idl:openapi:swagger/billing.swagger.json:route:List:10", Name: "List", Kind: "route", ParentKind: "file", Path: "swagger/billing.swagger.json", Line: 10, Signature: "GET /v1/billing (List)"},
		},
	}

	summary := buildIDLContractSummary(idlIndex)
	require.Equal(t, 4, summary.TotalFiles, "v1/health.proto, v2/health.proto, order.proto, and billing.swagger.json must all be preserved")
	require.Equal(t, 3, summary.ServiceCount)
	require.Equal(t, 4, summary.OperationCount)
	require.Equal(t, 1, summary.DeduplicatedFiles, "only same-stem order.swagger.json should be deduplicated")

	var keptPaths []string
	for _, g := range summary.Groups {
		for _, f := range g.Files {
			keptPaths = append(keptPaths, f.Path)
		}
	}
	require.Contains(t, keptPaths, "proto/v1/health.proto")
	require.Contains(t, keptPaths, "proto/v2/health.proto")
	require.Contains(t, keptPaths, "proto/order.proto")
	require.Contains(t, keptPaths, "swagger/billing.swagger.json")
	require.NotContains(t, keptPaths, "swagger/order.swagger.json")
}
