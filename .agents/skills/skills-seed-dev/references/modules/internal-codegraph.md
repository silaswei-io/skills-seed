# internal/codegraph

**分类**: business
**最后更新**: 2026-12-30 16:59:56

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 本地 CodeGraph 扫描/查询/加载入口契约

**适用边界**: 本地 CodeGraph 三入口契约：Scan 同步精确路径集合并执行 MergeContractIndex、normalizeIndex、PopulateStructuralSignatures 流水线；Query 只读查询已扫描结构（调用方负责先更新索引）；Load 读取 navigation.json 且缺失时报错提示先 sync，不伪装空项目或隐式扫描。被 service/navigation、command/codegraph、sourcecode 复用。

**已验证源码**

- `internal/codegraph/index.go:68` - Scan
- `internal/codegraph/index.go:158` - Query
- `internal/codegraph/index.go:266` - Load

**已验证入口**: `internal/codegraph/index.go:68` - Scan

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `signature_diff.go` — `SignatureDiff`、`DiffExportedSignatures`
- `worktree.go` — `ResolveWorktreeLink`、`ResolveWorktreeFallback`
- `declaration_hash.go` — `PopulateStructuralSignatures`、`PopulateStructuralSignaturesForPaths`
- `contracts.go` — `MergeContractIndex`、`ParseContractFile`
