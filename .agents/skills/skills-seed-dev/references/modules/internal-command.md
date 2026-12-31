# internal/command

**分类**: business
**最后更新**: 2026-12-29 15:34:32

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### rule 命令作用域解析与重试进度绑定流程

**适用边界**: rule 命令主流程：RunE 内先经 resolveRuleContent 解析内容、resolveTarget 解析作用域目标（子项目容器由调用方 defer 关闭），再通过 agent.NewRetryProgressBinder 与 runtimecontext.WithSeedPath 构造 ctx，在 tracker 步骤内调用 RuleSvc.UpsertRule 并基于已有规则计算保存差异。

**已验证入口**: `internal/command/rule/command.go:49` - Cmd

---

## 未覆盖子包与导出入口（CodeGraph）

以下直属子包与入口尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `commandutil/` — `ConsoleStepRunner`（`console_step_runner.go`）、`LockConfiguredMode`（`state.go`）
- `auth/` — `RunInteractiveWizard`（`command.go`）、`Cmd`（`command.go`）
- `workflow/` — `Cmd`（`command.go`）
- `update/` — `Cmd`（`command.go`）、`Updater`（`command.go`）
- `workspace/` — `Cmd`（`command.go`）、`Dependencies`（`command.go`）
- `status/` — `Cmd`（`command.go`）
