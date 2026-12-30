# 业务模式地图

**模式数量**: 30
**最后更新**: 2026-12-30 16:59:56

本页是按模块聚合的业务模式路由。按需求中的模块目录、业务动作或改动路径定位对应模块页，只读取相关模块参考，再回到当前源码确认边界。

## 相关参考

- [接口 / 契约模式](./api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。
- [状态 / 持久化模式](./database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。
- [错误处理](./error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 模块路由

### [internal](../modules/internal.md)（2）

- [bootstrap.Run 运行时初始化与命令注册编排](../modules/internal.md#bootstraprun-运行时初始化与命令注册编排)：`internal/bootstrap/bootstrap.go:38`
- [repositoryscope 知识采集路径边界](../modules/internal.md#repositoryscope-知识采集路径边界)：`internal/repositoryscope/scope.go:55`

### [internal/agent](../modules/internal-agent.md)（1）

- [统一重试执行器与重试进度 context 绑定](../modules/internal-agent.md#统一重试执行器与重试进度-context-绑定)：`internal/agent/retry.go:193`

### [internal/codegraph](../modules/internal-codegraph.md)（1）

- [本地 CodeGraph 扫描/查询/加载入口契约](../modules/internal-codegraph.md#本地-codegraph-扫描查询加载入口契约)：`internal/codegraph/index.go:68`

### [internal/command](../modules/internal-command.md)（1）

- [rule 命令作用域解析与重试进度绑定流程](../modules/internal-command.md#rule-命令作用域解析与重试进度绑定流程)：`internal/command/rule/command.go:49`

### [internal/command/codegraph](../modules/internal-command-codegraph.md)（1）

- [codegraph CLI 子命令统一入口](../modules/internal-command-codegraph.md#codegraph-cli-子命令统一入口)：`internal/command/codegraph/command.go:96`

### [internal/command/init](../modules/internal-command-init.md)（3）

- [agent 并行度在 project 与 workspace 模式下的不同分配规则](../modules/internal-command-init.md#agent-并行度在-project-与-workspace-模式下的不同分配规则)：`internal/command/init/command.go:721`
- [reset 命令的知识范围解析与备份语义](../modules/internal-command-init.md#reset-命令的知识范围解析与备份语义)：`internal/command/init/command.go:286`
- [初始化 .skills-seed 的前置校验与失败回滚](../modules/internal-command-init.md#初始化-skills-seed-的前置校验与失败回滚)：`internal/command/init/command.go:482`

### [internal/command/sync](../modules/internal-command-sync.md)（2）

- [sync --restart 会清除所有 seed 路径的命令状态，--resume 与 --restart 互斥](../modules/internal-command-sync.md#sync---restart-会清除所有-seed-路径的命令状态--resume-与---restart-互斥)：`internal/command/sync/command.go:181`
- [sync 生成触发条件：学习发生变化或生成产物缺失/哈希过期](../modules/internal-command-sync.md#sync-生成触发条件学习发生变化或生成产物缺失哈希过期)：`internal/command/sync/command.go:853`

### [internal/domain](../modules/internal-domain.md)（3）

- [Pattern 置信度增量更新与指标计算契约](../modules/internal-domain.md#pattern-置信度增量更新与指标计算契约)：`internal/domain/pattern_model.go:512`
- [知识标志闭集：仅允许 operational_risk](../modules/internal-domain.md#知识标志闭集仅允许-operational_risk)：`internal/domain/pattern_classification.go:24`
- [项目画像清洗不变量（CleanProjectProfile）](../modules/internal-domain.md#项目画像清洗不变量cleanprojectprofile)：`internal/domain/profile_cleaner.go:11`

### [internal/knowledge](../modules/internal-knowledge.md)（2）

- [Pattern claim 强度判定：硬约束优先，证据计数决定 solution/observation](../modules/internal-knowledge.md#pattern-claim-强度判定硬约束优先证据计数决定-solutionobservation)：`internal/knowledge/policy.go:22`
- [项目知识源码校验与能力单一事实源](../modules/internal-knowledge.md#项目知识源码校验与能力单一事实源)：`internal/knowledge/verified.go:20`

### [internal/projectpath](../modules/internal-projectpath.md)（1）

- [Skill 输出路径必须限制在项目根目录内（符号链接安全）](../modules/internal-projectpath.md#skill-输出路径必须限制在项目根目录内符号链接安全)：`internal/projectpath/projectpath.go:398`

### [internal/prompts](../modules/internal-prompts.md)（2）

- [提示词模板加载与运行时渲染](../modules/internal-prompts.md#提示词模板加载与运行时渲染)：`internal/prompts/loader.go:143`
- [项目/工作区 context 文件初始化](../modules/internal-prompts.md#项目工作区-context-文件初始化)：`internal/prompts/project.go:54`

### [internal/service](../modules/internal-service.md)（1）

- [Skill 输出就绪审计：frontmatter、必备文件、投影内容与本地链接完整性](../modules/internal-service.md#skill-输出就绪审计frontmatter必备文件投影内容与本地链接完整性)：`internal/service/skilloutput/readiness.go:31`

### [internal/service/fileanalysis](../modules/internal-service-fileanalysis.md)（1）

- [文件选择：focus 过滤与跳过原因语义](../modules/internal-service-fileanalysis.md#文件选择focus-过滤与跳过原因语义)：`internal/service/fileanalysis/selection.go:29`

### [internal/service/rule](../modules/internal-service-rule.md)（1）

- [Rule 落库前必须经 optimizer 优化并按非覆盖模式合并既有元数据](../modules/internal-service-rule.md#rule-落库前必须经-optimizer-优化并按非覆盖模式合并既有元数据)：`internal/service/rule/service.go:44`

### [internal/service/skilloutput](../modules/internal-service-skilloutput.md)（1）

- [Skill 输出目录的受限根目录原子替换](../modules/internal-service-skilloutput.md#skill-输出目录的受限根目录原子替换)：`internal/service/skilloutput/output.go:20`

### [internal/service/workflow](../modules/internal-service-workflow.md)（2）

- [Workflow Skill 输出整体重建契约](../modules/internal-service-workflow.md#workflow-skill-输出整体重建契约)：`internal/service/workflow/output.go:64`
- [Workflow 落库前经 optimizer 优化并保留既有 Scripts 与摘要合并语义](../modules/internal-service-workflow.md#workflow-落库前经-optimizer-优化并保留既有-scripts-与摘要合并语义)：`internal/service/workflow/service.go:42`

### [internal/skillgen](../modules/internal-skillgen.md)（1）

- [Renderer 按 Plan 声明式执行 Skill 落盘渲染](../modules/internal-skillgen.md#renderer-按-plan-声明式执行-skill-落盘渲染)：`internal/skillgen/renderer.go:23`

### [internal/sourcecode](../modules/internal-sourcecode.md)（2）

- [证据摘要以文件 sha256 计算并强制路径不能逃逸项目根](../modules/internal-sourcecode.md#证据摘要以文件-sha256-计算并强制路径不能逃逸项目根)：`internal/sourcecode/resolver.go:383`
- [路径分类规则：过程源（测试/CI/操作目录）与用户规则权威路径的判定边界](../modules/internal-sourcecode.md#路径分类规则过程源测试ci操作目录与用户规则权威路径的判定边界)：`internal/sourcecode/file_kind.go:251`

### [internal/templates/skills](../modules/internal-templates-skills.md)（1）

- [Skills 模板加载与渲染入口](../modules/internal-templates-skills.md#skills-模板加载与渲染入口)：`internal/templates/skills/loader.go:45`

### [internal/workspace](../modules/internal-workspace.md)（1）

- [子项目 Skill 目标解析与生成命名规则](../modules/internal-workspace.md#子项目-skill-目标解析与生成命名规则)：`internal/workspace/skill_target.go:22`
