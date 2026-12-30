<div align="center">

# Skills Seed

**让 AI Agent 先理解项目规则，再开始改代码。**

[![CI](https://img.shields.io/github/actions/workflow/status/silaswei-io/skills-seed/ci.yml?branch=main&label=ci&logo=github&style=flat-square)](https://github.com/silaswei-io/skills-seed/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/silaswei-io/skills-seed?style=flat-square)](https://github.com/silaswei-io/skills-seed/releases/latest)
[![Go Version](https://img.shields.io/github/go-mod/go-version/silaswei-io/skills-seed?style=flat-square)](go.mod)
[![License](https://img.shields.io/github/license/silaswei-io/skills-seed?style=flat-square)](LICENSE)

[简体中文](README.md) · [English](README.en.md)

[Wiki](docs/wiki/Home.md) · [快速开始](docs/wiki/Getting-Started.md) · [命令参考](docs/COMMANDS.md) · [配置参考](docs/CONFIGURATION.md)

</div>

默认 `sync` 先用 CodeGraph 本地扫描（优先外置，缺失时用内置 1.6.7 版），零 LLM 极速同步并生成「轻量清爽外层 `SKILL.md`（含模块知识直达检索表 + 3 条条件触发规则）+ 经典分层按需 `references/`（`modules/<mod>.md`、`business-methods.md`、`patterns/*.md`、`project-overview.md`、`project-spec.md`、`code-navigation.md` 等）」产物（升级同步时自动安全回收旧版扁平遗留文件）；需要签名级增量语义精炼时使用 `skills-seed sync --semantic` 或 `skills-seed sync --semantic --focus <path>`。支持 `skills-seed codegraph` 实时只读结构查询，并在隔离 Git worktree（含 submodule worktree）缺本地索引时自动只读回退主仓索引。也可用 `skills-seed sync --dry-run` 只读预览变更范围，用 `skills-seed status` 查看索引、语义基线与已学模式概况。详见[学习与同步](docs/wiki/Learning-and-Sync.md)。

Skills Seed 面向已有代码库。它将用户维护的项目约束、当前源码和可验证的项目知识组织为本地 Skills，让 Claude Code、Codex 等 Agent 在改动前理解规则、模块归属、可复用能力和影响边界。

它不是远端知识库，也不替代代码审查、测试或项目负责人判断。学习结果、用户规则、运行归档和生成产物默认保留在项目本地，可审阅、可更新、可提交。

## 快速开始

在 Git 项目根目录执行：

```bash
cd your-project
skills-seed init
skills-seed sync
```

初始化时可用 `skills-seed init --skills-name team-guide` 自定义 Skill 名称；不指定则按项目名生成。

先从[最新发布](https://github.com/silaswei-io/skills-seed/releases/latest)下载当前系统和架构对应的二进制，将其放入 `PATH` 后再执行以上命令。`init` 设置项目模式、LLM 提供商与 Skills 输出目录/软链；`sync` 学习当前代码并刷新生成的 Skills。后续可执行 `skills-seed update` 自动下载并校验官方发布，不需要 Go。完整前置条件、结果验证、单项目与 workspace 选择见 [快速开始 Wiki](docs/wiki/Getting-Started.md)。

## 它提供什么

- **明确规则优先**：团队用 Rule 保存不可从源码推导的强制约束和命令边界。
- **证据化项目知识**：从当前代码、结构和变更证据中沉淀模块地图、能力入口和可复用模式。
- **轻量 RAG 检索路由 + 分层按需 Skills**：外层 `SKILL.md` 保持 ~3–5KB 清爽体量，前置命令边界、规则/工作流与 3 条条件触发规则，内嵌「模块知识直达检索表」2 跳直达单个 `references/modules/<mod>.md`，下方收口分层参考书架（`business-methods.md`、`patterns/*.md`、`modules.md`、`project-overview.md`、`project-spec.md`、`project-docs.md`、`idl-contracts.md`、`bindings-summary.md`、`code-navigation.md`）与 `codegraph` 实时查询提示。
- **隔离 Worktree 只读图查询**：`skills-seed codegraph` 在普通 Git worktree 与 submodule worktree 缺本地 `.codegraph` 时，自动绝对只读回退查询主仓索引，保持 `stdout` 纯 JSON 并在 `stderr` 输出过期提醒。
- **持续同步与平滑升级**：增量学习、焦点精炼与旧版扁平遗留文件自动安全回收让知识随项目演进更新。
- **Workspace 路由**：根 `SKILL.md` 内联子项目快速路由表，子项目保留独立知识与产物；可选 `workspace.expose_child_skills` 按需以受管相对软链向根技能目录暴露子仓技能。

## 文档

| 需要解决的问题 | 阅读 |
|---|---|
| 第一次初始化、日常同步、恢复与排障 | [Wiki](docs/wiki/Home.md) |
| 所有命令和参数 | [命令参考](docs/COMMANDS.md) |
| 配置字段、默认值和运行时目录 | [配置参考](docs/CONFIGURATION.md) |
| 真实项目的生成效果 | [Medusa Demo 案例](docs/MEDUSA_DEMO_CASE.md) |
| 产品验收边界与维护者约束 | [最终目标](docs/ULTIMATE_GOAL.md) |
| 版本变化 | [更新日志](CHANGELOG.md) |
| 参与开发 | [Contributing](CONTRIBUTING.md) |

各文档的唯一职责与维护约定见 [Wiki 源说明](docs/wiki/README.md)。

## 开发

```bash
make build
go test ./...
go vet ./...
staticcheck ./...
```

---

<div align="center">

基于 [MIT License](LICENSE) 发布。

</div>
