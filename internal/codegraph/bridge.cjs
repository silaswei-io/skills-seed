// 通过官方 SDK 扫描与查询；支持低版本旧库前向升级/损坏重建，拒绝高于当前运行时的未来 schema，并在同步后压缩无解引用。
// 当 request.readOnly === true（隔离 Git worktree 只读回退）时，严禁执行任何写操作、schema 升级、compact、.gitignore 写入或删库。
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { pathToFileURL } = require('node:url');
const { DatabaseSync } = require('node:sqlite');
const { CodeGraph, setLogger, silentLogger } = require(path.join(process.argv[2], 'lib/dist/index.js'));
const { DatabaseConnection } = require(path.join(process.argv[2], 'lib/dist/db/index.js'));
const { createDatabase } = require(path.join(process.argv[2], 'lib/dist/db/sqlite-adapter.js'));
const { QueryBuilder } = require(path.join(process.argv[2], 'lib/dist/db/queries.js'));
const { CURRENT_SCHEMA_VERSION } = require(path.join(process.argv[2], 'lib/dist/db/migrations.js'));
const { loadGoModule, findGoModuleForImport, goModulePackageDir } = require(path.join(process.argv[2], 'lib/dist/resolution/go-module.js'));
let getUnavailableGrammarErrors = () => ({});
try {
  const grammars = require(path.join(process.argv[2], 'lib/dist/extraction/grammars.js'));
  if (typeof grammars?.getUnavailableGrammarErrors === 'function') {
    getUnavailableGrammarErrors = grammars.getUnavailableGrammarErrors;
  }
} catch {}
setLogger(silentLogger);

function posixDirOf(filePath) {
  const dir = path.posix.dirname(String(filePath || '').replace(/\\/g, '/'));
  return dir === '.' || dir === '/' ? '' : dir;
}

function collectDeclaredDependencies(root, graph, files, nodes, indexed, callEdges) {
  const pairs = new Map();
  const addPair = (source, target) => {
    if (!source || !target || source === target) return;
    if (!indexed.has(source) || !indexed.has(target)) return;
    pairs.set(`${source}\0${target}`, { source, target });
  };

  // 1. 原生显式 imports 边（覆盖 TS/JS/Vue/Svelte/Astro 相对路径与 tsconfig @/ 别名、Python、Rust、C/C++、Java 单类导入等）。
  for (const pair of graph.getFileImportPairs()) {
    addPair(pair.source, pair.target);
  }

  // 2. 框架路由导航与框架解析边（覆盖 Vue Router / 文件路由 navigates 及 resolvedBy='framework'）。
  const fileByNodeId = new Map();
  const allNodeIds = [];
  for (const node of nodes) {
    if (node.id && node.filePath) {
      fileByNodeId.set(node.id, node.filePath);
      allNodeIds.push(node.id);
    }
  }
  if (allNodeIds.length > 0) {
    for (const edge of graph.getOutgoingEdgesFrom(allNodeIds, ['navigates'])) {
      addPair(fileByNodeId.get(edge.source), fileByNodeId.get(edge.target));
    }
  }
  for (const edge of callEdges) {
    if (edge.metadata?.resolvedBy === 'framework') {
      addPair(fileByNodeId.get(edge.source), fileByNodeId.get(edge.target));
    }
  }

  // 3. Go 语言包级 import 节点解析（CodeGraph 不为 Go 写 e.kind='imports' 边，仅在 nodes 中保存 kind='import'）。
  //    向上探测所有已索引 .go 文件所属的根或子目录 go.mod，兼容单体、全栈子目录（如 backend/go.mod）与多模块仓库。
  const goFilesByDir = new Map();
  for (const file of files) {
    if (!file.path.endsWith('.go')) continue;
    const dir = posixDirOf(file.path);
    let bucket = goFilesByDir.get(dir);
    if (!bucket) {
      bucket = [];
      goFilesByDir.set(dir, bucket);
    }
    bucket.push(file.path);
  }
  if (goFilesByDir.size > 0) {
    const goModuleByDir = new Map();
    const nearestGoModule = (startDir) => {
      if (goModuleByDir.has(startDir)) return goModuleByDir.get(startDir);
      const walked = [];
      let cur = startDir;
      let found = null;
      for (;;) {
        if (goModuleByDir.has(cur)) {
          found = goModuleByDir.get(cur);
          break;
        }
        walked.push(cur);
        found = loadGoModule(cur ? path.join(root, cur) : root);
        if (found || cur === '') break;
        cur = posixDirOf(cur);
      }
      for (const d of walked) {
        goModuleByDir.set(d, found);
      }
      return found;
    };
    const moduleSet = new Set();
    const rootMod = nearestGoModule('');
    if (rootMod) moduleSet.add(rootMod);
    for (const dir of goFilesByDir.keys()) {
      const mod = nearestGoModule(dir);
      if (mod) moduleSet.add(mod);
    }
    const goModules = [...moduleSet];
    if (goModules.length > 0) {
      for (const node of nodes) {
        if (node.kind !== 'import' || !node.filePath || !node.filePath.endsWith('.go')) continue;
        const importPath = String(node.name || '').trim().replace(/^["'`]|["'`]$/g, '');
        if (!importPath) continue;
        const own = nearestGoModule(posixDirOf(node.filePath));
        const mod = findGoModuleForImport(importPath, goModules, own);
        if (!mod) continue;
        const rawPkgDir = goModulePackageDir(importPath, mod, root).replace(/\\/g, '/').replace(/\/+$/, '');
        const pkgDir = rawPkgDir === '.' ? '' : rawPkgDir;
        const targets = goFilesByDir.get(pkgDir);
        if (!targets) continue;
        for (const targetFile of targets) {
          addPair(node.filePath, targetFile);
        }
      }
    }
  }

  return [...pairs.values()].sort((a, b) => a.source.localeCompare(b.source) || a.target.localeCompare(b.target));
}

function primarySQLiteErrorCode(error) {
  if (!error || error.errcode === undefined || error.errcode === null) return 0;
  const raw = Number(error.errcode);
  if (!Number.isFinite(raw) || raw <= 0) return 0;
  return raw & 0xff;
}

function isSchemaCorruptError(error) {
  if (!error) return false;
  const primary = primarySQLiteErrorCode(error);
  // 11 = SQLITE_CORRUPT (含扩展码如 SQLITE_CORRUPT_VTAB = 267), 26 = SQLITE_NOTADB
  if (primary === 11 || primary === 26) return true;
  const text = `${error.errstr || ''} ${error.code || ''} ${error.message || ''}`.toLowerCase();
  return text.includes('sqlite_corrupt') ||
    text.includes('database disk image is malformed') ||
    text.includes('sqlite_notadb') ||
    text.includes('file is not a database') ||
    text.includes('no such table: schema_versions');
}

function isTransientOrAccessDBError(error) {
  if (!error) return false;
  const primary = primarySQLiteErrorCode(error);
  // 3 = SQLITE_PERM, 5 = SQLITE_BUSY, 6 = SQLITE_LOCKED, 8 = SQLITE_READONLY,
  // 10 = SQLITE_IOERR, 13 = SQLITE_FULL, 14 = SQLITE_CANTOPEN
  if (primary === 3 || primary === 5 || primary === 6 || primary === 8 || primary === 10 || primary === 13 || primary === 14) {
    return true;
  }
  const code = String(error.code || '').toUpperCase();
  if (code === 'EACCES' || code === 'EPERM' || code === 'EMFILE' || code === 'ENFILE' || code === 'EBUSY' || code === 'EROFS' || code === 'ENOSPC' || code === 'EIO') {
    return true;
  }
  const text = `${error.errstr || ''} ${error.code || ''} ${error.message || ''}`.toLowerCase();
  return text.includes('sqlite_busy') ||
    text.includes('sqlite_locked') ||
    text.includes('sqlite_readonly') ||
    text.includes('sqlite_perm') ||
    text.includes('sqlite_ioerr') ||
    text.includes('sqlite_cantopen') ||
    text.includes('sqlite_full') ||
    text.includes('database is locked') ||
    text.includes('database table is locked') ||
    text.includes('readonly database') ||
    text.includes('permission denied') ||
    text.includes('unable to open database file') ||
    text.includes('eacces') ||
    text.includes('emfile');
}

function isSchemaMigrationIncompatibleError(error) {
  if (!error || isTransientOrAccessDBError(error)) return false;
  if (isSchemaCorruptError(error)) return true;
  const primary = primarySQLiteErrorCode(error);
  // 17 = SQLITE_SCHEMA
  if (primary === 17) return true;
  const text = `${error.errstr || ''} ${error.code || ''} ${error.message || ''}`.toLowerCase();
  return text.includes('no such table') ||
    text.includes('no such column') ||
    text.includes('duplicate column name') ||
    text.includes('has no column named') ||
    text.includes('malformed database schema') ||
    text.includes('migration');
}

function shouldRebuildDatabaseOnOpenError(schema, openError) {
  if (!openError || isTransientOrAccessDBError(openError)) return false;
  if (schema?.status === 'corrupt' || isSchemaCorruptError(openError)) return true;
  if (schema?.status === 'needs_upgrade' && isSchemaMigrationIncompatibleError(openError)) return true;
  return false;
}

function hasRegularSidecarFile(filePath) {
  try {
    const stat = fs.lstatSync(filePath);
    return !stat.isSymbolicLink() && stat.isFile();
  } catch {
    return false;
  }
}

function validateReadOnlyDatabaseFiles(root) {
  const dir = path.join(root, '.codegraph');
  let dirStat;
  try {
    dirStat = fs.lstatSync(dir);
  } catch (error) {
    if (error && error.code === 'ENOENT') return { exists: false, dbPath: path.join(dir, 'codegraph.db') };
    throw error;
  }
  if (dirStat.isSymbolicLink() || !dirStat.isDirectory()) {
    throw new Error('CodeGraph read-only fallback refused: .codegraph must be a regular directory');
  }
  const dbPath = path.join(dir, 'codegraph.db');
  let dbStat;
  try {
    dbStat = fs.lstatSync(dbPath);
  } catch (error) {
    if (error && error.code === 'ENOENT') return { exists: false, dbPath };
    throw error;
  }
  if (dbStat.isSymbolicLink() || !dbStat.isFile()) {
    throw new Error('CodeGraph read-only fallback refused: codegraph.db must be a regular file');
  }
  for (const suffix of ['-wal', '-shm', '-journal']) {
    const sidecar = dbPath + suffix;
    try {
      const sideStat = fs.lstatSync(sidecar);
      if (sideStat.isSymbolicLink() || !sideStat.isFile()) {
        throw new Error(`CodeGraph read-only fallback refused: ${path.basename(sidecar)} must be a regular file`);
      }
    } catch (error) {
      if (error && error.code === 'ENOENT') continue;
      throw error;
    }
  }
  return { exists: true, dbPath };
}

function statRegularFileMeta(filePath) {
  try {
    const stat = fs.lstatSync(filePath, { bigint: true });
    if (stat.isSymbolicLink() || !stat.isFile()) {
      throw new Error(`CodeGraph read-only fallback refused: ${path.basename(filePath)} must be a regular file`);
    }
    return {
      exists: true,
      dev: stat.dev,
      ino: stat.ino,
      size: stat.size,
      mtimeNs: stat.mtimeNs,
      ctimeNs: stat.ctimeNs,
    };
  } catch (error) {
    if (error && error.code === 'ENOENT') {
      return { exists: false, dev: 0n, ino: 0n, size: 0n, mtimeNs: 0n, ctimeNs: 0n };
    }
    throw error;
  }
}

function sameSnapshotMeta(a, b) {
  return a.exists === b.exists &&
    a.dev === b.dev &&
    a.ino === b.ino &&
    a.size === b.size &&
    a.mtimeNs === b.mtimeNs &&
    a.ctimeNs === b.ctimeNs;
}

function copyRegularFileNoFollow(srcPath, dstPath) {
  const flags = fs.constants.O_RDONLY | (fs.constants.O_NOFOLLOW || 0) | (fs.constants.O_NONBLOCK || 0);
  let inFd;
  try {
    inFd = fs.openSync(srcPath, flags);
  } catch (error) {
    if (error && error.code === 'ENOENT') return false;
    if (error && error.code === 'ELOOP') {
      throw new Error(`CodeGraph read-only fallback refused: ${path.basename(srcPath)} must be a regular file`);
    }
    throw error;
  }
  try {
    const stat = fs.fstatSync(inFd);
    if (!stat.isFile()) {
      throw new Error(`CodeGraph read-only fallback refused: ${path.basename(srcPath)} must be a regular file`);
    }
    const outFd = fs.openSync(dstPath, fs.constants.O_WRONLY | fs.constants.O_CREAT | fs.constants.O_TRUNC, 0o600);
    try {
      const buf = Buffer.allocUnsafe(64 * 1024);
      for (;;) {
        const bytesRead = fs.readSync(inFd, buf, 0, buf.length, null);
        if (bytesRead <= 0) break;
        let offset = 0;
        while (offset < bytesRead) {
          offset += fs.writeSync(outFd, buf, offset, bytesRead - offset);
        }
      }
    } finally {
      fs.closeSync(outFd);
    }
    return true;
  } finally {
    fs.closeSync(inFd);
  }
}

function prepareIsolatedSnapshotCopy(effectiveDbPath) {
  // 当隔离临时副本携带热 rollback -journal 或未索引 -wal 时，先仅对隔离副本短暂读写打开执行只读探针，
  // 让 SQLite 在临时目录内完成回滚恢复或 WAL 索引初始化并立即关闭，再以严格只读方式打开查询（主仓全程物理 0 写）。
  const hasSnapshotSidecar = hasRegularSidecarFile(effectiveDbPath + '-journal') ||
    hasRegularSidecarFile(effectiveDbPath + '-wal');
  if (!hasSnapshotSidecar) return;
  let prepDb;
  try {
    prepDb = new DatabaseSync(effectiveDbPath);
    prepDb.exec('PRAGMA busy_timeout = 5000');
    prepDb.prepare('SELECT 1 FROM sqlite_master LIMIT 1').get();
  } finally {
    try { prepDb?.close(); } catch {}
  }
}

async function snapshotDatabaseToTempDir(dbPath, tmpDir) {
  const maxAttempts = 3;
  const targets = [
    { src: dbPath, dst: path.join(tmpDir, 'codegraph.db'), required: true },
    { src: dbPath + '-wal', dst: path.join(tmpDir, 'codegraph.db-wal'), required: false },
    { src: dbPath + '-journal', dst: path.join(tmpDir, 'codegraph.db-journal'), required: false },
  ];
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    const before = targets.map(t => statRegularFileMeta(t.src));
    if (!before[0].exists) {
      throw new Error('CodeGraph index not found in main repository (read-only fallback)');
    }
    for (const item of targets) {
      try { fs.rmSync(item.dst, { force: true }); } catch {}
    }
    try { fs.rmSync(path.join(tmpDir, 'codegraph.db-shm'), { force: true }); } catch {}

    for (let i = 0; i < targets.length; i++) {
      if (!before[i].exists) continue;
      const copied = copyRegularFileNoFollow(targets[i].src, targets[i].dst);
      if (targets[i].required && !copied) {
        throw new Error('CodeGraph index not found in main repository (read-only fallback)');
      }
    }

    const after = targets.map(t => statRegularFileMeta(t.src));
    const consistent = before.every((meta, idx) => sameSnapshotMeta(meta, after[idx]));
    if (consistent) {
      return path.join(tmpDir, 'codegraph.db');
    }
    if (attempt < maxAttempts) {
      await new Promise(resolve => setTimeout(resolve, 30 * attempt));
    }
  }
  const busyErr = new Error('SQLITE_BUSY: main repository CodeGraph database changed concurrently during read-only snapshot');
  busyErr.errcode = 5;
  throw busyErr;
}

function assertStrictReadOnlySchema(db) {
  let version = 0;
  try {
    const row = db.prepare('SELECT MAX(version) AS version FROM schema_versions').get();
    version = Number(row?.version ?? 0);
  } catch (error) {
    if (isSchemaCorruptError(error)) {
      throw new Error('CodeGraph index is corrupted (read-only fallback will not modify or delete the main repository index); rebuild it in the main repository or run skills-seed sync locally');
    }
    throw error;
  }
  if (version > CURRENT_SCHEMA_VERSION) {
    throw new Error(`CodeGraph index schema ${version} differs from selected runtime schema ${CURRENT_SCHEMA_VERSION}; rebuild the shared index with the selected CodeGraph version before running skills-seed`);
  }
  if (version <= 0) {
    throw new Error('CodeGraph index is corrupted (read-only fallback will not modify or delete the main repository index); rebuild it in the main repository or run skills-seed sync locally');
  }
  if (version < CURRENT_SCHEMA_VERSION) {
    throw new Error(`CodeGraph index schema ${version} is older than selected runtime schema ${CURRENT_SCHEMA_VERSION} (read-only fallback will not upgrade the main repository index); upgrade it in the main repository or run skills-seed sync locally`);
  }
}

// openStrictReadOnlySession 统一隔离 worktree 绝对只读查询通道：
// 1. 无 -wal/-shm/-journal 时直接以 immutable=1 单次打开（零创建文件、零 TOCTOU、兼容 0555）；
// 2. 存在 -wal/-shm/-journal 时通过 O_RDONLY|O_NOFOLLOW|O_NONBLOCK 将主库与常规伴随文件快照至隔离 0700 临时目录
//    （优先复用 Go 侧托管的 snapshotDir 以防信号泄漏），对隔离副本完成热 journal/WAL 恢复后以 readOnly + query_only=ON 查询，
//    确保对主仓物理 0 写、0 建 -shm。
async function openStrictReadOnlySession(root, externalSnapshotDir = '') {
  const checked = validateReadOnlyDatabaseFiles(root);
  if (!checked.exists) {
    throw new Error('CodeGraph index not found in main repository (read-only fallback)');
  }
  const hasActiveSidecar = hasRegularSidecarFile(checked.dbPath + '-wal') ||
    hasRegularSidecarFile(checked.dbPath + '-shm') ||
    hasRegularSidecarFile(checked.dbPath + '-journal');

  let tmpDir = '';
  let ownsTmpDir = false;
  let effectiveDbPath = checked.dbPath;
  let openTarget = `${pathToFileURL(checked.dbPath).href}?mode=ro&immutable=1`;
  let db = null;
  let graph = null;

  const cleanup = () => {
    try {
      if (graph) {
        graph.close();
      } else if (db) {
        db.close();
      }
    } catch {}
    graph = null;
    db = null;
    if (tmpDir) {
      if (ownsTmpDir) {
        try { fs.rmSync(tmpDir, { recursive: true, force: true }); } catch {}
      } else {
        for (const name of ['codegraph.db', 'codegraph.db-wal', 'codegraph.db-shm', 'codegraph.db-journal']) {
          try { fs.rmSync(path.join(tmpDir, name), { force: true }); } catch {}
        }
      }
      tmpDir = '';
    }
  };

  try {
    if (hasActiveSidecar) {
      const provided = typeof externalSnapshotDir === 'string' ? externalSnapshotDir.trim() : '';
      if (provided) {
        tmpDir = provided;
        ownsTmpDir = false;
      } else {
        tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'skills-seed-cg-ro-'));
        try { fs.chmodSync(tmpDir, 0o700); } catch {}
        ownsTmpDir = true;
      }
      effectiveDbPath = await snapshotDatabaseToTempDir(checked.dbPath, tmpDir);
      prepareIsolatedSnapshotCopy(effectiveDbPath);
      openTarget = effectiveDbPath;
    }
    const opened = createDatabase(openTarget, { readOnly: true });
    db = opened.db;
    db.exec('PRAGMA busy_timeout = 5000');
    db.exec('PRAGMA query_only = ON');
    assertStrictReadOnlySchema(db);
    const conn = DatabaseConnection.openOn(db, opened.backend, effectiveDbPath, { readOnly: true, deferIndexRecovery: true });
    graph = new CodeGraph(conn, new QueryBuilder(conn.getDb()), path.resolve(root));
    return { graph, cleanup };
  } catch (error) {
    cleanup();
    if (isSchemaCorruptError(error)) {
      throw new Error('CodeGraph index is corrupted (read-only fallback will not modify or delete the main repository index); rebuild it in the main repository or run skills-seed sync locally');
    }
    throw error;
  }
}

function inspectSchema(root) {
  const database = path.join(root, '.codegraph', 'codegraph.db');
  if (!fs.existsSync(database)) {
    return { status: 'missing', version: 0 };
  }
  let db;
  try {
    db = new DatabaseSync(database, { readOnly: true });
    db.exec('PRAGMA busy_timeout = 5000');
    const row = db.prepare('SELECT MAX(version) AS version FROM schema_versions').get();
    const version = Number(row?.version ?? 0);
    if (version > CURRENT_SCHEMA_VERSION) {
      throw new Error(`CodeGraph index schema ${version} differs from selected runtime schema ${CURRENT_SCHEMA_VERSION}; rebuild the shared index with the selected CodeGraph version before running skills-seed`);
    }
    if (version <= 0) return { status: 'corrupt', version };
    return { status: version < CURRENT_SCHEMA_VERSION ? 'needs_upgrade' : 'current', version };
  } catch (error) {
    if (isSchemaCorruptError(error)) {
      return { status: 'corrupt', version: 0 };
    }
    throw error;
  } finally {
    try { db?.close(); } catch {}
  }
}

function removeDatabaseFiles(root) {
  const dir = path.join(root, '.codegraph');
  for (const name of ['codegraph.db', 'codegraph.db-wal', 'codegraph.db-shm']) {
    fs.rmSync(path.join(dir, name), { force: true });
  }
}

function compactFailedUnresolvedRefs(root) {
  const database = path.join(root, '.codegraph', 'codegraph.db');
  if (!fs.existsSync(database)) return;
  let db;
  try {
    db = new DatabaseSync(database);
    db.exec('PRAGMA busy_timeout = 5000');
    const columns = db.prepare('PRAGMA table_info(unresolved_refs)').all();
    if (!Array.isArray(columns) || !columns.some(col => col?.name === 'status')) {
      return;
    }
    const info = db.prepare("DELETE FROM unresolved_refs WHERE status = 'failed'").run();
    const deleted = Number(info?.changes ?? 0);
    if (deleted > 0) {
      db.exec('PRAGMA optimize');
      const pageCount = Number(db.prepare('PRAGMA page_count').get()?.page_count ?? 0);
      const freePages = Number(db.prepare('PRAGMA freelist_count').get()?.freelist_count ?? 0);
      if (deleted >= 200 || freePages >= 32 || (pageCount > 0 && freePages * 5 >= pageCount)) {
        db.exec('VACUUM');
      }
      db.exec('PRAGMA wal_checkpoint(TRUNCATE)');
    }
  } catch {
    // 压缩无解引用为 best-effort 维护操作，遇到锁竞争或只读权限不得丢弃已完成的扫描结果。
  } finally {
    try { db?.close(); } catch {}
  }
}

function isRuntimeFatalErrorEntry(entry) {
  if (!entry || typeof entry !== 'object') return false;
  const severity = String(entry.severity || '').toLowerCase();
  if (severity === 'warning') return false;
  const code = String(entry.code || '').toLowerCase();
  const message = String(entry.message || '').toLowerCase();
  if (code === 'parser_error') return true;
  return message.includes('could not acquire file lock') ||
    message.includes('failed to initialize') ||
    message.includes('failed to get parser');
}

function assertNoUnavailableGrammars(unavailableErrors) {
  const entries = Object.entries(unavailableErrors || {}).filter(([, msg]) => Boolean(msg));
  if (entries.length > 0) {
    const detail = entries.map(([lang, msg]) => `${lang}: ${msg}`).join('; ');
    throw new Error(`CodeGraph grammar/wasm initialization failed: ${detail}`);
  }
}

// filterScannedFiles 将 size_exceeded 或含错误且无有效非 file 节点的文件排除出 indexed（自动归入 unindexed），
// 仅在运行时/语法初始化级故障时抛出错误中止全仓扫描。
function filterScannedFiles(allFiles, allowed, failedFilePaths, syncErrors, nonFileNodeCountByPath) {
  for (const err of (syncErrors || [])) {
    if (isRuntimeFatalErrorEntry(err)) {
      throw new Error(`CodeGraph runtime error: ${err.message || err.code || 'unknown error'}`);
    }
  }
  const excluded = new Set((failedFilePaths || []).filter(file => allowed.has(file)));
  const kept = [];
  for (const file of (allFiles || [])) {
    if (!allowed.has(file.path)) continue;
    const errs = Array.isArray(file.errors) ? file.errors : [];
    const fatal = errs.find(isRuntimeFatalErrorEntry);
    if (fatal) {
      throw new Error(`CodeGraph runtime/grammar error on ${file.path}: ${fatal.message || fatal.code}`);
    }
    if (excluded.has(file.path)) {
      continue;
    }
    const hasSizeExceeded = errs.some(entry => String(entry?.code || '').toLowerCase() === 'size_exceeded');
    if (hasSizeExceeded) {
      excluded.add(file.path);
      continue;
    }
    if (errs.length > 0) {
      const effectiveNodeCount = nonFileNodeCountByPath && typeof nonFileNodeCountByPath.has === 'function' && nonFileNodeCountByPath.has(file.path)
        ? Number(nonFileNodeCountByPath.get(file.path) ?? 0)
        : Number(file.nodeCount ?? 0);
      if (effectiveNodeCount <= 0) {
        excluded.add(file.path);
        continue;
      }
    }
    kept.push(file);
  }
  return kept;
}

function executeReadOnlyQuery(graph, request) {
  const [query, target] = request.args || [];
  switch (request.action) {
    case 'query': return graph.searchNodes(query, { limit: 30 });
    case 'node': return graph.getNode(query);
    case 'callers': return graph.getCallers(query, 2);
    case 'callees': return graph.getCallees(query, 2);
    case 'impact': return graph.getImpactRadius(query, 2);
    case 'trace': return graph.findPath(query, target, ['calls']);
    default: throw new Error(`Unsupported query: ${request.action}`);
  }
}

async function main() {
  const request = JSON.parse(fs.readFileSync(0, 'utf8'));
  const root = process.cwd();
  const strictReadOnly = request.readOnly === true;
  if (strictReadOnly) {
    if (request.action === 'scan') {
      throw new Error('CodeGraph read-only mode forbids scan and write operations');
    }
    const session = await openStrictReadOnlySession(root, request.snapshotDir);
    try {
      return executeReadOnlyQuery(session.graph, request);
    } finally {
      session.cleanup();
    }
  }
  const schema = inspectSchema(root);
  let graph;
  try {
    if (request.action === 'scan') {
      const paths = Array.isArray(request.paths) ? request.paths : [];
      const allowed = new Set(paths);
      if (schema.status === 'corrupt') {
        removeDatabaseFiles(root);
      }
      if (CodeGraph.isInitialized(root)) {
        try {
          graph = await CodeGraph.open(root, { sync: false });
        } catch (openError) {
          if (!shouldRebuildDatabaseOnOpenError(schema, openError)) throw openError;
          removeDatabaseFiles(root);
          graph = await CodeGraph.init(root, { index: false });
        }
      } else {
        graph = await CodeGraph.init(root, { index: false });
      }
      // 共享标准索引时只筛选本轮快照，不删除其他工具已索引的文件。
      const result = paths.length > 0 ? await graph.sync({ paths }) : { failedFilePaths: [], errors: [] };
      assertNoUnavailableGrammars(getUnavailableGrammarErrors());
      const rawFiles = graph.getFiles();
      const errorFilePaths = rawFiles
        .filter(file => allowed.has(file.path) && Array.isArray(file.errors) && file.errors.length > 0)
        .map(file => file.path);
      const nonFileNodeCounts = new Map();
      if (errorFilePaths.length > 0) {
        for (const filePath of errorFilePaths) {
          nonFileNodeCounts.set(filePath, 0);
        }
        for (const node of graph.getNodesInFiles(errorFilePaths)) {
          if (node && node.filePath && node.kind !== 'file') {
            nonFileNodeCounts.set(node.filePath, (nonFileNodeCounts.get(node.filePath) || 0) + 1);
          }
        }
      }
      const files = filterScannedFiles(rawFiles, allowed, result.failedFilePaths, result.errors, nonFileNodeCounts);
      const indexed = new Set(files.map(file => file.path));
      const nodes = graph.getNodesInFiles(files.map(file => file.path));
      const callable = nodes.filter(node => node.kind === 'function' || node.kind === 'method' || node.kind === 'route' || node.kind === 'component');
      const parents = graph.getIncomingEdgesTo(callable.map(node => node.id), ['contains']);
      const parentNodes = graph.getNodesByIds(parents.map(edge => edge.source));
      const declarations = new Set(parents.filter(edge => ['interface', 'trait', 'protocol'].includes(parentNodes.get(edge.source)?.kind)).map(edge => edge.target));
      const ownerKinds = new Set(['struct', 'interface', 'type_alias', 'class', 'enum', 'trait', 'protocol', 'component']);
      const parentByTarget = new Map();
      for (const edge of parents) {
        const parent = parentNodes.get(edge.source);
        if (!parent || parent.kind === 'file') continue;
        const prev = parentByTarget.get(edge.target);
        if (!prev || (!ownerKinds.has(prev.kind) && ownerKinds.has(parent.kind))) {
          parentByTarget.set(edge.target, parent);
        }
      }
      // 完成父边关联后过滤 Go 端完全不消费的 import / file 节点，缩减跨进程 JSON 与 navigation.json 体积。
      const nodeById = new Map();
      for (const node of nodes) {
        if (node.id) nodeById.set(node.id, node);
      }
      const fileNodes = nodes.filter(node => node.kind === 'file');
      const exportedNodes = nodes.filter(node => node.kind !== 'import' && node.kind !== 'file');
      const exportedNodeIds = new Set(exportedNodes.map(node => node.id));
      const rawCallEdges = graph.getOutgoingEdgesFrom(callable.map(node => node.id), ['calls']);
      const fileCallEdges = fileNodes.length > 0 ? graph.getOutgoingEdgesFrom(fileNodes.map(node => node.id), ['calls']) : [];
      const calls = new Map();
      for (const edge of rawCallEdges) {
        if (exportedNodeIds.has(edge.source) && exportedNodeIds.has(edge.target)) {
          calls.set(`${edge.source}\0${edge.target}`, { source: edge.source, target: edge.target });
        }
      }
      const declaredDependencies = collectDeclaredDependencies(root, graph, files, nodes, indexed, rawCallEdges);

      // 计算同文件顶层自调用标记（file -> same-file callable，并沿同文件未导出调用链 BFS 向下传播，
      // 覆盖 JS/TS `main().catch(...) -> helper` 与 Python `run_job() -> helper()` 间接自调用）与依赖图背书的跨文件入度。
      const topLevelSelfInvoked = new Set();
      const topLevelQueue = [];
      for (const edge of fileCallEdges) {
        const src = nodeById.get(edge.source);
        const dst = nodeById.get(edge.target);
        if (src && dst && src.kind === 'file' && exportedNodeIds.has(dst.id) && src.filePath && src.filePath === dst.filePath) {
          if (!topLevelSelfInvoked.has(dst.id)) {
            topLevelSelfInvoked.add(dst.id);
            if (!dst.isExported) {
              topLevelQueue.push(dst.id);
            }
          }
        }
      }
      const sameFileOutCalls = new Map();
      for (const edge of rawCallEdges) {
        const src = nodeById.get(edge.source);
        const dst = nodeById.get(edge.target);
        if (!src || !dst || !exportedNodeIds.has(src.id) || !exportedNodeIds.has(dst.id)) continue;
        if (!src.filePath || src.filePath !== dst.filePath) continue;
        if (dst.isExported) continue;
        let bucket = sameFileOutCalls.get(src.id);
        if (!bucket) {
          bucket = [];
          sameFileOutCalls.set(src.id, bucket);
        }
        bucket.push(dst.id);
      }
      for (let head = 0; head < topLevelQueue.length; head++) {
        const curId = topLevelQueue[head];
        const nexts = sameFileOutCalls.get(curId);
        if (!nexts) continue;
        for (const nextId of nexts) {
          if (!topLevelSelfInvoked.has(nextId)) {
            topLevelSelfInvoked.add(nextId);
            topLevelQueue.push(nextId);
          }
        }
      }
      const fileDepSet = new Set();
      const directDirDeps = new Map();
      const dirDeps = new Map();
      const addDirDep = (map, fromDir, toDir) => {
        let bucket = map.get(fromDir);
        if (!bucket) {
          bucket = new Set();
          map.set(fromDir, bucket);
        }
        bucket.add(toDir);
      };
      for (const dep of declaredDependencies) {
        fileDepSet.add(`${dep.source}\0${dep.target}`);
        const srcDir = posixDirOf(dep.source);
        const dstDir = posixDirOf(dep.target);
        if (srcDir !== dstDir) {
          addDirDep(directDirDeps, srcDir, dstDir);
          addDirDep(dirDeps, srcDir, dstDir);
        }
      }
      for (const [srcDir, mids] of directDirDeps.entries()) {
        for (const midDir of mids) {
          const nexts = directDirDeps.get(midDir);
          if (!nexts) continue;
          for (const dstDir of nexts) {
            if (dstDir !== srcDir) addDirDep(dirDeps, srcDir, dstDir);
          }
        }
      }
      const isDependencyBacked = (srcPath, dstPath) => {
        const srcDir = posixDirOf(srcPath);
        const dstDir = posixDirOf(dstPath);
        if (srcDir === dstDir) return true;
        if (fileDepSet.has(`${srcPath}\0${dstPath}`)) return true;
        return Boolean(dirDeps.get(srcDir)?.has(dstDir));
      };
      const crossFileInDegree = new Map();
      const seenIncomingEdges = new Set();
      for (const edge of [...rawCallEdges, ...fileCallEdges]) {
        const key = `${edge.source}\0${edge.target}`;
        if (seenIncomingEdges.has(key)) continue;
        seenIncomingEdges.add(key);
        const src = nodeById.get(edge.source);
        const dst = nodeById.get(edge.target);
        if (!src || !dst || !exportedNodeIds.has(dst.id)) continue;
        if (!src.filePath || !dst.filePath || src.filePath === dst.filePath) continue;
        if (!isDependencyBacked(src.filePath, dst.filePath)) continue;
        crossFileInDegree.set(dst.id, (crossFileInDegree.get(dst.id) || 0) + 1);
      }

      const response = {
        files: files.map(({ path, language, contentHash }) => ({ path, language, contentHash })).sort((a, b) => a.path.localeCompare(b.path)),
        nodes: exportedNodes.map(({ id, name, kind, filePath, startLine, endLine, signature, visibility, isExported, isAbstract }) => {
          const parent = parentByTarget.get(id);
          const inDegree = crossFileInDegree.get(id) || 0;
          return {
            id,
            name,
            kind,
            ...(parent ? { parentName: parent.name, parentKind: parent.kind } : {}),
            filePath,
            startLine,
            endLine,
            signature,
            ...(visibility ? { visibility } : {}),
            isExported,
            declarationOnly: isAbstract || declarations.has(id),
            ...(topLevelSelfInvoked.has(id) ? { topLevelSelfInvoked: true } : {}),
            ...(inDegree > 0 ? { crossFileInDegree: inDegree } : {})
          };
        }).sort((a, b) => a.filePath.localeCompare(b.filePath) || a.startLine - b.startLine || a.id.localeCompare(b.id)),
        calls: [...calls.values()].sort((a, b) => a.source.localeCompare(b.source) || a.target.localeCompare(b.target)),
        dependencies: declaredDependencies,
        unindexed: paths.filter(file => !indexed.has(file)).sort()
      };
      graph.close();
      graph = null;
      if (paths.length > 0 || schema.status === 'needs_upgrade') {
        compactFailedUnresolvedRefs(root);
      }
      return response;
    }
    if (!CodeGraph.isInitialized(root)) throw new Error('Run skills-seed sync to build the local index first');
    if (schema.status === 'corrupt') throw new Error('CodeGraph index is corrupted; run skills-seed sync to rebuild the local index');
    if (schema.status === 'needs_upgrade') {
      const upgrader = await CodeGraph.open(root, { sync: false });
      upgrader.close();
    }
    graph = await CodeGraph.open(root, { sync: false, readOnly: true });
    return executeReadOnlyQuery(graph, request);
  } finally { graph?.close(); }
}
main().then(result => process.stdout.write(JSON.stringify(result) + '\n')).catch(error => { console.error(error.message); process.exitCode = 1; });
