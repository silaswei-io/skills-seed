# internal/service/workflow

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

### Workflow Skill 输出整体重建契约

**风险标签**: `operational_risk`（核对源码保护边界）

**适用边界**: Workflow 输出采用整体重建策略：Write 先 RemoveAll workflows 输出目录与 scripts 根目录再重建；每个 workflow 渲染为 workflows/<id>.md（模板 shared/workflow-reference），脚本复制到 scripts/workflows/<id>/，markdown 中以 ../scripts/workflows/<id>/<path> 引用。空白 ID 的 workflow 被跳过；渲染文件使用 WriteFileAtomic 原子写入；脚本目录不存在时仅创建目标目录。

**已验证源码**

- `internal/service/workflow/output.go:64` - Write
- `internal/service/workflow/output.go:138` - copyWorkflowScripts
- `internal/service/workflow/output.go:401` - workflowScriptReferencePath

---

### Workflow 落库前经 optimizer 优化并保留既有 Scripts 与摘要合并语义

**适用边界**: Workflow 与 Rule 同构的写入口：ID 由名称派生，名称/内容必填，必须经 optimizer.OptimizeWorkflow 且产出内容非空。非 Overwrite 模式下 summary 为空沿用旧值、RouteTerms 追加去重、CreatedAt 保留；与 Rule 不同的是还额外保留 existing.Scripts 字段，且 AffectedProjects/Paths 不参与合并。

**已验证源码**

- `internal/service/workflow/service.go:42` - UpsertWorkflow

---
