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
	"github.com/silaswei-io/skills-seed/internal/sourcecode"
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

	// 场景 D（P0-1 防退化）：attempt1 返回空产出时严禁覆盖 attempt0 合法模式，且 qualityRecovered 必须为 false。
	t.Run("empty retry attempt never overwrites valid attempt0 and reports recovered=false", func(t *testing.T) {
		var calls int32
		cont := makeCont(t, func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				return &agent.AnalyzeCurrentCodebaseBatchResult{
					Focuses: []agent.AnalyzeCurrentEvidenceResult{{
						FocusID:   pack.Focus.ID,
						FocusName: pack.Focus.Name,
						Patterns: []domain.Pattern{{
							ID:          "orders-vague",
							Name:        "订单延期",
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
			}
			// 重试返回空结果（0 模式）
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{{
					FocusID:   pack.Focus.ID,
					FocusName: pack.Focus.Name,
					Patterns:  nil,
				}},
			}, nil
		})

		patterns, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, makeJob())
		require.NoError(t, err)
		require.Equal(t, int32(2), atomic.LoadInt32(&calls))
		require.True(t, retried)
		require.False(t, recovered, "empty retry output must never report recovered=true")
		require.Len(t, patterns, 1, "valid attempt0 pattern must not be wiped by empty retry")
		require.Equal(t, "orders-vague", patterns[0].ID)
	})

	// 场景 E（P0-1 按 focusID 保护）：多焦点批次中，焦点 A 首轮已达标、焦点 B 首轮失败；
	// 重试修复了焦点 B 但对焦点 A 返回空，合并后必须同时保留焦点 A 的首轮成果与焦点 B 的修复成果。
	t.Run("per-focus merge protects healthy focusA while adopting fixed focusB", func(t *testing.T) {
		writeLearnFile(t, root, "internal/billing/charge.go", "package billing\n\nfunc Charge(id string) error {\n\treturn nil\n}\n")
		packA := &moduleStructuralPack{
			Module: candidateModule{
				ID:    "mod-billing",
				Path:  "internal/billing",
				Files: []string{"internal/billing/charge.go"},
			},
			Focus: domain.EvidenceFocus{
				ID:         "mod-billing",
				Name:       "internal/billing",
				EntryPaths: []string{"internal/billing/charge.go"},
			},
		}
		multiJob := moduleBatchJob{
			number: 2,
			mode:   analyzer.FocusAnalysisModeFull,
			packs:  []*moduleStructuralPack{packA, pack},
			input: &agent.LearningSupplement{
				Focus:    packA.Focus,
				Evidence: `{"mode":"module_synthesis"}`,
				SourceHashes: map[string]string{
					"internal/billing/charge.go":          "hash-bill",
					"internal/orders/service.go":          "hash-go",
					"internal/orders/orders.swagger.json": "hash-swagger",
				},
				SourceRanges: map[string][]agent.SourceRange{
					"internal/billing/charge.go":          {{Start: 1, End: 5}},
					"internal/orders/service.go":          {{Start: 1, End: 5}},
					"internal/orders/orders.swagger.json": {{Start: 1, End: 1}},
				},
				Symbols: map[string][]agent.SupplementSymbol{
					"internal/billing/charge.go": {{Name: "Charge", Line: 3, Signature: "func Charge(id string) error"}},
					"internal/orders/service.go": {{Name: "ExtendOrder", Line: 3, Signature: "func ExtendOrder(id string) error"}},
				},
			},
		}

		var calls int32
		cont := makeCont(t, func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
			n := atomic.AddInt32(&calls, 1)
			if n == 1 {
				return &agent.AnalyzeCurrentCodebaseBatchResult{
					Focuses: []agent.AnalyzeCurrentEvidenceResult{
						{
							FocusID:   packA.Focus.ID,
							FocusName: packA.Focus.Name,
							Patterns: []domain.Pattern{{
								ID:          "billing-charge",
								Name:        "账单扣费状态机",
								Category:    domain.CategoryBusiness,
								Description: "Charge 统一校验账单幂等键并完成扣费落账。",
								Rule:        "所有扣费动作必须经过 internal/billing/charge.go 的 Charge。",
								GoodExample: "func Charge(id string) error",
								Confidence:  0.9,
								ScopePath:   "internal/billing",
								EvidenceLocations: []domain.PatternEvidenceLocation{
									{Path: "internal/billing/charge.go", Line: 3, Symbol: "Charge", Kind: "function"},
								},
							}},
						},
						{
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
						},
					},
				}, nil
			}
			// attempt1 修复了 packB，但丢空了原本已达标的 packA
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{
					{FocusID: packA.Focus.ID, FocusName: packA.Focus.Name, Patterns: nil},
					{
						FocusID:   pack.Focus.ID,
						FocusName: pack.Focus.Name,
						Patterns: []domain.Pattern{{
							ID:          "orders-extend",
							Name:        "订单延期业务流程",
							Category:    domain.CategoryBusiness,
							Description: "ExtendOrder 承载订单延期状态校验与有效期更新。",
							Rule:        "订单延期必须经由 internal/orders/service.go 的 ExtendOrder 执行。",
							GoodExample: "func ExtendOrder(id string) error",
							Confidence:  0.9,
							ScopePath:   "internal/orders",
							EvidenceLocations: []domain.PatternEvidenceLocation{
								{Path: "internal/orders/service.go", Line: 3, Symbol: "ExtendOrder", Kind: "function"},
							},
						}},
					},
				},
			}, nil
		})

		patterns, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, multiJob)
		require.NoError(t, err)
		require.True(t, retried)
		require.True(t, recovered)
		require.Len(t, patterns, 2, "must retain healthy focusA from attempt0 AND fixed focusB from attempt1")
		ids := []string{patterns[0].ID, patterns[1].ID}
		require.ElementsMatch(t, []string{"billing-charge", "orders-extend"}, ids)
	})
}

func TestPruneUnreachableTopLevelBindingsEdgeCases(t *testing.T) {
	// 1. 逗号多变量声明 `const a = [...], b = [...]` 必须保守跳过不误删 b。
	commaSrc := `
const unusedA = [{ module: 'dead-a' }], activeB = [{ module: 'live-b' }]
export default activeB
`
	prunedComma := pruneUnreachableTopLevelBindings(commaSrc, ".ts")
	require.Contains(t, prunedComma, "activeB")
	require.Contains(t, prunedComma, "live-b")
	require.Contains(t, prunedComma, "export default activeB")

	// 2. 正则字面量含未配对括号/引号（/\(/、/foo'bar/）与顶层控制流关键字（if/try/catch）绝不破坏切分与导出。
	regexAndCtrlSrc := `
const deadRoutes = [{ module: 'dead-only' }]
const patternA = /\(/
const patternB = /foo'bar/
const activeRoutes = [{ module: 'live-orders', re: patternA, re2: patternB }]
if (activeRoutes.length > 0) {
  try {
    register(activeRoutes)
  } catch (e) {
    throw e
  }
}
export default activeRoutes
`
	prunedRegex := pruneUnreachableTopLevelBindings(regexAndCtrlSrc, ".ts")
	require.NotContains(t, prunedRegex, "dead-only")
	require.Contains(t, prunedRegex, "live-orders")
	require.Contains(t, prunedRegex, "export default activeRoutes")
}

func TestPublicLibZeroFalseKillForGoPkgAndPackageJSONExports(t *testing.T) {
	// 1. Go 仓库：cmd/cli/main.go 仅导入 3 个 pkg/* 子包，其余 9 个公开 pkg/* 库子包绝不能被误杀。
	goRoot := t.TempDir()
	writeLearnFile(t, goRoot, "cmd/cli/main.go", `package main
import (
	"example.com/lib/pkg/mod_00"
	"example.com/lib/pkg/mod_01"
	"example.com/lib/pkg/mod_02"
)
func main() { mod_00.Run(); mod_01.Run(); mod_02.Run() }
`)
	goIdx := &codegraph.Index{
		Files: []codegraph.File{{Path: "cmd/cli/main.go", Language: "go"}},
		Nodes: []codegraph.Node{{ID: "main", Path: "cmd/cli/main.go", Name: "main", Kind: "function", Exported: false, Line: 7}},
	}
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("pkg/mod_%02d/api.go", i)
		writeLearnFile(t, goRoot, p, fmt.Sprintf("package mod_%02d\nfunc Run() error { return nil }\n", i))
		goIdx.Files = append(goIdx.Files, codegraph.File{Path: p, Language: "go"})
		goIdx.Nodes = append(goIdx.Nodes, codegraph.Node{
			ID: fmt.Sprintf("fn:%02d", i), Path: p, Name: "Run", Kind: "function", Exported: true, Line: 2, EndLine: 15,
		})
		if i < 3 {
			goIdx.Dependencies = append(goIdx.Dependencies, codegraph.Dependency{Source: "cmd/cli/main.go", Target: p})
		}
	}
	goAgg := aggregateCodeModulesWithRoot(goRoot, goIdx, nil)
	for i := 0; i < 12; i++ {
		p := fmt.Sprintf("pkg/mod_%02d/api.go", i)
		require.Contains(t, goAgg.FileToModule, p, "public Go pkg/ subpackage %s must never be pruned", p)
	}

	// 2. npm 公共库：package.json 声明 exports/types/main 且含 src/router 与 src/server 库子模块（无前端页面组件与显式应用入口），绝不误杀同级子包。
	npmRoot := t.TempDir()
	writeLearnFile(t, npmRoot, "package.json", `{
  "name": "universal-sdk",
  "main": "./dist/index.js",
  "types": "./dist/index.d.ts",
  "exports": { ".": "./dist/index.js", "./*": "./dist/*/index.js" }
}`)
	writeLearnFile(t, npmRoot, "src/index.ts", `
export * from './router/matcher'
export * from './server/adapter'
export * from './sub_00/api'
export * from './sub_01/api'
`)
	writeLearnFile(t, npmRoot, "src/router/matcher.ts", "export function matchRoute(p: string) { return p }\n")
	writeLearnFile(t, npmRoot, "src/server/adapter.ts", "export function createAdapter() { return {} }\n")
	npmIdx := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "src/index.ts", Language: "typescript"},
			{Path: "src/router/matcher.ts", Language: "typescript"},
			{Path: "src/server/adapter.ts", Language: "typescript"},
		},
		Nodes: []codegraph.Node{
			{ID: "idx", Path: "src/index.ts", Name: "version", Kind: "function", Exported: true, Line: 1},
			{ID: "rt", Path: "src/router/matcher.ts", Name: "matchRoute", Kind: "function", Exported: true, Line: 1, EndLine: 10},
			{ID: "sv", Path: "src/server/adapter.ts", Name: "createAdapter", Kind: "function", Exported: true, Line: 1, EndLine: 10},
		},
		Unindexed: []string{"package.json"},
	}
	for i := 0; i < 10; i++ {
		p := fmt.Sprintf("src/sub_%02d/api.ts", i)
		writeLearnFile(t, npmRoot, p, "export function run(x: number) { return x + 1 }\n")
		npmIdx.Files = append(npmIdx.Files, codegraph.File{Path: p, Language: "typescript"})
		npmIdx.Nodes = append(npmIdx.Nodes, codegraph.Node{
			ID: fmt.Sprintf("sub:%02d", i), Path: p, Name: "run", Kind: "function", Exported: true, Line: 1, EndLine: 10,
		})
	}
	npmAgg := aggregateCodeModulesWithRoot(npmRoot, npmIdx, nil)
	for i := 0; i < 10; i++ {
		p := fmt.Sprintf("src/sub_%02d/api.ts", i)
		require.Contains(t, npmAgg.FileToModule, p, "declared npm library subpackage %s must never be pruned", p)
	}
}

func TestGoEmbedSQLPreservedAndTier1MigrationDoesNotTriggerContractGate(t *testing.T) {
	// P1-2: Go //go:embed 指令引用的 SQL 绝不能被剥离注释后误判为孤立快照。
	root := t.TempDir()
	writeLearnFile(t, root, "internal/store/embed.go", `package store
import "embed"

//go:embed sqls/*.sql
var EmbeddedSQL embed.FS

func LoadInitSQL() ([]byte, error) { return EmbeddedSQL.ReadFile("sqls/app_v1.0.0.sql") }
`)
	writeLearnFile(t, root, "internal/store/sqls/app_v1.0.0.sql", "CREATE TABLE orders (id INT PRIMARY KEY);\n")

	// 直接验证 stripSourceComments 保留 //go:embed 指令行，同时剥离普通注释。
	stripped := stripSourceComments("// ordinary comment\n//go:embed sqls/*.sql\nvar fs embed.FS\n", ".go")
	require.NotContains(t, stripped, "ordinary comment")
	require.Contains(t, stripped, "//go:embed sqls/*.sql")

	idx := &codegraph.Index{
		Files:     []codegraph.File{{Path: "internal/store/embed.go", Language: "go"}},
		Nodes:     []codegraph.Node{{ID: "ld", Path: "internal/store/embed.go", Name: "LoadInitSQL", Kind: "function", Exported: true, Line: 7, EndLine: 15}},
		Unindexed: []string{"internal/store/sqls/app_v1.0.0.sql"},
	}
	agg := aggregateCodeModulesWithRoot(root, idx, nil)
	require.Contains(t, agg.FileToModule, "internal/store/sqls/app_v1.0.0.sql", "go:embed referenced SQL must not be filtered as orphan")

	// P2-2: 混合模块中引用 Tier 1 迁移 SQL 的业务模式不触发 contract_primary_evidence 红线。
	pack := &moduleStructuralPack{
		Module: candidateModule{
			ID:    "mod-store",
			Path:  "internal/store",
			Files: []string{"internal/store/embed.go", "internal/store/migrations/001_init.up.sql"},
		},
		Focus: domain.EvidenceFocus{ID: "mod-store", Name: "internal/store"},
	}
	pat := domain.Pattern{
		ID:          "store-migration",
		Name:        "账单初始化表结构迁移约定",
		Category:    domain.CategoryBusiness,
		Description: "订单与账单初始化表结构通过 001_init.up.sql 统一定义并在启动期执行迁移。",
		Rule:        "新增核心表结构变更必须以顺序迁移 SQL 落盘至 internal/store/migrations。",
		Confidence:  0.9,
		EvidenceLocations: []domain.PatternEvidenceLocation{
			{Path: "internal/store/migrations/001_init.up.sql", Kind: "file"},
		},
	}
	report := evaluateModuleBatchQuality(
		[]*moduleStructuralPack{pack},
		&agent.LearningSupplement{SourceHashes: map[string]string{"internal/store/embed.go": "h1", "internal/store/migrations/001_init.up.sql": "h2"}},
		map[string][]domain.Pattern{"mod-store": {pat}},
		map[string][]domain.Pattern{"mod-store": {pat}},
	)
	require.True(t, report.Passed, "Tier 1 migration sql evidence must not trip contract_primary_evidence gate")
}

func TestStage2PreservesCoreReferencedDemoAndBlocksUnreferencedHello(t *testing.T) {
	root := t.TempDir()
	writeLearnFile(t, root, "src/app/boot.go", "package app\n\nfunc Boot() error { return nil }\n")
	writeLearnFile(t, root, "src/demo/runner.go", "package demo\n\nfunc RunDemo() error { return nil }\n")
	writeLearnFile(t, root, "plugins/hello/routes.go", "package hello\n\nfunc AddRoutes() {}\n")

	idx := &codegraph.Index{
		Files: []codegraph.File{
			{Path: "src/app/boot.go", Language: "go"},
			{Path: "src/demo/runner.go", Language: "go"},
			{Path: "plugins/hello/routes.go", Language: "go"},
		},
		Nodes: []codegraph.Node{
			{ID: "n1", Path: "src/app/boot.go", Name: "Boot", Kind: "function", Exported: true, Line: 3},
			{ID: "n2", Path: "src/demo/runner.go", Name: "RunDemo", Kind: "function", Exported: true, Line: 3},
			{ID: "n3", Path: "plugins/hello/routes.go", Name: "AddRoutes", Kind: "function", Exported: true, Line: 3},
		},
		Dependencies: []codegraph.Dependency{
			{Source: "src/app/boot.go", Target: "src/demo/runner.go"},
		},
	}

	packApp := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-app", Path: "src/app", Files: []string{"src/app/boot.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-app", Name: "src/app", EntryPaths: []string{"src/app/boot.go"}},
	}
	packDemo := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-demo", Path: "src/demo", Files: []string{"src/demo/runner.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-demo", Name: "src/demo", EntryPaths: []string{"src/demo/runner.go"}},
	}
	packHello := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-hello", Path: "plugins/hello", Files: []string{"plugins/hello/routes.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-hello", Name: "plugins/hello", EntryPaths: []string{"plugins/hello/routes.go"}},
	}

	job := moduleBatchJob{
		number: 1,
		mode:   analyzer.FocusAnalysisModeFull,
		packs:  []*moduleStructuralPack{packApp, packDemo, packHello},
		input: &agent.LearningSupplement{
			Focus:    packApp.Focus,
			Evidence: `{"mode":"module_synthesis"}`,
			SourceHashes: map[string]string{
				"src/app/boot.go":         "h-app",
				"src/demo/runner.go":      "h-demo",
				"plugins/hello/routes.go": "h-hello",
			},
			SourceRanges: map[string][]agent.SourceRange{
				"src/app/boot.go":         {{Start: 1, End: 5}},
				"src/demo/runner.go":      {{Start: 1, End: 5}},
				"plugins/hello/routes.go": {{Start: 1, End: 5}},
			},
			Symbols: map[string][]agent.SupplementSymbol{
				"src/app/boot.go":         {{Name: "Boot", Line: 3, Signature: "func Boot() error"}},
				"src/demo/runner.go":      {{Name: "RunDemo", Line: 3, Signature: "func RunDemo() error"}},
				"plugins/hello/routes.go": {{Name: "AddRoutes", Line: 3, Signature: "func AddRoutes()"}},
			},
		},
	}

	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	mockAgent := cont.Agent.(*mocks.MockAgent)
	mockAgent.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		return &agent.AnalyzeCurrentCodebaseBatchResult{
			Focuses: []agent.AnalyzeCurrentEvidenceResult{
				{
					FocusID:   packApp.Focus.ID,
					FocusName: packApp.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "app-boot",
						Name:        "应用启动编排",
						Category:    domain.CategoryBusiness,
						Description: "Boot 负责初始化应用依赖并调用 demo 运行器执行内置诊断任务。",
						Rule:        "启动流程必须统一经由 src/app/boot.go 的 Boot 入口编排。",
						GoodExample: "func Boot() error",
						Confidence:  0.9,
						ScopePath:   "src/app",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "src/app/boot.go", Line: 3, Symbol: "Boot", Kind: "function"},
						},
					}},
				},
				{
					FocusID:   packDemo.Focus.ID,
					FocusName: packDemo.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "demo-runner",
						Name:        "核心引用的内置演示运行器",
						Category:    domain.CategoryBusiness,
						Description: "RunDemo 由 src/app/boot.go 直接依赖调用，提供内置演示运行流程。",
						Rule:        "调整内置演示流程时保持 RunDemo 签名与启动链路兼容。",
						GoodExample: "func RunDemo() error",
						Confidence:  0.9,
						ScopePath:   "src/demo",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "src/demo/runner.go", Line: 3, Symbol: "RunDemo", Kind: "function"},
						},
					}},
				},
				{
					FocusID:   packHello.Focus.ID,
					FocusName: packHello.Focus.Name,
					Patterns: []domain.Pattern{{
						ID:          "hello-plugin",
						Name:        "未引用 hello 占位插件",
						Category:    domain.CategoryBusiness,
						Description: "AddRoutes 为未被引用的 hello 演示插件挂载示例路由。",
						Rule:        "示例插件路由注册。",
						GoodExample: "func AddRoutes()",
						Confidence:  0.85,
						ScopePath:   "plugins/hello",
						EvidenceLocations: []domain.PatternEvidenceLocation{
							{Path: "plugins/hello/routes.go", Line: 3, Symbol: "AddRoutes", Kind: "function"},
						},
					}},
				},
			},
		}, nil
	}
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mockAgent, cont.ConfigRepo)

	ctxWithIdx := sourcecode.WithIndex(context.Background(), idx)
	patterns, _, _, _, err := executeModuleBatch(ctxWithIdx, cont, learnCurrentProjectOptions{}, root, job)
	require.NoError(t, err)
	ids := make([]string, 0, len(patterns))
	for _, p := range patterns {
		ids = append(ids, p.ID)
	}
	require.ElementsMatch(t, []string{"app-boot", "demo-runner"}, ids, "core-referenced demo must be preserved in Stage 2 while unreferenced plugins/hello is blocked")
}

func TestBatchCitationCollapseRecoveryReportsRecoveredTrueAndKeepsAll3Patterns(t *testing.T) {
	root := t.TempDir()
	longSrc := func(pkg, fn string) string {
		return fmt.Sprintf("package %s\n\nfunc %s() error {\n\treturn nil\n}\n\n\n\n\n\n\nfunc Extra%s() error { return nil }\n", pkg, fn, pkg)
	}
	writeLearnFile(t, root, "internal/a/svc.go", longSrc("a", "HandleA"))
	writeLearnFile(t, root, "internal/b/svc.go", longSrc("b", "HandleB"))
	writeLearnFile(t, root, "internal/c/svc.go", longSrc("c", "HandleC"))

	packA := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-a", Path: "internal/a", Files: []string{"internal/a/svc.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-a", Name: "internal/a", EntryPaths: []string{"internal/a/svc.go"}},
	}
	packB := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-b", Path: "internal/b", Files: []string{"internal/b/svc.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-b", Name: "internal/b", EntryPaths: []string{"internal/b/svc.go"}},
	}
	packC := &moduleStructuralPack{
		Module: candidateModule{ID: "mod-c", Path: "internal/c", Files: []string{"internal/c/svc.go"}},
		Focus:  domain.EvidenceFocus{ID: "mod-c", Name: "internal/c", EntryPaths: []string{"internal/c/svc.go"}},
	}

	job := moduleBatchJob{
		number: 1,
		mode:   analyzer.FocusAnalysisModeFull,
		packs:  []*moduleStructuralPack{packA, packB, packC},
		input: &agent.LearningSupplement{
			Focus:    packA.Focus,
			Evidence: `{"mode":"module_synthesis"}`,
			SourceHashes: map[string]string{
				"internal/a/svc.go": "ha",
				"internal/b/svc.go": "hb",
				"internal/c/svc.go": "hc",
			},
			SourceRanges: map[string][]agent.SourceRange{
				"internal/a/svc.go": {{Start: 1, End: 5}},
				"internal/b/svc.go": {{Start: 1, End: 5}},
				"internal/c/svc.go": {{Start: 1, End: 5}},
			},
			Symbols: map[string][]agent.SupplementSymbol{
				"internal/a/svc.go": {{Name: "HandleA", Line: 3, Signature: "func HandleA() error"}},
				"internal/b/svc.go": {{Name: "HandleB", Line: 3, Signature: "func HandleB() error"}},
				"internal/c/svc.go": {{Name: "HandleC", Line: 3, Signature: "func HandleC() error"}},
			},
		},
	}

	makePat := func(id, name, path, sym string, line int) domain.Pattern {
		return domain.Pattern{
			ID:          id,
			Name:        name,
			Category:    domain.CategoryBusiness,
			Description: sym + " 承担所属子域的核心状态校验与业务执行链路。",
			Rule:        "修改对应子域业务时必须经由 " + path + " 的 " + sym + " 入口。",
			GoodExample: "func " + sym + "() error",
			Confidence:  0.9,
			ScopePath:   path[:len(path)-len("/svc.go")],
			EvidenceLocations: []domain.PatternEvidenceLocation{
				{Path: path, Line: line, Symbol: sym, Kind: "function"},
			},
		}
	}

	var calls int32
	cont := newLearnCurrentTestContainer(t, domain.ModeProject, nil)
	mockAgent := cont.Agent.(*mocks.MockAgent)
	mockAgent.AnalyzeCurrentBatchFn = func(ctx context.Context, req *agent.AnalyzeCurrentCodebaseBatchRequest) (*agent.AnalyzeCurrentCodebaseBatchResult, error) {
		n := atomic.AddInt32(&calls, 1)
		if n == 1 {
			// 首轮 3 focus 分别产出 1 条候选：mod-a/mod-b 因行号越界校验淘汰（0/1, 0/1），mod-c 合法（1/1）
			// 触发纯批次级 batch_citation_collapse（1/3 < 50%），而单焦点 fReport0 均未触发单焦点红线。
			return &agent.AnalyzeCurrentCodebaseBatchResult{
				Focuses: []agent.AnalyzeCurrentEvidenceResult{
					{FocusID: packA.Focus.ID, FocusName: packA.Focus.Name, Patterns: []domain.Pattern{makePat("pat-a", "A 域处理", "internal/a/svc.go", "Extraa", 12)}},
					{FocusID: packB.Focus.ID, FocusName: packB.Focus.Name, Patterns: []domain.Pattern{makePat("pat-b", "B 域处理", "internal/b/svc.go", "Extrab", 12)}},
					{FocusID: packC.Focus.ID, FocusName: packC.Focus.Name, Patterns: []domain.Pattern{makePat("pat-c", "C 域处理", "internal/c/svc.go", "HandleC", 3)}},
				},
			}, nil
		}
		// 重试后 3 个 focus 全部修复为准确行号（3/3）
		return &agent.AnalyzeCurrentCodebaseBatchResult{
			Focuses: []agent.AnalyzeCurrentEvidenceResult{
				{FocusID: packA.Focus.ID, FocusName: packA.Focus.Name, Patterns: []domain.Pattern{makePat("pat-a", "A 域处理", "internal/a/svc.go", "HandleA", 3)}},
				{FocusID: packB.Focus.ID, FocusName: packB.Focus.Name, Patterns: []domain.Pattern{makePat("pat-b", "B 域处理", "internal/b/svc.go", "HandleB", 3)}},
				{FocusID: packC.Focus.ID, FocusName: packC.Focus.Name, Patterns: []domain.Pattern{makePat("pat-c", "C 域处理", "internal/c/svc.go", "HandleC", 3)}},
			},
		}, nil
	}
	cont.AnalyzerSvc = analyzer.NewAnalyzerService(mockAgent, cont.ConfigRepo)

	patterns, _, retried, recovered, err := executeModuleBatch(context.Background(), cont, learnCurrentProjectOptions{}, root, job)
	require.NoError(t, err)
	require.Equal(t, int32(2), atomic.LoadInt32(&calls))
	require.True(t, retried)
	require.True(t, recovered, "batch-level citation collapse recovery must accurately report recovered=true")
	require.Len(t, patterns, 3)
	ids := []string{patterns[0].ID, patterns[1].ID, patterns[2].ID}
	require.ElementsMatch(t, []string{"pat-a", "pat-b", "pat-c"}, ids)
}
