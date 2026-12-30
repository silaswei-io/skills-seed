# config 模式概览

**分类**: config
**模式数量**: 1
**最后更新**: 2026-12-30 11:24:12

---

## 概述

本页用于定位 config 分类下的 1 个源码证据模式。

## 相关参考

本页只覆盖 config 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [接口 / 契约模式](./api.md): 配置影响接口、消息、事件、路由、派生产物或外部契约时继续阅读。

- [状态 / 持久化模式](./database.md): 配置影响存储连接、迁移、状态结构、查询、缓存或持久化行为时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **LLM 配置三级合并解析（环境变量 > 项目 > 全局）**: LLM 运行配置的唯一解析入口：环境变量 > 项目配置 > 全局配置三级合并，全局凭据受同厂商且非跨主机保护；项目配置严禁持久化明文 api_key，只允许 api_key_env 指定环境变量名。回环 Base URL（如本地 Ollama）允许免 API Key（IsLoopbackBaseURL）。
  - 证据：1 个源码文件，范围 `internal/infra`
  - 位置：`internal/infra/config/llm_resolve.go:177 - ResolveLLMConfig` `internal/infra/config/llm_resolve.go:26 - ResolvedLLMConfig` `internal/infra/config/llm_resolve.go:84 - CrossHostCredentialError` 
