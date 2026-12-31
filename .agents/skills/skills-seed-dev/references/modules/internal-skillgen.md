# internal/skillgen

**分类**: business
**最后更新**: 2026-12-29 19:06:20

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### Renderer 按 Plan 声明式执行 Skill 落盘渲染

**适用边界**: Skill 生成的统一落盘入口：Renderer.Render 对 plan.OutputPath 执行 MkdirAll(0755)，按 plan.Files 逐个经 renderFile→renderContent 分发到 skills.Loader 的不同模板渲染方法（Render/RenderRelative/RenderReferenceFile/RenderPattern），plan.AgentMetadataData 非空时额外渲染 agent 元数据文件；每个文件前检查 ctx 取消，并用 logger.Diagnostic 记录开始/完成。当前 Plan 结构仅含 OutputPath、Files、AgentMetadataData，不含目录创建或路径删除声明。

**已验证源码**

- `internal/skillgen/renderer.go:23` - Render
- `internal/skillgen/plan.go:20` - Plan
- `internal/skillgen/renderer.go:62` - renderFile

**已验证入口**: `internal/skillgen/renderer.go:23` - Render

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `naming.go` — `ConfiguredSkillName`、`GeneratedSkillName`
