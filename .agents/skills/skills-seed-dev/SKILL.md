---
name: "skills-seed-dev"
description: "处理 skills-seed 项目的需求实现、问题排查、代码修改、测试或审查时使用（栈 go；核心域与主题 Skill、terminal、codegraph、CleanProjectProfile、workspace、knowledge），也适用于业务流程、接口与数据契约、配置、模块边界、项目规则、工作流、生成产物及影响分析；用于定位改动归属、复用现有能力并确认验证边界"
---

<!-- generated-by: skills-seed v1.1.0 -->
<!-- skills-template-sha256: b585297afc3a0ae9cf5accb0b8193484e67f4f8fbe961b49dc078d1ab26f059e -->

# skills-seed 开发技能

**语言**: go | **更新**: 2026-12-30 16:59:56 | **已验证模式**: 47

skills-seed 是一个 go 项目，核心目录覆盖 `internal/service`、`internal/command`、`internal/terminal`、`internal/utils`、`internal/domain`，已索引 234 个源码文件、32 个已验证复用入口、47 条源码模式。

**仓内权威原文**: `AGENTS.md`（改动前按适用范围核对，显式边界高于代码与学习摘要）。

## 核心目录速览

| 目录 | 文件数 | 核心职责 / 关键能力 |
| --- | ---: | --- |
| `internal/service` | 78 | 核心入口：SelectFiles、Reset、AuditReadiness；文件选择：focus 过滤与跳过原因语义 / Workflow Skill 输出整体重建契约 |
| `internal/command` | 22 | 核心入口：Cmd；codegraph CLI 子命令统一入口 / agent 并行度在 project 与 workspace 模式下的不同分配规则 |
| `internal/terminal` | 7 | 核心入口：Diagnostic、RunStep、RenderError；终端日志分级输出契约 / 折叠式多任务进度跟踪 |
| `internal/utils` | 3 | 核心入口：CleanEvidenceLocationPath、UniqueNonEmpty、UnmarshalFromTextStrict；证据位置路径规范化 / 字符串去重与首值选择规范 |
| `internal/domain` | 18 | 核心入口：UpdateConfidence；项目画像清洗不变量（CleanProjectProfile） / Pattern 置信度增量更新与指标计算契约 |
| `internal/workspace` | 10 | 核心入口：ResolveChildSkillTarget、RunProjectTasks；子项目 Skill 目标解析与生成命名规则 / workspace 项目并发执行与 fail-fast 取消 |
| `internal/sourcecode` | 5 | 核心入口：FindSymbol；证据摘要以文件 sha256 计算并强制路径不能逃逸项目根 / 路径分类规则：过程源（测试/CI/操作目录）与用户规则权威路径的判定边界 |
| `internal/container` | 2 | 核心入口：RegisterAgentFactoryForTest、NewContainer；Agent 工厂注册表（含测试注入） / Container 应用容器统一装配依赖 |
| `internal/prompts` | 2 | 核心入口：EnsureProjectContext、RenderForRuntimeTask；项目/工作区 context 文件初始化 / 提示词模板加载与运行时渲染 |
| `internal/templates/skills` | 2 | 核心入口：RenderRelative、SkillTemplateCatalog；Skills 模板加载与渲染入口 / 逻辑模板目录与 provider fallback 契约 |

## 核心复用入口

新增实现前先核对下方入口并优先复用；确认现有能力无法满足后再扩展或新增。

| 入口 | 源码位置 | 何时复用 / 禁另写 |
| --- | --- | --- |
| `GetWithParams` | `internal/i18n/i18n.go:67` | 需要输出带动态参数（路径、名称等）的用户可见文案时复用此入口，key 来自翻译资源文件。 |
| `Diagnostic` | `internal/terminal/logger/logger.go:165` | 跨模块排障日志统一使用此入口，agent/prompts/skillgen/service 均已复用。 |
| `ResolveChildSkillTarget` | `internal/workspace/skill_target.go:22` | 任何需要确定 workspace 子项目生成 Skill 的名称、输出目录或应读取哪份配置（子项目覆盖 vs 根配置）的改动都复用此入口；生成 Skill 名一律复用 skillgen.ConfiguredSkillName/GeneratedSkillName/Generat… |
| `Reset` | `internal/service/knowledge/reset.go:61` | 任务涉及重置/清空项目知识库（skills-seed 状态）时应调用此入口而非直接删除文件；删除类操作必须保留备份与回滚语义 |
| `CleanEvidenceLocationPath` | `internal/utils/pathx/pathx.go:45` | 需要对证据位置做路径级分组、匹配或去重时调用。 |
| `ResolveOutput` | `internal/projectpath/projectpath.go:398` | 任何解析或写入 Skill 输出位置的需求都应复用 ResolveOutput/ResolveCanonicalOutput/ConfiguredSkillOutput，禁止自行拼接路径或仅做字符串前缀判断 |
| `ReplaceWithinRoot` | `internal/service/skilloutput/output.go:20` | Skill 输出目录的生成/更新应复用此入口以获得原子替换与路径逃逸校验，避免直接调用 fileio.ReplaceDir。 |
| `Render` | `internal/skillgen/renderer.go:23` | 任何需要把 Skill 生成计划落盘的改动都应通过 Plan.AddFile 声明文件并调用 Renderer.Render，不要另写落盘逻辑。 |
| `SelectFiles` | `internal/service/fileanalysis/selection.go:29` | 所有需要限定在 focus/策略边界内读取项目文件做分析（学习、盘点等）的任务应复用此入口，保持统一的选择与跳过原因记录，不要另写 WalkDir。 |
| `WithSeedPath` | `internal/runtimecontext/context.go:39` | 任何需要一次性运行时输入文件定位的流程（sync、learn、generate、agent 输出保存）入口处注入，下游用 SeedPath/ProjectRoot 读取。 |
| `RunRetryingCall` | `internal/agent/retry.go:193` | 任何需要带重试与进度上报的 Agent 运行时调用应复用该入口，而不是手写重试循环 |
| `ResolveLLMConfig` | `internal/infra/config/llm_resolve.go:177` | 任何需要发起 LLM 调用或展示有效 LLM 配置的场景都应复用此入口（或其包装 ResolveCurrentLLMConfig），不要自行实现优先级合并。 |
| `UniqueNonEmpty` | `internal/utils/stringx/stringx.go:50` | 合并来源列表、工作区目录、规则路径等需要稳定去重时调用。 |
| `SkillsTemplatePath` | `internal/metadata/metadata.go:93` | 加载或渲染内置 Skills/prompt 模板前定位其嵌入路径时复用（templates/skills Loader 与 prompts 均依赖此契约）。 |
| `RunProjectTasks` | `internal/workspace/executor.go:76` | 需要在 workspace 内对每个子项目并行执行学习/生成等任务并要求 fail-fast 语义时复用，不要另写并发调度（会丢失排序、取消传播与首个失败项目定位）。 |

其余 17 个能力入口及完整功能说明、签名、前置条件与返回语义见 [能力入口完整清单](./references/entries.md)。

## 高风险边界与关键约束

改动触及下列边界时须回源码核对当前实现与保护条件；显式权威规则优先于代码观察。

- **[高风险]** **知识库重置采用备份迁移并支持失败回滚**（`internal/service/knowledge/reset.go:61` (`Reset`)、`internal/service/knowledge/reset.go:191` (`selectedResources`)）：重置知识库时不是直接删除，而是把选中资源移动到 <seed>.backup/<时间戳>/knowledge/ 下；任何一步失败按逆序回滚已移动项。资源映射固定：patterns->store/project.db，rules->rules，workflows->workflows，profiles…
- **[高风险]** **reset 命令的知识范围解析与备份语义**（`internal/command/init/command.go:286` (`parseKnowledgeResetScope`)、`internal/command/init/command.go:324` (`runKnowledgeReset`)）：reset [all|patterns|rules|workflows]：all 与其他 scope 互斥；patterns 隐含同时重置 profiles、cache、history。
- **[高风险]** **初始化 .skills-seed 的前置校验与失败回滚**（`internal/command/init/command.go:482` (`initializeSkillWithOptions`)、`internal/command/init/command.go:599` (`createInitSeedDirectories`)）：init 命令的初始化流程：要求项目根目录存在 .git、.skills-seed 尚未创建（否则报已初始化错误）；初始化失败且本次创建了 seed 目录时回滚删除整个 .skills-seed；成功后写入运行时状态 RuntimeState{Mode, ModeLocked:false}。
- **[高风险]** **Skill 输出目录的受限根目录原子替换**（`internal/service/skilloutput/output.go:20` (`ReplaceWithinRoot`)、`internal/service/skilloutput/output.go:15` (`Replace`)）：ReplaceWithinRoot 通过 staging 构建 + Validate 钩子（替换前重新 CanonicalWithinRoot 并与初始规范路径比对，不一致报 SkillOutputPathChanged）实现输出目录的原子替换与并发/路径漂移防护。
- **[高风险]** **Workflow Skill 输出整体重建契约**（`internal/service/workflow/output.go:64` (`Write`)、`internal/service/workflow/output.go:138` (`copyWorkflowScripts`)）：Workflow 输出采用整体重建策略：Write 先 RemoveAll workflows 输出目录与 scripts 根目录再重建；每个 workflow 渲染为 workflows/<id>.md（模板 shared/workflow-reference），脚本复制到 scripts/wo…
- **[高风险]** **sync --restart 会清除所有 seed 路径的命令状态，--resume 与 --restart 互斥**（`internal/command/sync/command.go:181` (`syncModeFromFlags`)、`internal/command/sync/command.go:232` (`clearSyncCommandStates`)）：syncModeFromFlags 规定 --resume 与 --restart 互斥（同时给出报 SyncRunModeConflict）。restart 模式下 clearSyncCommandStates 会清除命令状态：单项目清 cont.SeedPath。
- **项目知识源码校验与能力单一事实源**（`internal/knowledge/verified.go:20` (`VerifyProjectKnowledge`)、`internal/knowledge/business_primary_evidence.go:64` (`EnforceBusinessPrimaryEvidenceWithOptions`)）：项目知识落库前的统一校验门：resolver 解析符号引用，路径须经 scope.AllowsKnowledge 与 projectpath.CanonicalWithinRoot，业务模式主证据经 EnforceBusinessPrimaryEvidenceWithOptions 按优先级分层（…
- **Rule 落库前必须经 optimizer 优化并按非覆盖模式合并既有元数据**（`internal/service/rule/service.go:44` (`UpsertRule`)）：用户维护 Rule 的唯一写入口。规则 ID 由名称经 runtimefiles.SafePart 派生（非用户指定）；名称与内容必填。已存在且未显式 Overwrite 时，优化结果与既有 Rule 合并：AffectedProjects/Paths 取并集去重，summary 为空时沿用旧值，…

其余 39 条约束及全部模式详情（含源码锚点、硬约束规则与反例）见 [业务约束与模式详情](./references/constraints.md)。

## 实时代码图查询

- 查符号与入口：`skills-seed codegraph query "<关键词>"`（自动增量同步，已索引 234 文件，42 文件未索引请直读源码）。
- 查调用链与影响面：`skills-seed codegraph callers <id>` / `callees <id>` / `impact <id>` / `trace <from> <to>`（静态图不含动态分派与跨服务，改动前核对源码）。

## 按需参考

- **[能力入口完整清单](./references/entries.md)** - 未内联的其余复用能力入口及全部入口的完整签名、前置条件与返回语义
- **[业务约束与模式详情](./references/constraints.md)** - 全部业务约束、高风险边界与分类源码模式（含源码锚点、硬约束规则与反例）
- **[架构、权威规范与工程文档](./references/architecture.md)** - 权威工程规则、同步覆盖、架构与依赖摘要及仓内工程与测试文档索引
