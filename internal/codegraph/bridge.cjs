// 通过官方 SDK 扫描与查询；支持低版本旧库前向升级/损坏重建，拒绝高于当前运行时的未来 schema，并在同步后压缩无解引用。
const fs = require('node:fs');
const path = require('node:path');
const { DatabaseSync } = require('node:sqlite');
const { CodeGraph, setLogger, silentLogger } = require(path.join(process.argv[2], 'lib/dist/index.js'));
const { CURRENT_SCHEMA_VERSION } = require(path.join(process.argv[2], 'lib/dist/db/migrations.js'));
setLogger(silentLogger);

function inspectSchema(root) {
  const database = path.join(root, '.codegraph', 'codegraph.db');
  if (!fs.existsSync(database)) return { status: 'missing', version: 0 };
  let db;
  try {
    db = new DatabaseSync(database, { readOnly: true });
    const row = db.prepare('SELECT MAX(version) AS version FROM schema_versions').get();
    const version = Number(row?.version ?? 0);
    if (version > CURRENT_SCHEMA_VERSION) {
      throw new Error(`CodeGraph index schema ${version} differs from selected runtime schema ${CURRENT_SCHEMA_VERSION}; rebuild the shared index with the selected CodeGraph version before running skills-seed`);
    }
    if (version <= 0) return { status: 'corrupt', version };
    return { status: version < CURRENT_SCHEMA_VERSION ? 'needs_upgrade' : 'current', version };
  } catch (error) {
    if (String(error?.message || '').includes('differs from selected runtime schema')) {
      throw error;
    }
    return { status: 'corrupt', version: 0 };
  } finally {
    db?.close();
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
  const db = new DatabaseSync(database);
  try {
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
  } finally {
    db.close();
  }
}

async function main() {
  const request = JSON.parse(fs.readFileSync(0, 'utf8'));
  const root = process.cwd();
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
          if (schema.status !== 'needs_upgrade' && schema.status !== 'corrupt') throw openError;
          removeDatabaseFiles(root);
          graph = await CodeGraph.init(root, { index: false });
        }
      } else {
        graph = await CodeGraph.init(root, { index: false });
      }
      // 共享标准索引时只筛选本轮快照，不删除其他工具已索引的文件。
      const result = paths.length > 0 ? await graph.sync({ paths }) : { failedFilePaths: [] };
      const failedPaths = (result.failedFilePaths || []).filter(file => allowed.has(file));
      if (failedPaths.length) throw new Error(`CodeGraph could not parse: ${failedPaths.join(', ')}`);
      const files = graph.getFiles().filter(file => allowed.has(file.path));
      const failed = files.filter(file => file.errors?.length);
      if (failed.length) throw new Error(`CodeGraph extraction errors: ${failed.map(file => file.path).join(', ')}`);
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
      const exportedNodes = nodes.filter(node => node.kind !== 'import' && node.kind !== 'file');
      const exportedNodeIds = new Set(exportedNodes.map(node => node.id));
      const calls = new Map();
      for (const edge of graph.getOutgoingEdgesFrom(callable.map(node => node.id), ['calls'])) {
        if (exportedNodeIds.has(edge.source) && exportedNodeIds.has(edge.target)) {
          calls.set(`${edge.source}\0${edge.target}`, { source: edge.source, target: edge.target });
        }
      }
      const response = {
        files: files.map(({ path, language, contentHash }) => ({ path, language, contentHash })).sort((a, b) => a.path.localeCompare(b.path)),
        nodes: exportedNodes.map(({ id, name, kind, filePath, startLine, endLine, signature, visibility, isExported, isAbstract }) => {
          const parent = parentByTarget.get(id);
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
            declarationOnly: isAbstract || declarations.has(id)
          };
        }).sort((a, b) => a.filePath.localeCompare(b.filePath) || a.startLine - b.startLine || a.id.localeCompare(b.id)),
        calls: [...calls.values()].sort((a, b) => a.source.localeCompare(b.source) || a.target.localeCompare(b.target)),
        dependencies: graph.getFileDependencyPairs().filter(pair => indexed.has(pair.source) && indexed.has(pair.target)).sort((a, b) => a.source.localeCompare(b.source) || a.target.localeCompare(b.target)),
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
  } finally { graph?.close(); }
}
main().then(result => process.stdout.write(JSON.stringify(result) + '\n')).catch(error => { console.error(error.message); process.exitCode = 1; });
