package navigation

import (
	"context"
	"os"
	"path/filepath"
	"testing"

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
	require.NotEmpty(t, res.Hash)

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
	require.Equal(t, res.Hash, res2.Hash)
}
