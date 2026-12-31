---
name: "skills-seed-dev"
description: "处理 skills-seed 项目的需求实现、问题排查、代码修改、测试或审查时使用（栈 go；核心域与主题 Skill、terminal、codegraph、CleanProjectProfile、workspace、knowledge），也适用于业务流程、接口与数据契约、配置、模块边界、项目规则、工作流、生成产物及影响分析；用于定位改动归属、复用现有能力并确认验证边界"
---

<!-- generated-by: skills-seed v1.1.1 -->
<!-- skills-template-sha256: 9f0a3da0091a912492d4ddab380a41ba1e80bc4187014f7385f0eda5acdd8d68 -->

# skills-seed 开发技能

**语言**: go | **更新**: 2026-12-30 16:59:56 | **已验证模式**: 47

skills-seed（go）按需知识检索入口：按下方条件触发规则拉取最小必要参考，改动前以当前源码与显式权威规则为准。

**仓内权威原文**: `AGENTS.md`（改动前按适用范围核对，显式规则高于代码与学习摘要）。

## 按需读取规则

1. **改动命中特定模块** -> 先按下方「模块知识直达检索表」读取对应的 **1 个** `references/modules/<mod>.md`，再回源码核实保护条件。
2. **新增公共工具或核心逻辑** -> 先查 [能力入口索引](./references/business-methods.md) 优先复用或扩展已有能力，确认无法满足后再新增。
3. **查调用链、调用方或改动影响面** -> 直接运行 `skills-seed codegraph query "<关键词>"` 与 `callers` / `callees` / `impact` / `trace`（详见 [本地代码导航](./references/code-navigation.md)），勿凭记忆猜测。

## 模块知识直达检索表

| 源码目录 | 检索关键词与风险信号 | 直达文档 |
| --- | --- | --- |
| `internal` | bootstrap.Run 运行时…、repositoryscope 知识…、SafePart、i18n/、infra/ | [查看](./references/modules/internal.md) |
| `internal/agent` | 统一重试执行器与重试进度 context…、RuntimeSlug、llm/、RunRetryingCall | [查看](./references/modules/internal-agent.md) |
| `internal/codegraph` | 本地 CodeGraph 扫描/查询/加载入…、SignatureDiff、ResolveWorktreeLink | [查看](./references/modules/internal-codegraph.md) |
| `internal/command` | rule 命令作用域解析与重试进度绑…、commandutil/、auth/ | [查看](./references/modules/internal-command.md) |
| `internal/command/codegraph` | codegraph CLI 子命令统一入口 | [查看](./references/modules/internal-command-codegraph.md) |
| `internal/command/init` | **[高风险]** reset 命令的知识范围…、初始化 .skills-seed…、等 3 项 | [查看](./references/modules/internal-command-init.md) |
| `internal/command/sync` | **[高风险]** sync --restart 会清…、sync 生成触发条件、RunGenerateWorkspaceRoot | [查看](./references/modules/internal-command-sync.md) |
| `internal/domain` | Pattern 置信度增量更…、知识标志闭集、等 3 项、AllowsHardConstraint、KnowledgeChange | [查看](./references/modules/internal-domain.md) |
| `internal/knowledge` | Pattern claim 强度判定、项目知识源码校验与能…、SplitIdentifierWords、patternview/ | [查看](./references/modules/internal-knowledge.md) |
| `internal/projectpath` | Skill 输出路径必须限制在项目根目…、ResolveOutput | [查看](./references/modules/internal-projectpath.md) |
| `internal/prompts` | 提示词模板加载与运行…、项目/工作区 context… | [查看](./references/modules/internal-prompts.md) |
| `internal/service` | Skill 输出就绪审计、workspace/、analyzer/、AuditReadiness | [查看](./references/modules/internal-service.md) |
| `internal/service/fileanalysis` | 文件选择：focus 过滤与跳过原因语义、NewConfiguredSelectionPolicy、SelectFiles | [查看](./references/modules/internal-service-fileanalysis.md) |
| `internal/service/rule` | Rule 落库前必须经 optimizer 优化…、RuleOutputDir、UpsertRule | [查看](./references/modules/internal-service-rule.md) |
| `internal/service/skilloutput` | **[高风险]** Skill 输出目录的受限根目录原子替换、ReadManifest、ValidateLinkDirs | [查看](./references/modules/internal-service-skilloutput.md) |
| `internal/service/workflow` | **[高风险]** Workflow Skill 输出…、Workflow 落库前经… | [查看](./references/modules/internal-service-workflow.md) |
| `internal/skillgen` | Renderer 按 Plan 声明式执行…、ConfiguredSkillName | [查看](./references/modules/internal-skillgen.md) |
| `internal/sourcecode` | 证据摘要以文件…、路径分类规则、FindSymbol、Verifier、MatchZeroSymbolLineWindow | [查看](./references/modules/internal-sourcecode.md) |
| `internal/templates/skills` | Skills 模板加载与渲染入口、TemplateCatalogEntry、RenderRelative | [查看](./references/modules/internal-templates-skills.md) |
| `internal/workspace` | 子项目 Skill 目标解析与生成命名…、SpecFromProfile、ProfileFromConfig | [查看](./references/modules/internal-workspace.md) |

## 分层参考书架

- **[能力入口索引](./references/business-methods.md)** — 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引
- **[工程与测试文档](./references/project-docs.md)** — 仓内已有工程、架构与模块 README 文档索引
- **[本地代码导航](./references/code-navigation.md)** — CodeGraph 查询指南、未索引文件说明与权威原文入口
- **分类模式**: [结构模式](./references/patterns/structure.md) · [接口 / 契约模式](./references/patterns/api.md) · [产品 / 领域模式](./references/patterns/business.md) · [状态 / 持久化模式](./references/patterns/database.md) · [配置模式](./references/patterns/config.md) · [错误处理](./references/patterns/error.md) · [可复用工具模式](./references/patterns/utils.md) · [并发 / 生命周期模式](./references/patterns/concurrency.md)

## 实时代码图查询

- 查符号与入口：`skills-seed codegraph query "<关键词>"`（自动增量同步，已索引 238 文件，62 文件未索引请直读源码）。
- 查调用链与影响面：`skills-seed codegraph callers <id>` / `callees <id>` / `impact <id>` / `trace <from> <to>`（静态图不含动态分派与跨服务，改动前核对源码）。
