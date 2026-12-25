package codegraph

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSDKIncrementalIndexAndQueries(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	write := func(name, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(content), 0600))
	}
	write("main.go", "package example\ntype Contract interface { Run() }\ntype Service struct{}\nfunc (Service) Handle() {}\nfunc (Service) helper() {}\nfunc Shared() {}\nfunc Entry() { Shared() }\n")
	write(".skills-seed/cache/ignored/fake.go", "package fake\nfunc Poisoned() {}\n")
	index, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
	require.NoError(t, err)
	require.Len(t, index.Files, 1)
	require.Empty(t, index.Unindexed)
	var shared, entry string
	for _, node := range index.Nodes {
		require.Equal(t, "main.go", node.Path)
		require.GreaterOrEqual(t, node.EndLine, node.Line)
		if node.Name == "Shared" {
			shared = node.ID
		} else if node.Name == "Entry" {
			entry = node.ID
		} else if node.Name == "Run" {
			require.True(t, node.DeclarationOnly)
		} else if node.Name == "Handle" {
			require.True(t, node.Exported)
		} else if node.Name == "helper" {
			require.False(t, node.Exported)
		}
	}
	require.NotEmpty(t, shared)
	require.Contains(t, index.Calls, Call{Source: entry, Target: shared})
	data, err := Query(context.Background(), root, "callers", []string{shared}, "embedded")
	require.NoError(t, err)
	require.Contains(t, string(data), "Entry")
	data, err = Query(context.Background(), root, "query", []string{"Poisoned"}, "embedded")
	require.NoError(t, err)
	require.NotContains(t, string(data), `"name":"Poisoned"`)
	again, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
	require.NoError(t, err)
	require.Equal(t, index, again)
	write("extra.go", "package example\nfunc Extra() {}\n")
	_, err = Scan(context.Background(), root, []string{"main.go", "extra.go"}, "embedded")
	require.NoError(t, err)
	index, err = Scan(context.Background(), root, []string{"main.go"}, "embedded")
	require.NoError(t, err)
	require.Len(t, index.Files, 1)
	data, err = Query(context.Background(), root, "query", []string{"Extra"}, "embedded")
	require.NoError(t, err)
	require.Contains(t, string(data), `"name":"Extra"`)
	require.NoError(t, os.Remove(filepath.Join(root, "main.go")))
	index, err = Scan(context.Background(), root, []string{}, "embedded")
	require.NoError(t, err)
	require.Empty(t, index.Files)
	require.Empty(t, index.Nodes)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Scan(canceled, root, []string{}, "embedded")
	require.ErrorIs(t, err, context.Canceled)
}

func TestScanExtractsVueSvelteAstroComponentsSetupBindingsAndRouterRoutes(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
	}

	write("src/api/orders.ts", `export async function fetchOrders(): Promise<string[]> {
  return ['ord-1'];
}
`)
	write("src/views/OrderDashboard.vue", `<template>
  <section @click="reloadOrders">{{ title }}</section>
</template>
<script setup lang="ts">
import { fetchOrders } from '../api/orders';

const title = 'Orders';

async function reloadOrders() {
  return await fetchOrders();
}

function _privateDraftHelper() {
  return '';
}
</script>
`)
	write("src/views/LegacyOrderModal.vue", `<template>
  <button @click="confirmSubmit">OK</button>
</template>
<script>
export default {
  name: 'LegacyOrderModal',
  methods: {
    confirmSubmit() {
      return true;
    }
  }
}
</script>
`)
	write("src/router/index.ts", `import { createRouter, createWebHistory } from 'vue-router';
import OrderDashboard from '../views/OrderDashboard.vue';

export const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/orders', name: 'OrderList', component: OrderDashboard }
  ]
});
`)
	write("src/widgets/StatusBadge.svelte", `<script lang="ts">
  export function formatBadge(code: string): string {
    return code.toUpperCase();
  }
</script>
<span>badge</span>
`)
	write("src/pages/Overview.astro", `---
const heading = 'Overview';
---
<h1>{heading}</h1>
`)

	paths := []string{
		"src/api/orders.ts",
		"src/views/OrderDashboard.vue",
		"src/views/LegacyOrderModal.vue",
		"src/router/index.ts",
		"src/widgets/StatusBadge.svelte",
		"src/pages/Overview.astro",
	}
	index, err := Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)
	require.Empty(t, index.Unindexed, "Vue, Svelte, and Astro SFCs must be natively indexed by CodeGraph")
	require.Len(t, index.Files, len(paths))

	nodesByFileAndName := make(map[string]Node)
	var reloadID, fetchID string
	for _, n := range index.Nodes {
		nodesByFileAndName[n.Path+"::"+n.Kind+"::"+n.Name] = n
		if n.Path == "src/views/OrderDashboard.vue" && n.Name == "reloadOrders" {
			reloadID = n.ID
		}
		if n.Path == "src/api/orders.ts" && n.Name == "fetchOrders" {
			fetchID = n.ID
		}
	}

	dashboardComp, ok := nodesByFileAndName["src/views/OrderDashboard.vue::component::OrderDashboard"]
	require.True(t, ok, "Vue SFC component node must be extracted")
	require.True(t, dashboardComp.Exported)

	reloadFn, ok := nodesByFileAndName["src/views/OrderDashboard.vue::function::reloadOrders"]
	require.True(t, ok, "<script setup> handler function must be extracted")
	require.True(t, reloadFn.Exported, "<script setup> top-level function should normalize to exported")
	require.Equal(t, "OrderDashboard", reloadFn.Parent)
	require.Equal(t, "component", reloadFn.ParentKind)

	privateFn, ok := nodesByFileAndName["src/views/OrderDashboard.vue::function::_privateDraftHelper"]
	require.True(t, ok)
	require.False(t, privateFn.Exported, "underscore-prefixed helper inside <script setup> must remain unexported")

	optionsMethod, ok := nodesByFileAndName["src/views/LegacyOrderModal.vue::method::confirmSubmit"]
	require.True(t, ok, "Vue Options API method must be extracted")
	require.True(t, optionsMethod.Exported, "Vue Options API method should normalize to exported")

	_, hasSvelteComp := nodesByFileAndName["src/widgets/StatusBadge.svelte::component::StatusBadge"]
	require.True(t, hasSvelteComp, "Svelte component node must be extracted")

	_, hasAstroComp := nodesByFileAndName["src/pages/Overview.astro::component::Overview"]
	require.True(t, hasAstroComp, "Astro component node must be extracted")

	require.NotEmpty(t, reloadID)
	require.NotEmpty(t, fetchID)
	require.Contains(t, index.Calls, Call{Source: reloadID, Target: fetchID}, "Vue <script setup> call into TS API module must be preserved")
	require.Contains(t, index.Dependencies, Dependency{Source: "src/views/OrderDashboard.vue", Target: "src/api/orders.ts"})
}

func TestRuntimeRejectsTraversal(t *testing.T) {
	var payload bytes.Buffer
	writer := zip.NewWriter(&payload)
	file, err := writer.Create("../outside")
	require.NoError(t, err)
	_, err = file.Write([]byte("bad"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	require.ErrorContains(t, extractRuntime(context.Background(), payload.Bytes(), t.TempDir()), "unsafe")
}

func writeFakeCodeGraphRuntime(t *testing.T, home, version string, schemaVersion int) {
	t.Helper()
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	require.NoError(t, os.MkdirAll(filepath.Join(home, "lib", "dist", "db"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(home, node), []byte("stub"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(home, "lib", "package.json"), []byte(fmt.Sprintf(`{"name":"@colbymchenry/codegraph","version":%q}`, version)), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, "lib", "dist", "index.js"), []byte("stub"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(home, "lib", "dist", "db", "migrations.js"), []byte(fmt.Sprintf("exports.CURRENT_SCHEMA_VERSION = %d;\n", schemaVersion)), 0o600))
}

func TestRuntimeSelection(t *testing.T) {
	t.Setenv("SKILLS_SEED_CODEGRAPH_HOME", "")
	root := t.TempDir()
	home := filepath.Join(root, "bundle")
	writeFakeCodeGraphRuntime(t, home, Version, SchemaVersion)
	bin := filepath.Join(home, "bin")
	require.NoError(t, os.MkdirAll(bin, 0755))
	commandName := "codegraph"
	if runtime.GOOS == "windows" {
		commandName += ".exe"
	}
	require.NoError(t, os.WriteFile(filepath.Join(bin, commandName), []byte("stub"), 0700))
	t.Setenv("PATH", bin)
	selected, err := runtimeHome(context.Background(), "auto")
	require.NoError(t, err)
	resolvedHome, err := filepath.EvalSymlinks(home)
	require.NoError(t, err)
	require.Equal(t, resolvedHome, selected)
	selected, err = runtimeHome(context.Background(), "external")
	require.NoError(t, err)
	require.Equal(t, resolvedHome, selected)
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err == nil {
		selected, err = runtimeHome(context.Background(), "embedded")
		require.NoError(t, err)
		require.NotEqual(t, resolvedHome, selected)
	}
	platform := runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		platform = "win32-" + runtime.GOARCH
	}
	if runtime.GOARCH == "amd64" {
		platform = platform[:len(platform)-len("amd64")] + "x64"
	}
	npm := filepath.Join(root, "npm", "@colbymchenry", "codegraph")
	npmHome := filepath.Join(npm, "node_modules", "@colbymchenry", "codegraph-"+platform)
	writeFakeCodeGraphRuntime(t, npmHome, Version, SchemaVersion)
	require.NoError(t, os.WriteFile(filepath.Join(npm, commandName), []byte("stub"), 0700))
	t.Setenv("PATH", npm)
	selected, err = runtimeHome(context.Background(), "auto")
	require.NoError(t, err)
	resolvedNPMHome, err := filepath.EvalSymlinks(npmHome)
	require.NoError(t, err)
	require.Equal(t, resolvedNPMHome, selected)
	t.Setenv("PATH", root)
	_, err = runtimeHome(context.Background(), "external")
	require.ErrorContains(t, err, "external CodeGraph unavailable")
}

func TestAutoRuntimeFallsBackToEmbeddedWhenExternalIsOutdated162(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil {
		t.Skip("run make bundle for the official SDK integration test")
	}
	t.Setenv("SKILLS_SEED_CODEGRAPH_HOME", "")

	// 构造模拟宿主机 PATH 中遗留的外置 CodeGraph 1.6.2（CURRENT_SCHEMA_VERSION = 11）。
	fakeRoot := t.TempDir()
	oldHome := filepath.Join(fakeRoot, "codegraph-1.6.2")
	writeFakeCodeGraphRuntime(t, oldHome, "1.6.2", 11)
	oldBin := filepath.Join(oldHome, "bin")
	require.NoError(t, os.MkdirAll(oldBin, 0o755))
	commandName := "codegraph"
	if runtime.GOOS == "windows" {
		commandName += ".exe"
	}
	require.NoError(t, os.WriteFile(filepath.Join(oldBin, commandName), []byte("stub"), 0o700))
	t.Setenv("PATH", oldBin)

	// 1. external 模式必须明确报版本不匹配错误（包含 1.6.2 与 1.6.7），禁止静默使用旧版。
	_, err := runtimeHome(context.Background(), "external")
	require.Error(t, err)
	require.ErrorContains(t, err, "1.6.2")
	require.ErrorContains(t, err, Version)

	// 2. auto 模式（以及空字符串默认模式）必须自动回退至内置 1.6.7 运行时。
	embeddedHome, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)
	autoHome, err := runtimeHome(context.Background(), "auto")
	require.NoError(t, err)
	require.Equal(t, embeddedHome, autoHome)
	defaultHome, err := runtimeHome(context.Background(), "")
	require.NoError(t, err)
	require.Equal(t, embeddedHome, defaultHome)

	// 3. 当项目已存在 1.6.7 生成的 schema 17 索引库时，保持默认 runtime="auto" 调用真实 Scan 与 Query 均不崩溃。
	projDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(projDir, "service.go"), []byte("package demo\nfunc Serve() {}\n"), 0o600))
	_, err = Scan(context.Background(), projDir, []string{"service.go"}, "embedded")
	require.NoError(t, err)

	idxAuto, err := Scan(context.Background(), projDir, []string{"service.go"}, "auto")
	require.NoError(t, err)
	require.Len(t, idxAuto.Files, 1)

	qOut, err := Query(context.Background(), projDir, "query", []string{"Serve"}, "auto")
	require.NoError(t, err)
	require.Contains(t, string(qOut), "Serve")

	// 4. Schema 不匹配的外置包（如版本 >= 1.6.7 但 schema 升级至 99）在 auto 下同样安全回退内置运行时。
	futureHome := filepath.Join(fakeRoot, "codegraph-future")
	writeFakeCodeGraphRuntime(t, futureHome, "1.7.0", 99)
	futureBin := filepath.Join(futureHome, "bin")
	require.NoError(t, os.MkdirAll(futureBin, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(futureBin, commandName), []byte("stub"), 0o700))
	t.Setenv("PATH", futureBin)

	_, err = runtimeHome(context.Background(), "external")
	require.ErrorContains(t, err, "schema 99")
	fallbackHome, err := runtimeHome(context.Background(), "auto")
	require.NoError(t, err)
	require.Equal(t, embeddedHome, fallbackHome)
}

func TestBridgeCompactionSkipsUnresolvedRefsWithoutStatusColumn(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)
	bridgeBytes, err := runtimeFiles.ReadFile("bridge.cjs")
	require.NoError(t, err)

	// 验证 compactFailedUnresolvedRefs 在旧版无 status 列的 unresolved_refs 表上不会抛 SQL 异常。
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, IndexDir), 0o700))
	dbPath := filepath.Join(root, IndexDir, "codegraph.db")
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}

	initLegacy := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e",
		`const {DatabaseSync}=require('node:sqlite');const db=new DatabaseSync(process.argv[1]);db.exec("CREATE TABLE unresolved_refs (id INTEGER PRIMARY KEY, from_node_id TEXT, reference_name TEXT); INSERT INTO unresolved_refs(from_node_id, reference_name) VALUES ('n1', 'ref1');");db.close();`,
		dbPath)
	out, err := initLegacy.CombinedOutput()
	require.NoError(t, err, string(out))

	// 提取并直接调用 bridge.cjs 中的 compactFailedUnresolvedRefs 函数，确认 PRAGMA table_info 防护生效。
	script := string(bridgeBytes)
	const entryCall = "main().then("
	idx := bytes.Index([]byte(script), []byte(entryCall))
	require.Greater(t, idx, 0)
	harness := script[:idx] + "\ncompactFailedUnresolvedRefs(process.cwd());\nprocess.stdout.write('ok');\n"

	runCheck := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e", harness, "skills-seed", home)
	runCheck.Dir = root
	out, err = runCheck.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Equal(t, "ok", string(out))
}

func TestScanRejectsIncompatibleIndexWithoutMigration(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package example\nfunc Entry() {}\n"), 0600))
	_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
	require.NoError(t, err)
	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	command := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e", `const {DatabaseSync}=require('node:sqlite');const db=new DatabaseSync(process.argv[1]);db.prepare("INSERT INTO schema_versions(version,applied_at,description) VALUES (999,0,'test')").run();db.close();`, filepath.Join(root, IndexDir, "codegraph.db"))
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	_, err = Scan(context.Background(), root, []string{"main.go"}, "embedded")
	require.ErrorContains(t, err, "index schema 999 differs")
}

func TestScanHandlesNilPathsWithoutTypeError(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	index, err := Scan(context.Background(), root, nil, "embedded")
	require.NoError(t, err)
	require.Empty(t, index.Files)
	require.Empty(t, index.Nodes)
}

func TestLegacySchemaUpgradeCorruptRebuildAndUnresolvedCleanup(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	src := "package example\nimport \"fmt\"\ntype Worker struct{}\nfunc (w *Worker) Run() { fmt.Println(len(\"ok\")) }\n"
	require.NoError(t, os.WriteFile(filepath.Join(root, "worker.go"), []byte(src), 0600))

	index, err := Scan(context.Background(), root, []string{"worker.go"}, "embedded")
	require.NoError(t, err)
	var sawMethod bool
	for _, n := range index.Nodes {
		require.NotEqual(t, "file", n.Kind)
		require.NotEqual(t, "import", n.Kind)
		if n.Name == "Run" && n.Kind == "method" {
			sawMethod = true
			require.Equal(t, "Worker", n.Parent)
			require.Equal(t, "struct", n.ParentKind)
		}
	}
	require.True(t, sawMethod)

	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)
	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	dbPath := filepath.Join(root, IndexDir, "codegraph.db")

	// 1. 验证 sync 后 unresolved_refs 中 status='failed' 记录已被自动清理。
	checkClean := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e",
		`const {DatabaseSync}=require('node:sqlite');const db=new DatabaseSync(process.argv[1],{readOnly:true});const row=db.prepare("SELECT COUNT(*) AS c FROM unresolved_refs WHERE status='failed'").get();process.stdout.write(String(row.c));db.close();`,
		dbPath)
	out, err := checkClean.CombinedOutput()
	require.NoError(t, err, string(out))
	require.Equal(t, "0", string(out))

	// 2. 模拟低版本旧库（回退 schema_versions 至 11 并删掉 v17 新增表），验证 Query 与 Scan 自动前向迁移。
	downgrade := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e",
		`const {DatabaseSync}=require('node:sqlite');const db=new DatabaseSync(process.argv[1]);db.exec("DROP TABLE IF EXISTS object_members_fts; DROP TABLE IF EXISTS object_members; INSERT OR REPLACE INTO schema_versions(version, applied_at, description) VALUES (11, 0, 'v11'); DELETE FROM schema_versions WHERE version > 11;");db.close();`,
		dbPath)
	out, err = downgrade.CombinedOutput()
	require.NoError(t, err, string(out))

	qOut, err := Query(context.Background(), root, "query", []string{"Worker"}, "embedded")
	require.NoError(t, err)
	require.Contains(t, string(qOut), "Worker")

	// 3. 模拟损坏的旧库文件，验证 Scan 能自动清理并重建索引。
	require.NoError(t, os.WriteFile(dbPath, []byte("corrupted-sqlite-header"), 0600))
	rebuilt, err := Scan(context.Background(), root, []string{"worker.go"}, "embedded")
	require.NoError(t, err)
	require.Len(t, rebuilt.Files, 1)
}

func TestScanExportsTopLevelSelfInvokedAndCrossFileInDegreeAcrossLanguages(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0755))
		require.NoError(t, os.WriteFile(p, []byte(body), 0600))
	}
	write("go.mod", "module example.com/graphmeta\n\ngo 1.22\n")
	write("scripts/task.js", "function helper() { return 1; }\nfunction runTask() { return helper(); }\nrunTask();\n")
	write("scripts/async_task.js", "function reloadRoutes() { return 1; }\nasync function main() { return reloadRoutes(); }\nmain().catch((err) => { console.error(err); });\n")
	write("scripts/tool.ts", "function execTool() { return 2; }\nexecTool();\n")
	write("scripts/job.py", "def py_helper():\n    return 1\ndef run_job():\n    return py_helper()\nrun_job()\n")
	write("lib/shared.py", "def shared_fn():\n    return 2\nshared_fn()\n")
	write("app/caller.py", "from lib.shared import shared_fn\ndef use_shared():\n    return shared_fn()\n")
	write("lib/calc.js", "export function computeTotal(x) { return x + 1; }\n")
	write("app/consumer.js", "import { computeTotal } from '../lib/calc.js';\nexport function checkout(x) { return computeTotal(x); }\n")
	write("pkg/core/core.go", "package core\nfunc Serve() {}\n")
	write("cmd/app/main.go", "package main\nimport \"example.com/graphmeta/pkg/core\"\nfunc main() { core.Serve() }\n")

	paths := []string{
		"scripts/task.js",
		"scripts/async_task.js",
		"scripts/tool.ts",
		"scripts/job.py",
		"lib/shared.py",
		"app/caller.py",
		"lib/calc.js",
		"app/consumer.js",
		"pkg/core/core.go",
		"cmd/app/main.go",
	}
	index, err := Scan(context.Background(), root, paths, "embedded")
	require.NoError(t, err)

	findNode := func(filePath, name string) (Node, bool) {
		for _, n := range index.Nodes {
			if n.Path == filePath && n.Name == name {
				return n, true
			}
		}
		return Node{}, false
	}

	jsRun, ok := findNode("scripts/task.js", "runTask")
	require.True(t, ok)
	require.True(t, jsRun.TopLevelSelfInvoked)
	require.False(t, jsRun.Exported)
	require.Zero(t, jsRun.CrossFileInDegree)

	jsReload, ok := findNode("scripts/async_task.js", "reloadRoutes")
	require.True(t, ok)
	require.True(t, jsReload.TopLevelSelfInvoked, "same-file helper called transitively from main().catch(...) must inherit topLevelSelfInvoked")
	require.False(t, jsReload.Exported)
	require.Zero(t, jsReload.CrossFileInDegree)

	tsExec, ok := findNode("scripts/tool.ts", "execTool")
	require.True(t, ok)
	require.True(t, tsExec.TopLevelSelfInvoked)
	require.False(t, tsExec.Exported)
	require.Zero(t, tsExec.CrossFileInDegree)

	pyJob, ok := findNode("scripts/job.py", "run_job")
	require.True(t, ok)
	require.True(t, pyJob.TopLevelSelfInvoked)
	require.False(t, pyJob.Exported, "unimported Python standalone script entry must not be promoted to Exported")
	require.Zero(t, pyJob.CrossFileInDegree)

	pyHelper, ok := findNode("scripts/job.py", "py_helper")
	require.True(t, ok)
	require.True(t, pyHelper.TopLevelSelfInvoked)
	require.False(t, pyHelper.Exported)
	require.Zero(t, pyHelper.CrossFileInDegree)

	jsUtil, ok := findNode("lib/calc.js", "computeTotal")
	require.True(t, ok)
	require.True(t, jsUtil.Exported)
	require.False(t, jsUtil.TopLevelSelfInvoked)
	require.GreaterOrEqual(t, jsUtil.CrossFileInDegree, 1)

	goServe, ok := findNode("pkg/core/core.go", "Serve")
	require.True(t, ok)
	require.True(t, goServe.Exported)
	require.GreaterOrEqual(t, goServe.CrossFileInDegree, 1)
}
