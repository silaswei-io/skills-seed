package sourcecode

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/stretchr/testify/require"
)

func TestResolverValidatesLocalEvidenceWithoutExternalCLI(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "service.go"), []byte("package demo\nfunc Publish() {}\n"), 0600))

	// 1. 优先零子进程消费已构建内存索引，且不在被校验项目根创建 .codegraph。
	memIndex := &codegraph.Index{
		Files: []codegraph.File{{Path: "service.go", Language: "go"}},
		Nodes: []codegraph.Node{{Name: "Publish", Kind: "function", Path: "service.go", Line: 2, EndLine: 2, Signature: "()"}},
	}
	memCatalog, err := NewIndexResolver(memIndex).Resolve(context.Background(), root, []Reference{{Path: "service.go", Name: "Publish", Kind: "function"}})
	require.NoError(t, err)
	sym, ok := FindSymbol(memCatalog["service.go"], "Publish", "function", 2)
	require.True(t, ok)
	require.Equal(t, "func Publish()", sym.Signature)

	// 2. 无预构建索引时默认遵循 auto 策略解析（不污染目标仓库根）。
	r := NewResolver()
	cgResolver, ok := r.(codeGraphResolver)
	require.True(t, ok)
	require.Equal(t, codegraph.DefaultRuntime, cgResolver.runtime)

	catalog, err := r.Resolve(context.Background(), root, []Reference{{Path: "service.go", Name: "Publish", Kind: "function"}})
	require.NoError(t, err)
	_, ok = FindSymbol(catalog["service.go"], "Publish", "function", 2)
	require.True(t, ok)
	require.NoDirExists(t, filepath.Join(root, codegraph.IndexDir))
}
