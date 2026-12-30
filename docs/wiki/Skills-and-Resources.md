# Skills 与资源

默认 `sync` 先用 CodeGraph 本地扫描（优先外置，缺失时用内置 1.6.7 版），零 LLM 极速生成「1 跳高密度 `SKILL.md` + 按单一主题拆分的多页 `references/`」精简产物，并在升级同步时自动回收历史碎片与过渡态旧 `reference.md`。需要签名级语义精炼时使用 `sync --semantic` 或 `sync --semantic --focus <path>`。详见[学习与同步](Learning-and-Sync.md)。

> **适用场景：** 你需要理解生成目录的职责、评审入口 Skill，或区分 references、rules 与 workflows。

## 生成产物的职责

生成的 Skill 采用「1 跳高密度入口 + 最多 2 跳单一主题按需参考」的精简结构，避免 30–50 个深层碎片页拖慢 Agent 导航（无内容或体量不足独立成页的主题不生成微文件，短内容自动无损内联回 `SKILL.md`）：

### 单仓典型结构

```text
<project>-dev/
├── SKILL.md                     # 1 跳高密度入口：触发词、前置规则/工作流、项目定位、核心目录速览、Top 15 复用入口、Top 8 高风险边界与 codegraph 查图提示
├── references/
│   ├── entries.md               # 按需：其余复用能力入口清单 + 全部入口完整契约（签名、前置条件、返回语义）
│   ├── constraints.md           # 按需：全部业务约束、高风险边界与分类模式（含源码锚点、硬约束规则与反例）
│   ├── architecture.md          # 按需：权威规范与同步覆盖 + 架构与依赖摘要 + 仓内工程与测试文档
│   ├── idl-contracts.md         # 可选：存在 protobuf / OpenAPI / GraphQL 契约时生成
│   └── bindings-summary.md      # 可选：存在生成绑定文件时生成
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

实际目录会随项目模式、IDL/绑定文件、已有知识和用户资源变化。从旧版升级执行 `skills-seed sync` 时，无论是否存在 `.skills-seed/cache/generated-skills/<target>/manifest.json` 清单（含新鲜克隆、CI 或 `reset` 后场景），系统都会自动回收历史深层碎片文件（如旧版 `project-overview.md`、`project-spec.md`、`modules/`、`business-methods/`、`code-navigation.md`、`patterns/`）、过渡态旧 `reference.md`（经指纹核验）及空目录，同时严格保护用户自定义文件与符号链接边界。

CodeGraph 的结构事实保存在 `.codegraph/`，不再把完整符号表复制到 Skill 页面。`SKILL.md` 直接给出 2 行实时查图提示（`skills-seed codegraph query/callers/callees/impact/trace`），在隔离 Git worktree（含 submodule worktree）缺本地 `.codegraph` 时会自动只读回退主仓索引。

## 入口 Skill 应回答什么

单仓 `SKILL.md` 让 Agent 仅 1 跳即可判断：

1. 当前任务属于哪个核心目录、模块或高价值复用入口（附精确 `path:line` 与“何时复用 / 禁另写”）。
2. 是否先受显式命令策略、Rule、Workflow 或仓内权威原文约束。
3. 改动触及哪些 Top 高风险边界与保护条件。
4. 何时需要下钻读取 `references/entries.md`、`references/constraints.md`、`references/architecture.md`、`references/idl-contracts.md`、`references/bindings-summary.md` 或直接调用 `skills-seed codegraph` 做静态调用链查询。

工作区根 `SKILL.md` 直接内联子项目快速路由表，单子项目任务可直接跳转对应子仓 `SKILL.md`；如确需让仅扫描工作区根技能目录的 Agent 直接发现子仓技能，可在配置中显式开启 `workspace.expose_child_skills: true`（默认 `false`）。

Rule 与 Workflow 的 `summary`、`route_terms` 仅用于入口导航；规则范围和工作流权限仍以完整资源正文及显式范围为准。

它不应把“当前代码优先”写成可覆盖用户明确约束的笼统规则，也不应把技术服务名或偶然关键词当作稳定业务路由。

## References、Rules 与 Workflows

| 目录 | 内容 | 维护方式 |
|---|---|---|
| `references/` | 按单一主题拆分的 `entries.md` / `constraints.md` / `architecture.md` 及可选 `idl-contracts.md` / `bindings-summary.md`（工作区为 `workspace-overview.md` / `cross-project-rules.md`） | 由本地扫描与学习结果确定性生成 |
| `rules/` | 用户长期约束的投影 | 从 `.skills-seed/rules/` 生成 |
| `workflows/` | 用户维护的任务步骤和关联脚本 | 从 `.skills-seed/workflows/` 生成 |

Agent 使用 references 理解“项目现在如何实现”，使用 rules 理解“哪些边界必须遵守”，使用 workflows 执行“团队要求的任务过程”。三者不能互相替代。

## 如何评审生成质量

评审重点应回到实际开发决策：

- 入口是否 1 跳就能覆盖需求、排障、契约、配置、边界和验证任务。
- 强制约束是否来自正确的权威来源，且未被代码观察覆盖。
- 内联复用入口是否具备精确 `path:line` 与清晰的复用/禁另写指引。
- 高风险边界是否带精确源码锚点，完整约束与模式明细能否在 `references/constraints.md` 直达检索，且参考页微文件占比保持 0.0%。
- 生成目录是否只包含有效受管产物，旧碎片是否已自动回收，且全部本地链接有效。

生成就绪检查会解析真实 Markdown 链接，并在消解符号链接后确认目标仍位于当前 Skill 根目录内。缺失目标或逃逸根目录的链接会阻止交付；泛型、索引和调用等合法源码表达式不会被当成本地链接。

质量测试与开发维护见 [质量与贡献](Quality-and-Contributing.md)。

---

**下一步：** [Rule 与 Workflow](Rules-and-Workflows.md) - 为生成 Skill 补充明确约束和任务过程。

**相关主题：** [知识维护](Knowledge-Maintenance.md) - 修正已保存知识；[质量与贡献](Quality-and-Contributing.md) - 以真实改动判断交付价值。

**语言：** [English](en/Skills-and-Resources.md)
