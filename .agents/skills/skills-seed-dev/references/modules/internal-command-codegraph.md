# internal/command/codegraph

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

### codegraph CLI 子命令统一入口

**适用边界**: CLI 子命令：每个动作先 navigation.Refresh 刷新本地索引，再 graph.Query 执行并将 JSON 结果缩进输出到 stdout；trace 需要 2 个参数，query 接受搜索文本，其余动作接受 1 个 symbol-id。

**已验证源码**

- `internal/command/codegraph/command.go:96` - Cmd
- `internal/codegraph/index.go:158` - Query

---
