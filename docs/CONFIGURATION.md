# Skills Seed 配置说明

## 本地扫描与按需语义补充

默认使用本地 CodeGraph 结构扫描。`codegraph.runtime: auto` 优先外置 CodeGraph 平台包，找不到时使用内置 1.6.2；`external` 和 `embedded` 可强制指定来源。结构扫描不调用 AI，重要语义缺口仍由 AI 分析和独立审核。源码构建请先执行 `make bundle`；`SKILLS_SEED_CODEGRAPH_HOME` 可指定官方平台包目录，优先于配置。内置组件首次使用时解压到用户缓存，不在运行时下载。

```bash
skills-seed sync
skills-seed codegraph query "HTTP"
# 也可以主动指定需要更深入判断的范围：
skills-seed sync --semantic --focus internal/order --context "确认取消订单的状态边界"
skills-seed sync
```

生成的 `references/code-navigation.md` 按目录链接到符号入口，并要求开发 Agent 先检索、核对签名与调用示例，再决定复用、扩展或新增。目录是结构导航，不是自动推断的业务域。`codegraph callers/callees/impact` 使用查询返回的符号 ID；`codegraph trace <from-id> <to-id>` 查询静态调用路径。动态调用与跨服务关系可能不完整，空结果不能证明没有现成能力。

索引保存到标准 `.codegraph/`，与其他 CodeGraph 工具复用。skills-seed 只在该目录写入自己的 `navigation.json` 和锁文件；扫描按入选路径更新索引，不因范围收缩而重建共享数据库。切换运行时前会校验共享数据库的 schema 版本；不兼容时停止，提示用选定的 CodeGraph 版本重建索引，避免隐式迁移。源码选择沿用排除规则，缓存与生成 Skill 不参与反向学习。未被 SDK 索引的文件会显式列出。解析失败会报错，不冒充扫描成功。

本地结构扫描本身不更新语义学习指纹；只有自动补充完成分析、审核和入库后，才提交该范围的语义指纹。未完成的检查点保留。生成时，源码证据指纹变化的旧 Pattern 暂不投影；原知识仍保留。项目导航由本地索引和已保存知识确定性生成；源码证据变化时只停止投影失效的旧业务 Pattern。Rule/Workflow 保持原有维护方式，权威文件应由消费 Skill 的 Agent 按实际路径直接阅读。

工作区默认从显式配置生成项目路由，不通过 AI 猜测跨项目业务关系。子项目按同样策略自动补充；主动深挖时进入子项目使用 `--semantic --focus`。`--context` 传入自动补充任务；`--focus` 只限制本地扫描范围。`--force` 重新确认当前索引并触发产物刷新。

自动补充优先检查已有知识的变更证据，其次从本地 CodeGraph 调用图选择语义入口。同一调用链的下游能力保留在本地导航，不重复发起逐文件 AI 问题；无法由图确认的独立入口仍待分析。多个完整证据批次才使用紧凑结构事实并行预筛选，失败或不确定时保留候选。源码已删除的旧知识由生成阶段停止投影。候选按重要性顺序和完整证据容量动态组批，已有知识的关联证据必须保留；证据包上限 64 KiB、完整提示词上限 96 KiB。超限不截断，异常批次保留待补充。正常 `sync` 持续处理全部候选，不设置项目级总时长；单次 Agent 调用仍受 `agent.timeout`、重试次数和输入大小保护。AI 不可用、失败、超时或明确返回证据不足时，保留对应批次并继续其他独立批次，原因及待补充路径写入 `.skills-seed/runtime/local-supplement.json`。`mode` 和 `structural` 仅控制显式语义补充；默认流程不再有 AI 议程配置。

[简体中文](CONFIGURATION.md) | [English](CONFIGURATION.EN.md)

配置文件位于 `.skills-seed/config.yaml`。`skills-seed init` 会按当前项目生成默认配置；大多数路径都相对项目根目录或 `.skills-seed` 目录，具体以字段说明为准。

## 0.8.x 配置结构

0.8.x 继续沿用 0.7.x 配置结构，不保留旧字段兼容：

- 顶层 `project` 改名为 `profile`，表示当前配置文件所属项目或工作区本身，不表示 `project` 运行模式。
- `workspace` 下只保留 `projects`，不再提供 `shared`、`contracts`、`infra` 给用户手填。
- workspace 公共库、契约和基础设施路由由显式项目配置和本地 CodeGraph 事实确定，不通过额外 AI 画像调用猜测；生成阶段只消费已沉淀结果。
- workspace 根配置的 `profile.language` 默认留空，因为一个工作区可以包含多种语言子项目。
- `analysis.codegraph` 已移除，结构化上下文与符号校验统一配置在 `learning.current.structural`；默认 `provider: auto` 优先使用 CodeGraph，并在 CodeGraph 不可用时回退内嵌 tree-sitter。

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
  projects: []

agent:
  engine: "claude"
  commands:
    claude: "claude"
    codex: "codex"
  timeout: 1800
  max_turns: 80
  allow_user_plugins: false
  parallelism: 0
  model: ""
  retry:
    max_retries: 3
    initial_interval: 15
    max_interval: 120

learning:
  current:
    mode: "normal"
    pattern_admission:
      min_confidence: 0.75
      min_single_evidence_confidence: 0.85
    agenda:
    structural:
      enabled: true
      provider: "auto"
      max_symbols: 30
      max_file_size: 512
skills:
  target: "claude"
  locale: "en-US"
  paths:
    claude: ".claude/skills/<project-name>-dev"
    codex: ".agents/skills/<project-name>-dev"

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

`profile` 描述当前配置文件所属的项目或工作区本身，不表示 `project` 运行模式

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `name` | 当前目录名 | 项目名称，init 时自动填充 |
| `mode` | `project` | 初始化模式：`project` 单项目，`workspace` 多子项目工作区 |
| `language` | 自动识别或空 | 项目主要语言；init 识别不到时留空，可按项目设置 |
| `locale` | `zh-CN` | 工具输出、配置模板与 seed context 模板语言 |
| `git_remote` | 自动填充或空 | Git 远程仓库地址 |
| `root_path` | 当前项目绝对路径或空 | init 通常写入绝对路径；为空时运行时从当前 `.skills-seed` 所在目录推导项目根目录 |
| `initialized_at` | init 时间 | 初始化时间 |

#### 说明

1. `mode` 在开始学习或生成 skills 后会被锁定，不能直接在 `project` 和 `workspace` 模式之间切换。
2. 需要重新选择模式时，使用 `skills-seed reset --mode project` 或 `skills-seed reset --mode workspace`。
3. `locale` 支持 `zh-CN` 和 `en-US`。

### `workspace`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `projects` | `[]` | 子项目列表；workspace init 会尝试发现第一层目录中的项目 |

#### `projects` 项目字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `id` | 目录名规范化 | 子项目唯一标识 |
| `path` | 发现到的相对路径 | 子项目路径，相对 workspace 根目录 |
| `type` | 自动识别 | 子项目类型，例如应用、库、共享组件、基础设施或契约项目 |
| `language` | 自动识别 | 子项目主要语言 |

#### 行为

1. `skills-seed init --workspace` 会初始化根仓，并同步初始化当时检测到的子项目。
2. 后续新增或拷入 workspace 的子项目使用 `skills-seed workspace add .` 自动检测添加，或使用 `skills-seed workspace add <子项目>` 指定添加。
3. 子项目已有 `.skills-seed/config.yaml` 时不覆盖；如果子项目 agent 和根仓不同，只提示并保留子项目配置。
4. 子项目已有 `.skills-seed` 目录但缺少 `config.yaml` 时会报错，避免覆盖半初始化状态。
5. 只有 workspace 根目录第一层且拥有独立 `.git` 的目录会被识别为子项目。
6. `go.mod`、`package.json`、安装脚本、Helm/Terraform 等标记只用于识别 `type` 和 `language`，不再决定目录是否是项目。

### `learning.current`

`learning.current` 控制 `skills-seed sync --semantic` 语义学习阶段的文件探索策略。

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `mode` | `normal` | 学习策略均以高精准率准入：`fast` 缩小证据探索范围；`normal` 为默认；`deep` 扩大证据探索范围，但不降低模式准入标准 |

文件过滤策略由全局 `exclude` 与 `exclude.gitignore` 统一控制，默认纳入源码、构建配置和依赖配置，跳过文档、生成产物、全局 `exclude` 命中的路径以及已生成 Skills 输出目录。增量状态由持久化文件指纹与 CodeGraph 签名基线判定，不保存源码快照。

### Prompt 运行时调试

项目背景层从 `.skills-seed/context/` 读取，渲染时会过滤默认元数据、空脚手架和未填写占位内容，只保留用户实际写入的背景信息。它不能创建或覆盖 Rule、命令权限、Workflow 步骤或源码证据。

渲染后的 prompt 与 LLM 输出归档按需保存在 `.skills-seed/runtime/` 下（`rendered-prompts/`、`agent-outputs/`），并附带 `.manifest.json` 便于排查。所有结构化 LLM 调用（OpenAI、Anthropic、Gemini 官方 Go SDK）首轮同步内嵌严格 JSON Schema 约束并稳健剥离代码围栏；解析层使用 `jsonrepair-go` 修复 JSON 语法，修复结果仍必须通过严格 DTO 解码，不会放行未知字段或错误结构。

`skills-seed sync` 默认零 LLM 极速同步并生成模块化 Skills；需要语义精炼时使用 `skills-seed sync --semantic`，查看索引、语义基线与模式概况请使用 `skills-seed status`。

### `llm`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `provider` | 空 | LLM 厂商：`openai`、`anthropic` 或 `gemini`；留空继承全局配置（`~/.skills-seed/config.yaml`）或环境变量 |
| `base_url` | 空 | 可选自定义 API Base URL（用于 DeepSeek、Qwen、Ollama、OpenRouter 或兼容网关） |
| `model` | 空 | 模型名；留空继承全局配置或厂商默认值 |
| `api_key_env` | 空 | 自定义读取 API Key 的环境变量名；支持通过 `skills-seed auth` 管理三层凭据 |
| `timeout` | `1800` | 单次 LLM 阶段总预算（秒），包含排队、执行、退避和结构修复 |
| `parallelism` | `0` | 并发上限；`0` 表示按默认两档信号量自动控制 |
| `max_tokens` | `0` | 单次 LLM 输出 token 上限；`0` 表示自适应默认值（`16384`） |
| `reasoning_effort` | `off` | 推理/思考强度：`off`、`low`、`medium`、`high`、`auto`；三家 SDK 遇 400/422 自动降级重试 |
| `retry.max_retries` | `3` | 可重试错误（如 429 / 529 / overloaded）的最大重试次数 |
| `retry.initial_interval` | `15` | 首次重试等待秒数 |
| `retry.max_interval` | `120` | 指数退避最大等待秒数 |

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
    claude: ".claude/skills/<project-name>-dev"
    codex: ".agents/skills/<project-name>-dev"
```

也可以在初始化时直接指定：

```bash
skills-seed init --mode project --agent codex
skills-seed init --mode project --agent codex --agent-model gpt-5-mini
skills-seed init --workspace --agent codex
```

### 工作流资源

用户工作流不写入 `config.yaml`，也不属于 `profile.mode`。用户直接提供完整 Markdown 内容，正文保存到 `.skills-seed/workflows/<id>/WORKFLOW.md`，其中 `<id>` 由 `--name` 生成：

```bash
skills-seed workflow --name release --content "# 发布流程\n\n- 发布前检查环境变量和构建产物"
```

`--name` 与 `--content` 均为必填。工作流正文不强制固定章节，用户可按任务需要维护步骤、检查项和执行约束。同名工作流不会自动合并；需要更新时使用 `--overwrite` 完全替换。

生成 skills 时，工作流会写入输出目录的 `workflows/`，对应脚本目录会复制到 `scripts/workflows/<id>/`。

### `.skills-seed` 目录结构

`.skills-seed/store/` 是持久化数据目录，不应删除；`.skills-seed/cache/` 保存可恢复命令状态；`.skills-seed/runtime/` 保存按需开启的文件日志、渲染 prompt、Agent 输出和临时输入等运行时产物，可以在不需要排障时删除。初始化不会预建 `runtime/`；提示词输入目录仅在确实需要写入输入文件时创建，直接内联的输入不会留下空目录。关闭文件日志只影响 `runtime/logs/`，其他运行产物仍按需写入。

| 路径 | 作用 |
|---|---|
| `.skills-seed/store/project.db` | patterns、质量指标、文件指纹等索引数据 |
| `.skills-seed/store/documents/` | 画像、规范、状态和变更记录等可读 JSON 文档 |
| `.skills-seed/cache/commands/<command>/state.json` | 未完成命令的可恢复状态，包括尚未入库的焦点分析结果；全部持久化后自动清除，可删除并重新检测和规划 |
| `.skills-seed/runtime/logs/` | 显式设置 `logging.enabled: true` 后写入的文件日志 |
| `.skills-seed/runtime/rendered-prompts/` | 渲染后的 prompt 和 manifest |
| `.skills-seed/runtime/agent-outputs/` | Agent 输出归档 |
| `.skills-seed/runtime/` | 可重建运行时总目录；`skills-seed reset --runtime` 会删除它，`runtime.cleanup_before_reanalysis` 控制重新分析前是否自动清理 |

### `.skills-seed/context/`

`.skills-seed/context/` 不是 `config.yaml` 字段，但由 `skills-seed init` 创建，属于项目级非权威背景层。它仅用于项目背景、术语和 workspace 背景；必须遵守的长期规则由 `.skills-seed/rules/` 独立维护，任务步骤由 `.skills-seed/workflows/` 独立维护。

常见路径：

| 路径 | 作用 |
|---|---|
| `.skills-seed/context/background.md` | 代码看不到的业务背景、外部系统和线上事实 |
| `.skills-seed/context/terminology.md` | 术语、别名、状态名和业务词到代码词的对应关系 |
| `.skills-seed/context/workspace.md` | workspace 级上下文，仅 workspace 模式生成 |

这些文件会与内置 prompt 合并，不会替换内置 prompt。合并后还会追加一个内置最终输出契约，保护 AI 返回的 JSON / Markdown 格式，避免用户上下文破坏解析。

`--context` 和 `--context-path` 是单次 `skills-seed sync` 的一次性背景说明，不会写入 `.skills-seed/context/`。长期规则使用 `skills-seed rule` 维护；任务流程使用 `skills-seed workflow` 维护。

### `skills`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `name` | 空 | 显式 Skill 名称；为空时使用 `<project-name>-dev`，workspace 根使用 `<workspace-name>-workspace-dev` |
| `dir` | `.agents/skills` | 单一真源主输出基目录；完整落盘路径为 `<skills.dir>/<skill-name>` |
| `links` | `[]` | 可选相对软链镜像基目录列表（如 `[".claude/skills", ".cursor/skills"]`） |
| `locale` | `en-US` | AI 学习输出、沉淀内容和生成 Skills 使用的语言（`zh-CN` 或 `en-US`） |

#### 说明

1. `skills-seed sync` 默认将产物写入 `<skills.dir>/<skill-name>`，并为 `skills.links` 中的每个目录创建受管相对软链。
2. `skills.locale` 支持 `zh-CN` 和 `en-US`，默认英文；它统一控制运行时 AI 自然语言输出、沉淀内容以及生成 Skills 的语言。
3. `skills.dir` 与 `skills.links` 均按当前项目根目录解析，且必须留在项目目录内（含符号链接解析后的真实路径）。

初始化时可用 `skills-seed init --skills-name team-guide --skills-dir .agents/skills --link .claude/skills` 设置 Skill 名称、主输出目录与软链镜像。显式名称原样使用，不追加 `-dev`，限 1–64 个小写字母、数字或连字符，不能以连字符开头、结尾或包含连续连字符。

运行时 AI prompt 模板统一维护为英文单源模板，最终输出契约跟随 `skills.locale`；`profile.locale` 只影响工具输出、配置模板和 seed context 模板语言。

### `logging`

#### 字段

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `enabled` | `false` | 是否写入 runtime 文件日志；终端输出、运行记录与检查点仍正常工作 |
| `level` | `DEBUG` | 日志级别：`DEBUG`、`INFO`、`WARN`、`ERROR` |
| `logs_path` | `runtime/logs` | 日志目录，相对 `.skills-seed` |
| `max_log_files` | `30` | 最多保留的日志文件数量，超过后自动清理旧日志 |

### `exclude`

`exclude` 控制学习、预览、项目结构摘要、样例文件收集和结构化预扫描共享的全局文件边界。

| 字段 | 默认值 | 说明 |
|---|---:|---|
| `gitignore` | `true` | 是否排除 Git ignore 命中的文件，包括 `.gitignore`、`.git/info/exclude` 和全局 Git ignore |
| `paths` | 见下表 | 需要排除的相对路径或 glob |

关闭 `gitignore` 后，文件过滤仍会应用内置安全边界、已生成 Skills 输出目录和 `exclude.paths`，但不会再跳过被 Git ignore 规则忽略的源码文件。

#### 默认值

| Pattern | 说明 |
|---|---|
| `.*` | 点号开头的文件和目录，如 `.github`、`.cursor`、`.env` |
| `vendor/**` | 常见依赖目录 |
| `node_modules/**` | 常见依赖目录 |
| `dist/**` | 常见构建产物目录 |
| `build/**` | 常见构建产物目录 |
| `out/**` | 常见输出目录 |
| `target/**` | 常见构建产物目录 |
| `coverage/**` | 覆盖率报告目录 |
| `.cache/**` | 缓存目录 |
| `tmp/**` | 临时目录 |
| `temp/**` | 临时目录 |
| `*.log` | 日志文件 |
| `*.tmp` | 临时文件 |
| `*.bak` | 备份文件 |
| `*.swp` | 编辑器交换文件 |
| `*.zip` / `*.tar` / `*.tar.gz` / `*.tgz` / `*.rar` / `*.7z` | 压缩包 |
| `*.png` / `*.jpg` / `*.jpeg` / `*.gif` / `*.webp` / `*.ico` | 图片资源 |
| `*.pdf` | 文档产物 |
| `*.mp4` / `*.mov` | 视频资源 |

#### 说明

1. `exclude.paths` 使用 glob 风格匹配，不是正则。不含 `/` 的模式（如 `*.log`）会同时对文件基名和完整路径匹配。
2. 排除规则会影响学习、预览、项目结构摘要、样例文件收集和结构化预扫描；默认还会叠加 `exclude.gitignore`。
3. 生成的 skills 目录默认也会排除，包括配置中的 `skills.dir`、`skills.links`、`.claude/skills/**` 和 `.agents/skills/**`。
