# Skills Seed 配置说明

[简体中文](CONFIGURATION.md) | [English](CONFIGURATION.EN.md)

配置文件位于 `.skills-seed/config.yaml`。`skills-seed init` 会按当前项目生成默认配置；大多数路径都相对项目根目录或 `.skills-seed` 目录，具体以各字段说明为准。

## 本地 CodeGraph 扫描、隔离 Worktree 回退与按需语义精炼

默认 `skills-seed sync` 采用本地 CodeGraph 结构扫描（零 LLM 极速同步）。`codegraph.runtime: auto` 优先复用版本与 Schema 兼容的外置 CodeGraph 平台包，找不到时自动回退内置 1.6.7 版；`external` 和 `embedded` 可强制指定来源。源码构建请先执行 `make bundle`；`SKILLS_SEED_CODEGRAPH_HOME` 可指定官方平台包目录，优先于配置。内置组件首次使用时解压到用户缓存，不在运行时下载。

```bash
skills-seed sync
skills-seed codegraph query "HTTP"
# 工作区模式按子项目查图（隔离 worktree / submodule worktree 缺本地索引时自动只读回退主仓）：
skills-seed codegraph --project api callers "ValidateCredentials"
# 也可以主动指定需要签名级语义精炼的范围：
skills-seed sync --semantic --focus internal/order --context "确认取消订单的状态边界"
```

单仓生成轻量清爽的外层 `SKILL.md`（~3–5KB，包含项目定位、前置命令边界与规则/工作流、3 条可执行的按需条件触发规则、2 跳直达的「模块知识直达检索表」、紧凑分层参考书架与 2 行 `codegraph` 实时查询提示），详细知识按经典分层结构按需落盘至 `references/`：`modules/<mod>.md`（单模块 1.5–4KB 业务模式块）、`business-methods.md` 与 `business-methods/*.md`（可复用能力入口与完整契约）、`patterns/*.md`（分类源码模式）、`modules.md`、`project-overview.md`、`project-spec.md`、`project-docs.md`、`code-navigation.md`，以及按需生成的 `idl-contracts.md` 与 `bindings-summary.md`。从旧版扁平产物升级执行 `skills-seed sync` 时，会自动通过 manifest 与严格指纹校验安全清理遗留的扁平参考文件（`references/entries.md`、`constraints.md`、`architecture.md` 与过渡态 `reference.md`），严格保护用户自定义文件与符号链接边界。

索引保存到标准 `.codegraph/`，与其他 CodeGraph 工具复用。skills-seed 只在该目录写入自己的 `navigation.json` 和 `skills-seed.lock`；扫描按入选路径增量更新，不因范围收缩而重建共享数据库。切换运行时前会校验共享数据库的 schema 版本；高于当前运行时的未来 schema 会直接报错停止。

在隔离 Git linked worktree（同时兼容普通 `git worktree`、`git -C <submodule> worktree add` 与 superproject worktree 内检出的 submodule）中执行 `skills-seed codegraph` 且本地缺少 `.codegraph/codegraph.db` 时，CLI 会自动校验并绝对只读回退查询主工作树的 `.codegraph/codegraph.db`：严禁向主仓写入锁文件、`.gitignore`、`-wal`/`-shm`、升级 schema、压缩或删库；`stdout` 保持纯 JSON，`stderr` 输出回退提示及（当 HEAD 分叉或存在未提交变更时的）过期提醒与 `skills-seed sync` 刷新命令。

## 配置示例

### 默认结构

```yaml
profile:
  name: "your-project"
  mode: "project"
  language: ""
  locale: "zh-CN"
  git_remote: ""
  root_path: ""
  initialized_at: ""

workspace:
  parallelism: 0
  expose_child_skills: false
  projects: []

codegraph:
  runtime: "auto"

semantic:
  mode: "off"
  min_exported_delta: 1

llm:
  provider: ""
  base_url: ""
  model: ""
  api_key_env: ""
  timeout: 1800
  parallelism: 0
  max_tokens: 0
  reasoning_effort: ""
  retry:
    max_retries: 5
    initial_interval: 2
    max_interval: 40

learning:
  current:
    mode: "normal"

skills:
  name: ""
  dir: ".agents/skills"
  links: []
  locale: "en-US"

logging:
  enabled: false
  level: "DEBUG"
  logs_path: "runtime/logs"
  max_log_files: 30

exclude:
  gitignore: true
  paths:
    - ".*"
    - "vendor/**"
    - "node_modules/**"
    - "dist/**"
    - "build/**"
    - "out/**"
    - "target/**"
    - "coverage/**"
    - ".cache/**"
    - "tmp/**"
    - "temp/**"
    - "*.log"
    - "*.tmp"
    - "*.bak"
    - "*.swp"
    - "*.zip"
    - "*.tar"
    - "*.tar.gz"
    - "*.tgz"
    - "*.rar"
    - "*.7z"
    - "*.png"
    - "*.jpg"
    - "*.jpeg"
    - "*.gif"
    - "*.webp"
    - "*.ico"
    - "*.pdf"
    - "*.mp4"
    - "*.mov"
```

## 配置项

### `profile`

`profile` 描述当前配置文件所属的项目或工作区本身，不表示 `project` 运行模式。

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `name` | 当前目录名 | 项目名称，init 时自动填充 |
| `mode` | `project` | 初始化模式：`project` 单项目，`workspace` 多子项目工作区 |
| `language` | 自动识别或空 | 项目主要语言；workspace 根默认留空 |
| `locale` | `zh-CN` | 工具输出、配置模板与 seed context 模板语言（`zh-CN` 或 `en-US`） |
| `git_remote` | 自动填充或空 | Git 远程仓库地址（自动脱敏去除明文凭据） |
| `root_path` | 当前项目绝对路径或空 | 运行时始终从当前 `.skills-seed` 所在目录规范推导权威根目录 |
| `initialized_at` | init 时间 | 初始化时间 |

#### 说明

1. `mode` 在开始学习或生成 skills 后会被锁定，不能直接在 `project` 和 `workspace` 模式之间切换。
2. 需要重新选择模式时，使用 `skills-seed reset --mode project` 或 `skills-seed reset --mode workspace`。

### `workspace`

仅 `workspace` 模式生效，普通 `project` 子仓通常不需要配置。

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `parallelism` | `0` | 工作区并发扫描/学习子项目数（与 `llm.parallelism` 解耦）；`0` 使用默认值 `4`，`1` 表示子项目串行；可被 `SKILLS_SEED_WORKSPACE_PARALLELISM` 或 `--project-parallelism` 覆盖 |
| `expose_child_skills` | `false` | 是否在工作区根技能目录（`skills.dir` 及 `skills.links`）为各子项目 Skill 维护受管相对软链。默认 `false`（根 `SKILL.md` 已内联子项目快速路由表，零软链且默认兼容 Windows/Git）；开启后，仅扫描工作区根技能目录的 Agent 可直接发现全部子仓技能；关闭或移除子项目时自动安全回收受管软链，不触碰子仓真实目录或用户文件 |
| `projects` | `[]` | 子项目列表；`workspace init` 会尝试发现第一层目录中的 Git 子项目 |

#### `projects` 项目字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `id` | 目录名规范化 | 子项目唯一标识 |
| `path` | 发现到的相对路径 | 子项目路径，相对 workspace 根目录 |
| `type` | 自动识别 | 子项目类型，例如 `backend`、`frontend`、`library`、`contracts`、`infra` |
| `language` | 自动识别 | 子项目主要语言 |

#### 行为与安全边界

1. `skills-seed init --workspace` 会初始化根仓，并同步初始化当时检测到的子项目。
2. 后续新增或拷入 workspace 的子项目使用 `skills-seed workspace add .` 自动检测添加，或使用 `skills-seed workspace add <子项目>` 指定添加；移除登记使用 `skills-seed workspace remove <子项目>`。
3. 只有 workspace 根目录第一层且拥有独立 `.git` 的目录会被自动识别为子项目；`go.mod`、`package.json`、Helm/Terraform 等标记仅用于推断 `type` 与 `language`。
4. 启用 `workspace.expose_child_skills: true` 时，仅使用 `filepath.Rel` 相对软链并严格校验不越出工作区根目录、不覆盖用户真实目录或非受管软链；Windows 未开启开发者模式会自动降级告警而不中断同步，若根仓使用 Git 且含 Windows 协作者建议不提交软链或保持 `false`。

### `codegraph`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `runtime` | `auto` | `auto` 优先外置兼容平台包并回退内置 1.6.7 版；`external` / `embedded` 强制指定来源（环境变量 `SKILLS_SEED_CODEGRAPH_HOME` 优先级最高） |

### `semantic`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `mode` | `off` | `off`：默认零 LLM 极速本地同步；`signature`：仅导出符号签名/结构变更时执行语义精炼；`full`：对全部变更候选分析（可由 `sync --local-only` / `sync --semantic` 临时覆盖） |
| `min_exported_delta` | `1` | `signature` 模式下触发语义分析的最小导出符号变更数 |

### `llm`

项目级 LLM 参数配置。凭据请通过 `skills-seed auth` 写入本机 `~/.skills-seed/config.yaml` 或通过环境变量提供，严禁在项目 `config.yaml` 中写明文 `api_key`。

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `provider` | 空 | LLM 厂商：`openai`（兼容 DeepSeek/Qwen/Ollama/OpenRouter/内网网关）、`anthropic` 或 `gemini`；留空继承环境变量或全局配置 |
| `base_url` | 空 | 可选自定义 API Base URL（默认拒绝非回环明文 `http://`，并剥离跨源重定向认证头） |
| `model` | 空 | 模型名；留空继承环境变量、全局配置或厂商默认值 |
| `api_key_env` | 空 | 自定义读取 API Key 的环境变量名（严禁填明文密钥） |
| `timeout` | `1800` | 单次 LLM 阶段总预算（秒），包含排队、执行、退避和结构修复 |
| `parallelism` | `0` | 全进程共享 LLM 并发信号量（与 `workspace.parallelism` 解耦）；`0` 继承全局配置或默认 `2` |
| `max_tokens` | `0` | 单次 LLM 输出 token 上限；`0` 继承全局配置或默认 `16384` |
| `reasoning_effort` | 空（默认 `off`） | 推理/思考强度：`off`、`low`、`medium`、`high`、`auto`；遇 400/422 自动剥离参数降级重试 |
| `retry.max_retries` | `5` | 可重试错误（如 429 / 529 / overloaded）的最大重试次数 |
| `retry.initial_interval` | `2` | 首次重试等待秒数 |
| `retry.max_interval` | `40` | 指数退避最大等待秒数 |

#### 配置示例

```yaml
llm:
  provider: "openai"
  base_url: ""
  model: ""
  reasoning_effort: "off"

skills:
  name: ""
  dir: ".agents/skills"
  links:
    - ".claude/skills"
  locale: "en-US"
```

也可以在初始化时直接指定：

```bash
skills-seed init --mode project --provider openai --skills-dir .agents/skills --link .claude/skills
skills-seed init --workspace --provider anthropic --skills-dir .agents/skills --link .claude/skills
```

### `learning.current`

`learning.current` 控制 `skills-seed sync --semantic` 语义学习阶段的证据探索策略。

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `mode` | `normal` | 均采用高精准率准入：`fast` 缩小证据探索范围；`normal` 为默认；`deep` 扩大证据探索范围但不降低模式准入标准 |

### `skills`

控制生成的 Skills 单一真源主目录、可选相对软链镜像与内容语言（与 LLM 提供商解耦）。

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `name` | 空 | 显式 Skill 名称；为空时使用 `<project-name>-dev`，workspace 根使用 `<workspace-name>-workspace-dev` |
| `dir` | `.agents/skills` | 单一真源主输出基目录；完整落盘路径为 `<skills.dir>/<skill-name>` |
| `links` | `[]` | 可选相对软链镜像基目录列表（如 `[".claude/skills", ".cursor/skills"]`） |
| `locale` | `en-US` | AI 学习输出、沉淀内容和生成 Skills 使用的语言（`zh-CN` 或 `en-US`） |

#### 说明

1. `skills-seed sync` 默认将产物写入 `<skills.dir>/<skill-name>`，并为 `skills.links` 中的每个目录维护受管相对软链。
2. 显式 `skills.name` 原样使用不追加 `-dev`，限 1–64 个小写字母、数字或连字符，不能以连字符开头、结尾或包含连续连字符。
3. `skills.dir` 与 `skills.links` 均按当前项目根目录解析，且消解符号链接后必须留在项目根目录内。
4. 运行时 AI prompt 模板统一维护为英文单源模板，最终输出契约跟随 `skills.locale`；`profile.locale` 控制工具终端输出、配置模板与 seed context 模板语言。

### 工作流与规则资源

用户规则与工作流不写入 `config.yaml`，事实源分别保存于 `.skills-seed/rules/<id>/RULE.md` 和 `.skills-seed/workflows/<id>/WORKFLOW.md`（关联脚本置于 `.skills-seed/workflows/<id>/scripts/`）。执行 `skills-seed sync` 时确定性投影到生成目录的 `rules/`、`workflows/` 与 `scripts/workflows/<id>/`。

### `.skills-seed` 目录结构

`.skills-seed/store/` 是持久化数据目录，不应手工编辑；`.skills-seed/cache/` 保存可恢复命令状态；`.skills-seed/runtime/` 保存按需开启的文件日志、渲染 prompt、Agent 输出和临时诊断，不需要排障时可用 `skills-seed reset --runtime` 清理。

| 路径 | 作用 |
|---|---|
| `.skills-seed/config.yaml` | 项目或工作区配置文件 |
| `.skills-seed/context/` | 非权威项目背景层（`background.md`、`terminology.md`、`workspace.md`） |
| `.skills-seed/rules/<id>/RULE.md` | 用户维护的权威规则事实源 |
| `.skills-seed/workflows/<id>/WORKFLOW.md` | 用户维护的任务工作流事实源（含可选 `scripts/`） |
| `.skills-seed/store/project.db` | patterns、质量指标、文件指纹等持久化索引 |
| `.skills-seed/store/documents/` | 画像、规范、语义基线（`semantic-baseline.json`）与变更记录 |
| `.skills-seed/cache/commands/<command>/state.json` | 未完成命令的可恢复 checkpoint |
| `.skills-seed/cache/generated-skills/<target>/manifest.json` | 已生成 Skills 的版本、模板、知识哈希与受管软链清单（不受 `reset --runtime` 清理） |
| `.skills-seed/runtime/logs/` | 显式设置 `logging.enabled: true` 后写入的文件日志 |
| `.skills-seed/runtime/rendered-prompts/` | 渲染后的 prompt 与 manifest |
| `.skills-seed/runtime/agent-outputs/` | LLM 原始输出归档 |

### `logging`

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `enabled` | `false` | 是否写入 runtime 文件日志；只读命令（如 `status`、`codegraph`、`sync --dry-run`）不产生文件日志 |
| `level` | `DEBUG` | 日志级别：`DEBUG`、`INFO`、`WARN`、`ERROR` |
| `logs_path` | `runtime/logs` | 日志目录，必须为 `.skills-seed` 内的安全相对子目录 |
| `max_log_files` | `30` | 最多保留的日志文件数量，超过后自动清理旧日志 |

### `exclude`

`exclude` 控制扫描、学习、预览与结构分析共享的全局文件边界。

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `gitignore` | `true` | 是否叠加 Git ignore 规则（`.gitignore`、`.git/info/exclude` 与全局 Git ignore） |
| `paths` | 见默认配置示例 | glob 风格相对排除路径；不含 `/` 的模式同时匹配文件基名与完整路径 |

生成的 skills 目录（`skills.dir`、`skills.links`、`.claude/skills/**`、`.agents/skills/**`）、`.skills-seed/**` 与 `.codegraph/**` 默认排除，不参与反向学习。
