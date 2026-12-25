package learncurrent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/stretchr/testify/require"
)

func TestSemanticBaselineCompactStorageAndLegacyV1Compatibility(t *testing.T) {
	seedPath := filepath.Join(t.TempDir(), ".skills-seed")
	curr := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "pkg/user.go", Language: "go", Hash: "hash-user"},
		},
		Nodes: []codegraph.Node{
			{
				ID:              "struct:1",
				Name:            "User",
				Kind:            "struct",
				Path:            "pkg/user.go",
				Line:            3,
				EndLine:         8,
				DeclarationHash: "decl-hash-v1",
				Exported:        true,
			},
			{
				ID:         "method:1",
				Name:       "Save",
				Kind:       "method",
				Parent:     "User",
				ParentKind: "struct",
				Path:       "pkg/user.go",
				Line:       10,
				EndLine:    14,
				Signature:  "(ctx context.Context) error",
				Exported:   true,
			},
		},
	}
	merged := mergeSemanticBaseline(nil, curr, map[string]string{"pkg/user.go": "md5-user"}, nil, nil, nil)
	require.NoError(t, saveSemanticBaseline(seedPath, merged))

	raw, err := os.ReadFile(layout.New(seedPath).SemanticBaseline())
	require.NoError(t, err)
	rawStr := string(raw)
	require.Equal(t, 1, strings.Count(rawStr, "\n"), "v2 baseline should be stored as compact single-line JSON")
	require.Contains(t, rawStr, `"version":2`)
	require.Contains(t, rawStr, `"entries"`)
	require.NotContains(t, rawStr, `"startLine"`)

	loaded, err := loadSemanticBaseline(seedPath)
	require.NoError(t, err)
	require.Equal(t, 2, loaded.Version)
	require.Equal(t, "md5-user", loaded.FileHashes["pkg/user.go"])

	diff := codegraph.DiffExportedSignatures(loaded.toIndex(), curr)
	require.True(t, diff.HasBaseline)
	require.False(t, diff.HasStructuralChange("pkg/user.go"))

	// 验证对旧版 version=1 平铺格式的向后兼容读取。
	legacyV1 := `{
  "version": 1,
  "files": [{"path": "pkg/legacy.go", "language": "go", "contentHash": "cg-legacy"}],
  "nodes": [{"id": "fn:1", "name": "LegacyRun", "kind": "function", "filePath": "pkg/legacy.go", "startLine": 5, "endLine": 9, "signature": "() error", "isExported": true}],
  "file_hashes": {"pkg/legacy.go": "md5-legacy"}
}`
	require.NoError(t, os.WriteFile(layout.New(seedPath).SemanticBaseline(), []byte(legacyV1), 0o600))
	loadedV1, err := loadSemanticBaseline(seedPath)
	require.NoError(t, err)
	require.Equal(t, 1, loadedV1.Version)
	require.Equal(t, "md5-legacy", loadedV1.FileHashes["pkg/legacy.go"])
	require.Len(t, loadedV1.Nodes, 1)
	require.Equal(t, "LegacyRun", loadedV1.Nodes[0].Name)
}
