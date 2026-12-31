# internal/agent

**分类**: business
**最后更新**: 2026-12-30 11:24:12

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 统一重试执行器与重试进度 context 绑定

**适用边界**: 所有 agent 调用的统一重试执行器：RunRetryingCall 执行带重试的调用并统一上报重试进度；重试报告器通过 WithRetryReporter/WithAdditionalRetryReporter 绑定到 context，可同时投影到通用进度与任务级展示；学习补充（LearningSupplement）模式输入经 CloneWithQualityFeedback 复制追加反馈而不修改原始输入。

**已验证源码**

- `internal/agent/retry.go:193` - RunRetryingCall
- `internal/agent/retry.go:151` - WithRetryReporter
- `internal/agent/supplement.go:27` - CloneWithQualityFeedback

**已验证入口**: `internal/agent/retry.go:193` - RunRetryingCall

---

## 未覆盖子包与导出入口（CodeGraph）

以下直属子包与入口尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `runtime_task.go` — `RuntimeSlug`、`RuntimeTask`
- `llm/` — `Agent`（`client.go`）、`GlobalLimiterStatus`（`limiter.go`）
- `result.go` — `RequireResult`
- `call_budget.go` — `WithCallBudget`、`CallBudgetLimit`
- `aicontract/` — `StructuredOutputSchemaWithOptions`（`schema.go`）、`StructuredOutputValidator`（`validate.go`）
- `reasoning_effort.go` — `WithMinimumReasoningEffort`、`EffectiveReasoningEffort`
- `types.go` — `AnalyzeCurrentCodebaseBatchRequest`、`AnalyzeCurrentDeltaBatchRequest`
- `runtime_label.go` — `RuntimePromptInputPrefix`、`AnalyzeCurrentCodebaseBatchOperation`
- `parser/` — `ParseOptimizeContentResult`（`results.go`）、`ContractValidator`（`contract.go`）
- `diagnostic_error.go` — `NewInvocationDiagnosticError`、`NewResultContractError`

- 另有 8 个未覆盖子包已省略，按需执行 `skills-seed codegraph query` 检索。
