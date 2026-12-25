package learncurrent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/knowledge"
	"github.com/silaswei-io/skills-seed/internal/repositoryscope"
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
	"github.com/stretchr/testify/require"
)

func TestCoreArchitecturalSlotReservationAndCompactBatchBudget(t *testing.T) {
	// 1. 大型应用仓：28 个大型业务子域 + 4 个仅有 1~2 文件的核心架构目录（cmd / router / middleware / shared）。
	index := &codegraph.Index{}
	addFile := func(path, name, kind string, exported bool) {
		index.Files = append(index.Files, codegraph.File{Path: path, Language: "go"})
		index.Nodes = append(index.Nodes, codegraph.Node{
			ID:       "fn:" + path,
			Path:     path,
			Name:     name,
			Kind:     kind,
			Exported: exported,
			Line:     2,
			EndLine:  25,
		})
	}

	addFile("src/cmd/main.go", "main", "function", false)
	addFile("src/router/routes.go", "RegisterRoutes", "route", true)
	addFile("src/middleware/auth.go", "RequireAuth", "function", true)
	addFile("src/shared/context.go", "NewContext", "function", true)
	for i := 0; i < 28; i++ {
		for j := 0; j < 15; j++ {
			p := fmt.Sprintf("src/feat_%02d/handler_%02d.go", i, j)
			addFile(p, fmt.Sprintf("Handle%d", j), "function", true)
		}
		// 多个业务域依赖 src/shared（高入度公共底座）。
		if i < 4 {
			index.Dependencies = append(index.Dependencies, codegraph.Dependency{
				Source: fmt.Sprintf("src/feat_%02d/handler_00.go", i),
				Target: "src/shared/context.go",
			})
		}
	}
	index.Dependencies = append(index.Dependencies,
		codegraph.Dependency{Source: "src/cmd/main.go", Target: "src/router/routes.go"},
		codegraph.Dependency{Source: "src/router/routes.go", Target: "src/middleware/auth.go"},
		codegraph.Dependency{Source: "src/router/routes.go", Target: "src/feat_00/handler_00.go"},
	)

	agg := aggregateCodeModules(index, nil)
	require.GreaterOrEqual(t, len(agg.Modules), 16)
	require.LessOrEqual(t, len(agg.Modules), moduleAggregationAdaptiveHardCap)

	modPaths := make(map[string]bool, len(agg.Modules))
	for _, m := range agg.Modules {
		modPaths[m.Path] = true
	}
	for _, requiredCore := range []string{"src/cmd", "src/router", "src/middleware", "src/shared"} {
		require.True(t, modPaths[requiredCore], "core architectural directory %s must win a reserved front slot", requiredCore)
	}

	packs := make([]*moduleStructuralPack, 0, len(agg.Modules))
	for _, m := range agg.Modules {
		packs = append(packs, &moduleStructuralPack{
			Module:  m,
			Summary: strings.Repeat("c", 6000),
			Focus:   domain.EvidenceFocus{ID: m.ID, Name: m.Path, EntryPaths: m.Files[:min(len(m.Files), 2)]},
		})
	}
	jobs, err := packModuleBatches(packs, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(jobs), 4)
	require.LessOrEqual(t, len(jobs), 6)

	// 2. 模板仓：根脚手架 + 10 个顶层子树（其中部分含大量深层子目录），确认优先覆盖根脚手架与全部顶层子树且收敛在 3~4 批。
	tplIdx := &codegraph.Index{
		Unindexed: []string{
			"go.mod.tpl",
			"Dockerfile.tpl",
			"Makefile.tpl",
		},
	}
	topTrees := []string{"api", "rpc", "model", "gateway", "deploy", "config", "docker", "docs", "scripts", "plugins"}
	for _, top := range topTrees {
		for sub := 0; sub < 4; sub++ {
			for k := 0; k < 2; k++ {
				tplIdx.Unindexed = append(tplIdx.Unindexed, fmt.Sprintf("%s/sub_%02d/file_%d.tpl", top, sub, k))
			}
		}
	}
	tplAgg := aggregateCodeModules(tplIdx, nil)
	require.LessOrEqual(t, len(tplAgg.Modules), moduleDeclarativeMaxTarget)

	hasRootScaffold := false
	coveredTop := make(map[string]bool)
	for _, m := range tplAgg.Modules {
		if m.Path == "." {
			hasRootScaffold = true
		}
		for _, top := range topTrees {
			if m.Path == top || strings.HasPrefix(m.Path, top+"/") {
				coveredTop[top] = true
			}
		}
	}
	require.True(t, hasRootScaffold, "template repo root scaffold must be covered")
	for _, top := range topTrees {
		require.True(t, coveredTop[top], "template repo top-level subtree %s must be covered", top)
	}

	tplPacks := make([]*moduleStructuralPack, 0, len(tplAgg.Modules))
	for _, m := range tplAgg.Modules {
		tplPacks = append(tplPacks, &moduleStructuralPack{
			Module:  m,
			Summary: strings.Repeat("t", 4500),
			Focus:   domain.EvidenceFocus{ID: m.ID, Name: m.Path, EntryPaths: m.Files[:min(len(m.Files), 2)]},
		})
	}
	tplJobs, err := packModuleBatches(tplPacks, defaultModuleBatchByteLimit, defaultModuleBatchTargetSize)
	require.NoError(t, err)
	require.LessOrEqual(t, len(tplJobs), 4, "template repo should converge within 3-4 batches")
}

func TestModulePackRanksByReachabilityLinesAndSymbolDensityAndExcludesGoMain(t *testing.T) {
	root := t.TempDir()
	// a_stub.go 字母序最靠前但行数短、符号少；z_engine.go 字母序靠后但为 320 行高符号密度核心大文件；m_entry.go 为入口可达文件。
	writeLearnFile(t, root, "internal/core/a_stub.go", "package core\nfunc Ping() {}\n")
	var bigBuf strings.Builder
	bigBuf.WriteString("package core\n")
	var bigNodes []codegraph.Node
	for i := 0; i < 12; i++ {
		startLine := 2 + i*26
		fmt.Fprintf(&bigBuf, "func CoreOp%02d(id string) error {\n", i)
		for j := 0; j < 24; j++ {
			fmt.Fprintf(&bigBuf, "\t_ = id\n")
		}
		bigBuf.WriteString("\treturn nil\n}\n")
		bigNodes = append(bigNodes, codegraph.Node{
			ID:       fmt.Sprintf("big-%02d", i),
			Path:     "internal/core/z_engine.go",
			Name:     fmt.Sprintf("CoreOp%02d", i),
			Kind:     "function",
			Exported: true,
			Line:     startLine,
			EndLine:  startLine + 25,
		})
	}
	writeLearnFile(t, root, "internal/core/z_engine.go", bigBuf.String())
	writeLearnFile(t, root, "internal/core/m_entry.go", "package core\nfunc Dispatch(id string) error { return CoreOp00(id) }\n")
	writeLearnFile(t, root, "cmd/app/main.go", "package main\nfunc main() { Run() }\nfunc Run() error { return nil }\n")
	writeLearnFile(t, root, "web/entry.ts", `export const submitFlow = async (
  tenantId: string,
  opts = {
    retry: true,
    timeout: 5000,
  },
): Promise<{ ok: boolean }> => {
  return { ok: true };
};
export function main(req: string): string {
  return req;
}
`)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/core/a_stub.go", Language: "go"},
			{Path: "internal/core/z_engine.go", Language: "go"},
			{Path: "internal/core/m_entry.go", Language: "go"},
			{Path: "cmd/app/main.go", Language: "go"},
			{Path: "web/entry.ts", Language: "typescript"},
		},
		Nodes: append([]codegraph.Node{
			{ID: "stub", Path: "internal/core/a_stub.go", Name: "Ping", Kind: "function", Exported: true, Line: 2, EndLine: 2},
			{ID: "entry", Path: "internal/core/m_entry.go", Name: "Dispatch", Kind: "function", Exported: true, Line: 2, EndLine: 2, CrossFileInDegree: 2},
			{ID: "go-main", Path: "cmd/app/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 2, Signature: "func main()"},
			{ID: "go-run", Path: "cmd/app/main.go", Name: "Run", Kind: "function", Exported: true, Line: 3, EndLine: 3, Signature: "func Run() error"},
			{ID: "ts-submit", Path: "web/entry.ts", Name: "submitFlow", Kind: "function", Exported: true, Line: 1, EndLine: 9},
			{ID: "ts-main", Path: "web/entry.ts", Name: "main", Kind: "function", Exported: true, Line: 10, EndLine: 12},
		}, bigNodes...),
		Dependencies: []codegraph.Dependency{
			{Source: "cmd/app/main.go", Target: "internal/core/m_entry.go"},
		},
		Calls: []codegraph.Call{
			{Source: "go-main", Target: "entry"},
		},
	}

	corePack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:    "mod-core",
		Path:  "internal/core",
		Files: []string{"internal/core/a_stub.go", "internal/core/m_entry.go", "internal/core/z_engine.go"},
	}, map[string]string{
		"internal/core/a_stub.go":   "internal/core",
		"internal/core/m_entry.go":  "internal/core",
		"internal/core/z_engine.go": "internal/core",
		"cmd/app/main.go":           "cmd/app",
	}, nil, nil)
	require.NoError(t, err)
	posEntry := strings.Index(corePack.Summary, "`internal/core/m_entry.go`")
	posBig := strings.Index(corePack.Summary, "`internal/core/z_engine.go`")
	posStub := strings.Index(corePack.Summary, "`internal/core/a_stub.go`")
	require.Greater(t, posEntry, 0)
	require.Greater(t, posBig, 0)
	require.Greater(t, posStub, 0)
	require.Less(t, posBig, posStub, "large dense core file must rank ahead of small stub regardless of alphabetical order")
	require.Less(t, posEntry, posStub, "entry-reachable file must rank ahead of small unreachable stub")

	// Go func main() 必须从 module_pack 与 pack.Symbols 中彻底剔除，而 TS export function main() 与多行签名完整保留。
	entryPack, err := buildModuleStructuralPack(root, index, candidateModule{
		ID:    "mod-entry",
		Path:  ".",
		Files: []string{"cmd/app/main.go", "web/entry.ts"},
	}, map[string]string{
		"cmd/app/main.go": ".",
		"web/entry.ts":    ".",
	}, nil, nil)
	require.NoError(t, err)
	require.NotContains(t, entryPack.Summary, "func main()", "Go func main() must be stripped from module_pack summary")
	require.Contains(t, entryPack.Summary, "`Run`")
	require.Contains(t, entryPack.Summary, "`main`: `export function main(req: string): string`", "TS export function main() must remain in module_pack")
	require.Contains(t, entryPack.Summary, "opts = { retry: true, timeout: 5000 }): Promise<{ ok: boolean }>", "multi-line TS arrow signature must not truncate at default object brace")

	var tsSyms []string
	for _, s := range entryPack.Symbols["web/entry.ts"] {
		tsSyms = append(tsSyms, s.Name)
	}
	require.Contains(t, tsSyms, "main")
	require.Contains(t, tsSyms, "submitFlow")
	for _, s := range entryPack.Symbols["cmd/app/main.go"] {
		require.NotEqual(t, "main", s.Name)
	}
}

func TestRegistryReachabilityEliminatesDeadSiblingsAndBackupDirsWithoutFalseKillOnLibraries(t *testing.T) {
	t.Run("app repo with >=10 sibling modules and router/config wiring drops dead & backup dirs", func(t *testing.T) {
		root := t.TempDir()
		// 路由与配置接线源码：引用 4 个活跃模块，注释掉 2 个死模块。
		writeLearnFile(t, root, "src/router/routes.ts", `
import { mountOrders } from '../modules/orders/index';
export const routes = [
  { path: '/orders', component: mountOrders },
  { path: '/billing', component: () => import('@/modules/billing/Page.vue') },
  { path: '/users', component: () => import('@/modules/users/Page.vue') },
  // { path: '/dead_commented', component: () => import('@/modules/dead_commented/Page.vue') },
  /* { path: '/dead_block', component: () => import('@/modules/dead_block/Page.vue') }, */
];
`)
		writeLearnFile(t, root, "src/config/modules.ts", `
export const activeModules = [
  'orders',
  'billing',
  'users',
  'audit',
  // 'dead_unwired_a',
];
`)
		siblings := []string{
			"orders", "billing", "users", "audit",
			"shared_helper", // 未在路由直接引用，但被 orders 静态 import（extIn > 0，必须保留！）
			"dead_commented", "dead_block", "dead_unwired_a", "dead_unwired_b", "dead_unwired_c",
			"orders copy", "billing_before", "users-old",
		}
		index := &codegraph.Index{
			Files: []codegraph.File{
				{Path: "src/router/routes.ts", Language: "typescript"},
				{Path: "src/config/modules.ts", Language: "typescript"},
			},
			Nodes: []codegraph.Node{
				{ID: "rt", Path: "src/router/routes.ts", Name: "routes", Kind: "route", Exported: true, Line: 3, EndLine: 9},
				{ID: "cfg", Path: "src/config/modules.ts", Name: "activeModules", Kind: "type_alias", Exported: true, Line: 2, EndLine: 7},
			},
			Dependencies: []codegraph.Dependency{
				{Source: "src/router/routes.ts", Target: "src/modules/orders/index.ts"},
				{Source: "src/modules/orders/index.ts", Target: "src/modules/shared_helper/index.ts"},
			},
		}
		for _, sib := range siblings {
			p := fmt.Sprintf("src/modules/%s/index.ts", sib)
			writeLearnFile(t, root, p, "export function run() { return true; }\n")
			index.Files = append(index.Files, codegraph.File{Path: p, Language: "typescript"})
			index.Nodes = append(index.Nodes, codegraph.Node{
				ID:       "fn:" + sib,
				Path:     p,
				Name:     "run",
				Kind:     "function",
				Exported: true,
				Line:     1,
				EndLine:  1,
			})
		}

		agg := aggregateCodeModulesWithRoot(root, index, nil)
		for _, alive := range []string{"orders", "billing", "users", "audit", "shared_helper"} {
			p := fmt.Sprintf("src/modules/%s/index.ts", alive)
			require.Contains(t, agg.FileToModule, p, "wired or imported module %s must be kept", alive)
		}
		for _, dead := range []string{"dead_commented", "dead_block", "dead_unwired_a", "dead_unwired_b", "dead_unwired_c", "orders copy", "billing_before", "users-old"} {
			p := fmt.Sprintf("src/modules/%s/index.ts", dead)
			require.NotContains(t, agg.FileToModule, p, "dead or backup sibling %s must be excluded from candidate pool", dead)
			require.NotEmpty(t, agg.FilteredReason[p])
		}
	})

	t.Run("pure public library with >=10 sibling packages and no entry wiring has zero false kills", func(t *testing.T) {
		root := t.TempDir()
		index := &codegraph.Index{}
		for i := 0; i < 12; i++ {
			p := fmt.Sprintf("pkg/codec_%02d/codec.go", i)
			writeLearnFile(t, root, p, fmt.Sprintf("package codec_%02d\nfunc Encode(v []byte) []byte { return v }\n", i))
			index.Files = append(index.Files, codegraph.File{Path: p, Language: "go"})
			index.Nodes = append(index.Nodes, codegraph.Node{
				ID:       fmt.Sprintf("codec-%02d", i),
				Path:     p,
				Name:     "Encode",
				Kind:     "function",
				Exported: true,
				Line:     2,
				EndLine:  2,
			})
		}
		// 仅库内部两包互调，无任何入口/路由/配置接线，绝不能触发死兄弟目录过滤。
		index.Dependencies = []codegraph.Dependency{
			{Source: "pkg/codec_00/codec.go", Target: "pkg/codec_01/codec.go"},
		}
		agg := aggregateCodeModulesWithRoot(root, index, nil)
		require.Empty(t, agg.FilteredReason)
		for _, f := range index.Files {
			require.Contains(t, agg.FileToModule, f.Path, "pure library package %s must never be false-killed", f.Path)
		}
	})
}

func TestUpfrontMockAndStandaloneScriptFilteringInCandidatePool(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "mock/api.ts", "export function mockOrders() { return []; }\n")
	writeLearnFile(t, root, "src/mock-server.js", "export function startMockServer() {}\n")
	writeLearnFile(t, root, "scripts/oneoff.ts", "function syncOnce() { return 1; }\nsyncOnce();\n")
	writeLearnFile(t, root, "tools/run_job.py", "def run_job():\n    return 1\nrun_job()\n")
	writeLearnFile(t, root, "src/app/entry.ts", "export function main(req: string): string { return req; }\n")

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "mock/api.ts", Language: "typescript"},
			{Path: "src/mock-server.js", Language: "javascript"},
			{Path: "scripts/oneoff.ts", Language: "typescript"},
			{Path: "tools/run_job.py", Language: "python"},
			{Path: "src/app/entry.ts", Language: "typescript"},
		},
		Nodes: []codegraph.Node{
			{ID: "m1", Path: "mock/api.ts", Name: "mockOrders", Kind: "function", Exported: true, Line: 1, EndLine: 1},
			{ID: "m2", Path: "src/mock-server.js", Name: "startMockServer", Kind: "function", Exported: true, Line: 1, EndLine: 1},
			{ID: "s1", Path: "scripts/oneoff.ts", Name: "syncOnce", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0, Line: 1, EndLine: 1},
			{ID: "s2", Path: "tools/run_job.py", Name: "run_job", Kind: "function", Exported: false, TopLevelSelfInvoked: true, CrossFileInDegree: 0, Line: 1, EndLine: 2},
			{ID: "e1", Path: "src/app/entry.ts", Name: "main", Kind: "function", Exported: true, Line: 1, EndLine: 1},
		},
	}

	agg := aggregateCodeModulesWithRoot(root, index, nil)
	require.NotContains(t, agg.FileToModule, "mock/api.ts")
	require.NotContains(t, agg.FileToModule, "src/mock-server.js")
	require.NotContains(t, agg.FileToModule, "scripts/oneoff.ts")
	require.NotContains(t, agg.FileToModule, "tools/run_job.py")
	require.Contains(t, agg.FileToModule, "src/app/entry.ts", "exported TS main entry must stay in module pool")
}

func TestDeclarativeTemplateEndToEndZeroLossThroughKnowledgeVerification(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o644))
	}

	write("templates/api/handler.tpl", "package handler\n{{- define \"RenderHandler\" -}}\nfunc Handle{{.Name}}() {}\n{{- end -}}\n")
	write("templates/rpc/server.tmpl", "package server\n{{- define \"RenderServer\" -}}\nfunc Serve{{.Service}}() {}\n{{- end -}}\n")
	write("templates/sql/schema.sql", "CREATE TABLE tenant_quotas (\n  id BIGINT PRIMARY KEY,\n  quota_limit INT NOT NULL\n);\n")
	write("templates/gateway/order.api", "syntax = \"v1\"\n@server(\n  prefix: /v1\n)\nservice order-gateway {\n  @handler CreateOrder\n  post /orders\n}\n")

	// 构造覆盖命名模板、多词 SQL、作用域字段、.api 契约与裸文件的 5 条合法模式 + 1 条幻觉模式。
	patterns := []domain.Pattern{
		{
			ID:        "tpl-handler",
			Name:      "Handler Template",
			Category:  domain.CategoryStructure,
			Rule:      "Keep RenderHandler template block aligned with handler interface.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/api",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/api/handler.tpl", Line: 2, Symbol: "RenderHandler", Kind: "template"},
			},
		},
		{
			ID:        "tpl-server",
			Name:      "RPC Server Template",
			Category:  domain.CategoryStructure,
			Rule:      "Keep RenderServer entrypoint template.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/rpc",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/rpc/server.tmpl", Line: 2, Symbol: "RenderServer", Kind: "template"},
			},
		},
		{
			ID:        "sql-table",
			Name:      "Quota Table DDL",
			Category:  domain.CategoryDatabase,
			Rule:      "Maintain tenant_quotas schema with quota_limit.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/sql",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/sql/schema.sql", Line: 1, Symbol: "CREATE TABLE tenant_quotas", Kind: "table"},
				{Path: "templates/sql/schema.sql", Line: 3, Symbol: "tenant_quotas.quota_limit", Kind: "column"},
			},
		},
		{
			ID:        "api-handler",
			Name:      "Gateway API Handler",
			Category:  domain.CategoryAPI,
			Rule:      "Declare CreateOrder handler under order-gateway.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/gateway",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/gateway/order.api", Line: 6, Symbol: "CreateOrder", Kind: "handler"},
			},
		},
		{
			ID:        "tpl-bare-file",
			Name:      "Handler Bare File Reference",
			Category:  domain.CategoryStructure,
			Rule:      "Keep handler.tpl package declaration.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/api",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/api/handler.tpl", Kind: "file"},
			},
		},
		{
			ID:        "tpl-hallucinated",
			Name:      "Hallucinated Template",
			Category:  domain.CategoryStructure,
			Rule:      "Should be rejected.",
			Source:    domain.SourceLearnedCurrent,
			Status:    domain.PatternStatusActive,
			ScopePath: "templates/api",
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: "templates/api/handler.tpl", Line: 2, Symbol: "NonExistentBlock", Kind: "template"},
			},
		},
	}

	profile := &domain.ProjectProfile{ProjectName: "demo-templates", Language: "template"}
	gotProfile, gotPatterns, err := knowledge.VerifyProjectKnowledge(
		context.Background(),
		profile,
		patterns,
		root,
		sourcecode.NewResolver("embedded"),
		repositoryscope.New(nil),
	)
	require.NoError(t, err)
	require.Empty(t, gotProfile.BusinessMethods, "zero-symbol declarative anchors must never become BusinessMethods")

	gotIDs := make([]string, 0, len(gotPatterns))
	for _, p := range gotPatterns {
		gotIDs = append(gotIDs, p.ID)
	}
	require.Equal(t, []string{
		"tpl-handler",
		"tpl-server",
		"sql-table",
		"api-handler",
		"tpl-bare-file",
	}, gotIDs, "100%% of valid declarative/template patterns must survive VerifyProjectKnowledge without high-loss pruning")
}

func TestStripSourceCommentsHandlesJSRegexLiteralsAndTemplateEscapes(t *testing.T) {
	// 1. 正则字面量 `/^\/*/` 绝不可把 `/*` 误判为块注释起始从而吞噬后续活跃路由。
	srcSlashStar := "const re = /^\\/*/;\nconst activeRoute = () => import('@/modules/orders/Page.vue');\n"
	stripped1 := stripSourceComments(srcSlashStar, ".ts")
	require.Contains(t, stripped1, "@/modules/orders/Page.vue", "regex /^\\/*/ must not swallow subsequent active routes")

	// 2. 正则字面量 `/'/g` 绝不可误进入单引号字符串态导致后续死模块注释逃逸。
	srcQuoteRegex := "const clean = s.replace(/'/g, '');\n// import('@/modules/dead_after_regex/Page.vue');\nconst live = import('@/modules/billing/Page.vue');\n"
	stripped2 := stripSourceComments(srcQuoteRegex, ".ts")
	require.NotContains(t, stripped2, "dead_after_regex", "regex /'/g must not enter string state and leak commented dead import")
	require.Contains(t, stripped2, "@/modules/billing/Page.vue")

	// 3. JS/TS 模板字符串内转义反引号 `` \` `` 必须保持在模板字符串内，后续行注释正常剥离。
	srcTplEscape := "const label = `prefix \\` still template`;\n// import('@/modules/dead_after_tpl/Page.vue');\nconst live = import('@/modules/users/Page.vue');\n"
	stripped3 := stripSourceComments(srcTplEscape, ".ts")
	require.NotContains(t, stripped3, "dead_after_tpl", "escaped backtick in JS/TS template literal must not prematurely close string")
	require.Contains(t, stripped3, "@/modules/users/Page.vue")

	// 4. 字符类内含 `/`、`*`、`'` 的正则 `/[/*']/g` 与 Go 原始反引号字符串均保持准确。
	srcCharClass := "const re = /[/*']/g;\n// dead_char_class\nconst ok = true;\n"
	stripped4 := stripSourceComments(srcCharClass, ".ts")
	require.NotContains(t, stripped4, "dead_char_class")
	require.Contains(t, stripped4, "const ok = true;")

	goRaw := "const s = `raw \\`\n// dead_go_comment\nconst live = 1\n"
	strippedGo := stripSourceComments(goRaw, ".go")
	require.NotContains(t, strippedGo, "dead_go_comment", "Go raw backtick string must not treat backslash as escape")
	require.Contains(t, strippedGo, "const live = 1")

	// 5. Vue/HTML 结束标签 `</tag>` 与自闭合标签 `/>` 及 TSX `</div>; // dead` 绝不可被误判为正则字面量。
	vueSrc := "<template><div>ok</div><a href=\"https://example.com/docs\">doc</a><img src=\"/logo.png\" /></template>\n<script setup lang=\"ts\">\n// import '@/modules/dead_vue/Page.vue'\nimport '@/modules/orders/Page.vue'\n</script>\n"
	strippedVue := stripSourceComments(vueSrc, ".vue")
	require.NotContains(t, strippedVue, "dead_vue", "Vue </tag> and /> must not corrupt string/comment state")
	require.Contains(t, strippedVue, "@/modules/orders/Page.vue")

	tsxSrc := "export const View = () => <div><span>hi</span></div>; // import '@/modules/dead_tsx/Page'\nexport const Live = () => <Comp />; // import '@/modules/dead_self_close/Page'\nimport '@/modules/billing/Page';\n"
	strippedTSX := stripSourceComments(tsxSrc, ".tsx")
	require.NotContains(t, strippedTSX, "dead_tsx", "TSX </div> must not start a regex literal and leak trailing line comment")
	require.NotContains(t, strippedTSX, "dead_self_close", "TSX /> must not start a regex literal and leak trailing line comment")
	require.Contains(t, strippedTSX, "@/modules/billing/Page")
}

func TestRegistryReachabilityZeroFalseKillOnPublicLibraryBarrelsAndBusinessBackupCopyDirs(t *testing.T) {
	t.Run("pure TS public library with src/index.ts barrel keeps all 12 subpath packages", func(t *testing.T) {
		root := t.TempDir()
		writeLearnFile(t, root, "src/index.ts", `
export * from './sub_00/index';
export * from './sub_01/index';
export * from './sub_02/index';
`)
		index := &codegraph.Index{
			Files: []codegraph.File{{Path: "src/index.ts", Language: "typescript"}},
			Nodes: []codegraph.Node{{ID: "idx", Path: "src/index.ts", Name: "reexport", Kind: "function", Exported: true, Line: 1, EndLine: 4}},
		}
		for i := 0; i < 12; i++ {
			p := fmt.Sprintf("src/sub_%02d/index.ts", i)
			writeLearnFile(t, root, p, fmt.Sprintf("export function fn%02d() { return %d; }\n", i, i))
			index.Files = append(index.Files, codegraph.File{Path: p, Language: "typescript"})
			index.Nodes = append(index.Nodes, codegraph.Node{
				ID:       fmt.Sprintf("sub-%02d", i),
				Path:     p,
				Name:     fmt.Sprintf("fn%02d", i),
				Kind:     "function",
				Exported: true,
				Line:     1,
				EndLine:  1,
			})
			if i < 3 {
				index.Dependencies = append(index.Dependencies, codegraph.Dependency{Source: "src/index.ts", Target: p})
			}
		}

		agg := aggregateCodeModulesWithRoot(root, index, nil)
		require.Empty(t, agg.FilteredReason, "pure TS library barrel must never kill subpath-exported packages")
		for i := 0; i < 12; i++ {
			p := fmt.Sprintf("src/sub_%02d/index.ts", i)
			require.Contains(t, agg.FileToModule, p)
		}
	})

	t.Run("pure Python public library with __init__.py barrel keeps all 12 subpackages", func(t *testing.T) {
		root := t.TempDir()
		writeLearnFile(t, root, "mylib/__init__.py", "from .mod_00 import run\nfrom .mod_01 import run\nfrom .mod_02 import run\n")
		index := &codegraph.Index{
			Files: []codegraph.File{{Path: "mylib/__init__.py", Language: "python"}},
			Nodes: []codegraph.Node{{ID: "init", Path: "mylib/__init__.py", Name: "version", Kind: "function", Exported: true, Line: 1, EndLine: 3}},
		}
		for i := 0; i < 12; i++ {
			p := fmt.Sprintf("mylib/mod_%02d/core.py", i)
			writeLearnFile(t, root, p, "def run():\n    return True\n")
			index.Files = append(index.Files, codegraph.File{Path: p, Language: "python"})
			index.Nodes = append(index.Nodes, codegraph.Node{
				ID:       fmt.Sprintf("py-%02d", i),
				Path:     p,
				Name:     "run",
				Kind:     "function",
				Exported: true,
				Line:     1,
				EndLine:  2,
			})
			if i < 3 {
				index.Dependencies = append(index.Dependencies, codegraph.Dependency{Source: "mylib/__init__.py", Target: p})
			}
		}

		agg := aggregateCodeModulesWithRoot(root, index, nil)
		require.Empty(t, agg.FilteredReason, "pure Python library __init__.py barrel must never kill subpackages")
		for i := 0; i < 12; i++ {
			p := fmt.Sprintf("mylib/mod_%02d/core.py", i)
			require.Contains(t, agg.FileToModule, p)
		}
	})

	t.Run("legitimate business dirs internal/backup and pkg/copy are never false-killed while suffixed backup dirs are filtered", func(t *testing.T) {
		root := t.TempDir()
		files := []string{
			"internal/backup/service.go",
			"pkg/copy/engine.go",
			"internal/orders_backup/legacy.go",
			"internal/orders copy/legacy.go",
			"pkg/users-old/legacy.go",
		}
		index := &codegraph.Index{}
		for _, p := range files {
			writeLearnFile(t, root, p, "package demo\nfunc Run() error { return nil }\n")
			index.Files = append(index.Files, codegraph.File{Path: p, Language: "go"})
			index.Nodes = append(index.Nodes, codegraph.Node{
				ID:       "fn:" + p,
				Path:     p,
				Name:     "Run",
				Kind:     "function",
				Exported: true,
				Line:     2,
				EndLine:  2,
			})
		}

		agg := aggregateCodeModulesWithRoot(root, index, nil)
		require.Contains(t, agg.FileToModule, "internal/backup/service.go", "business directory internal/backup must not be false-killed")
		require.Contains(t, agg.FileToModule, "pkg/copy/engine.go", "business directory pkg/copy must not be false-killed")
		require.NotContains(t, agg.FileToModule, "internal/orders_backup/legacy.go")
		require.NotContains(t, agg.FileToModule, "internal/orders copy/legacy.go")
		require.NotContains(t, agg.FileToModule, "pkg/users-old/legacy.go")
	})
}

func TestDescendProtectsCmdAndDeadRootSubtreeDoesNotStealSlotsFromReachableServices(t *testing.T) {
	// 1. 根 cmd/ 与占比 >=95% 的 internal/ 并列时，descend 透传绝不可吞并 cmd/。
	descIdx := &codegraph.Index{}
	addGo := func(idx *codegraph.Index, path, name, kind string, exported bool) {
		idx.Files = append(idx.Files, codegraph.File{Path: path, Language: "go"})
		idx.Nodes = append(idx.Nodes, codegraph.Node{
			ID:       "fn:" + path,
			Path:     path,
			Name:     name,
			Kind:     kind,
			Exported: exported,
			Line:     2,
			EndLine:  20,
		})
	}
	addGo(descIdx, "cmd/server/main.go", "main", "function", false)
	addGo(descIdx, "cmd/server/boot.go", "Boot", "function", true)
	for d := 0; d < 8; d++ {
		for f := 0; f < 10; f++ {
			addGo(descIdx, fmt.Sprintf("internal/dom_%02d/svc_%02d.go", d, f), fmt.Sprintf("Run%d", f), "function", true)
		}
	}
	descIdx.Dependencies = append(descIdx.Dependencies,
		codegraph.Dependency{Source: "cmd/server/main.go", Target: "internal/dom_00/svc_00.go"},
	)

	descAgg := aggregateCodeModules(descIdx, nil)
	cmdModFound := false
	for _, m := range descAgg.Modules {
		if m.Path == "cmd" || m.Path == "cmd/server" {
			cmdModFound = true
		}
	}
	require.True(t, cmdModFound, "root cmd/ must stay protected and never be swallowed by >=85%% internal/ descend")

	// 2. 应用仓存在入口种子与路由可达活跃服务，同时存在 100 文件 10 子目录的 0 入度不可达死根子树：
	// 死根子树不得继续拆分或抢占路由可达活跃服务的模块槽位。
	slotIdx := &codegraph.Index{}
	addGo(slotIdx, "cmd/app/main.go", "main", "function", false)
	addGo(slotIdx, "router/routes.go", "MountRoutes", "route", true)
	slotIdx.Dependencies = append(slotIdx.Dependencies,
		codegraph.Dependency{Source: "cmd/app/main.go", Target: "router/routes.go"},
	)
	for s := 0; s < 14; s++ {
		for f := 0; f < 6; f++ {
			p := fmt.Sprintf("services/active_%02d/handler_%02d.go", s, f)
			addGo(slotIdx, p, fmt.Sprintf("Handle%d", f), "function", true)
			if f == 0 {
				slotIdx.Dependencies = append(slotIdx.Dependencies, codegraph.Dependency{
					Source: "router/routes.go",
					Target: p,
				})
			}
		}
	}
	// 庞大 0 入度不可达死根子树（10 个子目录 × 10 文件 = 100 死文件）。
	for d := 0; d < 10; d++ {
		for f := 0; f < 10; f++ {
			p := fmt.Sprintf("services/dead_monolith/sub_%02d/dead_%02d.go", d, f)
			addGo(slotIdx, p, fmt.Sprintf("DeadOp%d", f), "function", true)
		}
	}

	slotAgg := aggregateCodeModules(slotIdx, nil)
	activeMods := 0
	deadSubMods := 0
	for _, m := range slotAgg.Modules {
		if strings.HasPrefix(m.Path, "services/active_") {
			activeMods++
		}
		if strings.HasPrefix(m.Path, "services/dead_monolith/") {
			deadSubMods++
		}
	}
	require.Equal(t, 14, activeMods, "all 14 entry-reachable active services must receive dedicated module slots ahead of dead root subtree")
	require.Zero(t, deadSubMods, "unreachable 0-in-degree dead root subtree must not split into sub-modules and steal quota")
}
