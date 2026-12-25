package generator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	profilestore "github.com/silaswei-io/skills-seed/internal/infra/storage/profile"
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
				AgentCfg:   config.AgentConfig{Engine: "codex"},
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
				AgentCfg:   config.AgentConfig{Engine: "codex"},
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
				AgentCfg:   config.AgentConfig{Engine: "codex"},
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
				AgentCfg:   config.AgentConfig{Engine: "codex"},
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
		AgentCfg:   config.AgentConfig{Engine: "codex"},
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
				AgentCfg:   config.AgentConfig{Engine: "codex"},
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
