# internal/command/init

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

### agent 并行度在 project 与 workspace 模式下的不同分配规则

**适用边界**: agent 平行度配置仅对 project 模式直接写入 cfg.Agent.Parallelism；workspace 模式经 allocateWorkspaceParallelism 将总并行度裁剪到不超过子项目数且至少为 1。修改并行度分配行为需同时覆盖这两条路径。

**已验证源码**

- `internal/command/init/command.go:721` - applyInitProjectParallelism
- `internal/command/init/command.go:750` - configureInitializedWorkspace
- `internal/command/init/command.go:833` - allocateWorkspaceParallelism

---

### reset 命令的知识范围解析与备份语义

**风险标签**: `operational_risk`（核对源码保护边界）

**适用边界**: reset [all|patterns|rules|workflows]：all 与其他 scope 互斥；patterns 隐含同时重置 profiles、cache、history；scope 参数与 locale/mode 等 flag 混用时报错；未初始化（.skills-seed 缺失）时返回特定错误。隐式 reset（无 scope 参数）走 resetSkillWithOptions：若已存在 .skills-seed，先重命名到 .skills-seed.backup/<时间戳> 再重新初始化。

**已验证源码**

- `internal/command/init/command.go:286` - parseKnowledgeResetScope
- `internal/command/init/command.go:324` - runKnowledgeReset
- `internal/command/init/command.go:987` - resetSkillWithOptions

---

### 初始化 .skills-seed 的前置校验与失败回滚

**风险标签**: `operational_risk`（核对源码保护边界）

**适用边界**: init 命令的初始化流程：要求项目根目录存在 .git、.skills-seed 尚未创建（否则报已初始化错误）；初始化失败且本次创建了 seed 目录时回滚删除整个 .skills-seed；成功后写入运行时状态 RuntimeState{Mode, ModeLocked:false}。Workspace 模式还会为每个发现的子项目以 project 模式初始化并继承 workspace 根配置（agent、skills、learning 配置），子项目 agent 并行度清零。

**已验证源码**

- `internal/command/init/command.go:482` - initializeSkillWithOptions
- `internal/command/init/command.go:599` - createInitSeedDirectories
- `internal/command/init/command.go:583` - ensureInitProjectRoot
- `internal/command/init/command.go:768` - saveInitialRuntimeState
- `internal/command/init/command.go:890` - initializeWorkspaceChildAt
- `internal/command/init/command.go:944` - inheritWorkspaceChildSkills

---
