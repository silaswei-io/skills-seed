# error 模式概览

**分类**: error
**模式数量**: 1
**最后更新**: 2026-12-29 15:33:29

---

## 概述

本页用于定位 error 分类下的 1 个源码证据模式。

## 相关参考

本页只覆盖 error 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [接口 / 契约模式](./api.md): 错误需要映射为接口、消息、事件、错误码或外部可见失败结构时继续阅读。

- [产品 / 领域模式](./business.md): 错误分支表达业务规则、状态限制或审计语义时继续阅读。

- [状态 / 持久化模式](./database.md): 错误来自状态读写、查询、事务、唯一约束、缓存或持久化失败时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **结构化终端错误渲染**: ui 通过 ErrorDetailProvider 接口让业务错误在不反向依赖 ui 包的情况下提供结构化展示信息，ClassifyError 优先采用该接口、其次做启发式归类，RenderError 输出无重复的错误块到 stderr。
  - 证据：1 个源码文件，范围 `internal/terminal`
  - 位置：`internal/terminal/ui/error.go:26 - RenderError` `internal/terminal/ui/error.go:21 - ErrorDetailProvider` `internal/terminal/ui/error.go:85 - ClassifyError` 
