# Workspace

默认 `sync` 先用 CodeGraph 本地扫描（优先外置，缺失时用内置 1.6.7 版），零 LLM 极速生成子仓 1 跳 `SKILL.md` + 多主题 `references/`（`entries.md` / `constraints.md` / `architecture.md` 等按需生成）与工作区根 `SKILL.md`（内联子项目快速路由表）。需要语义精炼时使用 `sync --semantic` 或进入子项目运行 `sync --semantic --focus <path>`。详见[学习与同步](Learning-and-Sync.md)。

Workspace 模式适用于一个根目录下管理多个独立 Git 子项目的情况。它不把所有代码混成一个项目，而是保留事实归属：子项目学习自己的代码，根目录负责路由、共享约束和跨项目影响关系。

> **适用场景：** 你的根目录包含多个独立 Git 子项目，且需求需要先判断项目归属和跨项目影响。

## 何时使用

适合：

- 根目录包含多个可独立开发、测试或发布的 Git 子项目。
- 一项需求可能涉及多个项目，需要先判断归属与变更顺序。
- 团队希望每个子项目保留独立的 `.skills-seed` 和最终 Skill。

不适合：只有一个 Git 项目但目录很多的普通单仓；此时应使用项目模式，通过单仓 1 跳 `SKILL.md`、核心目录速览与多主题 `references/` 路由。

## 初始化与管理子项目

在 workspace 根目录初始化并登记子项目：

```bash
skills-seed init --workspace
skills-seed workspace add .
skills-seed sync
```

后续移除不再纳入的子项目登记可使用 `skills-seed workspace remove <project>`（不删除子项目源码）。实际交互和参数以 [命令参考](../COMMANDS.md) 为准。

用 `skills-seed init --workspace --skills-name team-guide` 可命名工作区根 Skill。该名称只作用于根，子项目仍使用各自的默认名或自定义名；根 Skill 的路由会读取子项目配置。若需要自定义子项目名称，先在该子项目执行 `skills-seed init --skills-name backend-guide`，再初始化工作区或添加子项目，已有子项目配置会保留。

## 根技能路由与 `workspace.expose_child_skills`

工作区根 `SKILL.md` 默认直接内联**子项目快速路由表**（包含路径模式、子项目 ID、类型/语言与子项目 `SKILL.md` 相对路径），默认零软链且天然兼容 Windows 与 Git。

如果使用的 Agent 只扫描工作区根技能目录（如根 `.agents/skills/` 或 `.claude/skills/`）而不向下加载子仓 `SKILL.md`，可以在根 `.skills-seed/config.yaml` 中显式开启：

```yaml
workspace:
  expose_child_skills: true
```

开启后，`skills-seed sync` 会在工作区根 `skills.dir` 及 `skills.links` 中为各子项目 Skill 维护受管相对软链（`filepath.Rel`），严格校验目标不越出工作区根目录，绝不覆盖用户真实目录或非受管软链；关闭开关或移除子项目时自动安全清理已登记软链。Windows 未开启开发者模式会自动降级告警而不中断同步；若工作区根仓使用 Git 且包含 Windows 协作者，建议不要提交软链或保持默认 `false`。

## 工作区 CodeGraph 查询与隔离 Worktree 回退

在工作区根目录可通过 `--project <id>` 只读查询指定子项目的 CodeGraph 索引（不会在工作区根建 `.codegraph`）：

```bash
skills-seed codegraph --project api query "HandleOrder"
skills-seed codegraph --project api callers "VerifySig"
```

当工作区本身或其子项目处于隔离 Git worktree（含普通 `git worktree` 与 `git submodule` worktree）且子项目本地缺少 `.codegraph/codegraph.db` 时，`skills-seed codegraph --project <id>` 会自动校验并以绝对只读方式回退查询主工作树对应子项目的索引，`stdout` 保持纯 JSON，`stderr` 输出回退与过期提示。

## 责任划分

| 位置 | 负责内容 |
|---|---|
| Workspace 根 | 内联子项目快速路由表、跨项目关系、根级 Rule 与影响说明 |
| 子项目 | 本项目源码学习、patterns、profile、`.codegraph` 索引和独立 Skill |
| 根级 Rule | 至少明确影响多个子项目，或影响工作区根路径 |
| 单项目 Rule | 仅归该子项目维护，不应错误提升到根级 |

根级 Rule 不会自动成为所有子项目的规则。资源归属必须由用户明确声明，系统不会根据自然语言猜测并扩大作用范围。

## 运行策略

- `workspace.parallelism`（默认 `4`，可被 `SKILLS_SEED_WORKSPACE_PARALLELISM` 或 `sync --project-parallelism` 覆盖）控制子项目并发度；`llm.parallelism` 控制全进程共享的 LLM API 并发上限，两者解耦。
- 跨项目任务先由根 `SKILL.md` 及 `references/workspace-overview.md` 识别受影响项目，再进入子项目 `SKILL.md` 与源码。
- 中断后优先使用 `skills-seed sync --resume` 恢复已有计划与 checkpoint，避免重新扫描无变化子项目。

配置项、恢复策略与根目录状态说明见 [配置与参考](Reference.md) 和 [运行、恢复与排障](Operations.md)。

---

**下一步：** [运行、恢复与排障](Operations.md) - 查看运行归档、状态与日常诊断入口。

**相关主题：** [Rule 与 Workflow](Rules-and-Workflows.md) - 定义子项目或根路径范围；[命令工作台](Command-Workbench.md) - 选择 workspace 子命令。

**语言：** [English](en/Workspace.md)
