# internal/service/rule

**分类**: business
**最后更新**: 2026-10-27 17:36:19

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### Rule 落库前必须经 optimizer 优化并按非覆盖模式合并既有元数据

**适用边界**: 用户维护 Rule 的唯一写入口。规则 ID 由名称经 runtimefiles.SafePart 派生（非用户指定）；名称与内容必填。已存在且未显式 Overwrite 时，优化结果与既有 Rule 合并：AffectedProjects/Paths 取并集去重，summary 为空时沿用旧值，RouteTerms 追加去重，CreatedAt 保留。内容必须经 optimizer.OptimizeRule 产出且非空，否则报错。最终 Save 后重新 repo.Get 返回最新持久化结果。

**已验证源码**

- `internal/service/rule/service.go:44` - UpsertRule

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `output.go` — `RuleOutputDir`、`ApplicableToProject`
