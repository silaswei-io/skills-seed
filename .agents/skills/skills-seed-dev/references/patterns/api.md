# api 模式概览

**分类**: api
**模式数量**: 1
**最后更新**: 2026-12-29 15:32:58

---

## 概述

本页用于定位 api 分类下的 1 个源码证据模式。

## 相关参考

本页只覆盖 api 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [产品 / 领域模式](./business.md): 接口、消息、事件或适配层字段承载领域状态、审计快照或跨资源规则时继续阅读。

- [错误处理](./error.md): 接口、消息、事件或适配层需要表达错误码、失败结构或错误语义时继续阅读。

- [配置模式](./config.md): 接口、契约、派生产物或适配层受配置开关、路由/事件配置或生成配置影响时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **Agent 工厂注册表（含测试注入）**: RegisterAgentFactory 以互斥锁保护的 engine→AgentFactory 映射注册自定义 LLM Provider Agent 工厂；RegisterAgentFactoryForTest 在注册测试工厂的同时返回清理函数，可恢复先前注册，便于测试隔离替换 Agent 实现。
  - 证据：1 个源码文件，范围 `internal/container`
  - 位置：`internal/container/container.go:94 - RegisterAgentFactoryForTest` `internal/container/container.go:84 - RegisterAgentFactory` 
