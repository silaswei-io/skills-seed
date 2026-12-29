package learncurrent

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/silaswei-io/skills-seed/internal/agent"
	"github.com/silaswei-io/skills-seed/internal/codegraph"
	"github.com/silaswei-io/skills-seed/internal/container"
	"github.com/silaswei-io/skills-seed/internal/domain"
	"github.com/silaswei-io/skills-seed/internal/infra/config"
	"github.com/silaswei-io/skills-seed/internal/service/analyzer"
	"github.com/silaswei-io/skills-seed/internal/test/mocks"
	"github.com/stretchr/testify/require"
)

func TestRegistryReachabilityPrunesDeadTopLevelBindingsAndTransitiveDeadClusters(t *testing.T) {
	root := t.TempDir()

	// tsconfig.json 定义路径别名 @mod/* -> src/modules/*
	writeLearnFile(t, root, "tsconfig.json", `{
  // JSONC 注释
  "compilerOptions": {
    "paths": {
      "@/*": ["src/*"],
      "@mod/*": ["src/modules/*"],
    }
  }
}`)

	// 活跃路由注册表：含未导出死顶层分组（deadPqcGroup / deadSecretGroup）与活跃导出分组（activeModules + alias 引用）
	writeLearnFile(t, root, "app/app-config.ts", `
const deadPqcGroup = [
  { path: '/pqc', module: 'dead-pqc' },
  { path: '/ra', module: 'dead-ra-manage' }
]
const deadSecretGroup = [
  { path: '/secret', module: 'dead-secret-center' }
]
const activeCore = [
  { path: '/orders', module: 'active-orders' },
  { path: '/billing', module: 'active-billing' },
  { path: '/audit', module: 'active-audit' },
  { path: '/aliased', component: () => import('@mod/active-aliased/index.vue') }
]
const mainModules = [
  ...activeCore
]
export { mainModules }
export default [
  { path: '/', children: mainModules }
]
`)

	// 备份配置文件（含空格 copy）绝不能保活死模块 dead-backup-ref
	writeLearnFile(t, root, "app/app-config copy.ts", `
export default [
  { path: '/bak', module: 'dead-backup-ref' }
]
`)

	writeLearnFile(t, root, "src/app.ts", `import router from './router/index'`)

	index := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "app/app-config.ts", Language: "typescript"},
			{Path: "app/app-config copy.ts", Language: "typescript"},
			{Path: "src/app.ts", Language: "typescript"},
		},
		Nodes: []codegraph.Node{
			{ID: "app:main", Path: "src/app.ts", Name: "bootstrap", Kind: "function", Exported: true, Line: 1},
		},
	}

	modules := []string{
		"active-orders",
		"active-billing",
		"active-audit",
		"active-aliased",
		"shared-dialog",      // 被活跃模块 active-orders 传递 import，必须保留
		"dead-pqc",           // 仅出现在未导出死绑定 deadPqcGroup，必须过滤
		"dead-ra-manage",     // 仅出现在未导出死绑定 deadPqcGroup 且被死兄弟 dead-ra-edit import，必须整簇过滤
		"dead-ra-edit",       // 未接线且 import dead-ra-manage，必须整簇过滤
		"dead-secret-center", // 仅出现在未导出死绑定 deadSecretGroup，必须过滤
		"dead-device-cert",   // 未接线但被死兄弟 dead-device-req import，必须整簇过滤
		"dead-device-req",    // 未接线，import dead-device-cert，必须整簇过滤
		"dead-backup-ref",    // 仅在 app-config copy.ts 备份配置中引用，必须过滤
	}
	for _, m := range modules {
		p := fmt.Sprintf("src/modules/%s/index.vue", m)
		writeLearnFile(t, root, p, "<template><div/></template>\n<script setup lang=\"ts\">export function mount() {}</script>\n")
		index.Files = append(index.Files, codegraph.File{Path: p, Language: "vue"})
		index.Nodes = append(index.Nodes, codegraph.Node{
			ID:       "comp:" + m,
			Path:     p,
			Name:     "Component_" + m,
			Kind:     "component",
			Exported: true,
			Line:     1,
		})
	}

	// 依赖边：
	// - active-orders -> shared-dialog（活跃模块依赖公共组件 -> 传递保留）
	// - dead-device-req -> dead-device-cert（死簇互引 -> 整簇清除）
	// - dead-ra-edit -> dead-ra-manage（死簇互引 -> 整簇清除）
	index.Dependencies = []codegraph.Dependency{
		{Source: "src/modules/active-orders/index.vue", Target: "src/modules/shared-dialog/index.vue"},
		{Source: "src/modules/dead-device-req/index.vue", Target: "src/modules/dead-device-cert/index.vue"},
		{Source: "src/modules/dead-ra-edit/index.vue", Target: "src/modules/dead-ra-manage/index.vue"},
	}

	agg := aggregateCodeModulesWithRoot(root, index, nil)

	for _, mustKeep := range []string{"active-orders", "active-billing", "active-audit", "active-aliased", "shared-dialog"} {
		p := fmt.Sprintf("src/modules/%s/index.vue", mustKeep)
		require.Contains(t, agg.FileToModule, p, "active or transitively-used module %s must be retained", mustKeep)
	}
	for _, mustDrop := range []string{"dead-pqc", "dead-ra-manage", "dead-ra-edit", "dead-secret-center", "dead-device-cert", "dead-device-req", "dead-backup-ref"} {
		p := fmt.Sprintf("src/modules/%s/index.vue", mustDrop)
		require.NotContains(t, agg.FileToModule, p, "dead module %s must be filtered out", mustDrop)
		require.Contains(t, agg.FilteredReason, p)
	}

	deadMods, deadFiles := countFilteredDeadModules(agg.FilteredReason)
	require.Equal(t, 7, deadMods)
	require.Equal(t, 7, deadFiles)
}

func TestRegistryReachabilityProtectsPublicLibraryBarrelAndWildcardGlob(t *testing.T) {
	// 1. 纯公共库（仅有 src/index.ts barrel 导出部分子包，无应用入口/路由/组件）绝不误杀未 re-export 的合法子包。
	libRoot := t.TempDir()
	writeLearnFile(t, libRoot, "src/index.ts", `
export * from './sub_00/api'
export * from './sub_01/api'
export * from './sub_02/api'
export * from './sub_03/api'
`)
	libIdx := &codegraph.Index{
		Files: []codegraph.File{{Path: "src/index.ts", Language: "typescript"}},
		Nodes: []codegraph.Node{{ID: "barrel", Path: "src/index.ts", Name: "version", Kind: "function", Exported: true, Line: 1}},
	}
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("src/sub_%02d/api.ts", i)
		writeLearnFile(t, libRoot, p, "export function compute(x: number) { return x * 2 }\n")
		libIdx.Files = append(libIdx.Files, codegraph.File{Path: p, Language: "typescript"})
		libIdx.Nodes = append(libIdx.Nodes, codegraph.Node{
			ID: fmt.Sprintf("fn:%02d", i), Path: p, Name: "compute", Kind: "function", Exported: true, Line: 1, EndLine: 20,
		})
	}
	libAgg := aggregateCodeModulesWithRoot(libRoot, libIdx, nil)
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("src/sub_%02d/api.ts", i)
		require.Contains(t, libAgg.FileToModule, p, "public library subpackage %s must never be false-killed", p)
	}

	// 2. 使用 import.meta.glob 通配动态加载页面的前端仓：全部页面兄弟目录均受保护，零误杀。
	globRoot := t.TempDir()
	writeLearnFile(t, globRoot, "src/router/index.ts", `
const pages = import.meta.glob('../pages/*/index.vue')
export const routes = [
  { path: '/p0', name: 'page_00' },
  { path: '/p1', name: 'page_01' },
  { path: '/p2', name: 'page_02' },
  pages
]
`)
	globIdx := &codegraph.Index{
		Files: []codegraph.File{{Path: "src/router/index.ts", Language: "typescript"}},
		Nodes: []codegraph.Node{{ID: "r", Path: "src/router/index.ts", Name: "routes", Kind: "route", Exported: true, Line: 2}},
	}
	for i := 0; i < 11; i++ {
		p := fmt.Sprintf("src/pages/page_%02d/index.vue", i)
		writeLearnFile(t, globRoot, p, "<template><div/></template>\n")
		globIdx.Files = append(globIdx.Files, codegraph.File{Path: p, Language: "vue"})
		globIdx.Nodes = append(globIdx.Nodes, codegraph.Node{
			ID: fmt.Sprintf("pg:%02d", i), Path: p, Name: "Page", Kind: "component", Exported: true, Line: 1,
		})
	}
	globAgg := aggregateCodeModulesWithRoot(globRoot, globIdx, nil)
	for i := 0; i < 11; i++ {
		p := fmt.Sprintf("src/pages/page_%02d/index.vue", i)
		require.Contains(t, globAgg.FileToModule, p, "wildcard-globbed page %s must be preserved", p)
	}
}

func TestOrphanedHistoricalSQLAndDemoDirectoryFiltering(t *testing.T) {
	// 1. 纯前端仓散落的孤立历史 SQL 快照应被过滤。
	feRoot := t.TempDir()
	writeLearnFile(t, feRoot, "package.json", `{"name":"console-web","dependencies":{"vue":"^2.7.0"}}`)
	writeLearnFile(t, feRoot, "src/App.vue", "<template><div/></template>\n")
	writeLearnFile(t, feRoot, "src/sqls/2026年1月送检.sql", "CREATE TABLE t_menu (id INT);\n")
	writeLearnFile(t, feRoot, "src/sqls/app_v1.0.0.sql", "INSERT INTO t_dict VALUES (1);\n")

	feIdx := &codegraph.Index{
		Files:     []codegraph.File{{Path: "src/App.vue", Language: "vue"}},
		Nodes:     []codegraph.Node{{ID: "app", Path: "src/App.vue", Name: "App", Kind: "component", Exported: true, Line: 1}},
		Unindexed: []string{"package.json", "src/sqls/2026年1月送检.sql", "src/sqls/app_v1.0.0.sql"},
	}
	feAgg := aggregateCodeModulesWithRoot(feRoot, feIdx, nil)
	require.Contains(t, feAgg.FileToModule, "src/App.vue")
	require.NotContains(t, feAgg.FileToModule, "src/sqls/2026年1月送检.sql")
	require.NotContains(t, feAgg.FileToModule, "src/sqls/app_v1.0.0.sql")
	require.Equal(t, "orphaned historical/snapshot sql resource", feAgg.FilteredReason["src/sqls/2026年1月送检.sql"])

	// 2. 后端仓：真实迁移与表结构 SQL 保留；docs 下无引用版本快照 SQL 与无引用 plugins/hello 及 examples/ 过滤；被核心引用的演示目录保留。
	beRoot := t.TempDir()
	writeLearnFile(t, beRoot, "internal/migrate.go", `package internal
const migrationDir = "file://desc/sql_migration"
func Migrate() error { return nil }
`)
	writeLearnFile(t, beRoot, "plugins/plugins.go", `package plugins
func LoadPlugins() {}
`)
	writeLearnFile(t, beRoot, "plugins/hello/main.go", `package main
func main() {}
`)
	writeLearnFile(t, beRoot, "plugins/hello/internal/routes.go", `package custom
func AddRoutes() {}
`)
	writeLearnFile(t, beRoot, "examples/quickstart/main.go", `package main
func main() {}
`)
	writeLearnFile(t, beRoot, "desc/sql_migration/001_init.up.sql", "CREATE TABLE users (id INT);\n")
	writeLearnFile(t, beRoot, "desc/sql/T_users.sql", "CREATE TABLE T_users (id INT);\n")
	writeLearnFile(t, beRoot, "docs/archive/snapshot_v1.0.0.sql", "INSERT INTO legacy VALUES (1);\n")

	beIdx := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "internal/migrate.go", Language: "go"},
			{Path: "plugins/plugins.go", Language: "go"},
			{Path: "plugins/hello/main.go", Language: "go"},
			{Path: "plugins/hello/internal/routes.go", Language: "go"},
			{Path: "examples/quickstart/main.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Path: "internal/migrate.go", Name: "Migrate", Kind: "function", Exported: true, Line: 3, EndLine: 15},
			{ID: "n2", Path: "plugins/plugins.go", Name: "LoadPlugins", Kind: "function", Exported: true, Line: 2, EndLine: 10},
			{ID: "n3", Path: "plugins/hello/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 10},
			{ID: "n4", Path: "plugins/hello/internal/routes.go", Name: "AddRoutes", Kind: "function", Exported: true, Line: 2, EndLine: 15},
			{ID: "n5", Path: "examples/quickstart/main.go", Name: "main", Kind: "function", Exported: false, Line: 2, EndLine: 10},
		},
		Unindexed: []string{
			"desc/sql_migration/001_init.up.sql",
			"desc/sql/T_users.sql",
			"docs/archive/snapshot_v1.0.0.sql",
		},
	}
	beAgg := aggregateCodeModulesWithRoot(beRoot, beIdx, nil)
	require.Contains(t, beAgg.FileToModule, "internal/migrate.go")
	require.Contains(t, beAgg.FileToModule, "desc/sql_migration/001_init.up.sql", "real backend migration sql must be preserved")
	require.Contains(t, beAgg.FileToModule, "desc/sql/T_users.sql", "real backend schema sql must be preserved")
	require.NotContains(t, beAgg.FileToModule, "docs/archive/snapshot_v1.0.0.sql", "unreferenced snapshot sql in docs must be filtered")
	require.NotContains(t, beAgg.FileToModule, "plugins/hello/main.go", "unreferenced placeholder hello plugin must be filtered")
	require.NotContains(t, beAgg.FileToModule, "plugins/hello/internal/routes.go", "unreferenced placeholder hello plugin subtree must be filtered")
	require.NotContains(t, beAgg.FileToModule, "examples/quickstart/main.go", "unreferenced examples dir must be filtered")

	// 3. 纯示例仓库（全部候选均位于 examples/ 下）绝不清空。
	onlyDemoRoot := t.TempDir()
	writeLearnFile(t, onlyDemoRoot, "examples/basic/app.go", "package basic\nfunc Run() error { return nil }\n")
	onlyDemoIdx := &codegraph.Index{
		Files: []codegraph.File{{Path: "examples/basic/app.go", Language: "go"}},
		Nodes: []codegraph.Node{{ID: "d1", Path: "examples/basic/app.go", Name: "Run", Kind: "function", Exported: true, Line: 2, EndLine: 10}},
	}
	onlyDemoAgg := aggregateCodeModulesWithRoot(onlyDemoRoot, onlyDemoIdx, nil)
	require.Contains(t, onlyDemoAgg.FileToModule, "examples/basic/app.go", "example-only repository must not be emptied")
}

func TestBatchQualityGateTriggersSingleTargetedRetryWithOffToLowEscalation(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "internal/orders/service.go", "package orders\n\nfunc ExtendOrder(id string) error {\n\treturn nil\n}\n")
	writeLearnFile(t, root, "internal/orders/orders.swagger.json", `{"swagger":"2.0","paths":{"/v1/orders/extend":{"post":{"operationId":"ExtendOrder"}}}}`)

	pack := &moduleStructuralPack{
		Module: candidateModule{
			ID:    "mod-orders",
			Path:  "internal/orders",
			Files: []string{"internal/orders/service.go", "internal/orders/orders.swagger.json"},
		},
		Focus: domain.EvidenceFocus{
			ID:         "mod-orders",
			Name:       "internal/orders",
			EntryPaths: []string{"internal/orders/service.go", "internal/orders/orders.swagger.json"},
		},
		SourceHashes: map[string]string{
			"internal/orders/service.go":          "hash-go",
			"internal/orders/orders.swagger.json": "hash-swagger",
		},
		SourceRanges: map[string][]agent.SourceRange{
			"internal/orders/service.go":          {{Start: 1, End: 5}},
			"internal/orders/orders.swagger.json": {{Start: 1, End: 1}},
		},
		Symbols: map[string][]agent.SupplementSymbol{
			"internal/orders/service.go": {{Name: "ExtendOrder", Line: 3, Signature: "func ExtendOrder(id string) error"}},
		},
	}

	makeJob := func() moduleBatchJob {
		return moduleBatchJob{
			number: 1,
			mode:   analyzer.FocusAnalysisModeFull,
			packs:  []*moduleStructuralPack{pack},
			input: &agent.LearningSupplement{
				Focus:        pack.Focus,
				Evidence:     `{"mode":"module_synthesis"}`,
				SourceHashes: pack.SourceHashes,
				SourceRanges: pack.SourceRanges,
				Symbols:      pack.Symbols,
			},
		}
	}

	makeCont := func(t *testing.T, fn func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error)) *container.Container {
		t.Helper()
		cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
		mockAgent := cont.Agent.(*mocks.MockAgent)
		mockAgent.AnalyzeCurrentBatchFn = fn
		cont.AnalyzerSvc = analyzer.NewAnalyzerService(mockAgent, cont.ConfigRepo)
		return cont
	}

	// 场景 A：首轮业务模式仅锚定 orders.swagger.json -> 触发且仅触发 1 次定向自愈重试，上下文自动抬升至 low 并携带诊断反馈。
	t.Run("recovers on single retry with low reasoning escalation", func(t *testing.T) {
		var calls int32
		var observedRetryEffort string
		var observedFeedback string

		cont := makeCont(t, func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
			n := atomic.AddInt32(&calls, 1)
			sup := agent.CurrentLearningSupplement(ctx)
			if n == 1 {
				require.Empty(t, agent.MinimumReasoningEffortFromContext(ctx))
				require.Empty(t, sup.QualityFeedback)
				return &agent.AnalyzeCurrentCodebaseBatchResult{
					Focuses: []agent.AnalyzeCurrentEvidenceResult{{
						FocusID:   pack.Focus.ID,
						FocusName: pack.Focus.Name,
						Patterns: []domain.Pattern{{
							ID:          "orders-extend",
							Name:        "订单延期业务流程",
							Category:    domain.CategoryBusiness,
							Description: "订单延期处理流程，定义在 swagger 路由契约中。",
							Rule:        "订单延期需校验状态后更新有效期。",
							GoodExample: "ExtendOrder",
							Confidence:  0.85,
							ScopePath:   "internal/orders",
							EvidenceLocations: []domain.PatternEvidenceLocation{
								{Path: "internal/orders/orders.swagger.json", Line: 1, Symbol: "ExtendOrder", Kind: "route"},
							},
						}},
					}},
				}, nil
			}
			observedRetryEffort = agent.EffectiveReasoningEffort(ctx, config.ReasoningEffortOff)
			observedFeedback = sup.QualityFeedback
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{{
					FocusID:   pack.Focus.ID,
					FocusName: pack.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "orders-extend",
						Name:        "订单延期业务流程",
						Category:    domain.CategoryBusiness,
						Description: "ExtendOrder 承载订单延期状态校验与有效期更新，避免在路由契约层重复编写业务规则。",
						Rule:        "订单延期必须统一经由 internal/orders/service.go 中的 ExtendOrder 执行。",
						GoodExample: "func ExtendOrder(id string) error",
						Confidence:  0.9,
						ScopePath:   "internal/orders",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "internal/orders/service.go", Line: 3, Symbol: "ExtendOrder", Kind: "function"},
						},
					}},
				}},
			}, nil
		})

		patterns, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, makeJob())
		require.NoError(t, err)
		require.Equal(t, int32(2), atomic.LoadInt32(&calls), "must trigger exactly 1 retry")
		require.True(t, retried)
		require.True(t, recovered)
		require.Equal(t, config.ReasoningEffortLow, observedRetryEffort)
		require.Contains(t, observedFeedback, "contract_primary_evidence")
		require.Contains(t, observedFeedback, "orders.swagger.json")
		require.Len(t, patterns, 1)
		require.Equal(t, "internal/orders/service.go", patterns[0].EvidenceLocations[0].Path)
	})

	// 场景 B：持续不达标批次严格受上限 1 次保护（绝不无限重试）。
	t.Run("caps targeted retries strictly at 1 per batch", func(t *testing.T) {
		var calls int32
		cont := makeCont(t, func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
			atomic.AddInt32(&calls, 1)
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{{
					FocusID:   pack.Focus.ID,
					FocusName: pack.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "orders-vague",
						Name:        "订单处理",
						Category:    domain.CategoryBusiness,
						Description: "Function body not provided in structural evidence; meaning unknown.",
						Rule:        "TODO",
						GoodExample: "func ExtendOrder(id string) error",
						Confidence:  0.85,
						ScopePath:   "internal/orders",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "internal/orders/service.go", Line: 3, Symbol: "ExtendOrder", Kind: "function"},
						},
					}},
				}},
			}, nil
		})

		_, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, makeJob())
		require.NoError(t, err)
		require.Equal(t, int32(2), atomic.LoadInt32(&calls), "initial attempt + at most 1 quality retry = 2 calls")
		require.True(t, retried)
		require.False(t, recovered)
	})

	// 场景 C：首轮达标的正常批次零重试（保持极速吞吐）。
	t.Run("healthy batch triggers zero retries", func(t *testing.T) {
		var calls int32
		cont := makeCont(t, func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
			atomic.AddInt32(&calls, 1)
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{{
					FocusID:   pack.Focus.ID,
					FocusName: pack.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "orders-extend",
						Name:        "订单延期业务流程",
						Category:    domain.CategoryBusiness,
						Description: "ExtendOrder 统一处理订单状态校验与有效期顺延。",
						Rule:        "新增订单延期逻辑应复用 internal/orders/service.go 的 ExtendOrder。",
						GoodExample: "func ExtendOrder(id string) error",
						Confidence:  0.9,
						ScopePath:   "internal/orders",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "internal/orders/service.go", Line: 3, Symbol: "ExtendOrder", Kind: "function"},
						},
					}},
				}},
			}, nil
		})

		patterns, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, makeJob())
		require.NoError(t, err)
		require.Equal(t, int32(1), atomic.LoadInt32(&calls))
		require.False(t, retried)
		require.False(t, recovered)
		require.Len(t, patterns, 1)
	})
}
