# Skills Seed 命令说明

[简体中文](COMMANDS.md) | [English](COMMANDS.EN.md)

本文是完整命令参考。所有命令都支持 `--help`。需要读取 `.skills-seed/config.yaml` 的命令必须先执行 `skills-seed init`。

## 命令总览

| 阶段 | 命令 | 用途 | 常见入口 |
|---|---|---|---|
| 基础信息 | [`skills-seed`](#skills-seed) | 查看全局帮助、版本和模板 hash | `skills-seed --help` |
| 初始化 | [`skills-seed init`](#skills-seed-init) | 初始化单项目或 workspace 根仓 | `skills-seed init --mode project` |
| Workspace | [`skills-seed workspace`](#skills-seed-workspace) | 添加或管理 workspace 子项目 | `skills-seed workspace add .` |
| 一键同步 | [`skills-seed sync`](#skills-seed-sync) | 增量学习代码并生成 skills（支持 `--focus`、`--dry-run`、`--semantic`） | `skills-seed sync` |
| 结构查询 | [`skills-seed codegraph`](#skills-seed-codegraph) | 只读查询本地 CodeGraph 符号、调用链与影响面 | `skills-seed codegraph query "Init"` |
| 规则 | [`skills-seed rule`](#skills-seed-rule) | 添加、更新或查看用户权威规则 | `skills-seed rule show` |
| 工作流 | [`skills-seed workflow`](#skills-seed-workflow) | 添加、更新或查看用户任务工作流 | `skills-seed workflow show` |
| 状态概览 | [`skills-seed status`](#skills-seed-status) | 只读查看模式、子项目、索引、语义基线与模式概况 | `skills-seed status` |
| 重置 | [`skills-seed reset`](#skills-seed-reset) | 重新初始化、按范围重置知识或清理 runtime 目录 | `skills-seed reset --runtime` |
| CLI 更新 | [`skills-seed update`](#skills-seed-update) | 从官方发布资产更新已安装 CLI | `skills-seed update` |
| 帮助 | [`skills-seed help`](#skills-seed-help) | 查看任意命令路径的帮助 | `skills-seed help sync` |

## 常见工作流

| 场景 | 推荐命令顺序 | 说明 |
|---|---|---|
| 初始化单项目 | `skills-seed init --mode project` → `skills-seed sync` | 创建配置、建立 CodeGraph 索引并生成 skills |
| 初始化 workspace | `skills-seed init --workspace` → `skills-seed workspace add .` → `skills-seed sync` | 根仓编排子项目同步，再生成子项目和根仓 skills |
| 日常增量同步 | `skills-seed sync` | 默认极速本地同步，有实际变化时更新 skills |
| 预览同步范围 | `skills-seed sync --dry-run` | 只读预览变更文件与生成范围，不写入知识库或输出 |
| 语义增量精炼 | `skills-seed sync --semantic --focus internal/service` | 仅对导出签名变化且命中范围的模块执行语义学习 |
| 检查仓库状态 | `skills-seed status` | 只读查看当前模式、子项目、`.codegraph`、语义基线与已学模式 |
| 维护规则与工作流 | `skills-seed rule --name <名称> --content "<Markdown>"` → `skills-seed sync` | 规则和工作流由用户维护，并同步投影到生成的 skills |
| 清理临时运行文件 | `skills-seed reset --runtime` | 清理 `.skills-seed/runtime` 下的临时日志与调试输入 |
| 更新已安装 CLI | `skills-seed update` | 下载并校验官方发布二进制；不读取项目状态，也不需要 Go |

<!-- COMMAND_TREE_START -->
## 自动生成命令索引

> 本节由 Cobra command tree 生成，用于校验命令、子命令和参数默认值是否与 CLI 实现一致；详细场景说明仍以各命令章节为准。

| 命令 | 摘要 | 子命令 | 参数 |
|---|---|---|---|
| `skills-seed` | 为 AI 助手培育项目技能 | `codegraph`, `init`, `reset [all\|patterns\|rules\|workflows\|runtime]...`, `rule`, `status`, `sync`, `update`, `workflow`, `workspace` | `--help, -h` = `false`<br>`--version, -v` = `false` |
| `skills-seed codegraph` | 查询本地代码结构与已有能力（不调用 AI） | `callees <symbol-id>`, `callers <symbol-id>`, `impact <symbol-id>`, `node <symbol-id>`, `query <search-text>`, `trace <from-id> <to-id>` | `--help, -h` = `false` |
| `skills-seed codegraph callees <symbol-id>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed codegraph callers <symbol-id>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed codegraph impact <symbol-id>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed codegraph node <symbol-id>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed codegraph query <search-text>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed codegraph trace <from-id> <to-id>` | 查询本地代码结构与已有能力（不调用 AI） | - | `--help, -h` = `false` |
| `skills-seed init` | 初始化 skills-seed 项目 | - | `--base-url` = ``<br>`--help, -h` = `false`<br>`--link` = `[]`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--model` = ``<br>`--provider` = ``<br>`--skills-dir` = ``<br>`--skills-locale` = ``<br>`--skills-name` = ``<br>`--workspace` = `false`<br>`--yes, -y` = `false` |
| `skills-seed reset [all\|patterns\|rules\|workflows\|runtime]...` | 备份并重置 skills-seed 初始化状态 | - | `--dry-run` = `false`<br>`--help, -h` = `false`<br>`--locale, -l` = ``<br>`--mode` = `project`<br>`--runtime` = `false`<br>`--skills-locale` = ``<br>`--workspace` = `false` |
| `skills-seed rule` | 管理用户权威规则 | `show [rule-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false`<br>`--path` = `[]`<br>`--project` = `[]` |
| `skills-seed rule show [rule-id]` | 查看已有规则的范围或完整原文 | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed status` | 查看项目或工作区状态概览 | - | `--help, -h` = `false` |
| `skills-seed sync` | 一键同步 skills | - | `--context-path` = `[]`<br>`--context` = ``<br>`--dry-run` = `false`<br>`--focus, -f` = `[]`<br>`--help, -h` = `false`<br>`--local-only` = `false`<br>`--restart` = `false`<br>`--resume` = `false`<br>`--semantic` = `false` |
| `skills-seed update` | 从官方发布资产更新 Skills Seed | - | `--help, -h` = `false`<br>`--version` = `latest` |
| `skills-seed workflow` | 管理用户工作流 | `show [workflow-id]` | `--child` = ``<br>`--content` = ``<br>`--help, -h` = `false`<br>`--name` = ``<br>`--overwrite` = `false` |
| `skills-seed workflow show [workflow-id]` | 查看已有工作流的摘要或完整详情 | - | `--child` = ``<br>`--format` = `table`<br>`--help, -h` = `false` |
| `skills-seed workspace` | 管理工作区子项目 | `add .\|project-id-or-path...` | `--help, -h` = `false` |
| `skills-seed workspace add .\|project-id-or-path...` | 向工作区添加子项目 | - | `--help, -h` = `false` |
<!-- COMMAND_TREE_END -->

## 顶层命令

### `skills-seed`

根命令，支持 `--help` / `-h` 与 `--version` / `-v`（输出版本号及内置模板 SHA-256 指纹）。

### `skills-seed init`

在 Git 仓库根目录初始化 `.skills-seed/`、默认配置与项目上下文模板；支持 `--mode project|workspace`、`--workspace`、`--provider`、`--model`、`--base-url`、`--skills-dir`、`--link`、`--skills-name`、`--locale`、`--skills-locale`、`--yes`。

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale zh-CN
skills-seed init --workspace --provider anthropic --locale zh-CN
```

### `skills-seed workspace`

在 workspace 模式根仓中通过 `skills-seed workspace add .` 或 `skills-seed workspace add <project...>` 发现并纳入子项目。

### `skills-seed sync`

统一同步入口，自动完成 CodeGraph 本地扫描、可选增量语义精炼与 Skills 渲染输出：

- `--dry-run`：只读预览本次变更文件与生成范围，不写入任何持久化状态或输出文件。
- `--focus, -f`：仅同步指定相对路径下的文件或目录（可重复传入）。
- `--local-only` / `--semantic`：显式覆盖配置中的 `semantic.mode`（本地零 Agent 同步或签名级增量语义精炼）。
- `--resume` / `--restart`：显式恢复未完成断点或放弃断点全量重扫。
- `--context` / `--context-path`：为本次运行附加一次性背景说明。

### `skills-seed codegraph`

提供本地只读代码图查询子命令：`query <search-text>`、`node <symbol-id>`、`callers <symbol-id>`、`callees <symbol-id>`、`impact <symbol-id>`、`trace <from-id> <to-id>`。

### `skills-seed rule`

添加、更新或查看用户维护的权威规则；使用 `skills-seed rule show [rule-id]` 查看规则列表或全文。

### `skills-seed workflow`

添加、更新或查看用户维护的任务工作流；使用 `skills-seed workflow show [workflow-id]` 查看工作流列表或全文。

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

查看任意命令或子命令的详细帮助，例如 `skills-seed help sync`。
