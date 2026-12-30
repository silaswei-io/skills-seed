# 快速开始

默认 `sync` 先用 CodeGraph 本地扫描（优先外置，缺失时用内置 1.6.7 版），零 LLM 极速生成带模块直达检索表的轻量 `SKILL.md` 与经典分层 `references/`（升级同步时自动安全清理旧版扁平遗留文件）。需要签名级语义精炼时使用 `sync --semantic` 或 `sync --semantic --focus <path>`。详见[学习与同步](Learning-and-Sync.md)。

本页完成一次单项目初始化。workspace 请阅读 [Workspace](Workspace.md)。

> **适用场景：** 你准备第一次为已有 Git 项目生成 Skills，或需要重新确认首次初始化的最短路径。

## 前置条件

- 当前目录是 Git 项目，或可从当前子目录找到 Git 根目录。
- 已安装 `skills-seed`。
- 若需要启用 `--semantic` 语义精炼、`rule` 或 `workflow` 优化，配置对应 LLM 厂商（OpenAI / Anthropic / Gemini）的 API Key（可通过 `skills-seed auth` 或环境变量）。默认零 LLM 模式的 `skills-seed sync` 无需 API Key。

从[最新发布](https://github.com/silaswei-io/skills-seed/releases/latest)下载当前系统和架构对应的压缩包，解压后将 `skills-seed`（Windows 为 `skills-seed.exe`）放入 `PATH`，再验证：

```bash
skills-seed --version
```

以后更新已安装 CLI：

```bash
skills-seed update
```

该命令下载并校验官方发布资产，不要求本机安装 Go，也不会影响项目 `.skills-seed`。从源码构建仅适用于开发者：

```bash
go build -o skills-seed ./cmd/skills-seed
./skills-seed --version
```

## 初始化项目

在项目根目录执行：

```bash
skills-seed init
```

交互式初始化会选择项目模式、LLM 提供商、Skills 输出目录/软链、语言和基础配置。脚本环境可显式给出这些选择：

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills --locale zh-CN --yes
```

可用 `skills-seed init --skills-name team-guide` 指定生成的 Skill 名称。名称原样用于 `SKILL.md` 的 `name` 和目标目录末级，例如 `.agents/skills/team-guide/`；不会自动追加 `-dev`。名称限 1–64 个小写字母、数字或连字符，不能以连字符开头、结尾或包含连续连字符。不指定时仍按项目名生成。

初始化后，`.skills-seed/` 是项目知识的本地工作区。它保存配置、用户资源、学习状态、运行归档和本地数据；是否提交其中的可协作内容由团队 Git 策略决定。

## 配置 LLM 与产物目录

`llm.provider` 与 `llm.model` 选择语义精炼与资源优化使用的官方 SDK（OpenAI / Anthropic / Gemini，凭据通过 `skills-seed auth` 或环境变量管理）；`skills.dir`（默认 `.agents/skills`）指定单一真源输出目录，`skills.links` 可选维护指向 `.claude/skills`、`.cursor/skills` 等目录的相对软链镜像。

日常同步默认零 LLM 运行；需要语义精炼时使用 `skills-seed sync --semantic`。完整配置字段以 [配置参考](Reference.md) 链接的权威文档为准。

## 第一次学习并生成

```bash
skills-seed sync
```

`sync` 是推荐的日常入口：它先用 CodeGraph 本地扫描并生成模块化 Skills。首次运行通常会索引全部源码，后续运行优先使用增量状态。

主输出目录由 `skills.dir` 决定，默认入口为 `.agents/skills/<project>-dev/SKILL.md`（如配置了 `skills.links`，例如 `.claude/skills`，会自动维护对应相对软链）。

## 验证结果

1. 查看终端的学习和生成完成摘要。
2. 打开生成的 `SKILL.md`，确认它清晰呈现项目定位、3 条按需条件触发规则、模块知识直达检索表、紧凑分层参考书架与 `codegraph` 查询提示，并能按需直达 `references/modules/<mod>.md`、`business-methods.md`、`patterns/*.md`、`project-overview.md`、`project-spec.md`、用户 rules 与 workflows。
3. 使用 `skills-seed status` 检查索引、语义基线与已学模式状态；在隔离 Git worktree 中也可以直接运行 `skills-seed codegraph query <keyword>` 只读回退查询主仓索引。
4. 让目标 Agent 在真实改动前加载入口 Skill，并确认它能定位正确模块和约束。

若第一次学习中断，不要先删除 `.skills-seed`；按 [运行、恢复与排障](Operations.md) 判断能否 `sync --resume`。

## 下一步

- 想知道学习结果包含什么，读 [核心概念](Concepts.md)。
- 想控制范围、模型、并发或输出路径，读 [配置与参考](Reference.md)。
- 想写入不可从源码推导的约束，读 [Rule 与 Workflow](Rules-and-Workflows.md)。

---

**下一步：** [核心概念](Concepts.md) - 区分 Rule、Workflow、Context 和源码学习知识。

**相关主题：** [Workspace](Workspace.md) - 初始化多项目根目录；[学习失败与人工修正](Learning-Failures-and-Manual-Repair.md) - 处理首次学习中断。

**语言：** [English](en/Getting-Started.md)
