# Skills 与资源

默认 `sync` 先用 CodeGraph 本地扫描（优先外置，缺失时用内置 1.6.7 版），零 LLM 极速生成「轻量清爽外层 `SKILL.md`（含模块直达检索表 + 条件触发规则）+ 经典分层按需 `references/`」产物，并在升级同步时自动安全清理旧版扁平遗留文件。需要签名级语义精炼时使用 `sync --semantic` 或 `sync --semantic --focus <path>`。详见[学习与同步](Learning-and-Sync.md)。

> **适用场景：** 你需要理解生成目录的职责、评审入口 Skill，或区分 references、rules 与 workflows。

## 生成产物的职责

生成的 Skill 采用「轻量 RAG 检索路由外层 `SKILL.md`（~3–5KB）+ 经典分层按需 `references/`」结构，让 Agent 既能一眼命中并 2 跳拉取单个 1.5–4KB 模块块，又不背负冗长的平铺上下文（微文件率保持 0.0%）：

### 单仓典型结构

```text
<project>-dev/
├── SKILL.md                     # 轻量 RAG 路由入口（~3–5KB）：定位、命令边界、规则/工作流、3 条条件触发规则、模块知识直达检索表、紧凑参考书架与 2 行 codegraph 查图提示
├── references/
│   ├── modules/<mod>.md         # 2 跳直达单模块业务模式与证据（1.5–4KB/块）
│   ├── modules.md               # 可选：关键模块目录与已验证入口
│   ├── business-methods.md      # 可选：能力入口索引（详情按分组位于 business-methods/*.md）
│   ├── patterns/                # 分类源码模式（business.md、api.md、database.md、error.md、utils.md 等）
│   ├── project-overview.md      # 可选：架构分层、依赖关系、数据流与技术栈
│   ├── project-spec.md          # 可选：显式权威规则与同步覆盖
│   ├── project-docs.md          # 可选：仓内工程与测试文档索引
│   ├── idl-contracts.md         # 可选：存在 protobuf / OpenAPI / GraphQL 契约时生成
│   ├── bindings-summary.md      # 可选：存在生成绑定文件时生成
│   └── code-navigation.md       # CodeGraph 查询入口、未索引文件说明与权威原文入口
├── rules/                       # 用户权威规则投影
└── workflows/                   # 用户任务工作流投影（关联脚本位于 scripts/workflows/<id>/）
```

### 工作区根典型结构

```text
<workspace>-workspace-dev/
├── SKILL.md                     # 根入口：根级规则/工作流 + 内联子项目快速路由表
├── references/
│   ├── workspace-overview.md    # 完整子项目路由、职责/技术栈、仓库证据依赖与同级根技能
│   └── cross-project-rules.md   # 可选：存在跨项目规则时生成
├── rules/
└── workflows/
```

实际目录会随项目模式、IDL/绑定文件、已有知识和用户资源变化。从 v1.1.0 扁平版升级执行 `skills-seed sync` 时，无论是否存在 `.skills-seed/cache/generated-skills/<target>/manifest.json` 清单（含新鲜克隆、CI 或 `reset` 后场景），系统都会经 `resolveSafeLegacyPath` 安全路径校验与严格 v1.1.0 指纹核验，自动回收遗留的扁平文件（`references/entries.md`、`references/constraints.md`、`references/architecture.md` 与过渡态 `references/reference.md`），同时严格保护用户自定义文件与符号链接边界。

CodeGraph 的结构事实保存在 `.codegraph/`，不再把完整符号表复制到 Skill 页面。`SKILL.md` 末尾直接给出 2 行实时查图提示（`skills-seed codegraph query/callers/callees/impact/trace`），并在 `references/code-navigation.md` 提供完整查询说明；在隔离 Git worktree（含 submodule worktree）缺本地 `.codegraph` 时会自动只读回退主仓索引。

## 入口 Skill 应回答什么

单仓外层 `SKILL.md` 让 Agent 快速完成精准检索路由：

1. 改动命中哪个源码目录，以及该模块对应的核心关键词、风险信号与 2 跳直达 `references/modules/<mod>.md` 链接。
2. 是否先受显式命令策略、Rule、Workflow 或仓内权威原文约束。
3. 3 条可执行的按需读取触发条件：改模块读单个 `references/modules/<mod>.md`、新增公共能力先查 `references/business-methods.md`、查调用链/影响面直接跑 `skills-seed codegraph`。
4. 紧凑的分层参考书架入口（`project-spec.md`、`project-overview.md`、`business-methods.md`、`modules.md`、`patterns/*.md`、`idl-contracts.md`、`bindings-summary.md`、`project-docs.md`、`code-navigation.md`）。

工作区根 `SKILL.md` 直接内联子项目快速路由表，单子项目任务可直接跳转对应子仓 `SKILL.md`；如确需让仅扫描工作区根技能目录的 Agent 直接发现子仓技能，可在配置中显式开启 `workspace.expose_child_skills: true`（默认 `false`）。

Rule 与 Workflow 的 `summary`、`route_terms` 仅用于入口导航；规则范围和工作流权限仍以完整资源正文及显式范围为准。

它不应把“当前代码优先”写成可覆盖用户明确约束的笼统规则，也不应把技术服务名或偶然关键词当作稳定业务路由。

## References、Rules 与 Workflows

| 目录 | 内容 | 维护方式 |
|---|---|---|
| `references/` | 经典分层参考目录：`modules/<mod>.md`、`business-methods.md` 与分组详情页、`patterns/*.md`、`modules.md`、`project-overview.md`、`project-spec.md`、`project-docs.md`、`idl-contracts.md`、`bindings-summary.md`、`code-navigation.md`（工作区为 `workspace-overview.md` / `cross-project-rules.md`） | 由本地扫描与学习结果确定性生成 |
| `rules/` | 用户长期约束的投影 | 从 `.skills-seed/rules/` 生成 |
| `workflows/` | 用户维护的任务步骤和关联脚本 | 从 `.skills-seed/workflows/` 生成 |

Agent 使用 references 理解“项目现在如何实现”，使用 rules 理解“哪些边界必须遵守”，使用 workflows 执行“团队要求的任务过程”。三者不能互相替代。

## 如何评审生成质量

评审重点应回到实际开发决策：

- 外层 `SKILL.md` 是否轻量清爽（~3–5KB），前置规则与 3 条条件触发规则是否清晰可执行。
- 强制约束是否来自正确的权威来源，且未被代码观察覆盖。
- 模块知识直达检索表是否能 2 跳直接定位目标 `references/modules/<mod>.md`，能力入口索引是否具备精确 `path:line` 与复用契约。
- 源码主证据占比与参考页微文件率（0.0%）是否健康无退步。
- 生成目录是否只包含有效受管产物，旧版扁平遗留文件是否已自动安全清理，且全部本地链接与标题锚点有效。

生成就绪检查会解析真实 Markdown 链接，并在消解符号链接后确认目标仍位于当前 Skill 根目录内。缺失目标或逃逸根目录的链接会阻止交付；泛型、索引和调用等合法源码表达式不会被当成本地链接。

质量测试与开发维护见 [质量与贡献](Quality-and-Contributing.md)。

---

**下一步：** [Rule 与 Workflow](Rules-and-Workflows.md) - 为生成 Skill 补充明确约束和任务过程。

**相关主题：** [知识维护](Knowledge-Maintenance.md) - 修正已保存知识；[质量与贡献](Quality-and-Contributing.md) - 以真实改动判断交付价值。

**语言：** [English](en/Skills-and-Resources.md)
