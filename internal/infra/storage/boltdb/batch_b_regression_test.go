package boltdb

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/stretchr/testify/require"
	bolt "go.etcd.io/bbolt"
)

// P1-18: 只读打开缺少 patterns / analyzed_files bucket 的空库或旧 schema 库时，4 个 View 方法不得 nil panic。
func TestP118ReadOnlyViewMethodsHandleNilBucketsWithoutPanic(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "empty.db")
	rawDB, err := bolt.Open(dbPath, 0o600, &bolt.Options{Timeout: time.Second})
	require.NoError(t, err)
	require.NoError(t, rawDB.Close())

	repo, err := NewReadOnlyPatternRepository(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo.Close() })

	ctx := context.Background()
	scope := domain.FileAnalysisScope{ProjectID: "p1", ScopePath: "."}

	similar, err := repo.FindSimilar(ctx, newTestPattern("p-1", "demo", domain.CategoryError, 0.9))
	require.NoError(t, err)
	require.Nil(t, similar)

	count, err := repo.Count(ctx)
	require.NoError(t, err)
	require.Equal(t, 0, count)

	rec, err := repo.GetAnalyzedFile(ctx, scope, "main.go")
	require.NoError(t, err)
	require.Nil(t, rec)

	records, err := repo.ListAnalyzedFiles(ctx, scope)
	require.NoError(t, err)
	require.Empty(t, records)
}
