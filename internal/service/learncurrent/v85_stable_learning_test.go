package learncurrent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/service/patternnorm"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestVerifySupplementPatternsStrippingOptionalBusinessMethodDoesNotKillPattern(t *testing.T) {
	input := &agent.LearningSupplement{
		SourceHashes: map[string]string{
			"internal/util/retry.go": "hash-retry",
			"codegen/handler.tpl":    "hash-tpl",
			"internal/err/wrap.go":   "hash-err",
		},
		SourceRanges: map[string][]agent.SourceRange{
			"internal/util/retry.go": {{Start: 1, End: 50}},
			"codegen/handler.tpl":    {{Start: 1, End: 40}},
			"internal/err/wrap.go":   {{Start: 1, End: 30}},
		},
		Symbols: map[string][]agent.SupplementSymbol{
			// 仅登记导出符号，未导出 helper 不在 Symbols 中，模拟 BusinessMethod 校验剥离。
			"internal/util/retry.go": {{Name: "RetryWithBackoff", Line: 10, Signature: "func RetryWithBackoff() error"}},
		},
	}

	// 1. 高置信架构契约模式（CategoryAPI）携带指向未导出符号的可选 BusinessMethod：剥离入口后仍满足 IsSemanticKnowledge，模式保留不反杀。
	apiContract := domain.NewPattern("api-retry", "Retry Backoff Contract", domain.CategoryAPI)
	apiContract.Rule = "Use bounded exponential backoff for transient upstream RPC failures."
	apiContract.Confidence = 0.88
	apiContract.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/util/retry.go", Line: 18}}
	apiContract.BusinessMethod = &domain.BusinessMethod{
		Name:          "internalBackoffHelper",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/util/retry.go:18"},
		Function:      "func internalBackoffHelper()",
		Description:   "Computes capped retry jitter delay.",
		Usage:         "Used internally by retry loop.",
		Prerequisites: "positive attempt counter",
		Returns:       "bounded backoff duration",
		Type:          "common",
	}

	// 2. 模板文件模式即使附带被剥离的 BusinessMethod，也应完整保留模式本体并清空 BusinessMethod。
	tplPattern := domain.NewPattern("tpl-layout", "Handler Template Layout", domain.CategoryStructure)
	tplPattern.Rule = "Keep generated handler template aligned with service interface."
	tplPattern.Confidence = 0.78
	tplPattern.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "codegen/handler.tpl", Line: 5}}
	tplPattern.BusinessMethod = &domain.BusinessMethod{
		Name:          "RenderHandler",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "codegen/handler.tpl:5"},
		Function:      "template RenderHandler",
		Description:   "Renders HTTP handler scaffolding.",
		Usage:         "Invoked by code generator.",
		Prerequisites: "valid endpoint descriptor",
		Returns:       "rendered source file",
		Type:          "common",
	}

	// 3. 普通 error/utils 样板即便挂一个幻觉/未验证的 BusinessMethod，剥离后也必须被统一门控 IsSemanticKnowledge 拦截，防止僵尸模式绕过。
	hallucinatedUtils := domain.NewPattern("util-hallucinated", "Generic Helper", domain.CategoryUtils)
	hallucinatedUtils.Rule = "Format helper string."
	hallucinatedUtils.Confidence = 0.72
	hallucinatedUtils.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/util/retry.go", Line: 18}}
	hallucinatedUtils.BusinessMethod = &domain.BusinessMethod{
		Name:          "nonExistentHelper",
		CodeLocation:  domain.CodeLocation{CurrentLocation: "internal/util/retry.go:18"},
		Function:      "func nonExistentHelper()",
		Description:   "Formats helper value.",
		Usage:         "Call internally.",
		Prerequisites: "non-empty input",
		Returns:       "formatted string",
		Type:          "common",
	}

	genericErr := domain.NewPattern("err-generic", "Generic Error", domain.CategoryError)
	genericErr.Rule = "Return errors to caller."
	genericErr.Confidence = 0.9
	genericErr.EvidenceLocations = []domain.PatternEvidenceLocation{{Path: "internal/err/wrap.go", Line: 4}}

	verified := verifySupplementPatterns([]domain.Pattern{*apiContract, *tplPattern, *hallucinatedUtils, *genericErr}, input)
	require.Len(t, verified, 2)

	byID := map[string]domain.Pattern{}
	for _, p := range verified {
		byID[p.ID] = p
		require.True(t, p.IsSemanticKnowledge(), "every verified pattern must satisfy downstream IsSemanticKnowledge invariant")
	}
	require.Contains(t, byID, "api-retry")
	require.Nil(t, byID["api-retry"].BusinessMethod, "unverified optional BusinessMethod must be stripped")
	require.Equal(t, "hash-retry", byID["api-retry"].EvidenceLocations[0].ContentHash)

	require.Contains(t, byID, "tpl-layout")
	require.Nil(t, byID["tpl-layout"].BusinessMethod)
	require.Equal(t, "hash-tpl", byID["tpl-layout"].EvidenceLocations[0].ContentHash)
	require.NotContains(t, byID, "util-hallucinated")
	require.NotContains(t, byID, "err-generic")
}

func TestGraphReachabilityAndInDegreePrioritizesCoreFilesAndSkipsIsolatedDeadDirs(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "cmd/app/main.go", "package main\nfunc main() { Serve() }\n")
	writeLearnFile(t, root, "internal/core/hot_engine.go", "package core\nfunc RunEngine() error { return nil }\n")
	writeLearnFile(t, root, "internal/core/cold_helper.go", "package core\nfunc UnusedHelper() error { return nil }\n")
	writeLearnFile(t, root, "internal/store/repo.go", "package store\nfunc SaveRecord() error { return nil }\n")
	writeLearnFile(t, root, "plugins/auth/plugin.go", "package auth\nfunc InitPlugin() error { return nil }\n")
	writeLearnFile(t, root, "legacy/dead_island/old.go", "package dead\nfunc abandonedHelper() error { return nil }\n")
	writeLearnFile(t, root, "scripts/adhoc/sync.js", "function runOnce() { return 1; }\nrunOnce();\n")
	writeLearnFile(t, root, "codegen/api/handler.tpl", "{{- define \"Handler\" -}}\nfunc Handle() {}\n{{- end -}}\n")

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "cmd/app/main.go", Language: "go"},
			{Path: "internal/core/hot_engine.go", Language: "go"},
			{Path: "internal/core/cold_helper.go", Language: "go"},
			{Path: "internal/store/repo.go", Language: "go"},
			{Path: "plugins/auth/plugin.go", Language: "go"},
			{Path: "legacy/dead_island/old.go", Language: "go"},
			{Path: "scripts/adhoc/sync.js", Language: "javascript"},
		},
		Unindexed: []string{"codegen/api/handler.tpl"},
		Nodes: []codegraph.Node{
			{ID: "main", Path: "cmd/app/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 2, Signature: "func main()"},
			{ID: "engine", Path: "internal/core/hot_engine.go", Name: "RunEngine", Kind: "function", Exported: true, Line: 2, EndLine: 2, CrossFileInDegree: 3},
			{ID: "cold", Path: "internal/core/cold_helper.go", Name: "UnusedHelper", Kind: "function", Exported: true, Line: 2, EndLine: 2},
			{ID: "save", Path: "internal/store/repo.go", Name: "SaveRecord", Kind: "function", Exported: true, Line: 2, EndLine: 2, CrossFileInDegree: 2},
			{ID: "plugin", Path: "plugins/auth/plugin.go", Name: "InitPlugin", Kind: "function", Exported: true, Line: 2, EndLine: 2},
			{ID: "dead", Path: "legacy/dead_island/old.go", Name: "abandonedHelper", Kind: "function", Exported: false, Line: 2, EndLine: 2},
			{ID: "script", Path: "scripts/adhoc/sync.js", Name: "runOnce", Kind: "function", Exported: false, Line: 1, EndLine: 1, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
		},
		Dependencies: []codegraph.Dependency{
			{Source: "cmd/app/main.go", Target: "internal/core/hot_engine.go"},
			{Source: "internal/core/hot_engine.go", Target: "internal/store/repo.go"},
			{Source: "scripts/adhoc/sync.js", Target: "internal/store/repo.go"},
		},
		Calls: []codegraph.Call{
			{Source: "main", Target: "engine"},
			{Source: "engine", Target: "save"},
		},
	}

	agg := aggregateCodeModulesWithRoot(root, index, nil)
	require.Contains(t, agg.FileToModule, "internal/core/hot_engine.go")
	require.Contains(t, agg.FileToModule, "internal/store/repo.go")
	require.Contains(t, agg.FileToModule, "codegen/api/handler.tpl")
	// 含导出符号的独立插件目录绝不可被物理删除。
	require.Contains(t, agg.FileToModule, "plugins/auth/plugin.go")

	// 叶子级纯未导出孤立死目录被图可达性跳过，独立自调用脚本前移到模块候选池过滤。
	require.NotContains(t, agg.FileToModule, "legacy/dead_island/old.go")
	require.Equal(t, "isolated 0-in-degree unreachable directory", agg.FilteredReason["legacy/dead_island/old.go"])
	require.NotContains(t, agg.FileToModule, "scripts/adhoc/sync.js")
	require.Equal(t, "standalone unexported self-invoked script", agg.FilteredReason["scripts/adhoc/sync.js"])

	// 模块内排序：高入度且入口可达的 hot_engine.go 必须排在 0 入度不可达的 cold_helper.go 之前（即便字母序 cold < hot）。
	pack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:            "mod-core",
		Path:          "internal/core",
		Files:         []string{"internal/core/cold_helper.go", "internal/core/hot_engine.go"},
		ExportedCount: 2,
	}, agg.FileToModule, nil, nil)
	require.NoError(t, err)
	hotPos := strings.Index(pack.Summary, "`internal/core/hot_engine.go`")
	coldPos := strings.Index(pack.Summary, "`internal/core/cold_helper.go`")
	require.Greater(t, hotPos, 0)
	require.Greater(t, coldPos, 0)
	require.Less(t, hotPos, coldPos, "high-in-degree entry-reachable core file must rank ahead of unreachable 0-in-degree sibling")
}

func TestCompactDeclarativeAndCodeBatchingReducesBatchCountSignificantly(t *testing.T) {
	// 1. 48 个紧凑模板/声明式模块：旧基线 ff36a78 按 4/批需 12 批；现按 8/批紧凑合并至 6 批（-50%）。
	declPacks48 := make([]*moduleStructuralPack, 0, 48)
	for i := 0; i < 48; i++ {
		modPath := fmt.Sprintf("codegen/dom_%02d", i)
		declPacks48 = append(declPacks48, &moduleStructuralPack{
			Module: candidateModule{
				ID:    fmt.Sprintf("mod-tpl-%02d", i),
				Path:  modPath,
				Files: []string{modPath + "/handler.tpl", modPath + "/model.tmpl"},
			},
			Summary: strings.Repeat("t", 2000),
			Focus: domain.EvidenceFocus{
				ID:         fmt.Sprintf("mod-tpl-%02d", i),
				Name:       modPath,
				EntryPaths: []string{modPath + "/handler.tpl"},
			},
		})
	}
	declJobs48, err := packModuleBatches(declPacks48, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.LessOrEqual(t, len(declJobs48), 6, "48 compact declarative modules must not explode into 12 batches")
	for _, job := range declJobs48 {
		totalBytes := 0
		for _, p := range job.packs {
			totalBytes += len(p.Summary)
		}
		require.LessOrEqual(t, totalBytes, defaultModuleBatchByteLimit)
	}

	// 2. 16 个常规代码模块：旧基线 ff36a78 按 3/批需 6 批；现提前升至 4/批收敛为 4 批（-33%）。
	codePacks16 := make([]*moduleStructuralPack, 0, 16)
	for i := 0; i < 16; i++ {
		modPath := fmt.Sprintf("internal/svc_%02d", i)
		codePacks16 = append(codePacks16, &moduleStructuralPack{
			Module: candidateModule{
				ID:    fmt.Sprintf("mod-code-%02d", i),
				Path:  modPath,
				Files: []string{modPath + "/service.go"},
			},
			Summary: strings.Repeat("c", 4000),
			Focus: domain.EvidenceFocus{
				ID:         fmt.Sprintf("mod-code-%02d", i),
				Name:       modPath,
				EntryPaths: []string{modPath + "/service.go"},
			},
		})
	}
	codeJobs16, err := packModuleBatches(codePacks16, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.Equal(t, 4, len(codeJobs16), "16 code modules should pack into 4 batches (-33% vs ff36a78)")
}

func TestCollectRepoDocExcerptsIncludesReadmeDocsAndTestsReadmeUnder2KB(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.md")
	require.NoError(t, os.WriteFile(outside, []byte("# Secret Outside Repo\nDo not leak.\n"), 0644))

	writeLearnFile(t, root, "README.md", strings.Join([]string{
		"[![Build](https://example.com/badge.svg)](https://example.com)",
		"<!-- internal html banner -->",
		"# Payment Ledger Engine",
		"Core settlement and reconciliation workflow with idempotent ledger postings.",
		strings.Repeat("中文架构说明条目，用于验证多字节截断安全边界与预算控制。\n", 40),
	}, "\n"))
	writeLearnFile(t, root, "tests/README.md", "# Test Suite\nRun `go test ./...` for unit tests and integration smoke checks.\n")
	writeLearnFile(t, root, "docs/architecture.md", "# Architecture\nSeparates command ingestion from ledger persistence.\n")
	writeLearnFile(t, root, "docs/protocol.md", "# Wire Protocol\nUses versioned protobuf frames with strict timeout budgets.\n")
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "docs", "escape.md")))

	excerpt := collectRepoDocExcerpts(root)
	require.NotEmpty(t, excerpt)
	require.LessOrEqual(t, len(excerpt), repoDocExcerptMaxBytes, "repo doc excerpts must stay strictly <= 2KB")
	require.True(t, utf8.ValidString(excerpt), "truncated excerpt must remain valid UTF-8")
	require.Contains(t, excerpt, "`README.md`")
	require.Contains(t, excerpt, "`tests/README.md`")
	require.Contains(t, excerpt, "`docs/architecture.md`")
	require.NotContains(t, excerpt, "badge.svg")
	require.NotContains(t, excerpt, "internal html banner")
	require.NotContains(t, excerpt, "Secret Outside Repo")
}

func TestPureBindingRepoInjectsGroupedSignatureDigestAndAuthorityPrecedenceWithZeroExtraCalls(t *testing.T) {
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	cfg := cont.ConfigRepo.Get()
	cfg.Semantic.Mode = config.SemanticModeSignature
	require.NoError(t, cont.ConfigRepo.Update(cfg))
	cont.PatternReader = cont.PatternRepo
	mock := cont.Agent.(*mocks.MockAgent)
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mock, cont.ConfigRepo)
	cont.PatternNormSvc = patternnorm.NewServiceWithNormalizer(cont.PatternRepo, mock)
	root := cfg.Project.RootPath

	writeLearnFile(t, root, "README.md", "# Native Crypto Binding SDK\nProvides thin Go wrappers over generated C FFI bindings.\n")
	writeLearnFile(t, root, "tests/README.md", "# Binding Tests\nVerify roundtrip signing and session cleanup.\n")
	writeLearnFile(t, root, "client/wrapper.go", "package client\n// OpenSession creates a managed wrapper session.\nfunc OpenSession(cfg string) error { return nil }\n")
	writeLearnFile(t, root, "ffi/bindings.go", "// Code generated by ffi-bindgen. DO NOT EDIT.\npackage ffi\n"+
		"type Handle struct{}\n"+
		"func InitLib() int { return 0 }\n"+
		"func OpenHandle() Handle { return Handle{} }\n"+
		"func CloseHandle(h Handle) {}\n"+
		"func SignPayload(h Handle, data []byte) []byte { return data }\n"+
		"func VerifyPayload(h Handle, sig []byte) bool { return true }\n"+
		"func DeriveKey(h Handle) []byte { return nil }\n"+
		"func ExportCert(h Handle) []byte { return nil }\n"+
		"func ImportCert(h Handle, raw []byte) error { return nil }\n")
	gitAddAll(t, root)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "client/wrapper.go", Language: "go"},
			{Path: "ffi/bindings.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "open-sess", Path: "client/wrapper.go", Name: "OpenSession", Kind: "function", Exported: true, Line: 3, EndLine: 3, Signature: "func OpenSession(cfg string) error"},
			{ID: "h-type", Path: "ffi/bindings.go", Name: "Handle", Kind: "struct", Exported: true, Line: 3, EndLine: 3, Signature: "type Handle struct{}"},
			{ID: "init-lib", Path: "ffi/bindings.go", Name: "InitLib", Kind: "function", Exported: true, Line: 4, EndLine: 4, Signature: "func InitLib() int"},
			{ID: "open-h", Path: "ffi/bindings.go", Name: "OpenHandle", Kind: "function", Exported: true, Line: 5, EndLine: 5, Signature: "func OpenHandle() Handle"},
			{ID: "close-h", Path: "ffi/bindings.go", Name: "CloseHandle", Kind: "function", Exported: true, Line: 6, EndLine: 6, Signature: "func CloseHandle(h Handle)"},
			{ID: "sign", Path: "ffi/bindings.go", Name: "SignPayload", Kind: "function", Exported: true, Line: 7, EndLine: 7, Signature: "func SignPayload(h Handle, data []byte) []byte"},
			{ID: "verify", Path: "ffi/bindings.go", Name: "VerifyPayload", Kind: "function", Exported: true, Line: 8, EndLine: 8, Signature: "func VerifyPayload(h Handle, sig []byte) bool"},
			{ID: "derive", Path: "ffi/bindings.go", Name: "DeriveKey", Kind: "function", Exported: true, Line: 9, EndLine: 9, Signature: "func DeriveKey(h Handle) []byte"},
			{ID: "export", Path: "ffi/bindings.go", Name: "ExportCert", Kind: "function", Exported: true, Line: 10, EndLine: 10, Signature: "func ExportCert(h Handle) []byte"},
			{ID: "import", Path: "ffi/bindings.go", Name: "ImportCert", Kind: "function", Exported: true, Line: 11, EndLine: 11, Signature: "func ImportCert(h Handle, raw []byte) error"},
		},
	}

	// 验证 <=70% 时不触发纯绑定摘要。
	halfIndex := &codegraph.Index{
		Files: index.Files,
		Nodes: []codegraph.Node{index.Nodes[0], index.Nodes[1]},
	}
	require.Empty(t, buildGeneratedBindingsDigest(root, halfIndex, nil))

	calls := 0
	var capturedEvidence string
	mock.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		calls++
		sup := agent.CurrentLearningSupplement(ctx)
		require.NotNil(t, sup)
		capturedEvidence = sup.Evidence
		p := admittedLearnCurrentPatternForTest("client-open-session", "Open managed wrapper session", domain.CategoryBusiness, "client/wrapper.go")
		p.EvidenceLocations[0].Line = 3
		return &agent.AnalyzeCurrentCodebaseBatchResult{
			Assessment: "resolved",
			Focuses: []agent.AnalyzeCurrentEvidenceResult{{
				FocusID:  req.Focuses[0].EvidenceFocus.ID,
				Patterns: []domain.Pattern{*p},
			}},
		}, nil
	}

	var res learnCurrentProjectResult
	require.NoError(t, supplementLocalProject(context.Background(), cont, learnCurrentProjectOptions{
		semantic:     true,
		semanticMode: config.SemanticModeSignature,
	}, root, index, &res))
	require.Equal(t, 1, calls, "pure-binding summary and repo docs must inject into existing batch with zero extra LLM calls")

	var payload struct {
		RepoDocs          string `json:"repo_docs"`
		GeneratedBindings string `json:"generated_bindings"`
		Boundary          string `json:"boundary"`
	}
	require.NoError(t, json.Unmarshal([]byte(capturedEvidence), &payload))
	require.Contains(t, payload.RepoDocs, "Native Crypto Binding SDK")
	require.Contains(t, payload.RepoDocs, "`tests/README.md`")
	require.LessOrEqual(t, len(payload.RepoDocs), repoDocExcerptMaxBytes)
	require.Contains(t, payload.GeneratedBindings, "Pure-binding repository detected")
	require.Contains(t, payload.GeneratedBindings, "SignPayload")
	require.Contains(t, payload.GeneratedBindings, "### `ffi`")
	require.Contains(t, payload.Boundary, "STRICTLY OVERRIDE inline source comments")
	require.Contains(t, payload.Boundary, "forbidden directories")
}

func TestModulePackDualSideGateBlocksGoMainAndNonGoStandaloneScripts(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "cmd/app/main.go", "package main\nfunc main() { Start() }\nfunc Start() error { return nil }\n")
	writeLearnFile(t, root, "scripts/sync.js", "function runOneOff() { return 1; }\nrunOneOff();\n")
	writeLearnFile(t, root, "scripts/cli.ts", "function execLocal() { return 2; }\nexecLocal();\nexport function runShared() { return 3; }\nrunShared();\n")
	writeLearnFile(t, root, "scripts/job.py", "def _adhoc():\n    return 1\n_adhoc()\ndef reused_helper():\n    return 2\nreused_helper()\n")
	writeLearnFile(t, root, "scripts/caller.py", "from job import reused_helper\ndef invoke():\n    return reused_helper()\n")

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "cmd/app/main.go", Language: "go"},
			{Path: "scripts/sync.js", Language: "javascript"},
			{Path: "scripts/cli.ts", Language: "typescript"},
			{Path: "scripts/job.py", Language: "python"},
			{Path: "scripts/caller.py", Language: "python"},
		},
		Nodes: []codegraph.Node{
			{ID: "go-main", Path: "cmd/app/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 2},
			{ID: "go-start", Path: "cmd/app/main.go", Name: "Start", Kind: "function", Exported: true, Line: 3, EndLine: 3},
			{ID: "js-oneoff", Path: "scripts/sync.js", Name: "runOneOff", Kind: "function", Exported: false, Line: 1, EndLine: 1, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			{ID: "ts-local", Path: "scripts/cli.ts", Name: "execLocal", Kind: "function", Exported: false, Line: 1, EndLine: 1, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			{ID: "ts-shared", Path: "scripts/cli.ts", Name: "runShared", Kind: "function", Exported: true, Line: 3, EndLine: 3, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			{ID: "py-adhoc", Path: "scripts/job.py", Name: "_adhoc", Kind: "function", Exported: false, Line: 1, EndLine: 2, TopLevelSelfInvoked: true, CrossFileInDegree: 0},
			{ID: "py-reused", Path: "scripts/job.py", Name: "reused_helper", Kind: "function", Exported: false, Line: 4, EndLine: 5, TopLevelSelfInvoked: true, CrossFileInDegree: 1},
			{ID: "py-invoke", Path: "scripts/caller.py", Name: "invoke", Kind: "function", Exported: true, Line: 2, EndLine: 3},
		},
		Calls: []codegraph.Call{
			{Source: "py-invoke", Target: "py-reused"},
		},
	}

	files := []string{"cmd/app/main.go", "scripts/sync.js", "scripts/cli.ts", "scripts/job.py", "scripts/caller.py"}
	fileToMod := map[string]string{}
	for _, f := range files {
		fileToMod[f] = "."
	}
	pack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:            "mod-scripts",
		Path:          ".",
		Files:         files,
		ExportedCount: 4,
	}, fileToMod, nil, nil)
	require.NoError(t, err)

	symNames := func(path string) []string {
		var out []string
		for _, s := range pack.Symbols[path] {
			out = append(out, s.Name)
		}
		return out
	}

	require.Equal(t, []string{"Start"}, symNames("cmd/app/main.go"))
	require.Empty(t, symNames("scripts/sync.js"), "JS unexported 0-indegree self-invoked script must be blocked")
	require.Equal(t, []string{"runShared"}, symNames("scripts/cli.ts"), "TS local standalone script blocked while exported function kept")
	require.Equal(t, []string{"reused_helper"}, symNames("scripts/job.py"), "Python adhoc script blocked while cross-file-called helper kept")
}

func TestAggregateCodeModulesZeroFalseKillAcrossRepoArchetypes(t *testing.T) {
	t.Run("pure public Go library keeps all packages", func(t *testing.T) {
		index := &codegraph.Index{
			Files: []codegraph.File{
				{Path: "pkg/auth/verifier.go", Language: "go"},
				{Path: "pkg/token/jwt.go", Language: "go"},
				{Path: "pkg/codec/json.go", Language: "go"},
			},
			Nodes: []codegraph.Node{
				{ID: "verify", Path: "pkg/auth/verifier.go", Name: "VerifyToken", Kind: "function", Exported: true, Line: 3, EndLine: 10},
				{ID: "parse", Path: "pkg/token/jwt.go", Name: "ParseJWT", Kind: "function", Exported: true, Line: 3, EndLine: 12},
				{ID: "encode", Path: "pkg/codec/json.go", Name: "Encode", Kind: "function", Exported: true, Line: 3, EndLine: 9},
			},
			Dependencies: []codegraph.Dependency{
				{Source: "pkg/auth/verifier.go", Target: "pkg/token/jwt.go"},
				{Source: "pkg/token/jwt.go", Target: "pkg/codec/json.go"},
			},
			Calls: []codegraph.Call{
				{Source: "verify", Target: "parse"},
				{Source: "parse", Target: "encode"},
			},
		}
		agg := aggregateCodeModules(index, nil)
		require.NotEmpty(t, agg.Modules)
		require.Empty(t, agg.FilteredReason)
		for _, f := range index.Files {
			require.Contains(t, agg.FileToModule, f.Path, "pure Go library file %s must never be killed", f.Path)
		}
	})

	t.Run("dynamic-route TSX frontend without component nodes keeps all modules", func(t *testing.T) {
		index := &codegraph.Index{
			Files: []codegraph.File{
				{Path: "src/pages/orders.tsx", Language: "tsx"},
				{Path: "src/api/orders.ts", Language: "typescript"},
				{Path: "src/utils/http.ts", Language: "typescript"},
			},
			Nodes: []codegraph.Node{
				{ID: "orders-page", Path: "src/pages/orders.tsx", Name: "OrdersPage", Kind: "function", Exported: true, Line: 4, EndLine: 30},
				{ID: "fetch-orders", Path: "src/api/orders.ts", Name: "fetchOrders", Kind: "function", Exported: true, Line: 3, EndLine: 15},
				{ID: "request", Path: "src/utils/http.ts", Name: "requestJSON", Kind: "function", Exported: true, Line: 2, EndLine: 18},
			},
			Dependencies: []codegraph.Dependency{
				{Source: "src/pages/orders.tsx", Target: "src/api/orders.ts"},
				{Source: "src/api/orders.ts", Target: "src/utils/http.ts"},
			},
			Calls: []codegraph.Call{
				{Source: "orders-page", Target: "fetch-orders"},
				{Source: "fetch-orders", Target: "request"},
			},
		}
		agg := aggregateCodeModules(index, nil)
		require.NotEmpty(t, agg.Modules)
		require.Empty(t, agg.FilteredReason)
		for _, f := range index.Files {
			require.Contains(t, agg.FileToModule, f.Path, "dynamic-route TSX file %s must never be killed", f.Path)
		}
	})

	t.Run("multi-plugin repo preserves independent exported plugins", func(t *testing.T) {
		index := &codegraph.Index{
			Files: []codegraph.File{
				{Path: "cmd/host/main.go", Language: "go"},
				{Path: "internal/core/runtime.go", Language: "go"},
				{Path: "plugins/audit/plugin.go", Language: "go"},
				{Path: "plugins/billing/plugin.go", Language: "go"},
			},
			Nodes: []codegraph.Node{
				{ID: "host-main", Path: "cmd/host/main.go", Name: "main", Kind: "function", Exported: false, Line: 3, EndLine: 5, Signature: "func main()"},
				{ID: "boot", Path: "internal/core/runtime.go", Name: "BootHost", Kind: "function", Exported: true, Line: 3, EndLine: 15},
				{ID: "audit", Path: "plugins/audit/plugin.go", Name: "RegisterAuditPlugin", Kind: "function", Exported: true, Line: 3, EndLine: 12},
				{ID: "billing", Path: "plugins/billing/plugin.go", Name: "RegisterBillingPlugin", Kind: "function", Exported: true, Line: 3, EndLine: 12},
			},
			Dependencies: []codegraph.Dependency{
				{Source: "cmd/host/main.go", Target: "internal/core/runtime.go"},
			},
			Calls: []codegraph.Call{
				{Source: "host-main", Target: "boot"},
			},
		}
		agg := aggregateCodeModules(index, nil)
		require.NotEmpty(t, agg.Modules)
		for _, f := range index.Files {
			require.Contains(t, agg.FileToModule, f.Path, "plugin or host file %s must never be killed", f.Path)
		}
	})

	t.Run("Node/TS application entry keeps entire src tree", func(t *testing.T) {
		index := &codegraph.Index{
			Files: []codegraph.File{
				{Path: "src/server/index.ts", Language: "typescript"},
				{Path: "src/routes/orders.ts", Language: "typescript"},
				{Path: "src/services/orders.ts", Language: "typescript"},
			},
			Nodes: []codegraph.Node{
				{ID: "srv", Path: "src/server/index.ts", Name: "startServer", Kind: "function", Exported: false, Line: 4, EndLine: 20, TopLevelSelfInvoked: true},
				{ID: "rt", Path: "src/routes/orders.ts", Name: "mountOrderRoutes", Kind: "function", Exported: true, Line: 3, EndLine: 16},
				{ID: "svc", Path: "src/services/orders.ts", Name: "createOrder", Kind: "function", Exported: true, Line: 3, EndLine: 18},
			},
			Dependencies: []codegraph.Dependency{
				{Source: "src/server/index.ts", Target: "src/routes/orders.ts"},
				{Source: "src/routes/orders.ts", Target: "src/services/orders.ts"},
			},
			Calls: []codegraph.Call{
				{Source: "srv", Target: "rt"},
				{Source: "rt", Target: "svc"},
			},
		}
		agg := aggregateCodeModules(index, nil)
		require.NotEmpty(t, agg.Modules)
		require.Empty(t, agg.FilteredReason)
		for _, f := range index.Files {
			require.Contains(t, agg.FileToModule, f.Path, "Node/TS app file %s must never be killed", f.Path)
		}
	})
}

func TestRealCodeGraphScanBlocksPythonAndAsyncJSStandaloneScriptsPreservesExportedTSMain(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "scripts/job.py", "def helper():\n    return 1\ndef run_job():\n    return helper()\nrun_job()\n")
	writeLearnFile(t, root, "scripts/async_sync.js", "function reloadRoutes() { return 1; }\nasync function main() { return reloadRoutes(); }\nmain().catch((err) => { console.error(err); });\n")
	writeLearnFile(t, root, "scripts/async_tool.ts", "function reloadRoutes(): number { return 1; }\nasync function main(): Promise<number> { return reloadRoutes(); }\nmain().catch((err) => { console.error(err); });\n")
	writeLearnFile(t, root, "web/entry.ts", "export function main(req: string): string { return req; }\n")
	writeLearnFile(t, root, "lib/shared.py", "def shared_fn():\n    return 2\nshared_fn()\n")
	writeLearnFile(t, root, "app/caller.py", "from lib.shared import shared_fn\ndef use_shared():\n    return shared_fn()\n")

	paths := []string{
		"scripts/job.py",
		"scripts/async_sync.js",
		"scripts/async_tool.ts",
		"web/entry.ts",
		"lib/shared.py",
		"app/caller.py",
	}
	index, err := codegraph.Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)

	fileToMod := map[string]string{}
	for _, p := range paths {
		fileToMod[p] = "."
	}
	pack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:            "mod-real-scripts",
		Path:          ".",
		Files:         paths,
		ExportedCount: 6,
	}, fileToMod, nil, nil)
	require.NoError(t, err)

	symNames := func(path string) []string {
		var out []string
		for _, s := range pack.Symbols[path] {
			out = append(out, s.Name)
		}
		return out
	}

	require.Empty(t, symNames("scripts/job.py"), "Python non-underscore standalone script run_job/helper without external importers must be blocked")
	require.Empty(t, symNames("scripts/async_sync.js"), "JS async main().catch(...) and its same-file unexported helper reloadRoutes must be blocked")
	require.Empty(t, symNames("scripts/async_tool.ts"), "TS async main().catch(...) and its same-file unexported helper reloadRoutes must be blocked")
	require.Equal(t, []string{"main"}, symNames("web/entry.ts"), "TS export function main must remain eligible")
	require.Equal(t, []string{"shared_fn"}, symNames("lib/shared.py"), "imported Python module function must remain eligible")
}

func TestPackModuleBatchesAccountsForContextDigestBudgetAndMergesSmallMixedRepo(t *testing.T) {
	// 1. 扣除 RepoDocs + GeneratedBindings 字节开销，确保单批总载荷（模块摘要 + 注入上下文）不超 56KB。
	digest := repoContextDigest{
		RepoDocs:          strings.Repeat("d", 2048),
		GeneratedBindings: strings.Repeat("b", 6*1024),
	}
	fullPacks := make([]*moduleStructuralPack, 0, 4)
	for i := 0; i < 4; i++ {
		modPath := fmt.Sprintf("internal/mod_%02d", i)
		fullPacks = append(fullPacks, &moduleStructuralPack{
			Module:  candidateModule{ID: fmt.Sprintf("m-%d", i), Path: modPath, Files: []string{modPath + "/svc.go"}},
			Summary: strings.Repeat("s", modulePackMaxBytes),
			Focus:   domain.EvidenceFocus{ID: fmt.Sprintf("m-%d", i), Name: modPath, EntryPaths: []string{modPath + "/svc.go"}},
		})
	}
	jobs, err := packModuleBatchesWithContext(fullPacks, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize, digest)
	require.NoError(t, err)
	require.Len(t, jobs, 2, "4×14KB packs plus 8KB digest must split to stay within 56KB total budget")
	for _, job := range jobs {
		total := len(digest.RepoDocs) + len(digest.GeneratedBindings)
		for _, p := range job.packs {
			total += len(p.Summary)
		}
		require.LessOrEqual(t, total, defaultModuleBatchByteLimit, "batch summary + repo context digest must not exceed 56KB")
	}

	// 2. 小型混合仓（2 个常规模块 + 2 个紧凑模板模块 <= 4）：应合并为 1 个批次而非无谓拆成 2 批。
	smallMixed := []*moduleStructuralPack{
		{
			Module:  candidateModule{ID: "reg-1", Path: "internal/orders", Files: []string{"internal/orders/svc.go"}},
			Summary: strings.Repeat("r", 3000),
			Focus:   domain.EvidenceFocus{ID: "reg-1", Name: "internal/orders", EntryPaths: []string{"internal/orders/svc.go"}},
		},
		{
			Module:  candidateModule{ID: "reg-2", Path: "internal/billing", Files: []string{"internal/billing/svc.go"}},
			Summary: strings.Repeat("r", 3000),
			Focus:   domain.EvidenceFocus{ID: "reg-2", Name: "internal/billing", EntryPaths: []string{"internal/billing/svc.go"}},
		},
		{
			Module:  candidateModule{ID: "tpl-1", Path: "codegen/api", Files: []string{"codegen/api/handler.tpl"}},
			Summary: strings.Repeat("t", 1500),
			Focus:   domain.EvidenceFocus{ID: "tpl-1", Name: "codegen/api", EntryPaths: []string{"codegen/api/handler.tpl"}},
		},
		{
			Module:  candidateModule{ID: "tpl-2", Path: "codegen/rpc", Files: []string{"codegen/rpc/service.tmpl"}},
			Summary: strings.Repeat("t", 1500),
			Focus:   domain.EvidenceFocus{ID: "tpl-2", Name: "codegen/rpc", EntryPaths: []string{"codegen/rpc/service.tmpl"}},
		},
	}
	mixedJobs, err := packModuleBatchesWithContext(smallMixed, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize, repoContextDigest{})
	require.NoError(t, err)
	require.Len(t, mixedJobs, 1, "small mixed repo with <= maxModuleBatchSize modules should merge into a single batch")
	require.Len(t, mixedJobs[0].packs, 4)
}
