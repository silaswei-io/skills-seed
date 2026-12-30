# 命令工作台

> **适用场景：** 你已知道要达成的结果，但需要选择正确的主命令和子命令。精确参数、默认值与完整示例始终以 [命令参考](../COMMANDS.md) 为准。

## 先按目标选择

| 目标 | 首选命令 | 是否调用 LLM | 是否修改长期状态 |
|---|---|---:|---:|
| 首次接入一个项目 | `init` → `sync` | 否（`--semantic` 时是） | 是 |
| 管理 LLM API 凭据 | `auth` / `auth status` | 否 | 写入本机全局凭据 |
| 预览本轮变更与生成范围 | `sync --dry-run` | 否 | 否 |
| 更新知识并生成 Skills | `sync` / `sync --semantic` | 视模式而定 | 是 |
| 查询本地或隔离 Worktree 代码图谱 | `codegraph query/node/callers/callees/impact/trace` | 否 | 否（worktree 回退绝对只读） |
| 查看索引与已学模式状态 | `status` | 否 | 否 |
| 维护团队约束或任务过程 | `rule ...`、`workflow ...` | 写入时可选 | 是 |
| 恢复、重置或升级 | `sync --resume`、`reset ...`、`update` | 视命令而定 | 是 |

## 初始化、学习与生成

| 命令 | 何时使用 | 常用形式 | 后续动作 |
|---|---|---|---|
| `skills-seed` / `help` | 查询版本或命令帮助 | `skills-seed help sync` | 按帮助确认参数 |
| `init` | 首次初始化单项目或工作区根 | `skills-seed init --mode project` | 执行 `sync` |
| `auth` | 配置、查看或清理本机全局 LLM API 凭据 | `skills-seed auth status` | 运行 `sync --semantic`、`rule` 或 `workflow` |
| `workspace add` / `remove` | 为 workspace 登记或移除子项目 | `skills-seed workspace add .` | 在根目录执行 `sync` |
| `sync --dry-run` | 同步前确认文件范围与产物状态 | `skills-seed sync --dry-run --focus <path>` | 修正过滤或继续同步 |
| `sync` | 日常完整更新（默认零 LLM 生成 1 跳 `SKILL.md` + 多主题 `references/` 并回收旧碎片与过渡态 `reference.md`，可选 `--semantic`） | `skills-seed sync` | 查看生成目录与 `status` |

`--context` 和 `--context-path` 只补充当前一次同步的背景，不会保存为 Rule、Workflow 或 Pattern。需要长期生效的约束或过程，应分别使用 Rule 和 Workflow。

## 状态与代码图谱查询

| 命令 | 何时使用 | 常用形式 | 影响 |
|---|---|---|---|
| `status` | 查看索引、语义基线、已学模式与工作区概况 | `skills-seed status` | 只读 |
| `codegraph query` | 检索本地符号定义 | `skills-seed codegraph query <name>` | 只读（`stdout` 纯 JSON） |
| `codegraph node` | 查看单个符号节点签名、行号与导出属性 | `skills-seed codegraph node <symbol-id>` | 只读（`stdout` 纯 JSON） |
| `codegraph callers` / `callees` | 查看上游调用方与下游被调用方 | `skills-seed codegraph callers <symbol-id>` | 只读（`stdout` 纯 JSON） |
| `codegraph trace` / `impact` | 追踪调用链或变更影响面 | `skills-seed codegraph impact <symbol-id>` | 只读（`stdout` 纯 JSON） |
| `codegraph --project <id> ...` | 工作区模式下查询指定子项目 | `skills-seed codegraph --project api query <name>` | 只读（不建根 `.codegraph`） |

在隔离 Git worktree（含普通 `git worktree` 与 `git submodule` worktree）中缺少本地 `.codegraph/codegraph.db` 时，`codegraph` 全部 6 个子命令及 `--project` 都会自动以绝对只读方式回退查询主工作树索引，`stdout` 保持纯 JSON，`stderr` 输出回退提示（若 HEAD 分叉或存在未提交脏文件，附过期提醒及 `skills-seed sync` 刷新命令）。

如果已学模式因源码变化而过时，通过 `skills-seed sync`（或 `skills-seed sync --semantic`）重新同步刷新，而不是手动编辑生成目录。

## Rule 与 Workflow

| 命令 | 何时使用 | 常用形式 | 关键边界 |
|---|---|---|---|
| `rule` | 新增或增量优化长期强制约束 | `skills-seed rule --name <name> --content "<约束>"` | 同名默认合并优化；`--overwrite` 才完整替换 |
| `rule show` / `remove` | 查看或移除已有规则 | `skills-seed rule show <id> --format json` | `show` 只读；移除后需 `sync` |
| `workflow` | 新增或增量优化任务过程 | `skills-seed workflow --name <name> --content "<过程>"` | 同名默认合并优化；冲突保留待确认项 |
| `workflow show` / `remove` | 查看或移除已有工作流 | `skills-seed workflow show <id> --format json` | `show` 只读；移除后需 `sync` |

在 workspace 根目录，Rule 的 `--child`、`--project`、`--path` 必须表达真实、明确的影响范围；不要让工具或 Agent 从描述猜测范围。Rule 或 Workflow 变更后均需执行 `skills-seed sync`，详情见 [知识维护](Knowledge-Maintenance.md)。

## 恢复、重置与升级

| 命令 | 何时使用 | 常用形式 | 风险边界 |
|---|---|---|---|
| `update` | 更新已安装 CLI | `skills-seed update` | 通过 GitHub Releases 下载并校验；不读取项目状态且不需要 Go |
| `sync --resume` | 从可恢复 checkpoint 继续 | `skills-seed sync --resume` | 优先于重新开始 |
| `sync --restart` | 明确丢弃本次恢复状态并重来 | `skills-seed sync --restart` | 仅用于状态不兼容或输入已失真 |
| `reset --runtime` | 清理临时运行日志与调试归档 | `skills-seed reset --runtime --dry-run` | 不影响持久化知识与配置 |
| `reset all` | 丢弃全部可重置知识后重新学习 | `skills-seed reset all` | 保留配置、Context 和生成输出；资源会进入备份目录 |
| `reset patterns ...` | 只丢弃指定知识 | `skills-seed reset patterns rules` | 可组合 patterns、rules、workflows；patterns 会连带清理学习状态 |
| `reset` | 备份后重置整个初始化状态或切换模式 | `skills-seed reset --mode project` | 会移动旧 `.skills-seed` 至备份目录 |

选择性重置完成后立即执行 `skills-seed sync`。学习中断或模式质量异常时，先看 [学习失败与人工修正](Learning-Failures-and-Manual-Repair.md)。

`update` 使用系统 `HTTPS_PROXY`、`HTTP_PROXY`、`NO_PROXY` 环境变量访问 GitHub Releases。下载阶段会显示已下载大小、总大小和百分比；每个网络请求最多等待 2 分钟。如果停在某个阶段后报错，先检查对应网络连接或代理，再重试。

---

**下一步：** [知识维护](Knowledge-Maintenance.md) - 按 Pattern、Rule、Workflow 和画像的事实源修正知识。

**相关主题：** [学习与同步](Learning-and-Sync.md) - 理解学习阶段；[学习失败与人工修正](Learning-Failures-and-Manual-Repair.md) - 选择续跑、重来或 reset。

**语言：** [English](en/Command-Workbench.md)
