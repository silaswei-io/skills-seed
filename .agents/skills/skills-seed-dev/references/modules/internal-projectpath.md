# internal/projectpath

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

### Skill 输出路径必须限制在项目根目录内（符号链接安全）

**适用边界**: Skill 输出路径必须位于项目根目录内且不得等于根目录：CanonicalWithinRoot 对根与目标都从最近存在祖先执行符号链接消解，再以 filepath.Rel 判断 relPath 为 ".."、以 ../ 开头或绝对路径即拒绝，防符号链接逃逸。

**已验证源码**

- `internal/projectpath/projectpath.go:398` - ResolveOutput
- `internal/projectpath/projectpath.go:455` - CanonicalWithinRoot
- `internal/projectpath/projectpath.go:506` - ConfiguredSkillOutput

**已验证入口**: `internal/projectpath/projectpath.go:398` - ResolveOutput

---
