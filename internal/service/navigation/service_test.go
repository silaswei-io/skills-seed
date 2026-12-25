package navigation

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/stretchr/testify/require"
)

func TestRefreshWithDetailsFiltersGeneratedAndTestFilesAndDropsFileImportNodes(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}

	write("AGENTS.md", "# Rules\n")
	write("service.go", "package demo\nimport \"fmt\"\nfunc Run() { fmt.Println(\"ok\") }\n")
	write("service_gen.go", "package demo\nfunc GeneratedNoise() {}\n")
	write("api.pb.go", "package demo\nfunc ProtoNoise() {}\n")
	write("mock_service.go", "package demo\nfunc MockNoise() {}\n")
	write("service_test.go", "package demo\nfunc TestNoise() {}\n")
	write("types.d.ts", "export interface AmbientNoise { id: string }\n")

	cfgRepo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	res, err := RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)
	require.True(t, res.Changed)
	require.Nil(t, res.Previous)
	require.NotEmpty(t, res.Hash)

	diskHash, err := Hash(root)
	require.NoError(t, err)
	require.Equal(t, res.Hash, diskHash)

	require.Len(t, res.Index.Files, 1)
	require.Equal(t, "service.go", res.Index.Files[0].Path)
	require.Equal(t, []string{"AGENTS.md"}, res.Index.AuthorityPaths)

	for _, node := range res.Index.Nodes {
		require.NotEqual(t, "file", node.Kind)
		require.NotEqual(t, "import", node.Kind)
		require.NotContains(t, []string{"GeneratedNoise", "ProtoNoise", "MockNoise", "TestNoise", "AmbientNoise"}, node.Name)
	}

	res2, err := RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)
	require.False(t, res2.Changed)
	require.NotNil(t, res2.Previous)
	require.Equal(t, res.Hash, res2.Hash)
}

func TestRefreshDetectsAuthorityRevisionChangeAndPopulatesPreviousSnapshot(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# v1 authority\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\nfunc Boot() {}\n"), 0o644))

	cfgRepo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "en-US")
	require.NoError(t, err)

	idx1, changed1, err := Refresh(context.Background(), cfgRepo, root)
	require.NoError(t, err)
	require.True(t, changed1)
	require.NotNil(t, idx1)
	hash1, err := Hash(root)
	require.NoError(t, err)

	// 源码未改，仅修改权威文件 AGENTS.md：必须触发 AuthorityRevision 变化并原子更新 navigation.json。
	require.NoError(t, os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("# v2 updated authority rule\n"), 0o644))
	res2, err := RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)
	require.True(t, res2.Changed)
	require.NotEqual(t, hash1, res2.Hash)
	require.NotNil(t, res2.Previous)
	require.Len(t, res2.Previous.Files, 1)

	diskHash2, err := Hash(root)
	require.NoError(t, err)
	require.Equal(t, res2.Hash, diskHash2)
}

func TestRefreshRecoversFromCorruptedSnapshotAndExcludesWorkspaceChildAuthorities(t *testing.T) {
	root := t.TempDir()
	_, err := Hash(root)
	require.Error(t, err, "Hash should fail when navigation.json does not exist yet")

	require.NoError(t, os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# Root rule\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "app.go"), []byte("package app\nfunc Serve() {}\n"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "child-svc"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "child-svc", "AGENTS.md"), []byte("# Child rule\n"), 0o644))

	cfgRepo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "zh-CN")
	require.NoError(t, err)
	cfg := cfgRepo.Get()
	cfg.Project.Mode = domain.ModeWorkspace
	cfg.Project.RootPath = root
	cfg.Workspace.Projects = []config.WorkspaceProjectConfig{
		{ID: "child-svc", Path: "child-svc", Type: "backend", Language: "go"},
	}
	require.NoError(t, cfgRepo.Update(cfg))

	// 预置损坏的 navigation.json，验证 RefreshWithDetails 能安全恢复并原子覆盖。
	snapPath := SnapshotPath(root)
	require.NoError(t, os.MkdirAll(filepath.Dir(snapPath), 0o755))
	require.NoError(t, os.WriteFile(snapPath, []byte("{corrupted json"), 0o600))

	res, err := RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)
	require.True(t, res.Changed)
	require.Nil(t, res.Previous)
	require.Equal(t, []string{"CLAUDE.md"}, res.Index.AuthorityPaths)
}

func TestRefreshWithDetailsPromotesIDLContractsOutOfUnindexed(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
	}

	write("service.go", "package demo\nfunc Run() {}\n")
	write("contracts/orders.proto", "syntax = \"proto3\";\npackage acme.orders.v1;\nservice OrderRPC {\n  rpc CreateOrder(CreateOrderReq) returns (CreateOrderResp);\n}\nmessage CreateOrderReq { string id = 1; }\nenum OrderKind { ORDER_KIND_UNSPECIFIED = 0; }\n")
	write("contracts/catalog.graphql", "type Item { id: ID! }\ninput CreateItemInput { name: String! }\ninterface Entity { id: ID! }\nenum ItemState { ACTIVE }\nunion SearchHit = Item\nscalar UUID\n")
	write("contracts/schema.gql", "type Tag { key: String! }\n")
	write("contracts/openapi.yaml", "openapi: 3.0.3\npaths:\n  /v1/orders:\n    get:\n      operationId: listOrders\ncomponents:\n  schemas:\n    OrderDTO:\n      type: object\n")
	write("contracts/swagger.json", `{"swagger":"2.0","paths":{"/v1/ping":{"get":{"operationId":"ping"}}},"definitions":{"PingResp":{"type":"object"}}}`)
	write("etc/config.yaml", "server:\n  port: 8080\n")

	cfgRepo, err := config.NewRepository(filepath.Join(root, ".skills-seed"), "zh-CN")
	require.NoError(t, err)

	res, err := RefreshWithDetails(context.Background(), cfgRepo, root)
	require.NoError(t, err)

	fileLang := make(map[string]string, len(res.Index.Files))
	for _, f := range res.Index.Files {
		fileLang[f.Path] = f.Language
	}
	require.Equal(t, "protobuf", fileLang["contracts/orders.proto"])
	require.Equal(t, "graphql", fileLang["contracts/catalog.graphql"])
	require.Equal(t, "graphql", fileLang["contracts/schema.gql"])
	require.Equal(t, "openapi", fileLang["contracts/openapi.yaml"])
	require.Equal(t, "openapi", fileLang["contracts/swagger.json"])
	require.NotEqual(t, "openapi", fileLang["etc/config.yaml"], "ordinary config yaml must not be promoted as OpenAPI")
	for _, n := range res.Index.Nodes {
		require.NotEqual(t, "etc/config.yaml", n.Path, "ordinary config yaml must not emit OpenAPI nodes")
	}

	for _, promotedPath := range []string{
		"contracts/orders.proto",
		"contracts/catalog.graphql",
		"contracts/schema.gql",
		"contracts/openapi.yaml",
		"contracts/swagger.json",
	} {
		require.NotContains(t, res.Index.Unindexed, promotedPath)
	}

	symbols := make(map[string]bool, len(res.Index.Nodes))
	for _, n := range res.Index.Nodes {
		symbols[n.Path+"::"+n.Name] = true
	}
	require.True(t, symbols["contracts/orders.proto::acme.orders.v1"])
	require.True(t, symbols["contracts/orders.proto::OrderRPC"])
	require.True(t, symbols["contracts/orders.proto::CreateOrder"])
	require.True(t, symbols["contracts/orders.proto::CreateOrderReq"])
	require.True(t, symbols["contracts/orders.proto::OrderKind"])
	require.True(t, symbols["contracts/catalog.graphql::Item"])
	require.True(t, symbols["contracts/catalog.graphql::CreateItemInput"])
	require.True(t, symbols["contracts/catalog.graphql::Entity"])
	require.True(t, symbols["contracts/catalog.graphql::ItemState"])
	require.True(t, symbols["contracts/catalog.graphql::SearchHit"])
	require.True(t, symbols["contracts/catalog.graphql::UUID"])
	require.True(t, symbols["contracts/schema.gql::Tag"])
	require.True(t, symbols["contracts/openapi.yaml::listOrders"])
	require.True(t, symbols["contracts/openapi.yaml::OrderDTO"])
	require.True(t, symbols["contracts/swagger.json::ping"])
	require.True(t, symbols["contracts/swagger.json::PingResp"])
}
