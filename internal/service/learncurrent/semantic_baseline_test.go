package learncurrent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/infra/storage/layout"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/fileanalysis"
	"github.com/silaswei-io/skills-seed/internal/service/navigation"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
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

func TestLegacyV1SemanticBaselineSmoothUpgradeZeroAndBodyOnlyChangesWithRealScan(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}

	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	orderV1 := `package order

type Order struct {
	ID     string
	Status string
}

type Service struct{}

func (s *Service) Submit(id string) error {
	return nil
}

type AlphaHandler struct{}
type BetaHandler struct{}

func (a *AlphaHandler) Handle(id string) error { return nil }
func (b *BetaHandler) Handle(id string) error  { return nil }
`
	billingV1 := `package billing

type Invoice struct {
	Amount int64
}

func (inv *Invoice) Charge() error {
	return nil
}
`
	writeLearnFile(t, root, "pkg/order/service.go", orderV1)
	writeLearnFile(t, root, "pkg/billing/charge.go", billingV1)
	gitAddAll(t, root)

	// 使用真实 codegraph.Scan 构建索引并持久化 navigation.json。
	paths := []string{"pkg/billing/charge.go", "pkg/order/service.go"}
	scannedV1, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	writeNavigationSnapshotForTest(t, root, scannedV1)

	// 提交 FileTracker 基线并构造与旧版 main (version=1) 完全一致的 semantic-baseline.json：
	// 所有结构性节点无 declarationHash，所有 method 节点无 parentName / parentKind。
	changesInit, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	require.NoError(t, fileanalysis.CommitCurrentChanges(context.Background(), cont.FileTracker, changesInit))

	fileHashesV1 := make(map[string]string, len(changesInit.Records))
	for _, rec := range changesInit.Records {
		fileHashesV1[filepath.ToSlash(rec.Path)] = rec.Hash
	}
	legacyNodes := make([]codegraph.Node, 0, len(scannedV1.Nodes))
	for _, n := range scannedV1.Nodes {
		if !n.Exported && n.Kind != "route" {
			continue
		}
		legacy := n
		legacy.DeclarationHash = ""
		legacy.Visibility = ""
		if legacy.Kind == "method" {
			legacy.Parent = ""
			legacy.ParentKind = ""
		}
		legacyNodes = append(legacyNodes, legacy)
	}
	writeLegacyV1Baseline := func(hashes map[string]string) {
		payload := map[string]any{
			"version":     1,
			"files":       scannedV1.Files,
			"nodes":       legacyNodes,
			"file_hashes": hashes,
		}
		raw, marshalErr := json.MarshalIndent(payload, "", "  ")
		require.NoError(t, marshalErr)
		baselinePath := layout.New(cont.SeedPath).SemanticBaseline()
		require.NoError(t, os.MkdirAll(filepath.Dir(baselinePath), 0o700))
		require.NoError(t, os.WriteFile(baselinePath, raw, 0o600))
	}
	writeLegacyV1Baseline(fileHashesV1)

	agentCalls := 0
	mock.AnalyzeCurrentBatchFn = func(_ context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		agentCalls++
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved"}, nil
	}

	// 场景 A：源码 0 字节修改，旧版 v1 基线升级后首次 --semantic --dry-run 与 --semantic 均必须 0 变更、0 Agent 调用。
	changesZero, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	previewZero, err := PreviewSemanticDryRun(
		context.Background(), cont, root, nil, false, config.SemanticModeSignature, true, changesZero, true,
	)
	require.NoError(t, err)
	require.True(t, previewZero.Enabled)
	require.False(t, previewZero.Initial)
	require.Empty(t, previewZero.ChangedFiles, "v1 基线 0 改动升级不得误报任何变更文件")
	require.Empty(t, previewZero.SelectedModules, "v1 基线 0 改动升级不得误选任何模块重跑 Agent")

	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, scannedV1, &learnCurrentProjectResult{}))
	require.Zero(t, agentCalls, "v1 基线 0 改动升级执行 sync --semantic 不得触发 Agent")

	upgraded, err := loadSemanticBaseline(cont.SeedPath)
	require.NoError(t, err)
	require.Equal(t, semanticBaselineVersion, upgraded.Version, "完成平滑校验后基线应自动就地升级至 v2")

	// 场景 B：重新写入旧版 v1 基线，并在 pkg/order/service.go 顶部插入多行注释（整体偏移行号）+ 仅修改单/同名多 receiver 方法体。
	writeLegacyV1Baseline(fileHashesV1)
	orderBodyCommentEdit := `// Package order manages order submission lifecycle.
// Added multi-line header comments during upgrade to shift every declaration line.
package order

type Order struct {
	// Primary order identifier
	ID     string
	Status string
}

type Service struct{}

func (s *Service) Submit(id string) error {
	if id == "" {
		return nil
	}
	return nil
}

type AlphaHandler struct{}
type BetaHandler struct{}

func (a *AlphaHandler) Handle(id string) error {
	_ = id
	return nil
}
func (b *BetaHandler) Handle(id string) error {
	if len(id) > 0 {
		return nil
	}
	return nil
}
`
	writeLearnFile(t, root, "pkg/order/service.go", orderBodyCommentEdit)
	scannedBodyEdit, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	writeNavigationSnapshotForTest(t, root, scannedBodyEdit)

	changesBody, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	previewBody, err := PreviewSemanticDryRun(
		context.Background(), cont, root, nil, false, config.SemanticModeSignature, true, changesBody, true,
	)
	require.NoError(t, err)
	require.Empty(t, previewBody.SelectedModules, "v1 基线升级时仅注释与函数体微调（含单/多同名 receiver）不得误触发模块重跑")

	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, scannedBodyEdit, &learnCurrentProjectResult{}))
	require.Zero(t, agentCalls, "v1 基线升级时仅注释与函数体微调不得调用 Agent")

	// 场景 C：重新写入旧版 v1 基线，真实修改导出方法 Service.Submit 签名时，仍必须精准检出 pkg/order 模块（且不误伤未改动的 pkg/billing）。
	writeLegacyV1Baseline(fileHashesV1)
	orderSigChange := strings.Replace(orderBodyCommentEdit,
		"func (s *Service) Submit(id string) error",
		"func (s *Service) Submit(id string, dryRun bool) error",
		1,
	)
	writeLearnFile(t, root, "pkg/order/service.go", orderSigChange)
	scannedSigChange, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	writeNavigationSnapshotForTest(t, root, scannedSigChange)

	changesSig, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	previewSig, err := PreviewSemanticDryRun(
		context.Background(), cont, root, nil, false, config.SemanticModeSignature, true, changesSig, true,
	)
	require.NoError(t, err)
	require.Len(t, previewSig.SelectedModules, 1)
	require.Equal(t, "pkg/order", previewSig.SelectedModules[0].Path)
	require.Equal(t, []string{"pkg/order/service.go"}, previewSig.ChangedFiles)
}

func TestPreviewSemanticDryRunDetectsTypeScriptAndPythonChangesWithRealScan(t *testing.T) {
	if _, err := os.Stat("../../../internal/codegraph/assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}

	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	tsV1 := "export class OrderClient {\n  submit(orderId: string): boolean {\n    return orderId.length > 0;\n  }\n}\n"
	pyV1 := "class AuthService:\n    def login(self, user: str) -> bool:\n        return bool(user)\n"
	writeLearnFile(t, root, "web/orders/client.ts", tsV1)
	writeLearnFile(t, root, "py/auth/service.py", pyV1)
	gitAddAll(t, root)

	paths := []string{"py/auth/service.py", "web/orders/client.ts"}
	idxV1, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	writeNavigationSnapshotForTest(t, root, idxV1)

	changesV1, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	require.NoError(t, fileanalysis.CommitCurrentChanges(context.Background(), cont.FileTracker, changesV1))
	hashesV1 := make(map[string]string, len(changesV1.Records))
	for _, rec := range changesV1.Records {
		hashesV1[filepath.ToSlash(rec.Path)] = rec.Hash
	}
	require.NoError(t, saveSemanticBaseline(cont.SeedPath, mergeSemanticBaseline(nil, idxV1, hashesV1, nil, nil, nil)))

	// 修改 TS export class 公开方法签名与 Python class/def 签名后，PreviewSemanticDryRun 必须同时检出两个模块。
	tsV2 := "export class OrderClient {\n  submit(orderId: string, retryCount: number, force: boolean): Promise<string> {\n    return Promise.resolve(orderId);\n  }\n  cancelOrder(orderId: string, reason: string): Promise<void> {\n    return Promise.resolve();\n  }\n}\n"
	pyV2 := "class AuthService:\n    def login(self, user: str, otp: str) -> dict[str, str]:\n        return {'user': user}\n\ndef verify_jwt_token(token: str, issuer: str) -> bool:\n    return True\n"
	writeLearnFile(t, root, "web/orders/client.ts", tsV2)
	writeLearnFile(t, root, "py/auth/service.py", pyV2)
	idxV2, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	writeNavigationSnapshotForTest(t, root, idxV2)

	changesV2, err := fileanalysis.PrepareCurrentChangesWithOptions(
		context.Background(), cont.FileTracker, cont.ConfigRepo, root, root, domain.FileAnalysisScope{}, nil, fileanalysis.CurrentChangeOptions{},
	)
	require.NoError(t, err)
	preview, err := PreviewSemanticDryRun(
		context.Background(), cont, root, nil, false, config.SemanticModeSignature, true, changesV2, true,
	)
	require.NoError(t, err)
	require.Equal(t, []string{"py/auth/service.py", "web/orders/client.ts"}, preview.ChangedFiles)
	require.Len(t, preview.SelectedModules, 2)
}

func writeNavigationSnapshotForTest(t *testing.T, root string, idx *codegraph.Index) {
	t.Helper()
	navPath := navigation.SnapshotPath(root)
	require.NoError(t, os.MkdirAll(filepath.Dir(navPath), 0o700))
	raw, err := json.Marshal(idx)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(navPath, raw, 0o600))
}
