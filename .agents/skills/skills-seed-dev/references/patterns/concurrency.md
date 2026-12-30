# concurrency 模式概览

**分类**: concurrency
**模式数量**: 1
**最后更新**: 2026-12-30 11:24:12

---

## 概述

本页用于定位 concurrency 分类下的 1 个源码证据模式。

## 相关参考

本页只覆盖 concurrency 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [状态 / 持久化模式](./database.md): 并发控制影响状态一致性、事务边界、缓存或持久化顺序时继续阅读。

- [产品 / 领域模式](./business.md): 锁、队列或异步流程承载业务状态变化时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **workspace 项目并发执行与 fail-fast 取消**: workspace 项目任务并发执行器：项目按 Path 排序，并行度经 EffectiveParallelism 限定（workspace 模式默认=项目数、上限 defaultWorkspaceParallelismCap，配置值优先）；任一任务返回错误即 cancel 取消其余 worker，最终返回首个失败项目（以 ID 或 Path 标识）的错误。
  - 证据：1 个源码文件，范围 `internal/workspace/executor.go`
  - 位置：`internal/workspace/executor.go:76 - RunProjectTasks` `internal/workspace/executor.go:20 - EffectiveParallelism` `internal/workspace/executor.go:131 - firstProjectTaskError` 
