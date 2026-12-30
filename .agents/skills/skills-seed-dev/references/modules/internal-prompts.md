# internal/prompts

**分类**: business
**最后更新**: 2026-12-29 18:48:22

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 提示词模板加载与运行时渲染

**适用边界**: prompts.Loader 加载内置提示词模板并按 Skills 目标语言约束输出；RenderForRuntimeTask 在渲染基础上，当 RuntimeTask.StructuredOutput 启用时通过 aicontract（StructuredOutputSchemaWithOptions/StrictStructuredOutputSchemaWithOptions）渲染 JSON 输出契约并追加 output contract guard，再拼接 seedPath 下 context 提示词片段，最后按 runtime 任务名保存调试渲染文件（runtimefiles.NameWithID + layout.Runtime）。被 internal/agent（structuredtask.Runner.RunResult、llm.Agent.optimizeContent）消费，container.NewContainer 负责构造。

**已验证源码**

- `internal/prompts/loader.go:143` - RenderForRuntimeTask
- `internal/prompts/loader.go:35` - Renderer
- `internal/prompts/loader.go:75` - RuntimeTask

**已验证入口**: `internal/prompts/loader.go:143` - RenderForRuntimeTask

---

### 项目/工作区 context 文件初始化

**适用边界**: EnsureProjectContext/EnsureWorkspaceContext 在 seedPath 的 context 目录下渲染并写入项目级或工作区级 context 文件（writeIfNotExists，不覆盖用户已有内容），自动填充 ProgramVersion 与 SeedTemplatesHash（metadata.HashOrUnavailable(metadata.SeedTemplatesHash(embedfs.FS))），并清理废弃的 context/prompts 目录。由 command 的 init 流程（ensureInitializedProjectContext/ensureWorkspaceContextFiles）调用。

**已验证源码**

- `internal/prompts/project.go:54` - EnsureProjectContext
- `internal/prompts/project.go:83` - EnsureWorkspaceContext

**已验证入口**: `internal/prompts/project.go:54` - EnsureProjectContext

---
