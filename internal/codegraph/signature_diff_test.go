package codegraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDiffExportedSignaturesDetectsStructuralChangesAndIgnoresBodyEdits(t *testing.T) {
	// 无基线（首次扫描）时默认全部视为有结构变化。
	initial := DiffExportedSignatures(nil, &Index{Files: []File{{Path: "order.go"}}})
	require.False(t, initial.HasBaseline)
	require.True(t, initial.HasStructuralChange("order.go"))

	previous := &Index{
		Files: []File{{Path: "body_only.go"}, {Path: "sig_changed.go"}, {Path: "route_changed.go"}, {Path: "deleted.go"}},
		Nodes: []Node{
			{ID: "b1", Path: "body_only.go", Name: "Process", Kind: "function", Signature: "func Process(id string) error", Exported: true, Line: 10, EndLine: 20},
			{ID: "b2", Path: "body_only.go", Name: "helper", Kind: "function", Signature: "func helper()", Exported: false, Line: 22, EndLine: 30},
			{ID: "s1", Path: "sig_changed.go", Name: "Submit", Kind: "method", Signature: "func (s *Svc) Submit(id string) error", Exported: true, Line: 10, EndLine: 20},
			{ID: "r1", Path: "route_changed.go", Name: "GET /health", Kind: "route", Signature: "GET /health", Exported: false, Line: 5, EndLine: 10},
			{ID: "d1", Path: "deleted.go", Name: "Legacy", Kind: "function", Signature: "func Legacy()", Exported: true, Line: 2, EndLine: 5},
		},
	}
	current := &Index{
		Files: []File{{Path: "body_only.go"}, {Path: "sig_changed.go"}, {Path: "route_changed.go"}, {Path: "added.go"}},
		Nodes: []Node{
			// 仅行号变化 + 内部未导出函数改动，导出签名完全一致。
			{ID: "b1", Path: "body_only.go", Name: "Process", Kind: "function", Signature: "func  Process(id string)  error", Exported: true, Line: 15, EndLine: 45},
			{ID: "b2", Path: "body_only.go", Name: "helper", Kind: "function", Signature: "func helper(debug bool)", Exported: false, Line: 50, EndLine: 60},
			// 导出方法签名发生变化。
			{ID: "s1", Path: "sig_changed.go", Name: "Submit", Kind: "method", Signature: "func (s *Svc) Submit(id string, dryRun bool) error", Exported: true, Line: 10, EndLine: 25},
			// 新增路由声明。
			{ID: "r1", Path: "route_changed.go", Name: "GET /health", Kind: "route", Signature: "GET /health", Exported: false, Line: 5, EndLine: 10},
			{ID: "r2", Path: "route_changed.go", Name: "POST /orders", Kind: "route", Signature: "POST /orders", Exported: false, Line: 12, EndLine: 20},
			// 新增文件。
			{ID: "a1", Path: "added.go", Name: "NewClient", Kind: "function", Signature: "func NewClient() *Client", Exported: true, Line: 3, EndLine: 8},
		},
	}

	diff := DiffExportedSignatures(previous, current)
	require.True(t, diff.HasBaseline)

	require.False(t, diff.HasStructuralChange("body_only.go"))
	require.Zero(t, diff.ExportedDelta("body_only.go"))

	require.True(t, diff.HasStructuralChange("sig_changed.go"))
	require.Equal(t, 1, diff.ExportedDelta("sig_changed.go"))
	sigEntry, ok := diff.FileDiff("sig_changed.go")
	require.True(t, ok)
	require.Equal(t, []string{"Submit"}, sigEntry.ModifiedSymbols)

	require.True(t, diff.HasStructuralChange("route_changed.go"))
	routeEntry, ok := diff.FileDiff("route_changed.go")
	require.True(t, ok)
	require.True(t, routeEntry.HasRouteChange)
	require.Equal(t, []string{"POST /orders"}, routeEntry.AddedSymbols)

	require.True(t, diff.HasStructuralChange("added.go"))
	addedEntry, _ := diff.FileDiff("added.go")
	require.True(t, addedEntry.FileAdded)

	require.True(t, diff.HasStructuralChange("deleted.go"))
	deletedEntry, _ := diff.FileDiff("deleted.go")
	require.True(t, deletedEntry.FileDeleted)
}
