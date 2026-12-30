# database 模式概览

**分类**: database
**模式数量**: 1
**最后更新**: 2026-12-30 11:24:12

---

## 概述

本页用于定位 database 分类下的 1 个源码证据模式。

## 相关参考

本页只覆盖 database 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [产品 / 领域模式](./business.md): 状态读写、持久化、缓存或索引表达领域状态、生命周期、审计或跨资源约束时继续阅读。

- [并发 / 生命周期模式](./concurrency.md): 数据修改涉及锁、幂等、并发更新或一致性窗口时继续阅读。

- [错误处理](./error.md): 状态、查询、事务、缓存或索引失败需要特定错误语义、包装或降级处理时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **知识库重置采用备份迁移并支持失败回滚** `[operational_risk]`: 重置知识库时不是直接删除，而是把选中资源移动到 <seed>.backup/<时间戳>/knowledge/ 下；任何一步失败按逆序回滚已移动项。资源映射固定：patterns->store/project.db，rules->rules，workflows->workflows，profiles 含 project/workspace-profile、workspace-spec、子项目 profiles 目录，cache 含 snapshots 与 commands，history->store/documents/change-log.json。空 Scope 返回 ErrScopeRequired；seed 目录或其 config 缺失返回 ErrSeedNotFound。
  - 证据：1 个源码文件，范围 `internal/service/knowledge`
  - 位置：`internal/service/knowledge/reset.go:61 - Reset` `internal/service/knowledge/reset.go:191 - selectedResources` `internal/service/knowledge/reset.go:229 - rollbackMovedResources` 
