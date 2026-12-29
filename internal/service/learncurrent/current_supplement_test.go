package learncurrent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/command/commandutil"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/i18n"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	resetknowledge "github.com/silaswei-io/skills-seed/internal/service/knowledge"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestAggregateCodeModulesConvergesForLargeRepo(t *testing.T) {
	index := &codegraph.Index{}
	addCodeFile := func(path string, exported bool) {
		index.Files = append(index.Files, codegraph.File{Path: path})
		index.Nodes = append(index.Nodes, codegraph.Node{
			ID:       "fn:" + path,
			Path:     path,
			Name:     "Process",
			Kind:     "function",
			Exported: exported,
			Line:     2,
			EndLine:  10,
		})
	}

	// 1. 模拟插件化大型子目录（单子目录透传 + 多业务子域 + 30 个细碎 3 文件模型目录）。
	addCodeFile("plugins/registry.go", true)
	for i := 0; i < 80; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/logic/orders/order_%02d.go", i), true)
	}
	for i := 0; i < 45; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/logic/users/user_%02d.go", i), true)
	}
	for i := 0; i < 55; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/logic/billing/bill_%02d.go", i), true)
	}
	for i := 0; i < 180; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/service/svc_%03d.go", i), true)
	}
	for i := 0; i < 30; i++ {
		for j := 0; j < 3; j++ {
			addCodeFile(fmt.Sprintf("plugins/core/internal/model/t_table_%02d/model_%d.go", i, j), true)
		}
	}
	for i := 0; i < 50; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/handler/h_%02d.go", i), true)
	}
	for i := 0; i < 40; i++ {
		addCodeFile(fmt.Sprintf("plugins/core/internal/helper/util_%02d.go", i), true)
	}
	for i := 0; i < 100; i++ {
		addCodeFile(fmt.Sprintf("internal/logic/l_%03d.go", i), true)
	}
	for i := 0; i < 35; i++ {
		addCodeFile(fmt.Sprintf("internal/handler/h_%02d.go", i), true)
	}
	for i := 0; i < 20; i++ {
		for j := 0; j < 3; j++ {
			addCodeFile(fmt.Sprintf("internal/model/t_sys_%02d/m_%d.go", i, j), true)
		}
	}
	for i := 0; i < 25; i++ {
		addCodeFile(fmt.Sprintf("internal/types/t_%02d.go", i), true)
	}
	for i := 0; i < 15; i++ {
		addCodeFile(fmt.Sprintf("cmd/cmd_%02d.go", i), true)
	}
	// 添加应被剔除的测试、生成和 mock 文件。
	for i := 0; i < 100; i++ {
		addCodeFile(fmt.Sprintf("internal/logic/l_%03d_test.go", i), true)
		addCodeFile(fmt.Sprintf("internal/types/t_%03d.pb.go", i), true)
		addCodeFile(fmt.Sprintf("mocks/mock_%03d.go", i), true)
	}

	agg := aggregateCodeModules(index, nil)
	require.GreaterOrEqual(t, len(agg.Modules), 8, "large repo should converge into at least 8 core modules")
	require.LessOrEqual(t, len(agg.Modules), 20, "large repo should converge into at most 20 core modules")
	require.Equal(t, 300, len(agg.FilteredReason), "test/generated/mock files must be filtered out")

	// 验证细碎 model 子目录没有被拆成 30 个零散模块。
	modelSubModules := 0
	for _, mod := range agg.Modules {
		if strings.HasPrefix(mod.Path, "plugins/core/internal/model/") {
			modelSubModules++
		}
	}
	require.Zero(t, modelSubModules, "tiny uniform leaf model dirs must stay folded inside parent module")

	// 验证每个候选文件都映射到唯一模块，且全部模块覆盖总数等于候选文件数。
	covered := 0
	for _, mod := range agg.Modules {
		covered += len(mod.Files)
		for _, f := range mod.Files {
			require.Equal(t, mod.Path, agg.FileToModule[f])
		}
	}
	require.Equal(t, len(agg.FileToModule), covered)
	require.Equal(t, 776, covered)
}

func TestAggregateCodeModulesFiltersBoilerplateAndProtectsExisting(t *testing.T) {
	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "api/types_gen.go"},
			{Path: "mocks/repo_mock.go"},
			{Path: "model/accessor.go"},
			{Path: "api/routes_gen.go"},
			{Path: "legacy/types_gen.go"},
			{Path: "service/order.go"},
			{Path: "etc/config.yaml"},
		},
		Nodes: []codegraph.Node{
			{ID: "gen", Path: "api/types_gen.go", Kind: "function", Name: "Encode", Exported: true},
			{ID: "mock", Path: "mocks/repo_mock.go", Kind: "function", Name: "MockRepo", Exported: true},
			{ID: "accessor", Path: "model/accessor.go", Kind: "method", Name: "GetName", Exported: true},
			{ID: "existing", Path: "legacy/types_gen.go", Kind: "function", Name: "Check", Exported: true},
			{ID: "domain", Path: "service/order.go", Kind: "function", Name: "CreateOrder", Exported: true},
		},
	}
	known := *admittedLearnCurrentPatternForTest("legacy-check", "Legacy check", domain.CategoryBusiness, "legacy/types_gen.go")

	agg := aggregateCodeModules(index, []domain.Pattern{known})
	require.NotEmpty(t, agg.FilteredReason["api/types_gen.go"])
	require.NotEmpty(t, agg.FilteredReason["mocks/repo_mock.go"])
	require.NotEmpty(t, agg.FilteredReason["model/accessor.go"])
	require.NotEmpty(t, agg.FilteredReason["etc/config.yaml"])
	require.Contains(t, agg.FileToModule, "legacy/types_gen.go", "existing semantic knowledge file must be protected")
	require.Contains(t, agg.FileToModule, "service/order.go", "domain entrypoint must be retained")
}

func TestModuleStructuralPackExtractsConciseSummaryWithoutFunctionBodies(t *testing.T) {
	root := t.TempDir()
	hugeBody := strings.Repeat("secretBodyToken := 1\n", 15000)
	orderSrc := "// Package order coordinates order lifecycle.\npackage order\n\n// OrderStore persists order state.\ntype OrderStore interface {\n\tSave(id string) error\n}\n\n// CreateOrder validates quota and creates a new order.\nfunc CreateOrder(ctx context.Context, id string) error {\n" + hugeBody + "\treturn nil\n}\n"
	writeLearnFile(t, root, "internal/order/service.go", orderSrc)
	writeLearnFile(t, root, "internal/billing/charge.go", "package billing\nfunc Charge(id string) error { return nil }\n")
	writeLearnFile(t, root, "internal/handler/order.go", "package handler\nfunc HandleCreate() {}\n")

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/order/service.go"},
			{Path: "internal/billing/charge.go"},
			{Path: "internal/handler/order.go"},
		},
		Nodes: []codegraph.Node{
			{ID: "store", Path: "internal/order/service.go", Name: "OrderStore", Kind: "interface", Exported: true, Line: 5, EndLine: 7},
			{ID: "create", Path: "internal/order/service.go", Name: "CreateOrder", Kind: "function", Signature: "(ctx context.Context, id string) error", Exported: true, Line: 10, EndLine: 15012},
			{ID: "charge", Path: "internal/billing/charge.go", Name: "Charge", Kind: "function", Signature: "(id string) error", Exported: true, Line: 2, EndLine: 2},
			{ID: "handle", Path: "internal/handler/order.go", Name: "HandleCreate", Kind: "function", Exported: true, Line: 2, EndLine: 2},
		},
		Calls: []codegraph.Call{
			{Source: "handle", Target: "create"},
			{Source: "create", Target: "charge"},
		},
	}

	mod := candidateModule{
		ID:            "mod-internal-order",
		Path:          "internal/order",
		Files:         []string{"internal/order/service.go"},
		ExportedCount: 2,
		Reason:        "cold-start module synthesis",
	}
	fileToMod := map[string]string{
		"internal/order/service.go":  "internal/order",
		"internal/billing/charge.go": "internal/billing",
		"internal/handler/order.go":  "internal/handler",
	}

	pack, err := buildModuleStructuralPack(root, index, mod, fileToMod, nil, nil)
	require.NoError(t, err)
	require.LessOrEqual(t, len(pack.Summary), modulePackMaxBytes)
	require.NotContains(t, pack.Summary, "secretBodyToken", "module structural pack must NEVER embed function bodies")
	require.Contains(t, pack.Summary, "Package order coordinates order lifecycle")
	require.Contains(t, pack.Summary, "type OrderStore interface")
	require.Contains(t, pack.Summary, "func CreateOrder(ctx context.Context, id string) error")
	require.Contains(t, pack.Summary, "CreateOrder validates quota")
	require.Contains(t, pack.Summary, "calls -> `internal/billing`")
	require.Contains(t, pack.Summary, "called-by <- `internal/handler`")
	require.NotEmpty(t, pack.SourceHashes["internal/order/service.go"])
	require.Len(t, pack.Symbols["internal/order/service.go"], 1)
	require.Equal(t, "func CreateOrder(ctx context.Context, id string) error", pack.Symbols["internal/order/service.go"][0].Signature)
	require.Equal(t, 10, pack.Symbols["internal/order/service.go"][0].Line)

	// 校验越界符号链接被拒绝。
	outside := filepath.Join(t.TempDir(), "escape.go")
	require.NoError(t, os.WriteFile(outside, []byte("package escape"), 0o600))
	require.NoError(t, os.Remove(filepath.Join(root, "internal/order/service.go")))
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "internal/order/service.go")))
	_, err = buildModuleStructuralPack(root, index, mod, fileToMod, nil, nil)
	require.ErrorContains(t, err, "leaves project")
}

func TestTruncateUTF8Safely(t *testing.T) {
	chinese := strings.Repeat("中文业务说明注释", 60)
	truncated := truncateSummaryLine(chinese, 50)
	require.True(t, utf8.ValidString(truncated), "truncated summary line must be valid UTF-8")
	require.True(t, strings.HasSuffix(truncated, "..."))

	huge := strings.Repeat("超长中文摘要内容。", 2000)
	capped := truncateUTF8ByBytes(huge, modulePackMaxBytes)
	require.LessOrEqual(t, len(capped), modulePackMaxBytes)
	require.True(t, utf8.ValidString(capped), "capped module summary must remain valid UTF-8")
}

func TestPackModuleBatchesConvergesUnderTenCallsAndSeparatesFullAndDelta(t *testing.T) {
	makePacks := func(n int, withExisting bool) []*moduleStructuralPack {
		packs := make([]*moduleStructuralPack, 0, n)
		for i := 0; i < n; i++ {
			modPath := fmt.Sprintf("internal/mod_%02d", i)
			pack := &moduleStructuralPack{
				Module:  candidateModule{ID: fmt.Sprintf("mod-%02d", i), Path: modPath, Files: []string{modPath + "/a.go"}},
				Summary: strings.Repeat("x", 3500),
				Focus:   domain.EvidenceFocus{ID: fmt.Sprintf("mod-%02d", i), Name: modPath, EntryPaths: []string{modPath + "/a.go"}},
			}
			if withExisting {
				pack.ExistingPatterns = []domain.Pattern{*admittedLearnCurrentPatternForTest("p-"+modPath, "P", domain.CategoryBusiness, modPath+"/a.go")}
			}
			packs = append(packs, pack)
		}
		return packs
	}

	// 16 个新模块（典型大型项目）收敛在 6 批以内（远低于 10 次调用上限）。
	jobs16, err := packModuleBatches(makePacks(16, false), defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.LessOrEqual(t, len(jobs16), 6)
	for _, job := range jobs16 {
		require.Equal(t, analyzer.FocusAnalysisModeFull, job.mode)
		require.GreaterOrEqual(t, len(job.packs), 2)
		require.LessOrEqual(t, len(job.packs), 4)
	}

	// 20 个新模块同样严格收敛在 ≤ 6 批。
	jobs20, err := packModuleBatches(makePacks(20, false), defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.LessOrEqual(t, len(jobs20), 6)

	// 混合 fresh + delta 模块自动分流。
	mixed := append(makePacks(2, false), makePacks(2, true)...)
	mixed[2].Module.ID = "mod-delta-0"
	mixed[2].Module.Path = "internal/delta_0"
	mixed[3].Module.ID = "mod-delta-1"
	mixed[3].Module.Path = "internal/delta_1"
	mixedJobs, err := packModuleBatches(mixed, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.Len(t, mixedJobs, 2)
	require.Equal(t, analyzer.FocusAnalysisModeFull, mixedJobs[0].mode)
	require.Equal(t, analyzer.FocusAnalysisModeDelta, mixedJobs[1].mode)
}

func TestSemanticModeOffMakesZeroAgentCalls(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.Semantic.Mode = config.SemanticModeOff
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath
	writeLearnFile(t, root, "service.go", "package service\nfunc Run() {}\n")
	gitAddAll(t, root)
	index := &codegraph.Index{
		Files: []codegraph.File{{Path: "service.go"}},
		Nodes: []codegraph.Node{{ID: "run", Path: "service.go", Name: "Run", Kind: "function", Exported: true, Line: 2, EndLine: 2}},
	}
	mock.AnalyzeCurrentBatchFn = func(context.Context, *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		t.Fatal("semantic.mode=off must never call Agent")
		return nil, nil
	}

	var result learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{}, root, index, &result))
	require.Zero(t, result.pendingCount)
}

func TestColdStartModuleSynthesisStoresAlignedPatternsAndSecondRunMakesZeroCalls(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	writeLearnFile(t, root, "orders/create.go", "package orders\ntype OrderSvc struct{}\nfunc (s *OrderSvc) CreateOrder(id string) error { return nil }\n")
	writeLearnFile(t, root, "billing/charge.go", "package billing\nfunc Charge(id string) error { return nil }\n")
	gitAddAll(t, root)

	index := &codegraph.Index{
		Files: []codegraph.File{{Path: "orders/create.go"}, {Path: "billing/charge.go"}},
		Nodes: []codegraph.Node{
			{ID: "order_svc", Path: "orders/create.go", Name: "OrderSvc", Kind: "struct", Exported: true, Line: 2, EndLine: 2},
			{ID: "create_order", Path: "orders/create.go", Name: "CreateOrder", Kind: "method", Signature: "(id string) error", Exported: true, Line: 3, EndLine: 3},
			{ID: "charge", Path: "billing/charge.go", Name: "Charge", Kind: "function", Signature: "(id string) error", Exported: true, Line: 2, EndLine: 2},
		},
		Calls: []codegraph.Call{{Source: "create_order", Target: "charge"}},
	}

	analyses := 0
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		analyses++
		require.NotNil(t, agent.CurrentLearningSupplement(ctx))
		require.Len(t, req.Focuses, 2, "two small modules should share one batch call")
		var focuses []agent.AnalyzeCurrentEvidenceResult
		for _, f := range req.Focuses {
			if f.EvidenceFocus.Name == "orders" {
				p := admittedLearnCurrentPatternForTest("orders-create-flow", "Order creation flow", domain.CategoryBusiness, "orders/create.go")
				p.EvidenceLocations[0].Line = 3
				p.BusinessMethod = &domain.BusinessMethod{
					Name:          "OrderSvc.CreateOrder",
					CodeLocation:  domain.CodeLocation{CurrentLocation: "orders/create.go:3"},
					Description:   "Creates and validates orders.",
					Usage:         "Call when submitting new orders.",
					Type:          "domain",
					Function:      "placeholder",
					Prerequisites: "valid order id",
					Returns:       "error on validation failure",
				}
				focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{
					FocusID:  f.EvidenceFocus.ID,
					Patterns: []domain.Pattern{*p},
				})
			} else {
				// 非 business 且无 BusinessMethod 的普通错误模式应被本地校验过滤掉。
				generic := admittedLearnCurrentPatternForTest("billing-err", "Generic error", domain.CategoryError, "billing/charge.go")
				generic.EvidenceLocations[0].Line = 2
				focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{
					FocusID:  f.EvidenceFocus.ID,
					Patterns: []domain.Pattern{*generic},
				})
			}
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: focuses}, nil
	}
	mock.NormalizePatternsFn = func(context.Context, *agent.NormalizePatternsRequest) (*agent.NormalizePatternsResult, error) {
		t.Fatal("module synthesis must not invoke extra AI normalization")
		return nil, nil
	}

	var first learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, index, &first))
	require.Equal(t, 1, analyses, "cold start of 2 modules must complete in 1 Agent call")
	require.Equal(t, 1, first.savedCount)
	require.Zero(t, first.pendingCount)

	stored, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, "orders", stored[0].ScopePath, "ScopePath must align to module path")
	require.NotEmpty(t, stored[0].EvidenceLocations[0].ContentHash)
	require.NotNil(t, stored[0].BusinessMethod)
	require.Equal(t, "func (s *OrderSvc) CreateOrder(id string) error", stored[0].BusinessMethod.Function, "qualified method name must verify and resolve to real declaration signature")

	// 验证独立持久化语义基线已生成。
	baseline, err := loadSemanticBaseline(cont.SeedPath)
	require.NoError(t, err)
	require.NotNil(t, baseline)
	require.Len(t, baseline.Files, 2)

	// 第二次无改动执行 --semantic -> 0 次 Agent 调用秒过。
	var second learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, index, &second))
	require.Equal(t, 1, analyses, "unchanged codebase must make 0 additional Agent calls")
}

func TestSignatureModeSkipsBodyOnlyEditsAndRetainsStaleKnowledge(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.Semantic.Mode = config.SemanticModeSignature
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	writeLearnFile(t, root, "order/submit.go", "package order\nfunc Submit(id string) error { return nil }\n")
	gitAddAll(t, root)

	prevIndex := &codegraph.Index{
		Files: []codegraph.File{{Path: "order/submit.go"}},
		Nodes: []codegraph.Node{{
			ID: "submit", Path: "order/submit.go", Name: "Submit", Kind: "function",
			Signature: "func Submit(id string) error", Exported: true, Line: 2, EndLine: 2,
		}},
	}
	existing := admittedLearnCurrentPatternForTest("order-submit", "Order submission contract", domain.CategoryBusiness, "order/submit.go")
	existing.ScopePath = "order"
	existing.EvidenceLocations[0].Line = 2
	require.NoError(t, cont.PatternRepo.Save(context.Background(), existing))

	deltaCalls := 0
	mock.AnalyzeCurrentDeltaFn = func(ctx context.Context, req *agent.AnalyzeCurrentDeltaBatchRequest) (*agent.AnalyzeCurrentDeltaBatchResult, error) {
		deltaCalls++
		updated := *existing
		updated.Description = "Updated submission contract supporting dry-run mode."
		return &agent.AnalyzeCurrentDeltaBatchResult{
			Assessment: "resolved",
			Changes: []domain.KnowledgeChange{{
				FocusAction:   domain.KnowledgeFocusExisting,
				FocusID:       req.Focuses[0].EvidenceFocus.ID,
				PatternAction: domain.KnowledgePatternUpdate,
				PatternID:     existing.ID,
				Proposal:      &updated,
				Anchors:       []domain.PatternDiffAnchor{{Path: "order/submit.go", Line: 2, ChangeKind: "present", Description: "signature changed"}},
				Reason:        "exported signature updated",
			}},
		}, nil
	}

	// 1. 仅修改函数体，导出签名不变 -> 0 次 Agent 调用，且保留既有模式并标记 stale。
	writeLearnFile(t, root, "order/submit.go", "package order\nfunc Submit(id string) error { _ = id; return nil }\n")
	currSameSig := &codegraph.Index{
		Files: []codegraph.File{{Path: "order/submit.go"}},
		Nodes: []codegraph.Node{{
			ID: "submit", Path: "order/submit.go", Name: "Submit", Kind: "function",
			Signature: "func Submit(id string) error", Exported: true, Line: 2, EndLine: 2,
		}},
	}
	_, err := supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, currSameSig, prevIndex, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Zero(t, deltaCalls, "body-only edit with unchanged exported signature must not invoke Agent")

	stored, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, domain.PatternStatusStale, stored[0].Status)
	require.NotEmpty(t, stored[0].StaleReason)

	// 2. 修改导出函数签名 -> 触发增量 Delta 模块合成。
	writeLearnFile(t, root, "order/submit.go", "package order\nfunc Submit(id string, dryRun bool) error { return nil }\n")
	currChangedSig := &codegraph.Index{
		Files: []codegraph.File{{Path: "order/submit.go"}},
		Nodes: []codegraph.Node{{
			ID: "submit", Path: "order/submit.go", Name: "Submit", Kind: "function",
			Signature: "func Submit(id string, dryRun bool) error", Exported: true, Line: 2, EndLine: 2,
		}},
	}
	_, err = supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, currChangedSig, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Equal(t, 1, deltaCalls, "exported signature change must trigger module delta synthesis")
}

// TestOffModeSyncPreservesSemanticBaselineForLaterSemanticSync 验证 P1-3 核心端到端场景：
// 平时连续跑 N 次默认 off 模式零 Agent sync，发版前跑一次 --semantic 仍能准确检出期间导出签名变更的模块。
func TestOffModeSyncPreservesSemanticBaselineForLaterSemanticSync(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	require.Equal(t, config.SemanticModeOff, cfg.Semantic.EffectiveMode())
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	writeLearnFile(t, root, "orders/service.go", "package orders\nfunc Run(id string) error { return nil }\n")
	writeLearnFile(t, root, "billing/helper.go", "package billing\nfunc Format(v string) string { return v }\n")
	gitAddAll(t, root)

	makeIndex := func(runSig, fmtSig string) *codegraph.Index {
		return &codegraph.Index{
			Files: []codegraph.File{{Path: "orders/service.go"}, {Path: "billing/helper.go"}},
			Nodes: []codegraph.Node{
				{ID: "run", Path: "orders/service.go", Name: "Run", Kind: "function", Signature: runSig, Exported: true, Line: 2, EndLine: 2},
				{ID: "fmt", Path: "billing/helper.go", Name: "Format", Kind: "function", Signature: fmtSig, Exported: true, Line: 2, EndLine: 2},
			},
		}
	}

	var analyzedModules []string
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		var focuses []agent.AnalyzeCurrentEvidenceResult
		for _, f := range req.Focuses {
			analyzedModules = append(analyzedModules, f.EvidenceFocus.Name)
			path := f.FocusPaths[0]
			p := admittedLearnCurrentPatternForTest("pat-"+f.EvidenceFocus.Name, "Contract "+f.EvidenceFocus.Name, domain.CategoryBusiness, path)
			p.ScopePath = f.EvidenceFocus.Name
			p.EvidenceLocations[0].Line = 2
			focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{
				FocusID:  f.EvidenceFocus.ID,
				Patterns: []domain.Pattern{*p},
			})
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: focuses}, nil
	}
	mock.AnalyzeCurrentDeltaFn = func(ctx context.Context, req *agent.AnalyzeCurrentDeltaBatchRequest) (*agent.AnalyzeCurrentDeltaBatchResult, error) {
		var changes []domain.KnowledgeChange
		for _, f := range req.Focuses {
			analyzedModules = append(analyzedModules, f.EvidenceFocus.Name)
			path := f.FocusPaths[0]
			p := admittedLearnCurrentPatternForTest("pat-"+f.EvidenceFocus.Name, "Updated "+f.EvidenceFocus.Name, domain.CategoryBusiness, path)
			p.ScopePath = f.EvidenceFocus.Name
			p.EvidenceLocations[0].Line = 2
			changes = append(changes, domain.KnowledgeChange{
				FocusAction:   domain.KnowledgeFocusExisting,
				FocusID:       f.EvidenceFocus.ID,
				PatternAction: domain.KnowledgePatternUpdate,
				PatternID:     p.ID,
				Proposal:      p,
				Anchors:       []domain.PatternDiffAnchor{{Path: path, Line: 2, ChangeKind: "present", Description: "signature updated"}},
				Reason:        "exported signature updated",
			})
		}
		return &agent.AnalyzeCurrentDeltaBatchResult{Assessment: "resolved", Changes: changes}, nil
	}

	// Day 0: 首次 --semantic 建立持久化语义基线。
	idxDay0 := makeIndex("func Run(id string) error", "func Format(v string) string")
	_, err := supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, idxDay0, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"orders", "billing"}, analyzedModules)

	// Day 1: 修改 orders 导出签名，跑默认 off 模式 sync（0 Agent 调用）。
	analyzedModules = nil
	writeLearnFile(t, root, "orders/service.go", "package orders\nfunc Run(id string, timeout int) error { return nil }\n")
	idxDay1 := makeIndex("func Run(id string, timeout int) error", "func Format(v string) string")
	_, err = supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{}, root, idxDay1, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Empty(t, analyzedModules)

	// Day 2: 仅修改 billing 函数体（签名不变），再跑默认 off 模式 sync。
	writeLearnFile(t, root, "billing/helper.go", "package billing\nfunc Format(v string) string { return \"[\" + v + \"]\" }\n")
	idxDay2 := makeIndex("func Run(id string, timeout int) error", "func Format(v string) string")
	_, err = supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{}, root, idxDay2, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Empty(t, analyzedModules)

	// Day 3: 发版前跑一次 --semantic：必须仅重跑 orders 模块，跳过仅体修改的 billing 并保留其 stale 知识。
	_, err = supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, idxDay2, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"orders"}, analyzedModules)

	stored, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	byID := make(map[string]domain.Pattern, len(stored))
	for _, p := range stored {
		byID[p.ID] = p
	}
	require.Equal(t, domain.PatternStatusActive, byID["pat-orders"].Status)
	require.Equal(t, domain.PatternStatusStale, byID["pat-billing"].Status)

	// Day 4: 无任何改动再跑 --semantic -> 0 Agent 调用。
	analyzedModules = nil
	_, err = supplementLocalProjectWithDetails(context.Background(), cont, learnCurrentProjectOptions{semantic: true, semanticMode: config.SemanticModeSignature}, root, idxDay2, nil, nil, &learnCurrentProjectResult{}, nil)
	require.NoError(t, err)
	require.Empty(t, analyzedModules)
}

func TestFullModeDoesNotDowngradeToSignatureGate(t *testing.T) {
	prev := &codegraph.Index{
		Files: []codegraph.File{{Path: "service/a.go"}},
		Nodes: []codegraph.Node{{ID: "a1", Path: "service/a.go", Kind: "function", Name: "Alpha", Signature: "func Alpha()", Exported: true}},
	}
	curr := &codegraph.Index{
		Files: []codegraph.File{{Path: "service/a.go"}},
		Nodes: []codegraph.Node{{ID: "a1", Path: "service/a.go", Kind: "function", Name: "Alpha", Signature: "func Alpha()", Exported: true}},
	}
	diff := codegraph.DiffExportedSignatures(prev, curr)
	agg := aggregateCodeModules(curr, nil)

	sigSel := selectModulesForSynthesis(moduleSelectionRequest{
		Index:        curr,
		Aggregation:  agg,
		ChangedPaths: map[string]bool{"service/a.go": true},
		SigDiff:      diff,
		Mode:         config.SemanticModeSignature,
		SemanticCfg:  config.SemanticConfig{MinExportedDelta: 1},
	})
	require.Empty(t, sigSel.SelectedModules, "signature mode must skip body-only edits")
	require.True(t, sigSel.SignatureUnchangedPaths["service/a.go"])

	fullSel := selectModulesForSynthesis(moduleSelectionRequest{
		Index:        curr,
		Aggregation:  agg,
		ChangedPaths: map[string]bool{"service/a.go": true},
		SigDiff:      diff,
		Mode:         config.SemanticModeFull,
		SemanticCfg:  config.SemanticConfig{MinExportedDelta: 2},
	})
	require.Len(t, fullSel.SelectedModules, 1, "full mode must not silently downgrade to signature gate")
	require.Empty(t, fullSel.SignatureUnchangedPaths)
}

func TestModuleSynthesisPartialFailureResumeAndUnavailableAgent(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.LLM.Parallelism = 1
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	// 创建 4 个独立模块，确保打包成 2 批（[mod0, mod1] 和 [mod2, mod3]）。
	index := &codegraph.Index{}
	for i := 0; i < 4; i++ {
		path := fmt.Sprintf("mod%d/service.go", i)
		writeLearnFile(t, root, path, fmt.Sprintf("package mod%d\nfunc Run%d() {}\n", i, i))
		index.Files = append(index.Files, codegraph.File{Path: path})
		index.Nodes = append(index.Nodes, codegraph.Node{ID: fmt.Sprintf("run%d", i), Path: path, Name: fmt.Sprintf("Run%d", i), Kind: "function", Exported: true, Line: 2, EndLine: 2})
	}
	gitAddAll(t, root)

	// 1. Agent 不可用时，挂起全部模块且不推进基线。
	mock.AvailableVal = false
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{semanticMode: config.SemanticModeSignature}, root, index, &learnCurrentProjectResult{}))
	data, err := os.ReadFile(filepath.Join(cont.SeedPath, "runtime", "local-supplement.json"))
	require.NoError(t, err)
	var status supplementStatus
	require.NoError(t, json.Unmarshal(data, &status))
	require.Len(t, status.PendingModules, 4)
	require.Equal(t, "agent", status.PendingModules[0].Failure.Stage)

	// 2. Agent 恢复但第一批失败、第二批成功：第二批提交知识与基线，第一批挂起待续跑。
	mock.AvailableVal = true
	failFirst := true
	calls := 0
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		calls++
		if failFirst && req.Focuses[0].EvidenceFocus.Name == "mod0" {
			return nil, errors.New("first batch transient failure")
		}
		var focuses []agent.AnalyzeCurrentEvidenceResult
		for _, f := range req.Focuses {
			p := admittedLearnCurrentPatternForTest("pat-"+f.EvidenceFocus.Name, "Domain "+f.EvidenceFocus.Name, domain.CategoryBusiness, f.FocusPaths[0])
			p.EvidenceLocations[0].Line = 2
			focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{FocusID: f.EvidenceFocus.ID, Patterns: []domain.Pattern{*p}})
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: focuses}, nil
	}

	var partial learnCurrentProjectResult
	var started, completed []string
	steps := commandutil.NewConsoleStepRunner(commandutil.ConsoleStepRunnerOptions{
		TotalSteps:     learnCurrentSemanticStepTotal,
		OnStepStart:    func(label string) { started = append(started, label) },
		OnStepComplete: func(label string) { completed = append(completed, label) },
	})
	require.NoError(t, steps.Run(i18n.Get("LearnLocalIndex"), func() error { return nil }))
	require.NoError(t, supplementLocalProjectWithSteps(context.Background(), cont, learnCurrentProjectOptions{semanticMode: config.SemanticModeSignature}, root, index, &partial, steps))
	require.Equal(t, []string{
		i18n.Get("LearnLocalIndex"), i18n.Get("ProgressLearnCurrentDetectChanges"),
		i18n.Get("LearnLocalPlan"), i18n.Get("LearnLocalCommitCoverage"),
		i18n.Get("LearnLocalSupplement"), i18n.Get("LearnLocalFinalize"),
	}, started)
	require.Equal(t, started, completed)
	require.Equal(t, 2, partial.savedCount, "second batch must commit even when first batch fails")
	require.Equal(t, 2, partial.pendingCount, "failed batch files must stay pending")

	// 3. 修复后重试：仅重跑失败的 2 个模块（1 次调用），不重跑已完成模块。
	failFirst = false
	callsBefore := calls
	var resumed learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{semanticMode: config.SemanticModeSignature}, root, index, &resumed))
	require.Equal(t, callsBefore+1, calls, "resume must re-run only the failed batch")
	require.Zero(t, resumed.pendingCount)

	stored, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 4)
}

func TestModuleSynthesisUsesConfiguredAgentParallelism(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.LLM.Parallelism = 2
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	// 7 个模块打包成 3 批（[3, 2, 2]），在 parallelism=2 下峰值并发应达到 2。
	index := &codegraph.Index{}
	for i := 0; i < 7; i++ {
		dir := fmt.Sprintf("domain%d", i)
		for j := 0; j < 4; j++ {
			path := fmt.Sprintf("%s/f%d.go", dir, j)
			writeLearnFile(t, root, path, fmt.Sprintf("package %s\nfunc Op%d() {}\n", dir, j))
			index.Files = append(index.Files, codegraph.File{Path: path})
			index.Nodes = append(index.Nodes, codegraph.Node{ID: path, Path: path, Name: fmt.Sprintf("Op%d", j), Kind: "function", Exported: true, Line: 2, EndLine: 2})
		}
	}
	gitAddAll(t, root)

	started := make(chan string, 10)
	release := make(chan struct{})
	var activeMu sync.Mutex
	active, peak := 0, 0
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		activeMu.Lock()
		active++
		peak = max(peak, active)
		activeMu.Unlock()
		defer func() {
			activeMu.Lock()
			active--
			activeMu.Unlock()
		}()
		started <- req.Focuses[0].EvidenceFocus.ID
		select {
		case <-release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		var focuses []agent.AnalyzeCurrentEvidenceResult
		for _, f := range req.Focuses {
			focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{FocusID: f.EvidenceFocus.ID})
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: focuses}, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- supplementLocalProject(ctx, cont, learnCurrentProjectOptions{force: true, semanticMode: config.SemanticModeFull}, root, index, &learnCurrentProjectResult{})
	}()

	observed := 0
	for observed < 2 {
		select {
		case <-started:
			observed++
		case <-ctx.Done():
			close(release)
			require.NoError(t, <-done)
			t.Fatal("independent module batches did not start concurrently")
		}
	}
	close(release)
	require.NoError(t, <-done)
	require.Equal(t, 2, peak)
}

func TestExplicitFocusOverridesDefaultFilterAndScopesBaseline(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	writeLearnFile(t, root, "helper.go", "package sample\nfunc helper() {}\n")
	writeLearnFile(t, root, "main.go", "package sample\nfunc Main() {}\n")
	gitAddAll(t, root)
	index := &codegraph.Index{
		Files: []codegraph.File{{Path: "main.go"}, {Path: "helper.go"}},
		Nodes: []codegraph.Node{
			{ID: "main", Path: "main.go", Kind: "function", Name: "Main", Exported: true, Line: 2, EndLine: 2},
			{ID: "helper", Path: "helper.go", Kind: "function", Name: "helper", Line: 2, EndLine: 2},
		},
	}

	// 先跑一次默认 off 模式提交本地覆盖。
	var offRes learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{}, root, index, &offRes))
	require.Equal(t, 2, offRes.changedCount)

	// 显式 --semantic --focus helper.go：即使已被 off 模式标为 selection_skipped，仍必须聚焦执行。
	var focusedPaths []string
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		for _, f := range req.Focuses {
			focusedPaths = append(focusedPaths, f.FocusPaths...)
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{
			Assessment: "resolved",
			Focuses:    []agent.AnalyzeCurrentEvidenceResult{{FocusID: req.Focuses[0].EvidenceFocus.ID}},
		}, nil
	}
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:   true,
		focusPaths: []string{"helper.go"},
	}, root, index, &learnCurrentProjectResult{}))
	require.Equal(t, []string{"helper.go"}, focusedPaths)
}

func TestModuleSynthesisLocalReviewPersistsVerifiedCapability(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.Semantic.Mode = config.SemanticModeSignature
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	path := "crypto/sm9.go"
	writeLearnFile(t, root, path, "package crypto\nfunc EncryptSM9(key, data []byte) ([]byte, error) { return data, nil }\n")
	gitAddAll(t, root)
	index := &codegraph.Index{
		Files: []codegraph.File{{Path: path}},
		Nodes: []codegraph.Node{{
			ID: "encrypt", Path: path, Kind: "function", Name: "EncryptSM9", Line: 2, EndLine: 2,
			Exported: true, Signature: "(key, data []byte) ([]byte, error)",
		}},
	}
	method := domain.BusinessMethod{
		Name: "EncryptSM9", CodeLocation: domain.CodeLocation{CurrentLocation: path + ":2"},
		Description: "Encrypts data using the existing SM9 implementation.",
		Usage:       "Use for compatible SM9 encryption requests.", Type: "common",
		Function: "invented signature", Prerequisites: "SM9 key", Returns: "ciphertext or error",
	}
	mock.AnalyzeCurrentBatchFn = func(_ context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		candidate := admittedLearnCurrentPatternForTest("sm9-encryption", "SM9 encryption", domain.CategoryUtils, path)
		candidate.EvidenceLocations[0].Line = 2
		candidate.BusinessMethod = &method
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: []agent.AnalyzeCurrentEvidenceResult{{
			FocusID: req.Focuses[0].EvidenceFocus.ID, Patterns: []domain.Pattern{*candidate},
		}}}, nil
	}

	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{}, root, index, &learnCurrentProjectResult{}))
	stored, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, stored, 1)
	require.Equal(t, domain.CategoryUtils, stored[0].Category)
	require.NotNil(t, stored[0].BusinessMethod)
	require.Equal(t, "func EncryptSM9(key, data []byte) ([]byte, error)", stored[0].BusinessMethod.Function)
	require.NotEmpty(t, stored[0].EvidenceLocations[0].ContentHash)
}

func TestSupplementCancellationStopsBeforeSemanticCalls(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	root := cont.ConfigRepo.GetProjectConfig().RootPath
	writeLearnFile(t, root, "main.go", "package main\nfunc Decide() {}\n")
	index := &codegraph.Index{
		Files: []codegraph.File{{Path: "main.go"}},
		Nodes: []codegraph.Node{{Path: "main.go", Kind: "function", Name: "Decide", Exported: true}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := supplementLocalProject(ctx, cont, learnCurrentProjectOptions{semanticMode: config.SemanticModeSignature}, root, index, &learnCurrentProjectResult{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestRunWithStateScopeOptionsPreservesExplicitSemanticForFocusedUnchangedModule(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	writeLearnFile(t, root, "orders/create.go", "package orders\ntype OrderSvc struct{}\nfunc (s *OrderSvc) CreateOrder(id string) error { return nil }\n")
	writeLearnFile(t, root, "billing/charge.go", "package billing\nfunc Charge(id string) error { return nil }\n")
	gitAddAll(t, root)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "orders/create.go", Language: "go", Hash: "h-orders"},
			{Path: "billing/charge.go", Language: "go", Hash: "h-billing"},
		},
		Nodes: []codegraph.Node{
			{ID: "order_svc", Path: "orders/create.go", Name: "OrderSvc", Kind: "struct", Exported: true, Line: 2, EndLine: 2},
			{ID: "create_order", Path: "orders/create.go", Name: "CreateOrder", Kind: "method", Signature: "(id string) error", Exported: true, Line: 3, EndLine: 3},
			{ID: "charge", Path: "billing/charge.go", Name: "Charge", Kind: "function", Signature: "(id string) error", Exported: true, Line: 2, EndLine: 2},
		},
	}
	// 写入已完成的语义基线，模拟已有 semantic-baseline.json 且文件零变更的场景。
	baseline := mergeSemanticBaseline(nil, index, map[string]string{
		"orders/create.go":  "h-orders",
		"billing/charge.go": "h-billing",
	}, nil, nil, nil)
	require.NoError(t, saveSemanticBaseline(cont.SeedPath, baseline))

	focusedModules := []string{}
	mock.AnalyzeCurrentBatchFn = func(_ context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		var focuses []agent.AnalyzeCurrentEvidenceResult
		for _, f := range req.Focuses {
			focusedModules = append(focusedModules, f.EvidenceFocus.Name)
			p := admittedLearnCurrentPatternForTest("orders-create-flow", "Order creation flow", domain.CategoryBusiness, "orders/create.go")
			p.EvidenceLocations[0].Line = 3
			focuses = append(focuses, agent.AnalyzeCurrentEvidenceResult{
				FocusID:  f.EvidenceFocus.ID,
				Patterns: []domain.Pattern{*p},
			})
		}
		return &agent.AnalyzeCurrentCodebaseBatchResult{Assessment: "resolved", Focuses: focuses}, nil
	}

	// 验证 RunWithStateScopeOptions 的选项映射会保留 ExplicitSemantic=true，使 --semantic --focus 不会因基线无变更被静默跳过。
	opts := currentRunOptionsToLearnOptions("sync", "", CurrentRunOptions{
		FocusPaths:       []string{filepath.Join(root, "orders")},
		SemanticMode:     config.SemanticModeSignature,
		ExplicitSemantic: true,
	})
	require.True(t, opts.semantic)
	var res learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     opts.semantic,
		semanticMode: opts.semanticMode,
		focusPaths:   opts.focusPaths,
	}, root, index, &res))
	require.Equal(t, []string{"orders"}, focusedModules)
}

func TestCommitCompletedModuleFilesHandlesNilChangesWithoutPanic(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	require.NoError(t, commitCompletedModuleFiles(context.Background(), cont, nil, []string{"orders/create.go"}))
}

func TestResetPatternsAllowsSemanticRelearnFromCleanBaseline(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cont.ConfigRepo.GetProjectConfig().RootPath

	writeLearnFile(t, root, "orders/service.go", "package orders\ntype OrderDTO struct {\n\tID string\n}\nfunc CreateOrder(req OrderDTO) error { return nil }\n")
	gitAddAll(t, root)

	index := &codegraph.Index{
		Files: []codegraph.File{{Path: "orders/service.go", Language: "go", Hash: "hash-v1"}},
		Nodes: []codegraph.Node{
			{ID: "dto", Path: "orders/service.go", Name: "OrderDTO", Kind: "struct", Exported: true, Line: 2, EndLine: 4},
			{ID: "fn", Path: "orders/service.go", Name: "CreateOrder", Kind: "function", Signature: "(req OrderDTO) error", Exported: true, Line: 5, EndLine: 5},
		},
	}
	codegraph.PopulateStructuralSignatures(root, index)

	calls := 0
	mock.AnalyzeCurrentBatchFn = func(_ context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		calls++
		p := admittedLearnCurrentPatternForTest("order-create", "Create order entry", domain.CategoryBusiness, "orders/service.go")
		p.EvidenceLocations[0].Line = 5
		return &agent.AnalyzeCurrentCodebaseBatchResult{
			Assessment: "resolved",
			Focuses: []agent.AnalyzeCurrentEvidenceResult{{
				FocusID:  req.Focuses[0].EvidenceFocus.ID,
				Patterns: []domain.Pattern{*p},
			}},
		}, nil
	}

	// 1. 首次 --semantic 学习写入模式与 semantic-baseline.json。
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, index, &learnCurrentProjectResult{}))
	require.Equal(t, 1, calls)
	patterns, err := cont.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, patterns, 1)

	// 2. 源码未变再次执行 --semantic 应命中语义基线跳过 Agent 调用。
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, index, &learnCurrentProjectResult{}))
	require.Equal(t, 1, calls)

	// 3. 执行知识重置（patterns + profiles + cache），验证 semantic-baseline.json 一并移走，
	// 随后在不改一行源码的情况下再次执行 --semantic 能够完整重学模式（消除 0 patterns 死锁）。
	require.NoError(t, cont.Close())
	_, err = resetknowledgeForSupplementTest(cont.SeedPath)
	require.NoError(t, err)

	restoreFactory := container.RegisterAgentFactoryForTest("mock", func(container.AgentFactoryOptions) agent.Agent {
		return mock
	})
	t.Cleanup(restoreFactory)

	reopened, err := container.NewContainer(context.Background(), cont.SeedPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = reopened.Close() })
	reopened.Agent = mock
	reopened.AnalyzerSvc = analyzer.NewAnalyzerService(mock, reopened.ConfigRepo)
	reopened.PatternNormSvc = patternnorm.NewServiceWithNormalizer(reopened.PatternRepo, mock)

	require.NoError(t, supplementLocalProject(context.Background(), reopened, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, index, &learnCurrentProjectResult{}))
	require.Equal(t, 2, calls, "reset patterns 后 --semantic 必须重新触发模块合成")
	relearned, err := reopened.PatternRepo.GetAll(context.Background())
	require.NoError(t, err)
	require.Len(t, relearned, 1)
}

func resetknowledgeForSupplementTest(seedPath string) (resetknowledge.Result, error) {
	return resetknowledge.Reset(seedPath, resetknowledge.Scope{
		Patterns: true,
		Profiles: true,
		Cache:    true,
	})
}

func TestBatchProgressTrackerMonotonicCountsHealAndCooldown(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	var updates []string
	runner := commandutil.NewConsoleStepRunner(commandutil.ConsoleStepRunnerOptions{
		TotalSteps: 1,
		OnStepUpdate: func(label string) {
			updates = append(updates, label)
		},
	})

	job1 := moduleBatchJob{number: 1, packs: []*moduleStructuralPack{{}, {}}}
	job2 := moduleBatchJob{number: 2, packs: []*moduleStructuralPack{{}}}
	job3 := moduleBatchJob{number: 3, packs: []*moduleStructuralPack{{}, {}}}

	tracker := newBatchProgressTracker(3, 5, i18n.Get("LearnLocalSupplement"), runner)
	tracker.markStarted(job1)
	tracker.markStarted(job2)
	tracker.markStarted(job3)
	tracker.markHealing(job2)
	tracker.onRetryEvent(agent.RetryInfo{Status: agent.RetryProgressStatusCooldown, WaitDuration: 8 * time.Second})

	// 即使 job3 先于 job1 完成，已完成批次数必须单调递增 0 -> 1 -> 2 -> 3，绝不倒跳。
	tracker.markFinished(job3)
	require.Equal(t, 1, tracker.completedCount())
	tracker.markFinished(job1)
	require.Equal(t, 2, tracker.completedCount())
	tracker.markFinished(job2)
	require.Equal(t, 3, tracker.completedCount())

	joined := strings.Join(updates, "\n")
	require.Contains(t, joined, "已完成 0/3 批")
	require.Contains(t, joined, "已完成 1/3 批")
	require.Contains(t, joined, "已完成 2/3 批")
	require.Contains(t, joined, "已完成 3/3 批")
	require.Contains(t, joined, "候选模块")
	require.NotContains(t, joined, "候选文件")
}

func TestBatchProgressTrackerConcurrentMonotonicStress(t *testing.T) {
	require.NoError(t, i18n.Init("zh-CN"))

	const totalBatches = 64
	const workers = 8

	var recMu sync.Mutex
	var observedBatches []int
	var observedModules []int
	batchPattern := regexp.MustCompile(`已完成 (\d+)/64 批 · 已处理 (\d+)/128 个候选模块`)

	runner := commandutil.NewConsoleStepRunner(commandutil.ConsoleStepRunnerOptions{
		TotalSteps: 1,
		OnStepUpdate: func(label string) {
			matches := batchPattern.FindStringSubmatch(label)
			if len(matches) != 3 {
				return
			}
			b, err1 := strconv.Atoi(matches[1])
			m, err2 := strconv.Atoi(matches[2])
			if err1 != nil || err2 != nil {
				return
			}
			recMu.Lock()
			observedBatches = append(observedBatches, b)
			observedModules = append(observedModules, m)
			recMu.Unlock()
		},
	})

	tracker := newBatchProgressTracker(totalBatches, totalBatches*2, i18n.Get("LearnLocalSupplement"), runner)
	jobs := make(chan moduleBatchJob, totalBatches)
	for i := 1; i <= totalBatches; i++ {
		jobs <- moduleBatchJob{number: i, packs: []*moduleStructuralPack{{}, {}}}
	}
	close(jobs)

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for job := range jobs {
				tracker.markStarted(job)
				if job.number%3 == 0 {
					tracker.onRetryEvent(agent.RetryInfo{Status: agent.RetryProgressStatusCooldown, WaitDuration: 2 * time.Second})
				}
				if job.number%4 == 0 {
					tracker.markHealing(job)
				}
				if job.number%3 == 0 {
					tracker.onRetryEvent(agent.RetryInfo{Status: agent.RetryProgressStatusRecovered})
				}
				tracker.markFinished(job)
			}
		}(w)
	}
	wg.Wait()

	require.Equal(t, totalBatches, tracker.completedCount())
	require.NotEmpty(t, observedBatches)
	require.Equal(t, totalBatches, observedBatches[len(observedBatches)-1])
	require.Equal(t, totalBatches*2, observedModules[len(observedModules)-1])

	for i := 1; i < len(observedBatches); i++ {
		require.GreaterOrEqual(t, observedBatches[i], observedBatches[i-1],
			"completed batches regressed at index %d: %d -> %d", i, observedBatches[i-1], observedBatches[i])
		require.GreaterOrEqual(t, observedModules[i], observedModules[i-1],
			"completed modules regressed at index %d: %d -> %d", i, observedModules[i-1], observedModules[i])
	}
}
