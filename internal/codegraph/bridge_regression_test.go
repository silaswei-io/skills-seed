package codegraph

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func runBridgeHarness(t *testing.T, home, workDir, extraJS string) (string, string, error) {
	t.Helper()
	bridgeBytes, err := runtimeFiles.ReadFile("bridge.cjs")
	require.NoError(t, err)
	script := string(bridgeBytes)
	const entryCall = "main().then("
	idx := bytes.Index([]byte(script), []byte(entryCall))
	require.Greater(t, idx, 0)
	harness := script[:idx] + "\n" + extraJS + "\n"

	node := "node"
	if runtime.GOOS == "windows" {
		node += ".exe"
	}
	cmd := exec.Command(filepath.Join(home, node), "--disable-warning=ExperimentalWarning", "-e", harness, "skills-seed", home)
	cmd.Dir = workDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	return strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()), err
}

// P0-6: inspectSchema 仅明确损坏/缺表返回 corrupt，SQLITE_BUSY/权限错误原样抛出且不删除共享库；compactFailedUnresolvedRefs best-effort。
func TestP06BridgeInspectSchemaAndCompactionLockSafety(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)

	t.Run("isSchemaCorruptError classifies corrupt vs busy/permission errors accurately", func(t *testing.T) {
		stdout, stderr, runErr := runBridgeHarness(t, home, t.TempDir(), `
const assert = require('node:assert/strict');
assert.equal(isSchemaCorruptError({ errcode: 11, message: 'database disk image is malformed' }), true);
assert.equal(isSchemaCorruptError({ errcode: 267, message: 'vtab corrupt' }), true);
assert.equal(isSchemaCorruptError({ errcode: 26, message: 'file is not a database' }), true);
assert.equal(isSchemaCorruptError({ message: 'no such table: schema_versions' }), true);
assert.equal(isSchemaCorruptError({ errcode: 5, errstr: 'database is locked', message: 'SQLITE_BUSY: database is locked' }), false);
assert.equal(isSchemaCorruptError({ errcode: 261, message: 'busy recovery' }), false);
assert.equal(isSchemaCorruptError({ errcode: 6, message: 'SQLITE_LOCKED' }), false);
assert.equal(isSchemaCorruptError({ code: 'EACCES', message: 'unable to open database file' }), false);
assert.equal(isSchemaCorruptError({ message: 'CodeGraph index schema 99 differs from selected runtime schema 17' }), false);

// needs_upgrade 遇锁竞争/权限/IO 错误绝不允许删库重建，仅 corrupt 或明确迁移不兼容才允许。
const needsUpgrade = { status: 'needs_upgrade', version: 1 };
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 5, message: 'SQLITE_BUSY: database is locked' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 261, message: 'SQLITE_BUSY_RECOVERY' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 6, message: 'SQLITE_LOCKED' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 8, message: 'SQLITE_READONLY' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 10, message: 'SQLITE_IOERR' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { code: 'EACCES', message: 'permission denied' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { code: 'EMFILE', message: 'too many open files' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { errcode: 267, message: 'SQLITE_CORRUPT_VTAB' }), true);
assert.equal(shouldRebuildDatabaseOnOpenError(needsUpgrade, { message: 'no such column: provenance' }), true);
assert.equal(shouldRebuildDatabaseOnOpenError({ status: 'corrupt', version: 0 }, { errcode: 5, message: 'SQLITE_BUSY' }), false);
assert.equal(shouldRebuildDatabaseOnOpenError({ status: 'current', version: 17 }, { errcode: 11, message: 'corrupt' }), true);
process.stdout.write('ok');
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
	})

	t.Run("needs_upgrade preserves DB and rethrows when CodeGraph.open hits SQLITE_BUSY", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc Run() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)
		dbPath := filepath.Join(root, IndexDir, "codegraph.db")

		// 将 schema_versions 降为旧版本触发 needs_upgrade，同时 stub CodeGraph.open 抛出 SQLITE_BUSY。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const assert = require('node:assert/strict');
const db = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
db.exec('DELETE FROM schema_versions');
db.exec("INSERT INTO schema_versions (version, applied_at, description) VALUES (1, 1, 'old')");
db.close();

const schema = inspectSchema(process.cwd());
assert.equal(schema.status, 'needs_upgrade');

const origOpen = CodeGraph.open;
CodeGraph.open = async () => {
  const err = new Error('SQLITE_BUSY: database is locked');
  err.errcode = 5;
  throw err;
};
const origReadFileSync = fs.readFileSync;
fs.readFileSync = (fd, enc) => {
  if (fd === 0) return JSON.stringify({ action: 'scan', paths: ['main.go'] });
  return origReadFileSync(fd, enc);
};

main().then(
  () => { process.stderr.write('unexpected success'); process.exit(1); },
  (err) => {
    CodeGraph.open = origOpen;
    fs.readFileSync = origReadFileSync;
    assert.match(String(err?.message || err), /SQLITE_BUSY/);
    process.stdout.write('ok');
  }
);
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
		require.FileExists(t, dbPath, "needs_upgrade + SQLITE_BUSY must never delete shared codegraph.db")
	})

	t.Run("inspectSchema returns corrupt on non-sqlite file and missing schema_versions table", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, IndexDir), 0o700))
		dbPath := filepath.Join(root, IndexDir, "codegraph.db")
		require.NoError(t, os.WriteFile(dbPath, []byte("not-a-valid-sqlite-database"), 0o600))

		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
process.stdout.write(JSON.stringify(inspectSchema(process.cwd())));
`)
		require.NoError(t, runErr, stderr)
		require.Contains(t, stdout, `"status":"corrupt"`)

		// 合法 SQLite 但缺失 schema_versions 表也应返回 corrupt
		require.NoError(t, os.Remove(dbPath))
		stdout, stderr, runErr = runBridgeHarness(t, home, root, `
const db = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
db.exec('CREATE TABLE other_table (id INTEGER PRIMARY KEY)');
db.close();
process.stdout.write(JSON.stringify(inspectSchema(process.cwd())));
`)
		require.NoError(t, runErr, stderr)
		require.Contains(t, stdout, `"status":"corrupt"`)
	})

	t.Run("inspectSchema sets busy_timeout and throws SQLITE_BUSY without deleting DB when locked", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc Run() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)
		dbPath := filepath.Join(root, IndexDir, "codegraph.db")

		// 在同一进程内先以 EXCLUSIVE 锁模式持有写事务，模拟外部 CodeGraph 进程独占锁/checkpoint 场景，
		// 验证 inspectSchema 抛出 locked/busy 错误而非返回 corrupt，同时验证 compactFailedUnresolvedRefs best-effort 不抛错。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const holder = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
holder.exec('PRAGMA locking_mode = EXCLUSIVE');
holder.exec('BEGIN EXCLUSIVE');
holder.exec("UPDATE schema_versions SET description = description");
try {
  // 缩短测试等待时间：通过覆写 DatabaseSync.prototype.exec 验证 PRAGMA busy_timeout 被设置且把 5000 改成 50ms。
  let sawBusyTimeout = false;
  const origExec = DatabaseSync.prototype.exec;
  DatabaseSync.prototype.exec = function(sql) {
    if (String(sql).toLowerCase().includes('busy_timeout')) {
      sawBusyTimeout = true;
      return origExec.call(this, 'PRAGMA busy_timeout = 50');
    }
    return origExec.call(this, sql);
  };
  let inspectThrew = '';
  try {
    inspectSchema(process.cwd());
  } catch (e) {
    inspectThrew = String(e?.message || e);
  }
  if (!sawBusyTimeout) throw new Error('busy_timeout was not set');
  if (!inspectThrew.toLowerCase().includes('locked') && !inspectThrew.toLowerCase().includes('busy')) {
    throw new Error('expected locked/busy error, got: ' + inspectThrew);
  }
  // compactFailedUnresolvedRefs 必须吞掉锁竞争错误，不中断流程。
  compactFailedUnresolvedRefs(process.cwd());
  process.stdout.write('ok');
} finally {
  holder.exec('ROLLBACK');
  holder.exec('PRAGMA locking_mode = NORMAL');
  holder.close();
}
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
		require.FileExists(t, dbPath, "shared codegraph.db must never be deleted on SQLITE_BUSY")
	})
}

// P0-7: 忽略 severity===warning；单文件解析失败归入 unindexed；仅运行时/初始化故障中止全仓。
func TestP07BridgeWarningIgnoredAndSingleFileFailureIsolated(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)

	t.Run("filterScannedFiles unit behavior", func(t *testing.T) {
		stdout, stderr, runErr := runBridgeHarness(t, home, t.TempDir(), `
const assert = require('node:assert/strict');
const allowed = new Set(['good.go', 'warn.yaml', 'partial.ts', 'onlyfile.ts', 'broken.ts', 'failed.py']);
const nonFileCounts = new Map([
  ['partial.ts', 2],
  ['onlyfile.ts', 0],
]);
const kept = filterScannedFiles(
  [
    { path: 'good.go', nodeCount: 3, errors: [] },
    { path: 'warn.yaml', nodeCount: 0, errors: [{ severity: 'warning', code: 'size_exceeded', message: 'exceeds 4 MiB' }] },
    { path: 'partial.ts', nodeCount: 3, errors: [{ severity: 'warning', code: 'partial_parse', message: 'minor warning' }] },
    { path: 'onlyfile.ts', nodeCount: 1, errors: [{ severity: 'error', code: 'parse_error', message: 'syntax error after synthetic file node' }] },
    { path: 'broken.ts', nodeCount: 0, errors: [{ severity: 'error', code: 'parse_error', message: 'syntax error' }] },
    { path: 'failed.py', nodeCount: 0, errors: [] },
  ],
  allowed,
  ['failed.py'],
  [],
  nonFileCounts
);
const keptPaths = kept.map(f => f.path).sort();
assert.deepEqual(keptPaths, ['good.go', 'partial.ts']);

// 运行时语法初始化故障（parser_error）必须抛错中止全仓。
assert.throws(() => {
  filterScannedFiles(
    [{ path: 'a.go', nodeCount: 0, errors: [{ severity: 'error', code: 'parser_error', message: 'Failed to get parser for language: go' }] }],
    new Set(['a.go']),
    [],
    []
  );
}, /runtime\/grammar error/i);

// sync 级别锁故障必须抛错中止全仓。
assert.throws(() => {
  filterScannedFiles([], new Set(['a.go']), [], [{ severity: 'error', message: 'Could not acquire file lock' }]);
}, /runtime error/i);

// 不可用 grammar/wasm 初始化故障必须显式抛错中止。
assert.doesNotThrow(() => assertNoUnavailableGrammars({}));
assert.throws(() => {
  assertNoUnavailableGrammars({ go: 'ENOENT: tree-sitter-go.wasm' });
}, /grammar\/wasm initialization failed/i);

process.stdout.write('ok');
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
	})

	t.Run("end-to-end Scan succeeds when repo contains >4MiB warning file alongside normal source", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package app\nfunc Handle() {}\n"), 0o600))
		// 构造 >4 MiB 的 YAML 文件触发 CodeGraph size_exceeded warning。
		oversize := strings.Repeat("key: value\n", 410000)
		require.NoError(t, os.WriteFile(filepath.Join(root, "huge.yaml"), []byte(oversize), 0o600))

		index, err := Scan(context.Background(), root, []string{"main.go", "huge.yaml"}, "embedded")
		require.NoError(t, err, "oversize warning file must not abort whole-repo scan")
		var sawMain bool
		for _, n := range index.Nodes {
			if n.Path == "main.go" && n.Name == "Handle" {
				sawMain = true
			}
		}
		require.True(t, sawMain, "healthy source files must still be indexed")
		require.Contains(t, index.Unindexed, "huge.yaml", "size_exceeded file must be reported in Unindexed")
		for _, f := range index.Files {
			require.NotEqual(t, "huge.yaml", f.Path, "size_exceeded file must not be reported in indexed Files")
		}
	})
}

// P1-17: inferLanguageFromPath 与 CodeGraph EXTENSION_MAP / sourcecode 扩展名对齐
func TestP117InferLanguageFromPathCoverage(t *testing.T) {
	cases := map[string]string{
		"a.mjs":     "javascript",
		"a.cjs":     "javascript",
		"a.mts":     "typescript",
		"a.cts":     "typescript",
		"a.dart":    "dart",
		"a.sol":     "solidity",
		"a.tf":      "terraform",
		"a.lua":     "lua",
		"a.luau":    "luau",
		"a.razor":   "razor",
		"a.cshtml":  "razor",
		"a.erl":     "erlang",
		"a.hrl":     "erlang",
		"a.ex":      "elixir",
		"a.exs":     "elixir",
		"a.hh":      "cpp",
		"a.hxx":     "cpp",
		"a.pyi":     "python",
		"a.pyw":     "python",
		"a.ets":     "arkts",
		"a.vb":      "vbnet",
		"a.sc":      "scala",
		"a.m":       "objc",
		"a.mm":      "objc",
		"a.tofu":    "terraform",
		"a.tfvars":  "terraform",
		"a.escript": "erlang",
	}
	for file, want := range cases {
		require.Equal(t, want, inferLanguageFromPath(file), file)
	}
}

// P1-18: embeddedRuntimeHome 损坏缓存自愈（.complete 存在但缺少文件时自动清理重建）
func TestP118EmbeddedRuntimeHomeSelfHealsCorruptCache(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil {
		t.Skip("run make bundle to embed runtime.zip")
	}
	cacheRoot := t.TempDir()
	// 隔离用户缓存目录（macOS 使用 HOME/Library/Caches，Linux 使用 XDG_CACHE_HOME，Windows 使用 LocalAppData）。
	t.Setenv("XDG_CACHE_HOME", cacheRoot)
	t.Setenv("HOME", cacheRoot)
	t.Setenv("LocalAppData", cacheRoot)

	home1, err := embeddedRuntimeHome(context.Background())
	require.NoError(t, err)
	require.NoError(t, validateRuntime(home1))

	// 人为破坏已解压目录（删除关键文件但保留 .complete 标记），模拟缓存半损坏状态。
	indexJS := filepath.Join(home1, "lib", "dist", "index.js")
	require.NoError(t, os.Remove(indexJS))
	require.Error(t, validateRuntime(home1))

	// 再次调用应自动检测到损坏、清理 target 并原子重建恢复可用运行时。
	home2, err := embeddedRuntimeHome(context.Background())
	require.NoError(t, err)
	require.Equal(t, home1, home2)
	require.NoError(t, validateRuntime(home2))
	require.FileExists(t, indexJS)
}

// Batch 2: 绝对只读回退模式下遇到损坏、旧 schema、锁冲突或 scan 请求时仅只读报错，绝不删改、升级或压缩主仓 DB。
func TestBridgeStrictReadOnlyNeverMutatesOrDeletesMainDB(t *testing.T) {
	if _, err := runtimeFiles.ReadFile("assets/runtime.zip"); err != nil && os.Getenv("SKILLS_SEED_CODEGRAPH_HOME") == "" {
		t.Skip("run make bundle for the official SDK integration test")
	}
	home, err := runtimeHome(context.Background(), "embedded")
	require.NoError(t, err)

	t.Run("corrupt DB fails read-only without deleting codegraph.db", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, IndexDir), 0o700))
		dbPath := filepath.Join(root, IndexDir, DatabaseFileName)
		corruptBytes := []byte("corrupted-main-db-payload")
		require.NoError(t, os.WriteFile(dbPath, corruptBytes, 0o600))

		_, err := QueryReadOnly(context.Background(), root, "query", []string{"Foo"}, "embedded")
		require.Error(t, err)
		require.Contains(t, err.Error(), "corrupted")
		got, readErr := os.ReadFile(dbPath)
		require.NoError(t, readErr)
		require.Equal(t, corruptBytes, got, "strict read-only fallback must never delete or rewrite a corrupt main DB")
	})

	t.Run("outdated schema fails read-only without upgrading main DB", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc Run() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)
		dbPath := filepath.Join(root, IndexDir, DatabaseFileName)

		// 将主仓 schema_versions 降为旧版本 1，模拟旧版主仓索引。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const db = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
db.exec('DELETE FROM schema_versions');
db.exec("INSERT INTO schema_versions (version, applied_at, description) VALUES (1, 1, 'old')");
db.close();
process.stdout.write('ok');
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)

		_, err = QueryReadOnly(context.Background(), root, "query", []string{"Run"}, "embedded")
		require.Error(t, err)
		require.Contains(t, err.Error(), "older than selected runtime schema")

		// 验证主仓 schema_versions 仍为 1，绝对未被隐式升级。
		stdout, stderr, runErr = runBridgeHarness(t, home, root, `
const db = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'), { readOnly: true });
const row = db.prepare('SELECT MAX(version) AS version FROM schema_versions').get();
db.close();
process.stdout.write(String(row?.version ?? 0));
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "1", stdout, "strict read-only fallback must never upgrade main DB schema")
		require.FileExists(t, dbPath)
	})

	t.Run("locked active-WAL DB reads committed snapshot without mutating main DB or creating -shm", func(t *testing.T) {
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc Run() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)
		dbPath := filepath.Join(root, IndexDir, DatabaseFileName)

		// 即使主仓存在活跃 EXCLUSIVE 写事务与未提交 WAL 帧，只读快照通道仍可通过 O_NOFOLLOW 隔离副本
		// 读取已提交视图且绝不修改、删除或向主仓写任何文件。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const assert = require('node:assert/strict');
const holder = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
holder.exec('PRAGMA locking_mode = EXCLUSIVE');
holder.exec('BEGIN EXCLUSIVE');
holder.exec("UPDATE schema_versions SET description = 'uncommitted-change'");
const origReadFileSync = fs.readFileSync;
fs.readFileSync = (fd, enc) => {
  if (fd === 0) return JSON.stringify({ action: 'query', args: ['Run'], readOnly: true });
  return origReadFileSync(fd, enc);
};
main().then(
  (res) => {
    fs.readFileSync = origReadFileSync;
    try { holder.exec('ROLLBACK'); holder.exec('PRAGMA locking_mode = NORMAL'); holder.close(); } catch {}
    assert.ok(JSON.stringify(res).includes('Run'), 'expected committed Run symbol from snapshot, got: ' + JSON.stringify(res));
    process.stdout.write('ok');
  },
  (err) => {
    fs.readFileSync = origReadFileSync;
    try { holder.exec('ROLLBACK'); holder.exec('PRAGMA locking_mode = NORMAL'); holder.close(); } catch {}
    process.stderr.write(String(err?.message || err));
    process.exit(1);
  }
);
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
		require.FileExists(t, dbPath, "locked main DB must never be deleted in strict read-only mode")
	})

	t.Run("0555 main dir with active -wal and no -shm succeeds with zero main-dir writes or -shm creation", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX chmod 0555 test")
		}
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc SnapshotTarget() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)

		// 在 WAL 模式下把节点重命名为仅落在 -wal 中（未 checkpoint）的新符号名，并制造存在 -wal 且无 -shm 的遗留状态。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const db = new DatabaseSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
db.exec('PRAGMA journal_mode = WAL');
db.exec('PRAGMA wal_autocheckpoint = 0');
db.exec("UPDATE nodes SET name = 'WalOnlySymbol', qualified_name = 'WalOnlySymbol' WHERE name = 'SnapshotTarget'");
// 复制出包含已提交帧的 -wal 文件与主库，关闭后再回填并删除 -shm，构造异常退出遗留 -wal 无 -shm 现场。
const walPath = path.join(process.cwd(), '.codegraph', 'codegraph.db-wal');
const walBytes = fs.readFileSync(walPath);
const dbBytes = fs.readFileSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'));
db.close();
fs.writeFileSync(path.join(process.cwd(), '.codegraph', 'codegraph.db'), dbBytes);
fs.writeFileSync(walPath, walBytes);
fs.rmSync(path.join(process.cwd(), '.codegraph', 'codegraph.db-shm'), { force: true });
process.stdout.write('ok');
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)

		indexDir := filepath.Join(root, IndexDir)
		dbPath := filepath.Join(indexDir, DatabaseFileName)
		walPath := dbPath + "-wal"
		shmPath := dbPath + "-shm"
		require.FileExists(t, walPath)
		require.NoFileExists(t, shmPath)

		origDB, err := os.ReadFile(dbPath)
		require.NoError(t, err)
		origWAL, err := os.ReadFile(walPath)
		require.NoError(t, err)

		// 锁定主仓 .codegraph 目录与文件为 0555 / 0444 只读权限。
		require.NoError(t, os.Chmod(dbPath, 0o444))
		require.NoError(t, os.Chmod(walPath, 0o444))
		require.NoError(t, os.Chmod(indexDir, 0o555))
		t.Cleanup(func() {
			_ = os.Chmod(indexDir, 0o700)
			_ = os.Chmod(dbPath, 0o600)
			_ = os.Chmod(walPath, 0o600)
		})

		raw, err := QueryReadOnly(context.Background(), root, "query", []string{"WalOnlySymbol"}, "embedded")
		require.NoError(t, err)
		require.Contains(t, string(raw), "WalOnlySymbol", "snapshot query must observe committed WAL frames")

		// 验证主仓物理 0 写、0 新建 -shm。
		require.NoFileExists(t, shmPath, "strict read-only snapshot must never create -shm in main repository")
		afterDB, err := os.ReadFile(dbPath)
		require.NoError(t, err)
		afterWAL, err := os.ReadFile(walPath)
		require.NoError(t, err)
		require.Equal(t, origDB, afterDB)
		require.Equal(t, origWAL, afterWAL)
	})

	t.Run("symlinked -wal sidecar is refused by strict read-only snapshot", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink test requires POSIX")
		}
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc SymCheck() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)

		outside := filepath.Join(t.TempDir(), "evil-wal")
		require.NoError(t, os.WriteFile(outside, []byte("not-a-wal"), 0o600))
		walLink := filepath.Join(root, IndexDir, DatabaseFileName+"-wal")
		_ = os.Remove(walLink)
		require.NoError(t, os.Symlink(outside, walLink))

		_, err = QueryReadOnly(context.Background(), root, "query", []string{"SymCheck"}, "embedded")
		require.Error(t, err)
		require.ErrorIs(t, err, ErrWorktreeUnsafePath)
	})

	t.Run("R2-P1-5 hot rollback -journal in 0555 main dir succeeds with zero main-dir writes", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("POSIX chmod 0555 test")
		}
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package demo\nfunc JournalTarget() {}\n"), 0o600))
		_, err := Scan(context.Background(), root, []string{"main.go"}, "embedded")
		require.NoError(t, err)

		// 切到 DELETE rollback journal 模式并在未提交事务中捕获包含有效回滚头的真实 hot -journal + 主库字节，
		// 模拟进程异常退出后主仓遗留热 -journal 现场。
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const dbPath = path.join(process.cwd(), '.codegraph', 'codegraph.db');
const journalPath = dbPath + '-journal';
const db = new DatabaseSync(dbPath);
db.exec('PRAGMA journal_mode = DELETE');
db.exec('PRAGMA synchronous = FULL');
db.exec('BEGIN IMMEDIATE');
db.exec("UPDATE nodes SET name = 'UncommittedName' WHERE name = 'JournalTarget'");
const snapDB = fs.readFileSync(dbPath);
const snapJournal = fs.readFileSync(journalPath);
if (snapJournal.length < 28) throw new Error('expected real hot rollback journal, got len=' + snapJournal.length);
db.exec('ROLLBACK');
db.close();
fs.writeFileSync(dbPath, snapDB);
fs.writeFileSync(journalPath, snapJournal);
process.stdout.write('ok');
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)

		indexDir := filepath.Join(root, IndexDir)
		dbPath := filepath.Join(indexDir, DatabaseFileName)
		journalPath := dbPath + "-journal"
		require.FileExists(t, journalPath)

		origDB, err := os.ReadFile(dbPath)
		require.NoError(t, err)
		origJournal, err := os.ReadFile(journalPath)
		require.NoError(t, err)

		require.NoError(t, os.Chmod(dbPath, 0o444))
		require.NoError(t, os.Chmod(journalPath, 0o444))
		require.NoError(t, os.Chmod(indexDir, 0o555))
		t.Cleanup(func() {
			_ = os.Chmod(indexDir, 0o700)
			_ = os.Chmod(dbPath, 0o600)
			_ = os.Chmod(journalPath, 0o600)
		})

		raw, err := QueryReadOnly(context.Background(), root, "query", []string{"JournalTarget"}, "embedded")
		require.NoError(t, err, "isolated snapshot copy must recover hot -journal cleanly without SQLITE_READONLY_ROLLBACK")
		require.Contains(t, string(raw), "JournalTarget", "recovered snapshot must reflect committed pre-crash state")
		require.NotContains(t, string(raw), "UncommittedName")

		// 验证主仓物理 0 写、-journal 完整未删未改。
		afterDB, err := os.ReadFile(dbPath)
		require.NoError(t, err)
		afterJournal, err := os.ReadFile(journalPath)
		require.NoError(t, err)
		require.Equal(t, origDB, afterDB)
		require.Equal(t, origJournal, afterJournal)
	})

	t.Run("bridge rejects scan action when readOnly flag is true", func(t *testing.T) {
		root := t.TempDir()
		stdout, stderr, runErr := runBridgeHarness(t, home, root, `
const assert = require('node:assert/strict');
const origReadFileSync = fs.readFileSync;
fs.readFileSync = (fd, enc) => {
  if (fd === 0) return JSON.stringify({ action: 'scan', paths: ['main.go'], readOnly: true });
  return origReadFileSync(fd, enc);
};
main().then(
  () => { process.stderr.write('unexpected success'); process.exit(1); },
  (err) => {
    fs.readFileSync = origReadFileSync;
    assert.match(String(err?.message || err), /forbids scan/i);
    process.stdout.write('ok');
  }
);
`)
		require.NoError(t, runErr, stderr)
		require.Equal(t, "ok", stdout)
		require.NoDirExists(t, filepath.Join(root, IndexDir))
	})
}
