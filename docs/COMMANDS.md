# Skills Seed 命令说明

[简体中文](COMMANDS.md) | [English](COMMANDS.EN.md)

本文是完整命令参考。所有命令都支持 `--help` 与 `--no-color`。需要读取 `.skills-seed/config.yaml` 的命令通常需先执行 `skills-seed init`（例外：在隔离 Git worktree 中运行 `skills-seed codegraph` 时，即使本地 `.skills-seed/` 因 `.gitignore` 缺失，仍会自动以绝对只读方式回退读取主工作树配置与索引）。

## 命令总览

| 阶段 | 命令 | 用途 | 常见入口 |
|---|---|---|---|
| 基础信息 | [`skills-seed`](#skills-seed) | 查看全局帮助、版本和模板 hash | `skills-seed --help` |
| 初始化 | [`skills-seed init`](#skills-seed-init) | 初始化单项目或 workspace 根仓 | `skills-seed init --mode project` |
| 凭据管理 | [`skills-seed auth`](#skills-seed-auth) | 配置、检查或清理本机全局 LLM API 凭据 | `skills-seed auth status` |
| Workspace | [`skills-seed workspace`](#skills-seed-workspace) | 添加或移除 workspace 子项目 | `skills-seed workspace add .` |
| 一键同步 | [`skills-seed sync`](#skills-seed-sync) | 增量学习代码并生成 Skills（支持 `--focus`、`--dry-run`、`--semantic`） | `skills-seed sync` |
| 结构查询 | [`skills-seed codegraph`](#skills-seed-codegraph) | 只读查询本地 CodeGraph 符号、调用链与影响面（支持 `--project` 与 worktree 只读回退） | `skills-seed codegraph query "Init"` |
| 规则 | [`skills-seed rule`](#skills-seed-rule) | 添加、更新、查看或移除用户权威规则 | `skills-seed rule show` |
| 工作流 | [`skills-seed workflow`](#skills-seed-workflow) | 添加、更新、查看或移除用户任务工作流 | `skills-seed workflow show` |
| 状态概览 | [`skills-seed status`](#skills-seed-status) | 只读查看模式、子项目、索引、语义基线与模式概况 | `skills-seed status` |
| 重置 | [`skills-seed reset`](#skills-seed-reset) | 重新初始化、按范围重置知识或清理 runtime 目录 | `skills-seed reset --runtime` |
| CLI 更新 | [`skills-seed update`](#skills-seed-update) | 从官方发布资产更新已安装 CLI | `skills-seed update` |
| 帮助 | [`skills-seed help`](#skills-seed-help) | 查看任意命令路径的帮助 | `skills-seed help sync` |

## 常见工作流

| 场景 | 推荐命令顺序 | 说明 |
|---|---|---|
| 初始化单项目 | `skills-seed init --mode project` → `skills-seed sync` | 创建配置、建立 CodeGraph 索引并生成带模块直达检索表的 `SKILL.md` 与分层 `references/` |
| 初始化 workspace | `skills-seed init --workspace` → `skills-seed workspace add .` → `skills-seed sync` | 根仓编排子项目同步，再生成子项目和根仓 Skills（根 `SKILL.md` 内联子项目快速路由表） |
| 配置 LLM 凭据 | `skills-seed auth` → `skills-seed auth status` | 将凭据安全写入本机 `~/.skills-seed/config.yaml`，不写入项目仓库 |
| 日常增量同步 | `skills-seed sync` | 默认零 LLM 极速本地同步，有实际变化时更新 Skills 并安全清理旧版扁平遗留文件 |
| 预览同步范围 | `skills-seed sync --dry-run` | 只读预览变更文件与生成范围，不写入知识库或输出 |
| 语义增量精炼 | `skills-seed sync --semantic --focus internal/service` | 仅对导出签名变化且命中范围的模块执行语义精炼 |
| 隔离 Worktree 查图 | `skills-seed codegraph query "Login"` / `skills-seed codegraph --project api query "Login"` | 本地缺 `.codegraph/codegraph.db` 时自动只读回退主仓索引，`stdout` 纯 JSON，`stderr` 输出回退与过期提示 |
| 检查仓库状态 | `skills-seed status` | 只读查看当前模式、子项目、`.codegraph`、语义基线与已学模式 |
| 维护规则与工作流 | `skills-seed rule --name <名称> --content "<Markdown>"` → `skills-seed sync` | 规则和工作流由用户维护，并同步投影到生成的 Skills |
| 清理临时运行文件 | `skills-seed reset --runtime` | 清理 `.skills-seed/runtime` 下的临时日志与调试输入 |
| 更新已安装 CLI | `skills-seed update` | 下载并校验官方发布二进制；不读取项目状态，也不需要 Go |

<!-- COMMAND_TREE_START -->
## 自动生成命令索引

> 本节与 Cobra command tree 对齐，用于核对命令、子命令和参数默认值；详细场景说明见下方各命令章节。

| 命令 | 摘要 | 子命令 | 参数 |
|---|---|---|---|
| `skills-seed` | 为 AI 助手培育项目技能 | `auth`, `codegraph`, `init`, `reset [all\|patterns\|rules\|workflows\|runtime]...`, `rule`, `status`, `sync`, `update`, `workflow`, `workspace` | `--help, -h` = `false`<br>`--no-color` = `false`<br>`--version, -v` = `false` |
| `skills-seed auth` | 配置和管理本机全局 LLM API 凭据 | `clear`, `set`, `status` | `--help, -h` = `false`<br>`--no-verify` = `false` |
| `skills-seed auth set` | 非交互写入全局 LLM API 凭据与默认参数 | - | `--api-key` = ``<br>`--base-url` = ``<br>`--help, -h` = `false`<br>`--model` = ``<br>`--parallelism` = `0`<br>`--provider` = ``<br>`--reasoning-effort` = ``<br>`--verify` = `false` |
| `skills-seed auth status` | 查看当前生效的 LLM 配置来源与掩码凭据状态 | - | `--help, -h` = `false` |
| `skills-seed auth clear` | 清理本机全局 LLM API 凭据 | - | `--help, -h` = `false` |
| `skills-seed codegraph` | 查询本地代码结构与已有能力（不调用 AI） | `callees <symbol-id>`, `callers <symbol-id>`, `impact <symbol-id>`, `node <symbol-id>`, `query <search-text>`, `trace <from-id> <to-id>` | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph callees <symbol-id>` | 查询指定符号内部调用的所有下游符号 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph callers <symbol-id>` | 查询调用指定符号的所有上游调用方 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph impact <symbol-id>` | 分析修改指定符号可能波及的上下游影响范围 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph node <symbol-id>` | 查看指定符号节点的签名、源码位置与元信息 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph query <search-text>` | 按关键词搜索符号名称、签名与定义位置 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed codegraph trace <from-id> <to-id>` | 追踪两个符号之间的静态调用路径 | - | `--help, -h` = `false`<br>`--project` = `` |
| `skills-seed init` | 初始化 skills-seed 项目 | - | `--base-url` = ``<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--model` = ``<br>`--provider` = ``<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--skills-name` = ``<br>`--workspace` = `false`<br>`--yes, -y` = `false` |
| `skills-seed reset [all\|patterns\|rules\|workflows\|runtime]...` | 备份并重置 skills-seed 初始化状态 | - | `--dry-run` = `false`<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--runtime` = `false`<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--workspace` = `false` |
| `skills-seed rule` | 管理用户权威规则 | `remove <rule-id>`, `show [rule-id]` | `--child` = ``<br>`--content` = ``<br>`--file` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false`<br>`--path` = `[]`<br>`--project` = `[]` |
| `skills-seed rule remove <rule-id>` | 移除指定用户权威规则 | - | `--child` = ``<br>`--help, -h` = `false` |
| `skills-seed rule show [rule-id]` | 查看已有规则的范围或完整原文 | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed status` | 查看项目或工作区状态概览 | - | `--help, -h` = `false` |
| `skills-seed sync` | 一键同步 skills | - | `--context-path` = `[]`<br>`--context` = ``<br>`--dry-run` = `false`<br>`--focus, -f` = `[]`<br>`--help, -h` = `false`<br>`--local-only` = `false`<br>`--project-parallelism` = `0`<br>`--restart` = `false`<br>`--resume` = `false`<br>`--semantic` = `false` |
| `skills-seed update` | 从官方发布资产更新 Skills Seed | - | `--help, -h` = `false`<br>`--version` = `latest` |
| `skills-seed workflow` | 管理用户工作流 | `remove <workflow-id>`, `show [workflow-id]` | `--child` = ``<br>`--content` = ``<br>`--file` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false` |
| `skills-seed workflow remove <workflow-id>` | 移除指定用户工作流 | - | `--child` = ``<br>`--help, -h` = `false` |
| `skills-seed workflow show [workflow-id]` | 查看已有工作流的摘要或完整详情 | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed workspace` | 管理工作区子项目 | `add .\|project-id-or-path...`, `remove <project-id-or-path>...` | `--help, -h` = `false` |
| `skills-seed workspace add .\|project-id-or-path...` | 向工作区添加子项目 | - | `--help, -h` = `false` |
| `skills-seed workspace remove <project-id-or-path>...` | 从工作区移除子项目登记 | - | `--help, -h` = `false` |
<!-- COMMAND_TREE_END -->

## 顶层命令

### `skills-seed`

根命令，支持 `--help` / `-h`、`--no-color` 与 `--version` / `-v`（输出版本号及内置模板 SHA-256 指纹）。

### `skills-seed init`

在 Git 仓库根目录初始化 `.skills-seed/`、默认配置与项目上下文模板；支持 `--mode project|workspace`、`--workspace`、`--provider`、`--model`、`--base-url`、`--skills-dir`、`--link`、`--skills-name`、`--locale`、`--skills-locale`、`--yes`。

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale zh-CN
skills-seed init --workspace --provider anthropic --locale zh-CN
```

### `skills-seed auth`

管理本机全局 LLM API 凭据（存储于 `~/.skills-seed/config.yaml`，不写入项目仓库）：

- `skills-seed auth`：交互式向导配置 Provider、Model、Base URL 与 API Key（默认探测连通性，可用 `--no-verify` 跳过）。
- `skills-seed auth set`：非交互方式写入凭据与默认参数（`--provider`、`--api-key`、`--base-url`、`--model`、`--parallelism`、`--reasoning-effort`、`--verify`）。
- `skills-seed auth status`：只读查看当前生效配置来源（环境变量 / 项目覆盖 / 全局默认）与脱敏后的凭据状态。
- `skills-seed auth clear`：清理本机全局凭据。

### `skills-seed workspace`

在 workspace 模式根仓中管理子项目登记：

- `skills-seed workspace add .` 或 `skills-seed workspace add <project...>`：发现并纳入子项目。
- `skills-seed workspace remove <project...>`：从工作区配置移除指定子项目登记（不删除子项目源码目录）。

### `skills-seed sync`

统一同步入口，自动完成 CodeGraph 本地扫描、可选增量语义精炼与分层 Skills 渲染输出（单仓生成轻量清爽的外层 `SKILL.md`——含 3 条按需条件触发规则、模块知识直达检索表、紧凑参考书架与 2 行 `codegraph` 查询提示——以及按需分层 `references/`：`modules/<mod>.md`、`business-methods.md` 与分组详情页、`patterns/*.md`、`modules.md`、`project-overview.md`、`project-spec.md`、`project-docs.md`、`idl-contracts.md`、`bindings-summary.md`、`code-navigation.md`，升级同步时自动安全清理旧版扁平遗留文件；工作区根 `SKILL.md` 内联子项目快速路由表，并在显式开启 `workspace.expose_child_skills: true` 时维护子仓技能的受管相对软链）：

- `--dry-run`：只读预览本次变更文件与生成范围，不写入任何持久化状态或输出文件。
- `--focus, -f`：仅同步指定相对路径下的文件或目录（可重复传入）。
- `--local-only` / `--semantic`：显式覆盖配置中的 `semantic.mode`（默认零 LLM 本地同步或签名级增量语义精炼）。
- `--project-parallelism`：临时覆盖工作区并发处理子项目数（优先级高于 `SKILLS_SEED_WORKSPACE_PARALLELISM` 与配置项 `workspace.parallelism`）。
- `--resume` / `--restart`：显式恢复未完成断点或放弃断点全量重扫。
- `--context` / `--context-path`：为本次运行附加一次性背景说明。

### `skills-seed codegraph`

提供确定性本地只读代码图查询子命令，不调用任何外部 AI：

- `query <search-text>`：按关键词搜索符号名称、签名与定义位置。
- `node <symbol-id>`：查看指定符号节点的签名、源码位置与元信息。
- `callers <symbol-id>`：查询调用指定符号的上游调用方。
- `callees <symbol-id>`：查询指定符号内部调用的下游符号。
- `impact <symbol-id>`：分析修改指定符号的传递影响范围。
- `trace <from-id> <to-id>`：追踪两个符号之间的静态调用链路。
- `--project <id>`：工作区模式下指定目标子项目 ID 或相对路径（单项目模式下传入会报错，工作区模式下未传会列出可选子项目）。

**隔离 Git Worktree 主仓索引自动只读回退**：

- 当目标目录缺少本地 `.codegraph/codegraph.db` 且属于隔离 Git linked worktree（同时兼容普通 `git worktree`、`git -C <submodule> worktree add` 直接 submodule worktree，以及 superproject worktree 内检出的 submodule）时，`skills-seed codegraph` 会自动通过 `git worktree list --porcelain` / `git rev-parse --git-common-dir` / `core.worktree` / `--show-superproject-working-tree` 严谨推导并验证主工作树，以**绝对只读**方式回退查询主仓的 `.codegraph/codegraph.db`（即使当前 worktree 因 `.gitignore` 缺少 `.skills-seed/` 也可直接回退）。
- **安全与只读隔离边界**：严格校验主工作树合法、非当前目录本身、无符号链接逃逸，且主仓 `.codegraph` 为常规目录、`codegraph.db` 及伴随 `-wal`/`-shm`/`-journal` 为常规文件；回退期间 Go 侧与 `bridge.cjs` 均不建目录、不写锁文件、不写 `.gitignore`、不执行 `sync`/`compact`/schema 升级或删库（遇到锁、损坏或旧 schema 仅只读报错，绝不触碰主仓文件）。若主仓也未建索引，则明确报错提示运行 `skills-seed sync`，绝不在 worktree 隐式建库。
- **输出契约**：`stdout` 始终保持纯 JSON 零污染；`stderr` 输出带 i18n 的回退提示（标明主仓索引路径；若当前 worktree 与主仓 `HEAD` 分叉或存在未提交变更，则附简洁过期提醒及刷新命令 `skills-seed sync`）。

```bash
# 单仓或隔离 worktree 中直接查询
skills-seed codegraph query "HandleLogin"

# 工作区（含工作区 worktree / submodule worktree）按子项目查询
skills-seed codegraph --project api callers "ValidateCredentials"
```

### `skills-seed rule`

添加、更新、查看或移除用户维护的权威规则；支持 `--file` 从文件读取正文、使用 `skills-seed rule show [rule-id]` 查看规则列表或全文、使用 `skills-seed rule remove <rule-id>` 移除规则。

### `skills-seed workflow`

添加、更新、查看或移除用户维护的任务工作流；支持 `--file` 从文件读取正文、使用 `skills-seed workflow show [workflow-id]` 查看摘要或全文、使用 `skills-seed workflow remove <workflow-id>` 移除工作流。

### `skills-seed status`

只读展示当前项目或工作区的模式、根目录与输出配置、手工维护的规则/工作流数量、`.codegraph` 索引状态、`semantic-baseline.json` 语义基线、已学模式统计以及 workspace 子项目状态。

### `skills-seed reset`

支持三种重置方式：

- `skills-seed reset --runtime` 或 `skills-seed reset runtime`（可搭配 `--dry-run`）：清理 `.skills-seed/runtime` 临时运行目录。
- `skills-seed reset all|patterns|rules|workflows`：按范围备份并重置可重新学习的知识，保留配置与手工 Context。
- `skills-seed reset`（不带范围）：将现有 `.skills-seed` 备份至 `.skills-seed.backup/<timestamp>` 并重新初始化。

### `skills-seed update`

从官方 GitHub Release 下载、校验并更新本地 `skills-seed` 可执行文件（默认 `--version latest`）。

### `skills-seed help`

查看任意命令或子命令的详细帮助，例如 `skills-seed help sync`、`skills-seed help codegraph`。
