# 更新日志

[简体中文](CHANGELOG.md) | [English](CHANGELOG.en.md)

## [v1.1.1]

> 发布日期：2026-12-31

### 统一模块视图收敛同目录跨分类模式与外层检索反哺

- **模块页紧凑收敛同目录非 `business` 已学模式（零 LLM）**：将 `plan_builder.go` 与 `module_index.go` 统一收口到同一模块视图模型（`buildBusinessModuleViews`），在保持原有 `CategoryBusiness` 正文与标题锚点不变的前提下，自动收集同 `scope_path` 下的活跃非 `business` 模式（如 `middleware`/`api`/`database`/`error`/`utils`），按目标分类模板（`default` ClaimGroup 标题 / `utils` 换行归一化标题）生成精确单行交叉引用（含首个源码位置与高区分度符号、不复制正文），并对称渲染于中英文模块详情页。
- **跨分类与未覆盖信号受控反哺外层 `SKILL.md`**：将同目录跨分类模式及未覆盖关键入口按总宽预算与安全净化规则（先剥离反引号与折叠空白再拆分 `](`，避免合成断链）反哺进外层 `SKILL.md` 模块知识直达检索表，同时收紧「等 N 项」计数语序，使盲查也能 1 跳直达对应模块页且不撑大 `SKILL.md`。

### 模块页确定性 CodeGraph 未覆盖子包与导出入口补全

- **多语言通用确定性目录补全（零 LLM）**：新增 `internal/service/generator/module_codegraph.go`，仅消费已有 `.codegraph` 导航索引，按最长模块前缀排除独立子模块并过滤已覆盖文件/子包及多语言测试/生成/契约文件，仅对未覆盖项生成克制上限（最多 10 行 + 省略计数）的紧凑入口索引——多直属子目录按直属子包 1 行列出 Top 1–2 导出入口及相对文件，扁平目录按文件 1 行列出核心导出入口；全部动态字段严格走 CommonMark `mdCode`/`mdLinkText`。
- **热度折叠与严格全序确定性**：跨语言将同文件方法及构造工厂函数（含 `New<T>`/`create<T>`/`make<T>` 与 Python/Rust `snake_case` 工厂 `create_*`/`new_*`/`make_*`）的跨文件引用热度统一折叠回所属导出类型；保留多语言 `get`/`set`/`is`/`has` 业务导出函数与高入度方法（仅 `inDeg == 0` 温和降权并仅过滤未折叠纯样板方法），以严格全序排序保障重复运行字节级确定性。

### `module_pack.go` 多子包轮询保底采样

- **避免大子包垄断采样配额（零额外 LLM 成本）**：在 `internal/service/learncurrent/module_pack.go` 引入 `rebalanceMultiSubpackageRanking`，当单模块包含多个直属子包且候选文件数超出详细采样上限时，先按直属子包 round-robin 各保底 1 个最高分入口文件，剩余配额再按原得分顺序回填，在不放宽文件/字节硬上限、不增加 LLM 费用的前提下显著改善多子包模块覆盖均衡性。

## [v1.1.0]

> 发布日期：2026-12-30

### 经典分层 RAG 目录、轻量外层 `SKILL.md` 模块检索表与条件触发规则

- **经典分层 RAG 参考目录**：坚持职责清晰的经典分层参考结构（`references/modules/*.md`、`references/modules.md`、`references/patterns/*.md`、`references/business-methods.md` 与分组详情页、`references/project-overview.md`、`references/project-spec.md`、`references/project-docs.md`、`references/code-navigation.md`，以及按需生成的 `idl-contracts.md`、`bindings-summary.md`、`cross-project-rules.md`），保持 0.0% 微文件率与完整源码主证据覆盖。
- **轻量清爽外层 `SKILL.md` 与 2 跳模块直达检索表**：将单仓主入口 `SKILL.md` 升级为 ~3–5 KB 的 RAG 检索路由页——显眼前置命令执行边界、手写 `rules/`、`workflows/` 与权威原文，内置 3 条可执行「按需读取规则」（改代码命中模块先读单个 `references/modules/<mod>.md`；新增公共工具或核心逻辑先查 `references/business-methods.md`；查调用链/影响面直接运行 `skills-seed codegraph`），并以紧凑单行「模块知识直达检索表」（源码目录、检索关键词与高风险信号、2 跳直达链接）搭配分层参考书架与实时代码图提示，大幅降低按需读取上下文成本。
- **安全回收旧版残留参考文件**：升级同步 `sync` 时基于 manifest、逐段 `Lstat` 软链拒绝与 `CanonicalWithinRoot` 边界校验（`resolveSafeLegacyPath`）及严格模板指纹保护，自动清理升级遗留的非分层旧参考文件，绝不误删用户手工维护文件或软链。

### Git / Submodule Worktree 只读回退与主仓物理零写入

- **4 类 Worktree / Submodule 场景主仓索引只读回退**：支持独立嵌套仓、linked worktree、worktree 内 submodule（未初始化/已初始化）及链式 submodule worktree 下精准识别 Git 边界（`isGitBoundaryDir` 截断嵌套 worktree 穿透同时放行主仓正常 submodule），自动只读回退主仓 `.codegraph/codegraph.db` 并准确检测 `HEAD` / gitlink 陈旧度与 orphan 分支。
- **统一 `gitRunner` 与物理零写入 SQLite 只读通道**：集中化只读 Git 调用，净化全部 `GIT_*` 环境变量并强制附加 `--no-optional-locks`、`-c core.fsmonitor=false` 与 `--local`；`bridge.cjs` 严格只读通道改由 Go 侧托管 `0700` 隔离快照临时目录并结合 `O_RDONLY|O_NOFOLLOW|O_NONBLOCK`、`bigint` 元数据校验与隔离副本热 `-wal`/`-journal` 恢复，确保在 `0555` 只读或并发主仓目录下物理零写入、零建文件。

### 一等 `ReadOnly` 运行模式与两阶段受管软链同步

- **显式 `ReadOnly` 运行模式契约**：在 `bootstrap` 与 `container` 建立一等只读契约，`codegraph`、`status`、`sync --dry-run`（含工作区子仓容器）统一跳过文件日志写入、旧快照缓存清理与默认 `config.yaml` 自动落盘。
- **工作区 `workspace.expose_child_skills` 与两阶段受管软链同步**：新增工作区可选子技能暴露配置并补齐 YAML 往返落盘；统一受管根/子软链的生命周期、过期降级记录收敛与两阶段先清理后创建流程，避免改名冲突与 Windows 降级死循环；工作区路由漂移校验精准收窄至路由表节并覆盖子仓 `SKILL.md` 改名检测。

### 全量模板 CommonMark 安全渲染加固与细节打磨

- **全量模板 `mdCode` / `mdCodeBlock` / `mdCell` / `mdLinkText` 加固**：全面采用 CommonMark 动态多反引号行内代码定界、多行围栏、表格转义与链接标签转义原语，覆盖全部中英文项目与工作区模板，统一严格 0–3 空格围栏解析与 `AuditReadiness` 校验，彻底消除路径、符号与 `ScopePath` 中内嵌反引号、竖线或 Markdown 链接片段引发的断链与结构破坏。
- **微文件与渲染细节优化**：为 `code-navigation*.md.tmpl` 补充简洁常用查询速查，确保无权威规则文件与 0 符号仓库同样稳定满足非微文件门槛；优化模块检索词 ASCII 词边界截断与纯资源项目文案去重。

## [v1.0.1]

> 发布日期：2026-12-30

### 安全与路径沙箱加固

- **统一路径沙箱与软链防护**：`NewContainer` 移除旧版 `snapshots` 缓存、`resetknowledge.Reset`、`collectWorkspaceChildSeedPaths`、`runtimeclean.Clear`、`status` 工作区子项目探测以及 `rule`/`workflow` 仓储的读/写/脚本复制均补齐 `Lstat` 软链拒绝与 `CanonicalWithinRoot`/`ResolveProjectRoot` 边界校验；`workflow.Repository.Save` 移除保留软链的 `os.CopyFS`，改为仅复制普通文件的递归实现；`copyWorkflowScripts` 改为以权威 `workflows` 根进行校验。
- **全局配置目录与权威根保护**：`ProjectRootFromSeedPath` 在配置加载与容器打开时强制覆写 `profile.root_path`；`IsGlobalConfigDir` 复用 `resolvePathFromExistingAncestor` 并补齐 `os.SameFile` 与 macOS/Windows 大小写无关比对，避免误删或误初始化 `~/.skills-seed`。
- **日志目录与配置文件防覆写**：`logging.logs_path` 全面接入 `ResolveLogsDir`（含 `learncurrent/workspace_current`），拒绝 `.`、绝对路径、越界及软链逃逸；`NewRepository` 引入内部哨兵 `errConfigFileNotExist` 并排除悬空 `config.yaml` 软链，杜绝权限错误、软链循环或悬空 `logs_path` 覆写用户既有 `config.yaml`。
- **凭据与 Git 远程地址脱敏**：严格收窄 `project.api_key_env` 为 `SKILLS_SEED_*` 并纳入同源转发校验；`SanitizeGitRemote` 支持含未转义特殊字符（`%`、`@`、`[`、`]`、`^`、空格）凭据的 URL 剥离，保留 SCP 风格地址并在 `normalizeProjectConfig` 同步脱敏；`SyncManaged` 保留非受管文件并复核规范输出路径。

### 自更新安全与跨平台替换

- **原子替换与权限保护**：`selfupdate` 移除 `.cmd` 脚本改为 Windows `.old` 原子替换与失败回滚；下载链路补齐 HTTPS 与跨源重定向校验、4 处大小上限及 Zip/Tar 仅普通文件校验；解压可执行文件按已有读权限位补对应执行位（始终保底 `0o100`，不放宽 `0o700` 私有权限）。

### LLM SDK 隔离、端点规范化与降级重试

- **彻底禁用 SDK 隐式环境默认项**：Anthropic、Gemini 与 OpenAI（含默认官方端点与自定义 BaseURL）统一禁止继承宿主环境默认 Key/BaseURL/组织与项目头/自定义头，杜绝向第三方网关或官方端点泄漏环境头或劫持 `auth set --verify`。
- **网络与凭据防护**：三家 SDK 统一阻断跨源重定向并剥离认证头、拒绝非回环明文 `http://`、`redactError` 全路径脱敏原始/编码 Key 与 BaseURL 密码；自定义 BaseURL 规范化保留子路径与查询参数（OpenAI `?api-version=`、Anthropic `?tenant=`、Gemini `/v1beta`）。
- **稳定性、超时与降级**：`Probe` 提升 `maxOutputTokens` 至 512 且强制 `ReasoningEffortOff`；Gemini 实现 4 步有界独立降级、`<=128` token 自动关闭 thinking 并替换不安全的 `resp.Text()`；OpenAI 实现 `max_completion_tokens -> max_tokens` 与 `16384→8192→4096` 阶梯降档缓存及 `parseRetryAfter` 防溢出；`deriveAttemptContext` 在 `remaining <= budget` 直接复用父上下文，退避期外层 `ctx` 到期完整保留 `InvocationDiagnosticError`。

### CodeGraph 桥接与索引隔离

- **共享数据库锁安全**：`inspectSchema` 设置 `busy_timeout` 并对 `SQLITE_BUSY`/`EACCES` 等锁/权限/IO 错误原样抛出；`needs_upgrade` 打开失败时绝不因锁竞争、权限或 IO 错误删除共享 `.codegraph/codegraph.db`；`isSchemaCorruptError` 按 `& 0xff` 掩码识别扩展损坏码（如 `SQLITE_CORRUPT_VTAB = 267`）；无解引用压缩改为 best-effort。
- **单文件与语法初始化故障精确分级**：>4 MiB `size_exceeded` 及含错误且无有效非 `file` 节点的文件排除出 `indexed` 归入 `unindexed` 而不中断全仓扫描；扫描后显式校验 `getUnavailableGrammarErrors()`，`.wasm` 语法初始化失败立即中止；补齐 78/78 源码语言扩展名对齐与嵌入运行时损坏缓存自愈。

### 多语言作用域、YAML 与并发稳定性

- 修复嵌套 `**/<dir>/**` 目录剪枝与 `**/<name>` 路径段边界匹配；补齐 `WorkspaceDependency`/`WorkspaceReference` 全部 YAML 标签；修复 `MultiTracker` 并发竞态、BoltDB 全部只读 `View` 方法 nil bucket 崩溃、`retry`/`call_budget` 边界与跨平台单测隔离。

## [v1.0.0]

### 重大变更与架构升级

- **移除本机 Claude/Codex CLI 依赖，接入多厂商官方 Go SDK**：语义精炼与资源优化统一通过 OpenAI、Anthropic、Gemini 官方 SDK 直连，新增 `skills-seed auth` 三层凭据管理（环境变量、本机凭据存储、配置），支持三层可配 `reasoning_effort`（默认 `off`）与 400/422 参数自动降级重试，以及两档并发信号量、429 冷却退避和自适应 `max_tokens`。
- **技能输出单一真源与受管相对软链镜像**：解耦技能输出目录与 LLM 引擎，默认输出到单一真源目录，并通过 `skills.links` 与 `init --link` 维护指向 `.claude/skills` 等 Agent 目录的受管相对软链。
- **零 LLM 确定性投影与 CodeGraph 1.6.7 升级**：将语义学习引擎重构为 CodeGraph 模块级结构包合成，升级内置 CodeGraph 至 `1.6.7` 并完成体积瘦身；支持多语言全函数骨架摘要、通用 IDL 契约索引、跨子项目静态依赖提取、自适应模块划分、稀疏微文件归并、严格 GFM 锚点与工作区语言自愈。
- **CLI 命令收敛与现代化终端输出系统**：将 CLI 收敛至 9 个核心命令并移除 Charmbracelet TUI 依赖；重构终端输出与进度渲染系统，完善 `TERM=dumb` 兼容、并发单调性、多仓失败态汇总与 Unicode 字素簇安全截断。

### 破坏性变更与旧兼容清理

- **彻底移除 0.x 历史兼容路径**（从 0.x 升级的旧仓库请重新执行 `skills-seed init` 或将 `.skills-seed/config.yaml` 迁移为 `llm:` 与 `skills.dir`/`skills.links`）：
  - 移除已废弃的 `init --skills <claude|codex>` 参数（改用 `--skills-dir` 与 `--link`）。
  - 移除旧配置 `agent:`、`skills.target`、`skills.paths` 只读迁移逻辑。
  - 移除旧版 `codex-agent-openai`（`agents/openai.yaml`）模板渲染逻辑。
  - 移除旧 `.skills-seed/runtime/generated-skills/*/manifest.json` 迁移与旧版 64/16 位哈希碎片参考文件清理逻辑。

### 质量门禁与稳定性

- 落地四项通用质量门禁（业务主证据源码优先级、公共库保护、核心引用 demo 放行与渲染去噪）及定向自愈防退化机制。
- 结构化 LLM 调用首轮同步内嵌严格 JSON Schema 并稳健剥离代码围栏，补齐多语言对抗回归单测。
- 清理 v0.21 之前的废弃 AI 契约（`ProjectProfile`、`AuthorityExtraction`、`WorkspaceProfile`、`WorkspaceSpec`）、废弃解析器、旧提示词构造器与未引用辅助函数。

### 发布工程

- `metadata.ProgramVersion` 升级为 `v1.0.0` 并支持构建期 `-ldflags -X` 版本注入；Release 工作流自动注入 tag 版本号与 `-trimpath`。

## [v0.21.1]

### 优化

- 新增 `codegraph.runtime` 配置：`auto` 优先使用本机外置 CodeGraph 平台包，缺失时回退发行包内置版；`external` 和 `embedded` 可强制选择来源。扫描和查询共用同一选择逻辑。
- 共享 `.codegraph` 数据库在 SDK 打开前校验 schema 版本，不兼容时停止并提示重建，避免不同 CodeGraph 版本隐式迁移索引。

### 测试与文档

- 增加运行时选择和索引兼容性回归测试；更新中英文配置模板、配置说明和学习 Wiki。

## [v0.21.0]

### 架构重构

- 将学习链路重构为本地 CodeGraph 结构扫描、调用关系导航和关键语义补充；仅在重要业务语义无法由本地证据确定时调用 AI，并保留独立审查与中断续跑。
- 将 Skill 生成重构为简洁入口和按需加载的业务方法、模式、规则与工作流详情，帮助后续 Agent 定位改动归属、复用已有能力并检查影响边界。
- 删除代码快照链路，按需写入运行诊断文件，文件日志默认关闭；收敛重复的学习编排和静态知识输出。

### 修复

- 修复 workspace 子项目的 `profile.root_path` 为空时，相对 `skills.paths` 被错误解析到工作区根目录并报“输出路径越界”的问题；生成和安全校验现在统一使用当前子项目根目录。

### 测试与文档

- 修正 `go.mod` 的依赖分类，使 CI 的 `go mod tidy` 检查通过；增加空根路径下的 Skills 生成和相对输出替换回归测试，并更新中英文配置、运行排障与开发构建说明。

## [v0.20.35]

### 优化

- 将 Claude/Codex 当前学习任务收敛到共享 `agent/learning` 实现，Provider 只保留进程与会话差异。
- 学习编排下沉到 `service/learncurrent`，`learn` 命令仅保留 CLI 适配；焦点分析/审查/入库/画像按阶段拆分文件。
- 学习会话字段按依赖、项目、变更、议程、知识分组，降低编排对象耦合。
- 拆除空心文件筛选控制台步骤，项目级 learn current 顶层阶段调整为 6 步。
- 焦点分析通过统一 `Mode`（full/delta）入口编排，避免调用点散落布尔分支。
- 规范化丢弃的候选写入 run journal 与 changelog，并在学习摘要中暴露丢弃数量与原因。
- Pattern 领域模型拆至独立文件；`patternview.Normalize` / `NormalizeForSave` 清空 `DiffAnchors` 等运行短暂态。
- Skill 生成在缺少已审查 DevelopmentFocus 时，可从证据路径派生导航入口，派生焦点只挂分类级引用避免死链。

### 修复

- 将 `LearningRuntime` 移出 `agent` 包，消除 `agent` ↔ `prompts` 在测试中的导入环。

### 测试与文档

- 补充 FocusBatch 分发、learncurrent 会话结构与生成焦点派生相关回归；同步更新中英文 Learning-and-Sync Wiki。

## [v0.20.34]

### 新增

- `init --skills-name <name>` 和交互式初始化支持指定 Skill 名称，保存为 `skills.name`，统一用于生成入口与输出目录；显式名称不追加 `-dev`，工作区根与子项目保持独立命名。
- 增加名称合法性校验，在写入配置或重置备份前拒绝路径分隔符、非法字符与超长名称；工作区路由读取子项目实际配置的名称和路径。

### 优化

- 将焦点源码分析与独立知识审查拆成可分别恢复的阶段，分析成功立即保存候选和事实材料；审查失败后续跑只补审查，并保存其他在途分析的成功结果，减少重复调用。
- 源码分析与串行审查流水执行并共享 Agent 调用额度，workspace 子项目不再放大根级并发；审查使用独立会话，复用源码路径、diff 引用与结构事实。
- 明确焦点独占的学习责任与可共享的只读证据边界；无关联候选跳过 Agent 规范化，单一来源保留已审查的身份、文本和置信度，规范化检查点绑定相关知识和用户上下文。
- 结构化结果失败最多执行一次携带前次输出及校验原因的修复；排队、执行、退避和修复共享阶段超时预算，避免重试不断延长运行。

### 升级说明

- checkpoint 格式升级为 schema 5，不迁移旧执行状态；升级后若有旧的未完成运行，请使用 `skills-seed sync --restart`。

### 测试与文档

- 补充阶段恢复、取消与并发预算、结构修复、规范化保真、自定义名称持久化和工作区边界回归测试；同步更新中英文命令、配置、快速开始与学习排障 Wiki。

## [v0.20.33]

### 修复

- 统一以消解符号链接后的真实路径校验 Skill 输出目录和 Markdown 本地链接，拒绝配置到项目外的生成目录、构建期间被替换为外部符号链接的输出目标，以及逃逸生成 Skill 根目录的链接。
- 使用 Go 语法解析识别 CommonMark 误判为链接的泛型、索引和调用表达式；复杂源码表达式不再触发假阳性，同时相邻的真实链接仍会执行完整性检查。

### 测试

- 补齐 CLI 入口、重试生命周期、文件变更分类、知识证据核验、领域模型、输出 manifest、仓储和同步流程等关键分支，将全仓语句覆盖率提升到 75.3%。
- 增加路径逃逸、符号链接切换、编码与文件系统错误、取消恢复及中英文输出等回归用例，并通过 race、vet 和 staticcheck 检查。

## [v0.20.32]

### 修复

- 将 Skills readiness 的手写 Markdown 链接扫描替换为标准 Markdown AST 解析，避免把 `SetCtxValue[bool](ctx, ...)` 等 Go 泛型调用和普通源码括号误判为本地链接，同时继续校验真实的内联链接、引用链接与图片。
- 补充 frontmatter、链接边界、输出替换和 manifest 异常路径测试，`skilloutput` 包覆盖率提高到 95.1%。

## [v0.20.31]

### 修复

- 将 Agent 结构化输出的 JSON Schema 校验与业务 parser 语义校验统一纳入每次调用的重试边界；即使 CLI 错误报告 success，缺少 verdict、非法枚举、回执不完整或其他契约错误也不会直接终止当前学习焦点。
- 将 Agent 自身调用超时纳入可重试错误分类；每次失败保留独立 attempt 诊断归档，重试耗尽后仍可通过 `sync --resume` 复用已完成焦点。
- 让可选 DTO 字段显式返回 `null` 时与运行时 Schema 和 Go 解码语义一致，避免本地校验制造误报。
- 补充 Claude、Codex 伪成功结构化输出、业务语义错误、超时重试和诊断归档回归测试，并提高解析链路覆盖率。

## [v0.20.30]

### 文档

- 明确生成 readiness 会校验真实本地 Markdown 引用，同时忽略行内代码、代码围栏和源码索引表达式，便于区分生成内容问题与校验器误报。

## [v0.20.29]

### 修复

- 收窄 Markdown readiness 链接识别的代码索引豁免范围，仅忽略带引号或数字索引的源码表达式，同时继续检查紧邻书写的真实 Markdown 链接，避免校验器漏报坏链接。

## [v0.20.28]

### 修复

- 修复 `sync --resume` 仍进入普通候选筛选和议程规划阶段、造成看起来从零开始的问题；恢复运行现在直接复用已保存的候选与议程，只处理尚未完成的证据焦点。
- 修正恢复诊断中的待处理数量，区分输入文件、已完成焦点和剩余焦点，避免进度统计误导。
- 强化 AI 结构化结果的统一边界校验，拒绝空 verdict、非法 reason code、缺失字段、越界置信度和无效知识标记，并补充跨运行恢复与解析回归测试。
- 修复生成 readiness 将源码索引表达式（如 `params["deadline"](RFC3339Nano)`）误识别为 Markdown 链接的问题，继续校验真实本地链接并忽略代码片段中的链接样式。

## [v0.20.27]

### 变更

- 优化 workspace `sync` 的子项目进度终态，分别显示学习变化统计、无学习变化并跳过生成，以及无学习变化但补全缺失 Skills，不再使用含糊的“完成”或带全局前缀的跳过文案。
- workspace 顶层学习结果现在聚合全部子项目的文件变化、候选模式、规范化写入和移除数量，并同步写入终端汇总、changelog 与 sync 运行记录；工作区关系未变化不再掩盖子项目学习产出。
- 补充工作区同步结果与中英文统计文案的回归测试，并同步更新配置文档和中英文 Wiki。

## [v0.20.26]

### 修复

- 统一学习统计文案，将本轮审查产出明确显示为“发现候选模式”，将包含相关既有 Pattern 的最终 upsert 数显示为“规范化写入”，避免出现“发现 5 个、保存 7 个”时被误解为超额新增。
- 同步修正分析结果、实时 `sync` 摘要、learn/sync 运行记录和 changelog 明细的中英文表述，并补充国际化回归测试。

## [v0.20.25]

### 修复

- 修复当前代码规范化结果第一次水合展开已有 Pattern 的历史 `MergedFrom` 谱系后，入库前重复校验把该合法谱系误判为未知来源的问题。
- 来源索引现在只将无歧义的历史谱系回指到当前有效 Pattern，并按主 Pattern ID 去重水合来源；当前候选仍覆盖同 ID 旧记录，存在多重归属的谱系仍会被拒绝。
- 补充 `heartbeat-driven-node-registration-and-sync` / `heartbeat-driven-node-lifecycle` 现场回归测试，以及唯一和歧义谱系的索引边界测试。

## [v0.20.24]

### 修复

- 修复当前源码全量与增量分析只在提示词中声明焦点约束、却未将焦点 ID 传入 Claude/Codex 运行时 Schema 的问题；实际供应商调用现在会按本批输入收紧焦点枚举与结果数量。
- 修复增量候选被本地证据准入拒绝后整条焦点决策一并丢失的问题；没有其他合格决策时会保留唯一的 `no_change` 回执，不再把“无可入库模式”误报为“遗漏证据焦点”。
- 补充 Claude、Codex 实际 CLI Schema 与增量准入降级的回归测试，覆盖 `api-contract-design` 失败场景。

## [v0.20.23]

### 修复

- 修复当前源码候选继承既有 `MergedFrom` 后，本地回退仍把不同能力入口误视为同一 Pattern 来源的问题；本轮候选现在统一以自己的 Pattern ID 重建来源身份，历史归并谱系不再回流为当前输入归属。
- 统一独立知识审查与最终规范化的当前候选准备边界，并补充 `RunConfiguredHealthChecks`、`RegisterConfiguredResources` 和 `config-driven-resource-initialization` 的真实失败回归测试。
- 明确 `sync --resume` 会在目标仓库源码与 checkpoint 指纹不一致时自动丢弃旧执行态并重新规划议程；CLI 升级本身不会触发该行为。

## [v0.20.22]

### 修复

- 修复当前候选与模式库已有记录使用相同 Pattern ID 时被误判为跨能力入口合并的问题；同 ID 当前候选现在作为该 Pattern 的唯一有效版本参与校验和水合。
- 统一规范化校验与水合的来源索引，避免旧记录的能力入口、证据或知识字段污染当前候选，并补充真实 capability 名称的回归测试。

## [v0.20.21]

### 修复

- 修复当前代码学习回放已保存的模式规范化决策时绕过能力入口归属校验的问题；非法合并会自动改为保留独立候选并覆盖检查点，不再使 `sync --resume` 在入库校验阶段失败。
- 补充非法检查点回放的回归测试，确保不同能力入口不会因历史决策被合并为同一条 Pattern。
- 忽略本仓运行时生成的根目录 `.skills-seed/`，避免本地学习状态被发布流程意外提交。

## [v0.20.20]

### 变更

- 将 `.skills-seed/context/` 明确收敛为非权威背景层：只能补充术语、业务背景与源码不可见事实，不能覆盖 Rule、命令权限、Workflow 或源码证据。
- 学习议程、源码/差异分析、独立知识审查、模式规范化、项目地图和权威规则提取现在都会读取用户维护的 Rule 与 Workflow 快照；Rule 约束推断边界，Workflow 不再被错误沉淀为源码模式或权威规则。
- 学习提示词只接收最小化的用户资源投影，移除时间戳和脚本元数据，避免无关信息扩大上下文。

### 修复

- 将 `skills-seed log` 的持久运行记录从可清理的 `.skills-seed/runtime/journal/` 移至 `.skills-seed/store/journal/`，不再回读已废弃的变更摘要，避免 runtime 清理后丢失历史记录。

## [v0.20.19]

### 修复

- 将运行记录从变更摘要中拆出，改为写入 `.skills-seed/runtime/journal/`；`skills-seed log` 现在优先读取该运行记录层。
- 工作区根目录的 `log` 会合并子项目运行记录，并按时间倒序输出，避免只看到根项目摘要而丢失子项细节。
- `learn`、`generate` 和 `sync` 的运行作用域现在显式传递，不再依赖项目模式推断，减少子项目与根项目记录混写。

## [v0.20.18]

### 修复

- 收紧 `user_context` 的可选上下文表达，缺失时改为显式提示，不再让提示词暗示存在未提供的用户上下文。
- 为当前代码批次增加按焦点的一对一结构约束，确保每个输入焦点都被单独回收并校验，不再允许焦点 ID 漏配或复用后静默通过。
- 补充相关提示词、Schema 和回归测试，统一这条链路的约束表达。

## [v0.20.17]

### 修复

- 为 `learning-delta-pack-analyze` 增加按焦点的一对一结构约束，`knowledge_changes` 现在会按输入焦点 ID 收窄，减少增量分析遗漏焦点的概率。
- 同步收紧 delta prompt 文案，明确要求每个输入焦点都必须返回一条决策，包括 `no_change`。
- 补充 delta schema 与 prompt 渲染回归测试，避免后续再次退回成“少一条就整体失败”的松散契约。

## [v0.20.16]

### 修复

- 新增 `skills-seed clear runtime`，用于清理 `.skills-seed/runtime` 下的运行数据；默认只清 runtime，不影响 store 和 cache。
- 为重新分析增加可配置的 runtime 预清理开关，默认开启，但在续跑场景下保守跳过，避免误删正在恢复的运行数据。
- 统一终端进度与运行时输出的语义边界，降低日志、提示词与 AI 结果混杂带来的排查成本。

## [v0.20.15]

### 修复

- 将 `preview files` 的输出改为写入 `.skills-seed/runtime/preview/files/` 的 Markdown 审查页，终端只保留报告路径并标注可删除，便于人工复核完整文件范围。
- 将工作区同步的子项目步骤前缀统一为“学习 / 生成”，让实时进度更清晰，并避免中英文提示词在运行时混用。
- 将 AI 运行时提示词统一为英文自然语言，保留最终 Skills 输出语言由配置控制的分层语义，避免提示词层与产物层混淆。

## [v0.20.14]

### 修复

- 修复 `sync` 中断续跑只完成后续阶段时学习摘要丢失的问题；已入库的模式发现数、保存数和变更范围现在会随恢复状态持久化，续跑完成后不再显示为 0，也不会误判为无变化而跳过生成。
- 为权威规则提取增加章节一对一结构化约束，要求本次输入的每个权威章节都返回覆盖回执，避免 Agent 漏返章节后在权威规则与项目地图刷新阶段失败。
- 补充中断续跑摘要、命令状态提交摘要和权威章节 Schema 的回归测试，并同步更新 Wiki 说明。

## [v0.20.13]

### 修复

- 修复 `patterns update` 未被项目运行时判定表登记的问题；在已初始化项目中执行该命令时，现在会正确加载项目容器并完成模式修订。
- 增加 `patterns update` 的启动判定回归测试，避免命令帮助、运行时初始化和实际执行路径再次不一致。

## [v0.20.12]

### 变更

- 为独立知识审查增加候选回执的一对一结构化约束：当前批次候选 ID 进入动态枚举，决策数量必须与候选数量一致，并继续由本地校验拒绝重复、遗漏和未知 ID。
- 明确审查输出中 `business_method` 与 `revision` 必须处于决策对象同级，避免模型把能力入口错误嵌入修订对象后触发解析失败。
- 收敛生成 Skill 的开发焦点入口，只展示首读参考和代表证据，减少关键词重叠造成的多焦点上下文膨胀。
- 明确 `project-spec`、业务模式和能力入口索引的职责边界，并同步中英文提示词、配置文档、Wiki 与回归测试。

## [v0.20.11]

### 变更

- 增强 Agent 调用失败诊断：归档输出 Schema、错误原因和完整 manifest，并在可重试提示中显示诊断位置。
- 按 Agent 能力生成运行时结构化输出契约；工作区画像和规则 Schema 会约束为当前有效的项目 ID，减少恢复和联动阶段的无效输出。
- 补充重试原因、诊断归档和工作区项目 ID 约束的中英文回归测试。

## [v0.20.10]

### 变更

- 强化当前代码学习的证据焦点流水线：议程只组织可复用的源码责任边界，未分配路径由可配置的覆盖批次安全网处理，并在终端区分开发焦点与覆盖批次。
- 改进中断恢复：议程规划完成后立即持久化，恢复指纹只绑定分析范围、计划契约和显式强制重跑，避免无关配置变化导致重复规划。
- 优化 Rule、Workflow、项目焦点和能力入口的生成路由，补充增量优化、渐进加载和中英文 Wiki、配置、质量实验室回归覆盖。

### 修复

- 修复学习议程覆盖回执、空候选 ID、焦点级知识审查和结构化输出契约的边界校验问题，减少无效知识进入模式库。
- 明确本地源码分析上下文准备阶段不执行 AI 调用，并统一终端提示、运行状态和恢复文案的中英文语义。

## [v0.20.9]

### 变更

- 为 `skills-seed update` 增加真实下载进度：下载阶段显示已下载大小、总大小和百分比，并继续保留查询、校验、安装阶段的动态进度。
- 自更新网络请求增加 2 分钟超时，并明确继承 `HTTPS_PROXY`、`HTTP_PROXY`、`NO_PROXY` 环境变量；网络不可达时不再无限等待。
- 同步更新中英文命令参考、Wiki 和 CLI 帮助，说明下载源、代理配置、进度显示和超时行为。

### 修复

- 修复下载过程只有 spinner、无法判断是否仍在传输的问题；进度事件按时间和字节阈值节流，避免高频刷新造成终端抖动。

## [v0.20.8]

### 变更

- 新增可恢复的选择性知识重置：`skills-seed reset all` 可清空全部可重学知识，`skills-seed reset patterns rules workflows` 可按资源组合重置；被重置的资源会移入时间戳备份，配置、长期 Context 和生成输出保持不变。
- 统一 `reset` 的命令形式为简短的位置范围参数，移除 `--all`、`--patterns`、`--rules`、`--workflows` 等重复 flag；补充中英文命令帮助、命令参考、Wiki 与全局 CLI Skill 指引。

### 修复

- 重置 patterns 时同步移除依赖的项目画像、文件快照、恢复 checkpoint 和学习历史，确保下一次 `sync` 从干净知识状态重新学习，而不是复用旧分析状态。
- 为范围拼写错误、重复指定、`all` 混用和初始化参数冲突提供本地化校验，避免错误重置范围或把选择性重置误当成完整重新初始化。

## [v0.20.7]

### 变更

- 新增 `skills-seed update`：从官方 GitHub Release 下载当前平台发布资产，校验 `checksums.txt` 后更新已安装的 CLI；支持 `--version` 指定版本，不读取或修改项目 `.skills-seed` 状态。
- 为全局 `skills-seed-cli` 操作 Skill、命令参考、Wiki 和快速开始补充 CLI 更新路由、边界与恢复说明；普通用户安装和后续更新不再依赖 Go。

### 修复

- 为自更新链路增加发布资产命名、校验失败、缺失资产、损坏压缩包和平台不支持的保护，确保失败时保留原有可执行文件。

## [v0.20.6]

### 变更

- 将生成 Skill 的审计清单从 Agent 消费目录迁移到 `.skills-seed/runtime/generated-skills/<target>/manifest.json`；清单现在记录实际输出目录，并继续校验完整生成文件哈希，避免运行时元数据污染生成 Skill。
- 重构双语 Wiki 为按任务组织的操作手册，新增命令工作台、知识维护和学习失败人工修正路径，并统一页面的下一步、相关主题和语言导航。
- 扩大全局 `skills-seed-cli` 的触发描述：初始化、学习、同步、生成、检查以及 Pattern、Rule、Workflow 维护等自然语言操作都会命中，无需用户准确说出 CLI 子命令。
- 为 Workflow 明确脚本归属与路径基准：关联脚本保存于所属 `.skills-seed/workflows/<id>/scripts/`；workspace 工作流使用 workspace 根相对路径，项目及子项目工作流使用目标项目根相对路径，生成时脚本投影到 `scripts/workflows/<id>/`。

### 修复

- 修复全局 CLI Skill 对“添加工作流”“修正规则”等自然语言维护请求命中不足的问题，并统一 CLI Skill 中的增量文件预览示例。

## [v0.20.5]

### 修复

- 修复 Codex 严格结构化输出提供方拒绝含可选字段的 JSON Schema。Codex 现在使用通用严格 Schema 投影：递归补全对象 `required`，并以可空值或空集合保留原始 DTO 的可选语义，同时校正可选枚举的 `null` 约束。

## [v0.20.4]

### 变更

- 权威规则同步升级为“提取 + 独立复核”的完整两阶段链路：复核 Agent 只重读同一批用户指令来源与初次候选，按不可变章节目录返回完整替换结果；程序继续负责来源、章节、范围与命令策略校验。
- 最终 Skill 的开发焦点路由现在先按已知改动路径筛选，再补充需求语义；多焦点命中时要求并读全部参考并用证据消歧，无法确定时明确报告边界。

### 修复

- 修复入口 Skill 无条件“当前代码优先”可能覆盖用户权威约束的问题。显式规则现在定义可修改边界和命令权限，代码只用于校正陈旧的源码学习摘要。
- 修复构建、CI 与自动化文件可被当作权威命令许可、以及“用户手动执行”被误投影为 `requires_authorization` 的风险；自动化文件不再单独授予命令权限，`forbidden`、`describe_only`、`requires_authorization` 与 `allowed` 的语义在生成入口中明确展示。
- 修复临时覆盖焦点可能进入长期开发焦点导航，以及等价权威规则投影去重可能误删不同约束的问题。

## [v0.20.2]

### 变更

- 简化独立知识审查中的能力入口契约：完整 `business_method` 表示设置或替换，省略即移除，消除状态字段与对象字段互相矛盾的无效输出；审查提示词要求打开直接关联源码中的精确定义，保留完整签名、前置条件和结果语义。

### 修复

- 修复候选证据位于调用方、可复用能力定义位于直接关联实现时被错误拒绝的问题；本地层继续校验完整能力契约和安全的项目相对位置，语义关联由独立源码审查确认。
- 修复 Claude/Codex 可重试错误统一记录为 `ERROR` 却只显示截断原始 JSON 的问题；现在识别结构化输出 Schema 重试耗尽，并在终端与结构化日志中输出本地化的具体原因、调用信息和原始归档路径。

## [v0.20.1]

### 变更

- 扩大项目与工作区 Skill 的 frontmatter 触发语义：保留项目名称作为范围信号，覆盖需求实现、问题排查、业务流程、接口与数据契约、配置、模块边界、Rule/Workflow、生成产物、影响分析和验证任务，不再由项目语言缩窄首次命中范围。
- 为 `.test/quality` 增加可配置的入口 frontmatter 契约，从正文加载前可见的 `name` 和 `description` 独立评测触发完整度、命名和长度；评分引擎不包含特定项目、语言、框架或业务判断。
- 将生成 Skill 的用户 Rule 投影调整到根级 `rules/`，与 `workflows/` 同级，并同步生成计划、链接、文档和回归测试。

### 修复

- 修复失效权威文件符号链接在项目准备阶段被错误报告为“获取当前目录失败”的问题；现在保留权威源路径和原始错误链，并按当前 CLI 语言显示准确的阶段上下文。
- 修复独立知识审查在能力入口已由候选自身完整记录、但该位置未重复出现在普通证据列表时错误拒绝的问题；审查仍禁止引入候选边界之外的位置。

## [v0.20.0]

### 变更

- 以 `docs/ULTIMATE_GOAL.md` 为验收契约重构知识生产流水线，明确分离权威规则提取、项目地图刷新、源码证据学习、独立知识审查、全局规范化和最终 Skill 投影；生产逻辑与提示词不包含特定项目、语言、框架或质量夹具判断。
- 将学习议程升级为证据焦点模型：本地候选完整进入规划，Agent 按源码责任和决策边界组织焦点并返回显式跳过回执；当前分析和 diff 学习共享结构化上下文、证据归属与严格输出契约。
- 独立知识审查改为焦点级串行流水线，同一焦点候选保持在一次 Agent 调用中，每个焦点完成后立即保存 checkpoint，全部焦点通过后再执行一次跨焦点全局规范化；移除固定候选条数切批。
- 新增项目 Rule 的完整维护和生成链路，Rule 与 Workflow 均以 `.skills-seed` 为单一事实源，统一使用 `--content`；同名输入默认在已有内容上由独立提示词增量优化，只有 `--overwrite` 才完整替换。
- 重构生成 Skill 的知识边界与按需加载结构，权威约束、源码知识、能力入口、用户 Rule 和 Workflow 分别投影；删除从源码猜测测试/部署流程、冗余验证矩阵和重复聚合内容，并增加交付就绪检查及生成 manifest。
- 扩充 `.test/quality` 为稳定的 100 分质量评测体系，加入通用多业务 fixture、权威规则覆盖、能力入口、架构关系、证据链接、渐进加载、输出稳定性和生产提示词独立性门禁；测试资源全部保留在 `.test/quality`。
- 统一 Claude/Codex 结构化任务执行、DTO Schema、prompt 输入文件和输出归档，权威章节、学习焦点、知识审查及规范化均使用可校验的一对一回执，并继续保留本地确定性所有权和证据校验。
- 优化 8 阶段终端流水线和中英文 i18n，展示候选准备、议程焦点、隔离分析、焦点级审查、知识入库、权威提取、项目地图和 Skill 就绪状态；CLI 运行错误只输出一次当前语言前缀。

### 修复

- 修复学习规划的跳过回执引用不存在路径、权威规则引用空章节或未知章节时直接阻断同步的问题，从输入收集和结构化归属边界校验真实来源。
- 修复独立知识审查中 `accept`/`reject` 携带无效 revision、能力入口隐式 `keep` 导致不完整回执，以及未经证据证明的安全、原子性、排序或一致性结论可能被保留的问题。
- 修复 API 及项目关键约束可能淹没在画像摘要、业务路由机械聚类、模块依赖自环或错误路径、能力入口索引名不副实和 reference 重复加载的问题。
- 修复 workspace 根 Rule 必须机械影响多个子项目、同名 Rule/Workflow 默认拒绝更新，以及作用范围可能被 Agent 猜测扩大的问题。
- 修复命令权限与 Workflow 安全边界冲突、源码流程被误写为用户工作流，以及生成目录可能被反向学习为权威事实的问题。
- 修复旧命令状态 schema 自动删除恢复信息的问题；不兼容 checkpoint 现在保留原文件并显式报错，由用户决定是否使用 `sync --restart`。
- 修复 Cobra 固定英文 `Error:` 与应用层本地化错误重复输出的问题；中文模式只显示 `错误:`，英文模式只显示 `Error:`。

## [v0.15.5]

### 变更

- 放宽用户工作流优化模板，工作流正文改为按任务选择合适的 Markdown 结构，不再强制固定章节或要求所有工作流包含 Validation / 回滚内容。
- 更新 workflow 命令文档、配置文档、prompt 文档和 CLI Skill 参考，明确工作流内容结构可按任务调整，校验步骤只在相关场景保留。

### 修复

- 修复同名工作流合并时，把章节命名、可选章节或文档内容格式变化误判为冲突的问题；当新输入是在放宽或收窄格式要求时，优先更新工作流正文。
- 修复未提供 `--name` 时，AI 生成中文标题会触发“不安全的标题”并阻断保存的问题；标题继续作为展示名，安全 ID 会从用户输入生成稳定哈希兜底。
- 修复 workspace 模式下仍提示旧命令 `skills-seed add` 的问题，统一改为 `skills-seed workspace add`。
- 修复工作流摘要提取可能把“适用于以下场景：”这类短标签行当作摘要的问题。

## [v0.15.4]

### 变更

- 将当前代码学习的焦点分析彻底改为独立 runtime 调用，并通过共享 runtime 上下文承接议程规划结果，避免串行 batch 复用同一分析会话导致上下文膨胀。
- 新增当前学习模式的 AI 合并优化：AI 只输出候选来源归属和规范化建议，本地规范化服务继续负责字段补齐、覆盖率恢复、严格校验、checkpoint 和入库；AI 失败或输出不合格时自动降级到本地确定性路径。
- 收紧生成 Skill 模板和学习提示词，业务/分类 reference 默认输出路由说明而不是长模式摘要，并明确源码学习结果不是权威硬规则或安全保证。

### 修复

- 修复当前学习后续 batch 因新开或复用会话策略不清而重复读取上下文、分析焦点过多且运行变慢的问题。
- 修复类似 `html.UnescapeString` 这类源码观察可能被学习或生成模板误表达为 XSS 防护结论的问题。

## [v0.15.3]

### 变更

- 工作区画像与规范的 Agent 输出 schema 现在会按当前 workspace 配置动态收窄项目 ID，`project_id`、`from_project_id`、`producers`、`consumers`、`affected_projects` 和 `project_ids` 只能使用已配置的子项目 ID。
- `learning.current.structural.provider: auto` 的语义调整为优先使用 CodeGraph，并在 CodeGraph 命令或索引不可用时回退内嵌 tree-sitter；显式 `provider: codegraph` 仍保持强制 CodeGraph。

### 修复

- 修复工作区关系学习中根工作区名称可能被 Agent 当成子项目 ID，导致 `unknown project "ntls-workspace"` 之类错误的问题。
- 修复 GitHub CI 环境未安装 `codegraph` 时，项目画像符号校验和生成阶段证据过滤测试失败的问题。

## [v0.15.2]

### 变更

- 调整工作区 `sync` 流程：每个子项目按“学习当前代码库 -> 生成该子项目 skills”独立完成，所有子项目处理完毕后再生成工作区根 skills，工作区聚合逻辑继续保持在根项目边界内。
- 优化工作区同步进度输出，降低子项目并发日志噪声，并在刷新行中展示当前子项目、步骤和耗时，便于定位长时间运行或失败的子单元。
- 将当前学习的模式整理从 Agent 提示词迁移为本地确定性归一化、合并和校验流程，删除 `learning-pattern-curate` 提示词和 `--curation-output` 调试出口，减少一次 AI 往返和 schema 漂移风险。
- 改进生成 skills 的知识快照质量：合并重复模式，优先使用仓库证据支持的验证命令，补全测试覆盖缺口提示，并避免输出空洞的通用工具章节。

### 修复

- 修复 Agent 已返回合法 JSON 时仍先进入修复流程，导致嵌套对象被误提取为顶层结果并触发 `unknown field "needed"` 或 `unknown field "profile_refresh_recommended"` 的学习失败问题。
- 升级 `github.com/silaswei-io/jsonrepair-go` 到 `v1.1.2`，并在本地 JSON 解析入口增加合法 JSON 快路径，确保正常结构化输出按原始 JSON 严格解析。
- 修复工作区断点续跑时子项目流程状态与终端提示不一致的问题，避免看起来全新开始但实际复用子项目学习记忆。

## [v0.15.1]

### 变更

- 简化 Agent 模型配置，只保留 `agent.model` 与 `init --agent-model`；空值继承本机 Agent CLI 默认模型，避免引入 profile、effort、预算或 provider 专属配置。
- Claude 与 Codex 调用统一从 `agent.model` 派生 `--model` 参数，初始化交互仅在高级选项中询问模型名，并在执行摘要中显示当前模型来源。
- workspace 新初始化的子项目会继承根仓 `agent.model`，确保低成本模型设置在多项目学习中一致生效。
- 同步配置模板、README、命令文档和配置文档，明确模型名格式由具体 Agent CLI 决定。

### 修复

- 清理未发布测试配置中的 `agent.profile`、`agent.effort`、`agent.max_budget_usd` 和 `agent.provider_options` 残留，避免旧草案字段继续污染配置文件。
- 修复 Agent 工厂测试签名调整后的未用导入和模型运行参数传递覆盖不足问题。

## [v0.15.0]

### 变更

- 将当前代码学习重构为独立 runtime 调用流程：候选收敛、学习议程规划、证据焦点分析、增量 diff 分析和项目画像同步分别使用单次结构化调用，跨阶段上下文通过 runtime 文件显式传递，避免长会话上下文膨胀。
- 重写学习提示词架构，统一 `learning-*` 与 `core-*` 命名，强化源码证据、业务模式、代码模式、边界说明、召回优先和反泛化要求，并删除无状态学习、旧分析单元、fix/check/review/history 等非核心提示词与命令路径。
- 引入统一 JSON 解析工具，所有 Agent 结构化输出先从文本中提取并修复 JSON，再按目标 schema 严格解析，兼容 Claude/Codex 返回 Markdown 代码块、前置说明或局部格式错误的情况。
- 收敛内部包架构：删除含义不清的 `internal/pkg`，将日志和进度移动到 `internal/terminal`；将项目路径能力移动到 `internal/projectpath`；将源码分类移动到 `internal/sourcecode`；将知识展示子包合并为 `internal/knowledge`。
- 将 Go 版本提升到 `go 1.26`，并同步更新配置、命令、提示词和 Skill 模板文档。

### 修复

- 修复 Agent 成功返回但 structured output 被包在普通文本或 Markdown JSON 代码块中时学习失败的问题。
- 修复终端阶段输出滞后、AI 候选收敛长时间无可见进度，以及失败后诊断信息不够直接的问题。
- 修复增量学习和工作区学习中焦点编号、重复焦点、项目画像刷新和模式策展边界不清导致的重复分析或覆盖回退问题。
- 修复生成 Skill 中部分覆盖警告、知识声明和验证建议文案绕过 i18n、学习结果被误表达为权威硬规则、以及模板/代码结构说明不一致的问题。
- 删除 token 费用/用量计算与相关冗余状态，避免不准确统计影响终端输出和架构复杂度。

## [v0.14.2]

### 变更

- 统一 Agent CLI 重试流程，Claude/Codex 共享重试、进度恢复和可重试错误判断，减少运行时分支差异。
- 收敛 Agent Token 消耗展示：终端、诊断字段和运行时 manifest 只输出 Token 统计，不再输出费用明细。
- 改进工作区关系学习的候选归一化，配置继续作为项目身份真源，AI 输出中的项目路径别名、外部系统名称和无效路径会在进入严格校验前规范化或丢弃。

### 修复

- 修复工作区画像学习中平台名、镜像仓库、Jenkins URL 或不存在根路径被写入 `shared`/`contracts`/`infra` 后导致学习失败的问题。
- 修复 workspace 默认路由与影响路由重复、子项目路径别名导致未知项目、以及工作区路径消费者/生产者合并不完整的问题。
- 修复仅保存工作流但尚无模式时生成提示不准确的问题。

## [v0.14.1]

### 变更

- 移除质量不足且扩大架构复杂度的 `local`/`hybrid` 学习后端，当前代码、历史提交、项目画像和模式策展恢复为一致的 Agent 学习链路；CodeGraph 继续作为结构化源码分析与符号校验能力使用。
- 将项目工程规则建模为带来源和证据的独立知识类型，从仓库级说明文件提取可执行规则，并在生成 Skill 时与源码学习模式明确分层。
- 重构工作区画像和规范边界：配置负责项目身份，Agent 只负责关系事实与候选指导；项目引用改为带类型的强类型引用，系统规则、用户规则和分析建议分别表达。
- 统一工作区子项目 Skill 目标解析，学习与生成共享同一条配置解析和旧默认路径规范化链路。

### 修复

- 修复本地学习模式触发空指针崩溃、少量低质量模式以及历史学习语义退化的问题，并删除对应的本地分析、确定性策展和源码采集冗余代码。
- 修复恢复状态只保存简化文件输入而丢失哈希算法、时间、来源、筛选原因和分析状态的问题；未完成运行现在可基于完整文件记录可靠恢复。
- 修复工作区关系指纹发生变化时仍跳过分析、AI 结果覆盖配置默认路由或系统规则，以及未知项目引用延迟到生成阶段才暴露的问题。
- 修复子项目路由仍可能指向旧 `skills-seed-skills` 目录、规则证据路径通过符号链接越出项目根目录，以及无测试文件的 Go module 缺少基础编译校验命令的问题。

## [v0.14.0]

### 变更

- 新增 `learning.backend: local|hybrid|agent`。默认 `hybrid` 使用 CodeGraph 本地规划分析单元并提取确定性模式，仅把未覆盖文件和有竞争关系的策展候选交给 Agent；`local` 学习全流程不创建 Agent，`agent` 保留完整 AI 流程。
- 将本地源码事实收敛到共享 `SymbolCollector`：`auto`/`codegraph` 优先使用并维护 CodeGraph，`auto` 不可用时才回退 tree-sitter；本地模式只在同类源码信号有重复证据时成立。
- 将当前模式策展拆成确定性候选和疑难候选，疑难候选以最多 25 条的小批次调用 Agent；每个批次独立 checkpoint，最终结果统一做来源归属、覆盖校验和一次原子模式库变更。
- 将 `learn history` 弱化为纯本地历史证据增强：只把 Git 变更路径关联到已有模式的源码证据，幂等记录提交、首次/末次出现和共同变更路径，不再从历史调用 Agent 生成新模式。

### 修复

- 修复学习后端切换后复用不兼容恢复状态、旧 checkpoint schema 阻断新运行，以及工作区新子项目未继承根学习后端的问题。
- 修复纯本地学习仍要求 Agent provider/CLI 可用，以及项目画像和工作区画像仍可能调用 Agent 的问题。

## [v0.13.12]

### 变更

- 将 CodeGraph 索引生命周期、结构化上下文和源码符号解析收敛为共享基础设施；`auto` 默认稳定使用并自动维护 CodeGraph，只有显式配置 `treesitter` 时才使用内嵌解析器，同时升级 gotreesitter 以修复深层语法树解析的栈溢出问题。
- 重构当前代码与工作区学习为有状态运行对象。分析单元结果逐批写入 command cache，恢复时从首个未完成单元继续；项目日志、worker 日志作用域和工作区并发错误现在保留真实来源。
- 将文件指纹和源码快照提交延后到全部单元分析、项目画像、模式策展及模式库写入成功之后，避免中断后把未入库结果误标记为已学习。
- 模式策展新增候选集合绑定的决策 checkpoint，并支持 `sync --resume --curation-output` 导入既有 Claude/Codex 结构化归档；本地校验或入库失败后可直接重放，不再重复消耗 AI Token。
- 源码位置验证统一通过可切换的 symbol resolver，生成阶段复用相同 CodeGraph/tree-sitter 事实目录，减少学习、校验和 Skills 生成之间的解析差异。

### 修复

- 修复 AI 策展对同一 source 同时保留、合并和丢弃时产生重复所有权、重复 dropped 决策或覆盖缺口的问题；同 ID 输出优先拥有自身来源，无明确归属的冲突交给本地确定性恢复，最终严格校验保持不变。
- 修复工作区某个子项目失败后返回兄弟任务取消错误、项目最终错误未写入对应日志、worker goroutine 丢失日志 scope，以及已完成项目再次运行仍重新筛选、规划和分析的问题。
- 修复分析计划未完整覆盖过滤后代码文件时仍提前进入项目画像、部分单元完成即提交文件状态，以及恢复状态与当前调用参数不一致时复用旧计划的问题。
- 修复文件筛选和分析单元规划无法读取按路径引用的 runtime 输入或必要仓库源码，以及生成阶段重复解析源码、验证符号来源不一致的问题。

## [v0.13.11]

### 变更

- 重构生成 Skill 的知识模型，将内容明确分为用户/内置规则、源码支持的可复用解决方案和弱证据观察；入口 Skill 补齐调试、测试、API、插件、数据库迁移和架构分析等触发语义，并为长 reference、验证策略、业务入口和源码位置提供更紧凑的按需路由。
- 收敛 generator、knowledge、domain 和 template 的职责边界，移除 Claude/Codex 重复项目模板、基于字符串猜测的规则弱化与业务分组，以及 generator 对 Agent DTO 的依赖；项目画像、模式证据、业务入口和验证命令改由强类型本地模型统一生成。
- `learn current` 语义策展改为最小 AI 契约：Agent 只输出规范文本、置信度和真实 `source_ids`，示例、证据、业务方法、频次、来源及统计由本地代码从输入恢复；未分类候选只做确定性本地恢复，不再完整重跑昂贵的策展请求。
- 文件筛选、分析单元规划和模式策展标记为自包含 prompt-only 任务；Claude 禁用仓库读取工具，避免模型在已提供完整输入时重复 Read/Glob/Grep/LS。代码分析和项目画像仍保留只读源码工具。
- Agent runtime 归档按调用 attempt 独立保存，并在 manifest 中记录输入、输出、缓存和费用；控制台将非缓存 Token 与上下文处理量分开展示，失败调用也计入汇总。
- `learn current` 终端阶段改为“AI 策展模式 → 校验策展结果 → 写入模式库”，并将 learner API 命名收敛为 `CurateAndSavePatterns`，避免把长耗时 AI 调用误显示成磁盘保存。
- 生成 Skill 将验证命令和本地测试事实分别集中到 `references/validation.md` 与 `references/testing.md`；Go 测试矩阵由真实 `go.mod` 和 `_test.go` 确定性生成，并按最近 module 给出工作目录、命令、测试数和源码证据。
- 发布脚本保留 Go 测试、vet、staticcheck 和构建门禁，不再运行外部 shell 质量用例，也移除对应的 `--skip-quality` 分支。

### 修复

- 修复 `error_max_structured_output_retries` 被误报为 API 速率限制、30 分钟 deadline 只显示 `signal: killed`，以及重试 attempt 覆盖前一次 runtime 证据的问题。
- 修复策展结果引用虚构来源 ID 时触发完整 AI 重试、未知 dropped 条目污染覆盖率，以及同一候选同时出现在 canonical pattern 和 dropped 中导致最终入库失败的问题；`compact --ai` 继续保持严格失败语义。
- 修复中断发生在项目画像或模式策展阶段时重复分析已完成单元的问题；恢复状态现在保存完整分析结果和画像提交状态，`sync --resume` 可以直接从未完成的策展/持久化阶段继续。
- 修复生成 Skill 中零证据结论、重复模式、空项目规则、无验证闭环、过长 reference 无目录、局部学习结果被渲染成硬约束，以及业务入口被通用目录名错误分组的问题。
- 修复验证命令分类接受部署、启动等非验证命令，路径清理和业务路由依赖语言/框架特例，以及来源证据排序与最终主来源不一致的问题。
- 修复验证矩阵把业务源码误当作命令证据、无作用域的 `jzero gen` 仅凭语义关联到无关业务函数，以及验证内容在入口、规范和概览中重复漂移的问题。
- 修复工作区子项目仍路由到旧 `skills-seed-skills/SKILL.md`、入口重复列出全部业务详情链接，以及学习结果把 Base64 等编码手段描述为安全存储或安全传输的问题。

## [v0.13.10]

### 变更

- Claude 与 Codex 统一使用 DTO 生成的 JSON Schema 约束原生结构化输出，解析层收敛为 `jsonrepair-go` 语法修复加严格 DTO 解码，并统一拒绝空 Agent 结果、未知字段和错误结构。
- 重构 `learn current` 执行边界，将准备、变更检测、文件筛选、单元分析、进度和持久化拆分为独立职责；恢复状态新增调用指纹、Schema 版本和产物已提交标记，避免不兼容调用复用旧计划或重复写入学习结果。
- 当前代码学习新增源码级 pattern 证据校验与策展结果回填，校验文件、符号、行号、示例和证据来源，并按真实证据重新计算频次与置信度，减少无依据、重复或跨作用域污染的模式。
- 新增 `workflow show` 的表格/JSON 摘要与详情查询、workspace 子项目查询、冲突结果处理和稳定重名编号；工作流文档及脚本现在通过生成 Skills 的模板和事务目录输出。
- 新增 `cli-skills install|uninstall`，由 skills-seed 完整生成和管理全局 `skills-seed-cli` 操作 Skill，并通过版本及 prompt/skills 模板指纹判断是否需要更新。
- 生成 Skills 改为独占管理配置输出目录，通过同级 staging、持久化事务记录、目标锁、发布前路径复检和失败回滚完整替换；默认目录统一为 `<project-name>-dev` 和 `<workspace-name>-workspace-dev`，并清理旧 workspace 输出。
- 用户可见错误、命令索引、workspace fallback、弱证据提示和自动修复补丁头补齐中英文 i18n；工作流文档、Git hook 与 prompt scaffold 清理改用嵌入模板作为单一来源。

### 修复

- 修复 `learn current` 中断恢复时可能丢失已完成单元、重复持久化 patterns/profile、复用不兼容参数状态或吞掉历史学习/指纹提交错误的问题。
- 修复并发分析进度在完成计数、运行中单元和稳定顺序上的状态不一致，并确保批量结果按原计划顺序合并。
- 修复目录级生成和快照替换可能留下半成品、误覆盖路径边界变化目标或无法从中断发布恢复的问题。
- 修复英文 Skills 中出现中文 workspace 默认规则、AutoFix 消息模板参数未展开，以及 seed context 默认脚手架与源模板重复维护的问题。

## [v0.13.9]

### 修复

- Agent CLI 触发可重试的速率限制或过载错误时，终端现在会稳定输出包含等待时间和 API 原因的重试提示，避免动态进度行刷新后丢失具体原因。
- Claude / Codex 的可重试调用失败不再打印成最终的 “CLI 调用失败” 警告，避免后续重试成功后仍让用户误以为本轮 AI 文件筛选失败。

## [v0.13.8]

### 变更

- 提示词学习、整理和当前代码分析流程增加共享抽象层级规则，统一区分事实、局部实现、项目模式和工作区规则，减少弱事实或代码摘要进入 pattern。
- 当前代码学习、项目画像、工作区画像、工作流整理和修复生成 prompt 补充稳定排序、证据边界和抽象层级说明，提高重复运行时的输出稳定性和可路由性。

### 修复

- 运行时 prompt / Agent 输出归档继续使用秒级时间戳，并在同一秒内追加递增序号，避免重复任务覆盖调试文件，同时不引入微秒或纳秒级文件名。
- 修复显式传入 runtime ID 时仍会额外消耗自动 ID 序号的问题，避免后续自动生成的 runtime 文件名出现无意义跳号。
- 用户手工定义 pattern 的 prompt 不再追加代码学习专用抽象规则，避免把无源码证据的人工约定误判为不可沉淀。

## [v0.13.7]

### 变更

- 初始化交互和默认配置模板补充 `learning.current.mode` 与 `learning.current.scope` 的选择建议，明确 `normal` / `flow` 是默认稳妥组合，并说明 `fast`、`deep`、`domain`、`module` 的适用边界。
- 配置文档同步扩展学习模式和分析单元切分范围说明，帮助用户在高层长期规则、流程级稳定拆分和模块化仓库之间选择合适策略。
- 分析单元规划和当前代码学习 prompt 明确要求按当前配置的 mode / scope 决策，避免模型在不同学习模式或切分策略之间折中混用。

## [v0.13.6]

### 修复

- 运行时 AI 输出契约增加最终自检要求：模型在返回前必须同时检查 JSON 可解析性和目标语言一致性，若自然语言字段不符合 `skills.locale`，需要先在内部翻译或重写后再输出，避免英文 Skills 中混入中文 learned pattern。
- 语言自检明确只约束用户可见自然语言字段；任务要求原样复制的代码片段可以保留源码注释和字符串字面量，避免破坏证据片段。

## [v0.13.5]

### 变更

- `learn current` / `sync` 的 AI 文件筛选会识别大候选集里的超宽 `include` 结果；当模型返回过大的目录或通配符时，优先保留显式 `selected_paths`，否则只保留带入口、编排、服务、模型、配置等结构信号的文件，避免大项目重新膨胀到整包学习。
- 当前代码批量学习 prompt 拆出可复用的 pattern evidence 追加片段，并收紧候选准入、证据片段、画像增量和验证命令规则，降低弱事实、未确认路径和过长示例进入 patterns / profile 的概率。
- 生成 Skills 的验证命令矩阵只展示能由证据映射到具体改动范围的命令；其它已学习命令保留为待确认清单，避免把全局测试、构建或泛化 check 误写成精确验证建议。
- README 增加 medusa-demo 真实项目案例入口，并新增案例文档说明默认 `sync` 生成的项目级 Skill 与手写任务 Skills 的互补关系和价值边界。

### 修复

- 清理项目画像中的 `unconfirmed`、`unknown`、`待确认` 等占位路径，生成前直接丢弃缺少真实路径的模块和工具方法，避免无证据位置污染 `project-spec`、模块索引和工具索引。
- 输出契约追加模板补充 JSON 字符串转义要求，防止模型在代码片段或正则内容中输出 `\s`、`\ ` 等非法 JSON escape。
- 修复 runtime prompt 文件名在 batch 标签下重复拼接的问题，让 `pattern-learn-current-batch` 搭配 `batch-008` 生成更稳定的 runtime slug。
- 新增 Prompt 模板说明文档，记录 loader 模板、append 模板和生产调用关系，降低后续压缩 prompt 时的维护风险。

## [v0.13.4]

### 变更

- `learn current` / `sync` 的文件筛选和分析单元规划会优先使用 CodeGraph 结构化上下文；缺少索引或索引异常时会自动初始化、同步或修复，只有真正不可用时才降级到内嵌 tree-sitter。
- 分析规划和项目画像 prompt 不再内联展开完整候选/焦点文件列表，改为将路径清单去重、排序后写入 runtime 输入文件，并在 prompt 中只引用文件路径和数量，减少大项目 prompt 噪音。
- 文件筛选、分析单元规划和当前代码学习 prompt 增加稳定决策规则；最终 JSON 输出契约也补充通用稳定排序约束，降低相同输入下的随机漂移。

### 修复

- 移除 AI 文件筛选固定数量预算残留，保留结果完全由相关性建议和本地校验决定，避免大项目被意外收敛到固定文件数。
- 收敛本地过滤、AI 文件筛选和文件指纹提交的终端输出，只展示源数量、过滤数量和最终数量等关键关系，详细诊断继续写入 runtime 日志。
- 将 AI 文件筛选前的结构化上下文收集拆到独立边界，避免 tree-sitter 在无明确 seed 时触发全仓扫描，并让结构化上下文传递链路可测试。

## [v0.13.3]

### 变更

- `learn current` / `sync` 的 AI 文件选择改为将完整候选文件列表与元数据写入 runtime，再由 AI 基于文件路径、状态、大小和类型给出相关性建议，移除 gotree 结构索引和候选确认阶段，让文件选择链路更直接、可排查。
- 收敛语言配置职责：`locale` 只负责工具输出、配置模板和 seed context 模板语言；`skills.locale` 统一负责运行时 AI 输出契约、学习沉淀内容和生成 Skills 语言，避免工具语言与 Skills 内容语言交叉混用。
- 将本地 Agent 项目记忆文件 `AGENTS.md` 加入忽略规则并从仓库跟踪中移除，避免个人/本地协作规则进入远程代码仓库。

### 修复

- 清理文件选择和命令依赖注入链路中随 gotree 结构索引遗留的类型、helper、测试夹具和提示词字段，减少运行时 prompt 与 Go DTO 的漂移风险。
- 收敛生成 skill 名称与 workspace 子项目 skill 路径解析规则，避免 generator / workspace 重复维护命名逻辑，并防止 workspace 学习输入读取阶段创建子项目默认配置。

## [v0.13.2]

### 修复

- 清理 `staticcheck` 发现的未使用函数、无效 append、可简化结构转换和冗余格式化调用，让 `staticcheck ./...` 可以作为有效质量门禁运行。
- 将 bbolt 锁超时判断迁移到新版 `go.etcd.io/bbolt/errors` 错误变量，避免依赖已废弃的 `bolt.ErrTimeout`。
- 删除测试包中未使用的 helper 和历史遗留类型，减少后续重构时的噪音。

## [v0.13.1]

### 变更

- `learn current` / `sync` 的文件选择拆分为本地过滤、gotree 结构索引、gotree 文件确认、AI 文件选择和 AI 单元选择等清晰阶段，终端进度只展示关键阶段，细节指标写入日志和统一摘要。
- 大型项目的 AI 文件选择现在使用 gotreesitter 结构索引生成高价值入口候选，避免把超长文件树直接塞进 Agent prompt，并减少不同运行间分析文件数量的大幅波动。
- 运行时 AI JSON 输出契约改为由 Go DTO 生成，提示词不再手写易漂移的 JSON 字段说明，降低模型输出字段类型和解析结构不一致的风险。
- 将初始化生成的长期上下文模板移到 `embedfs/templates/seed/context/`，让运行时 prompt、种子模板和生成 Skills 模板职责更清晰。

### 修复

- 修复多个学习/画像/生成 prompt 中 JSON 字段说明与 Go 解析结构不一致的问题，包括验证命令证据、画像增量、位置字段和批量单元输出。
- 修复恢复上次分析计划时终端摘要口径不清晰的问题，现在展示源文件数量、本地过滤后计划输入、发送给 AI 文件选择、AI 最终选择、恢复后待分析文件和分析单元。
- AI 输出解析继续保留 `jsonrepair-go` 作为通用 JSON 修复能力，但移除额外补丁式兼容解析，失败从源头通过契约和提示词约束修复。

## [v0.13.0]

### 变更

- 将运行时 AI prompt 模板收敛为英文单源模板，移除独立 `.en-US` 运行时模板，减少中英文模板漂移和维护成本。
- `skills.locale` 现在明确控制 AI 学习输出、生成 Skills 以及沉淀内容语言；运行时 prompt 通过统一输出契约要求模型按目标语言输出，同时保留代码标识、路径、命令和配置键。
- 删除废弃的 workspace runtime prompt 模板路径，workspace profile/spec 学习继续通过 loader prompt 体系渲染，避免长期 context 模板和运行时分析模板职责混在一起。
- README、命令文档、配置文档和模板说明补充核心特性、`skills.locale` 语义以及运行时 prompt 单源模板规则。

### 修复

- 修复未显式传入 Skills 语言时 prompt loader 会回退到工具界面语言的问题，默认改为使用内置 Skills 语言配置，避免中文工具界面意外改变 AI 输出语言。
- 输出契约尾部模板现在按目标语言渲染输出语言规则，保证 JSON 输出约束始终追加在用户上下文之后。

## [v0.12.2]

### 变更

- 将 `.skills-seed/context/` 的长期上下文文件命名收敛为 `background.md`、`constraints.md`、`terminology.md` 和 `workspace.md`，并更新 README、命令文档、配置文档和模板说明。
- 初始化流程会清理旧的 `project.md`、`rules.md`、`glossary.md` 以及废弃的 `.skills-seed/prompts/` 目录，避免旧 prompt 脚手架继续参与运行时上下文合并。
- 生成层会把弱证据或局部模式降级为复核线索，并为覆盖不足的业务分组输出提示，减少单条证据被写成硬约束的风险。
- 收紧 command 架构边界，新增 `internal/service/syncflow` 承载 sync 学习后生成的应用流程，`sync` 和 `workspace` 命令不再横向依赖其它 command 包。

### 修复

- 生成 references 前会过滤不存在的代码片段示例，并更保守地处理疑似非项目相对路径，避免误删 URL、外部标识或普通描述文本。
- workspace context 模板不再写入运行时占位符和分析目标文案，保持它作为长期可编辑项目上下文的职责。

## [v0.12.1]

### 变更

- 将初始化生成的长期 AI 上下文收敛到 `.skills-seed/context/`，新增 `project.md`、`rules.md`、`glossary.md` 和 workspace 上下文文件，并在运行时渲染中按 context 片段合并用户实际填写的内容。
- `learn current` 新增候选模式入库预算和当前改动规模画像，支持按单元、单次运行、极小/小改动、置信度和可路由证据限制新增模式，减少小改动产生碎片规则。
- 为 pattern 增加生命周期字段，默认只让 active 模式参与 check、curate、generate 和统计流程，为后续陈旧/替代/废弃模式治理保留状态边界。
- 更新 README、命令文档、配置文档和默认配置模板，说明新的项目上下文目录与 `learning.current.budget` 配置。

### 修复

- 修复学习和项目画像提示词中的 JSON 契约与代码结构不一致的问题，移除已不匹配的 `business_method.layer` 示例，并明确业务方法、画像增量、证据位置和验证命令等字段的字符串、数组、对象和数值类型约束。
- 清理未填写的旧 prompt 脚手架时会保留已有用户内容，避免迁移到 context 目录时把真实项目补充误删。

## [v0.12.0]

### 变更

- 重构 Skills 生成架构，新增 `internal/skillgen` 生成计划与渲染器，将生成计划构建、模板渲染和文件写入边界拆分清楚，减少 generator 服务内的写文件和模板分支逻辑。
- 新增 `internal/knowledge` 分层，分别承载策略判定、业务路由、验证命令选择和规则断言视图；生成层改为消费稳定知识视图，不再在模板适配代码里混合分类、路由和展示规则。
- 将 patterns reference 的“重要性分层”升级为“规则断言”，为每条模式输出可执行断言、证据数量、适用范围、位置和使用建议，降低弱证据观察被误当硬约束的风险。
- 完成生成文案的 i18n 收敛，新增工作流、分类、相关参考、验证矩阵、规则断言和渲染器错误等中英文文案 key，减少生成层硬编码展示文本。

### 修复

- Agent 调用和结果解析失败时现在会输出统一诊断信息，包含 agent、operation、attempt、输出/错误长度、短预览以及 content/raw/stderr/manifest 归档路径，便于区分 CLI 调用失败和 Agent 返回格式不符合 JSON 契约。

## [v0.11.6]

### 变更

- 收紧当前代码学习和历史提交学习提示词，新增候选入选门槛与“事实不是模式”规则，要求 pattern 必须具备直接源码证据、项目特有性、可执行性、可路由性和保守置信度。
- 将业务覆盖矩阵定位为防漏工具，不再引导每个业务子域强制产出模式；低频、局部或只能描述事实的候选会优先丢弃，避免用弱证据凑数。
- 优化学习读取策略，要求只扩展到能证明候选规则的直接相关文件，避免为了补强弱候选继续扩大读取范围。

## [v0.11.5]

### 变更

- HTML 介绍页迁移到 `docs/html/skills-seed.html`，README 中的页面入口同步指向新位置。
- HTML 介绍页拆分独立 CSS 和 JS，支持深色/浅色模式切换、中英文切换，并让 README 链接跳转到 GitHub 上对应语言的 README。

### 修复

- 修正文档中“生成的 Skills 结构”示例，移除不存在的 `testing.md`，补齐当前实际生成的 patterns 分类。

## [v0.11.4]

### 变更

- `init` 交互会根据当前仓库是否已初始化动态切换：首次运行继续进入初始化配置流程；再次运行时改为提示查看当前配置、重新初始化或取消，避免重复展示首次初始化问题并防止静默覆盖已有配置。
- `sync` 交互会区分首次同步、日常增量同步和未完成续跑状态：未生成 Skills 时引导建立第一版上下文；已有输出时提供按当前状态同步或重新开始；存在未完成状态时继续提示续跑或重来。

### 修复

- 重新初始化路径复用 reset 备份流程，并保留交互中选择的 Agent、Skills 类型、并发、分析深度和切分范围配置。

## [v0.11.3]

### 变更

- JSON 修复逻辑改为复用 `github.com/silaswei-io/jsonrepair-go`，并在结构化解析失败时尝试从文本中恢复 JSON，减少维护自研修复器的复杂度。
- `learn current`、`patterns add/update` 和 `sync` 统一支持可重复的 `--context-path`，可从文件或目录读取一次性上下文；旧的单文件 `--context-file` 和 `patterns --files` 语义收敛为上下文路径。
- `sync` 聚焦为“学习当前代码并按需生成 skills”的入口，移除直接添加用户模式的 `--pattern` 路径；补充或修订用户模式改由 `patterns add/update` 负责，并记录 changelog。
- AI 文件选择增加本地稳定策略：显式 focus 路径强制保留，大候选集下对过窄 AI 建议按确定性预算补足，降低多次学习的覆盖面波动。
- 生成的业务方法索引按业务入口和支撑入口分层，触发提示会结合业务方法信号补充授权、状态流转和持久化编排场景；验证命令选择也会按改动类型过滤和加权。
- 更新 README、命令/配置文档和新增 HTML 介绍页，说明 `--context-path`、稳定文件选择策略以及新的 `sync` / `patterns` 分工。

### 修复

- 解析 pattern 和业务方法 payload 时兼容字符串形式的代码位置、字符串数值行号和字符串置信度，降低 Agent 输出轻微类型漂移导致的中断。
- `learn current` 续跑进度会从已完成单元数开始显示，避免恢复运行时进度从当前待处理数量误算。

## [v0.11.2]

### 变更

- 新增 `learning.current.max_units_per_call`，用于控制一次 AI 调用最多合并分析的单元数，默认 `1`，保持单元逐个调用以降低长输出解析失败和跨单元结论串扰风险。
- `learn current` 支持按批次分析多个单元，并复用同一轮代码库快照上下文；分析进度、模式保存、文件指纹提交和画像增量合并仍按单元落地。
- 生成 skills 时收紧核心规则分层：只有置信度、频次和证据数量都足够的模式才进入强约束层，低频或局部证据会作为参考性规则展示，避免把一两次出现的写法固化为硬标准。

### 修复

- JSON 提取逻辑识别批量分析结果中的顶层 `units` 字段，避免合法批量响应因外层键未识别而解析失败。
- 当前代码学习提示词强化画像层级字段的 JSON 类型契约，要求 `layers` 输出对象数组而不是字符串，减少 `profile_delta.layers` 类型漂移导致的解析失败。

## [v0.11.1]

### 变更

- `learn current` 支持项目内分析单元并发，新增 `learning.current.parallelism`；workspace 模式下根配置的 `agent.parallelism` 控制子项目并发，子项目内单元并发由 `learning.current.parallelism` 控制。
- 初始化交互改为常用路径优先：默认只确认工具语言、初始化类型、Agent、总并发和执行计划；分析深度、切分范围、Skills 语言和 Skills 类型收敛到可选高级配置。
- 初始化时填写 Agent 总并发数后会自动分配并写入项目单元并发或 workspace 子项目/单元并发，并在摘要中展示最终配置。
- 新增 `learning.current.scope`，支持 `domain`、`flow`、`module` 三种单元切分范围，规划分析单元时可按业务域、业务流程或模块/插件粒度引导切分。
- 并发分析进度会展示当前进度和运行中的单元列表，workspace 学习输出会同时展示子项目并发和子项目内单元并发。

### 修复

- 续跑状态纳入 `learning.current.scope`，切换分析深度或切分范围后不会复用旧分析单元计划。
- Agent JSON 修复新增对 `"line": 29-43` 这类非法数值范围的容错，并强化学习提示词，要求证据行号只能输出单个整数。
- 并发单元失败时不再把最后的进度行刷新为 `运行中 []`，避免掩盖失败时正在处理的单元。

## [v0.11.0]

### 变更

- 新增 `learning.current.mode` 配置，支持 `fast`、`normal`、`deep` 三档学习策略；切换模式会参与续跑状态指纹，避免复用不匹配的旧分析单元。
- 精简并抽象当前代码学习提示词，同时保留业务子域、覆盖矩阵、候选筛选、业务展开方向和 utils 误判防护等关键质量约束。
- 生成的 project skills 新增相关参考路由、业务模式重要性分层、按改动范围组织的验证矩阵，以及按模块分组的入口方法索引。
- 入口方法索引会为 `Run`、`main`、`Start`、`Init` 等泛名入口补充 receiver、模块或路径上下文，提升可读性和定位精度。
- 生成 references 前会基于项目根目录校验证据路径，过滤不存在的 evidence、业务入口和模块路径，减少错误导航。

## [v0.10.7]

### 变更

- `patterns add` 改为显式使用 `--context` 传入自然语言模式描述，并支持 `--files` 指定关联文件或目录；`sync --context` 统一作为“添加用户模式后生成 skills”的入口，移除旧的 `sync --add` 语义。
- 新增 `patterns update <pattern-id> --context <说明>`，可在保留原 pattern ID、创建时间和 workspace 归属的前提下，让 Agent 根据修订说明重新生成结构化模式内容。
- `patterns show` 概览默认按最近更新时间排序，并新增 `--sort updated|score|hits|category`，方便按质量、命中次数或分类查看已沉淀规则。
- 调整 `internal/agent/parser` 结构，将 JSON 提取与修复逻辑收敛到 `jsonrepair` 子包，解析入口、payload 转换和 workspace 解析按职责重新内聚。

### 修复

- 加强 Agent JSON 输出修复，新增对尾随逗号、注释、单引号字符串、Python 风格 `True`/`False`/`None`、对象字段/数组元素漏逗号等常见非标准 JSON 的恢复。
- 业务方法字段解析兼容 `prerequisites` 和 `returns` 返回字符串数组的情况，避免合法 JSON 因字段类型轻微漂移导致 `learn current` 中断。

## [v0.10.6]

### 变更

- 新增统一的交互式命令入口：无参数执行 `init` 时会进入终端选择流程，按工具语言、项目模式、Skills 语言、Agent 类型和 Skills 类型逐步确认；无参数执行 `sync` 时会根据未完成状态提示继续执行或重新开始。
- `init` 启动横幅改为统一的终端 banner，展示 CLI 版本和内置 prompt 模板版本短 hash，移除 `open-source` 标签，保持文案为英文版本元数据。
- `check`、`hook`、`init` 和 `sync` 复用统一的终端选择组件，减少各命令重复 UI 逻辑。
- 抽取命令行步骤进度 runner，统一 `learn current` 阶段细节、Agent 重试状态和失败标签展示。

### 修复

- `sync` 新增 `--resume`、`--restart` 和 `--no-interactive`，可显式继续未完成学习状态、清理命令状态后重新执行，或在脚本环境中关闭交互。
- 项目画像 JSON 解析兼容字符串或数组两种列表字段，降低 Agent 输出轻微漂移导致画像解析失败的概率。

## [v0.10.5]

### 变更

- `learn current` 单元分析不再把已有模式库注入每个单元 prompt，避免上下文随模式数膨胀；模式去重继续由入库后的本地确定性合并承担，仍可按需使用 `patterns compact --ai` 做语义整理。
- 优化学习进度展示，单项目和 workspace 模式都会显示当前阶段内的具体动作，并以已规划总量展示单元进度，例如 `分析当前代码库 · 单元 6/7 · NTLS API网关`。
- 生成的 `project-overview.md` 改为使用更保守的项目概览摘要，不再把局部业务单元画像误当作整个项目简介。

### 修复

- 加强 Agent JSON 输出修复，覆盖字符串内原始换行/控制字符、裸对象键和数组中缺失对象起始符等异常，降低长上下文学习时因模型输出格式漂移导致的解析失败。

## [v0.10.4]

### 修复

- 修复确定性模式合并在候选模式与已有模式 ID 相同时可能输出重复 curated pattern ID 的问题，避免 `learn current` 因结构校验失败降级重走 fallback。
- 修复异常历史模式库中重复 ID 可能让本地合并结果无法通过结构校验的问题；确定性合并现在会在内部按 ID 维护唯一 accepted 集合。

### 文档

- 更新 README 和配置说明，补充模式入库阶段的本地确定性合并与同 ID 去重行为。

## [v0.10.3]

### 变更

- Agent 输出归档继续使用 `.md`，但当最终内容是合法 JSON 时会格式化为可读的 `json` 代码块，便于直接查看 `runtime/agent-outputs` 调试结果。
- 加强 JSON 型 prompt 的最终输出契约，要求 Agent 在内部自检失败时先修正为合法 JSON，再输出最终对象。

### 修复

- 放宽 runtime 文件名语义片段长度，避免 `pattern-learn-current-unit-auth-admin-login` 被截断成 `...auth-admi` 这类不完整标签。

## [v0.10.2]

### 变更

- 重构 `learn current` 为业务分析单元计划 + 单元级学习流程：先由 Agent 按业务能力规划 unit，再逐 unit 分析并即时保存 patterns 与文件指纹，失败后可基于已落库结果继续。
- 新增 `.skills-seed/cache/commands/<command>/state.json` 作为可删除、可重建的命令续跑状态；业务学习事实仍以 `store/project.db` 为准，`runtime` 仅保存 prompt、Agent 输出和日志等临时调试产物。
- 调整 `.skills-seed` 目录语义：`store/documents` 保存项目画像、规范、状态和 changelog 等持久文档，`cache` 保存可重建缓存，`runtime` 保存可删除运行产物。
- 拆分并重命名当前学习相关 prompt：项目初始化、项目画像分析、当前代码业务学习、业务单元规划各自只做一个任务；提示词和 skill 模板继续走 i18n/template，不在代码中硬编码。
- 优化生成的 project skills，使业务模式总览、业务方法、触点索引和模式详情更聚焦“需求方会如何描述业务”，减少纯工程结构视角。

### 修复

- 修复当前学习中 AI 文件选择后仍把 `ai_skipped` 文件纳入业务单元规划输入的问题。
- 修复分单元学习时项目画像增量只保留最后一个 unit 的风险，现在会聚合本轮所有成功 unit 的画像增量。
- 修复单元学习成功后后续 unit 仍使用旧 known patterns 快照的问题，后续 unit 会读取最新已保存模式。

### 文档

- 更新 README、命令参考和配置说明，说明新的 `store/cache/runtime` 边界、当前学习计划缓存以及 prompt/skill 生成职责。

## [v0.9.19]

### 变更

- 生成项目 `SKILL.md` 时，用户工作流列表的介绍改为从 Agent 整理后的工作流正文归纳，不再直接使用用户传入的原始说明。
- 项目 skill 入口不再内置 `skills-seed learn history` / `skills-seed generate skills` 等工具维护命令，保持内容聚焦于被学习项目本身；受配置控制的生成标识保持不变。

### 修复

- 工作流导出中的上下文、脚本和摘要章节识别改为走 i18n 文案，避免在工作流介绍提炼中硬编码中英文标题。

## [v0.9.18]

### 变更

- 未指定 `--name` 新增工作流时，自动使用 Agent 生成的英文标题分配可读 ID；标题重复时追加序号，避免隐式更新已有工作流。

### 文档

- 更新中英文 README 和配置说明，明确工作流保存目录使用 `<id>`，未显式命名时来自 Agent 生成的英文标题 slug。

## [v0.9.17]

### 变更

- 删除 skills dirty state 机制：`sync` 在学习或添加模式后始终进入 `generate skills`，显式生成也继续按当前画像、patterns 和工作流完整重建，不再维护或清理 dirty 目标。
- 调整用户工作流更新语义：同名工作流默认合并去重，只有 `--overwrite` 才完全重写；删除旧的 `--append` 参数。
- 未指定 `--name` 新增工作流时，自动分配基于 Agent 标题和本次输入的稳定 ID；重复输入追加序号，避免隐式更新已有工作流。
- 工作流 prompt 从“整理器”调整为“推导器”，支持从用户显式传入的目标、约束、背景、路径或零散说明中推导开发、测试、验收、代码生成和发布流程。

### 修复

- 修复无文件变化但项目画像缺失时 `learn current` 仍跳过画像刷新，导致 workspace 子项目生成 skills 失败后下一次 `sync` 无法补建 profile 的问题。

### 文档

- 更新中英文 README、命令参考和配置说明，移除 skills dirty、`--append` 和 sync 跳过生成相关旧描述。

## [v0.9.16]

### 变更

- 重构 skills 生成链路：显式执行 `generate skills` 时不再做生成输入指纹或 dirty state 跳过，而是删除旧的 skills-seed 生成目录并按当前项目画像、patterns 和工作流完整重建；同时移除 `--force`。
- 模式入库和 `patterns compact` 默认改为本地确定性合并，逐个处理候选并保留质量分更高的模式；只有显式传入 `patterns compact --ai` 时才调用 Agent 做语义合并。
- 移除自动工作流提取，工作流只通过 `skills-seed workflow --context ...` 由用户显式添加；workspace 根目录可用 `--child` 将工作流写入指定子项目。
- 生成 skills 不再调用 Agent 生成摘要，改为基于已整理的 patterns、画像和工作流直接生成，降低生成耗时和不确定性。

### 文档

- 更新中英文 README、命令参考和配置说明，明确 `generate skills` 的完整重建语义、`patterns compact --ai` 的显式 AI 合并策略，以及用户工作流的保存和生成方式。

## [v0.9.15]

### 变更

- 新增 `skills-seed log`，以类似 `git log` 的格式展示学习和生成带来的变更记录；记录保存在 `.skills-seed/store/documents/change-log.json`，不再把用户可见摘要混入详细诊断日志。
- 调整 Git pre-commit hook 行为：安装后的 hook 不再默认强制检查或学习，而是在交互式终端中提供“同步并生成 skills / 只学习 / 跳过本次”的选择菜单；非交互式环境会直接跳过，避免阻塞 IDE、脚本和 Git 自动流程。

### 文档

- 更新中英文命令参考，补充 `skills-seed log` 说明，并同步新的 hook 菜单行为。

## [v0.9.14]

### 文档

- 优化命令参考开头，新增可跳转的命令总览和常见工作流，便于按使用场景定位具体命令。
- 补齐 `skills-seed preview` 命令说明，并补充 `generate skills --no-references` 参数说明。

### 维护

- 新增基于 Cobra command tree 生成的命令索引区块，并在测试中校验中英文命令文档的自动区块与 CLI 实现保持一致，降低命令和参数文档漂移风险。

## [v0.9.13]

### 变更

- 将运行时提示词模板从 `embedfs/templates/prompts/common` 拆分到 `loader` 目录，并把尾部追加的最终输出契约移动到独立的 `append` 目录，避免普通 prompt 模板和追加约束混在一起。
- 统一所有 JSON 型运行时 prompt 的最终输出契约，由 loader 在尾部追加更强制的 JSON 硬约束，要求最终响应只能是单个可解析 JSON 对象并在回复前完成 JSON 自检。

### 修复

- 修复 `.gitignore` 或 `exclude` 命中的历史快照文件仍可能作为删除 diff 发送给 AI 的问题；快照仍保存完整当前状态，但 AI 分析输入中的 diff 会按当前文件过滤策略剔除。
- 修复模式策展结果中 `dropped` 引用了非候选 ID 时告警不清晰的问题；现在会忽略这类无效 dropped 条目并输出更明确的提示，避免看起来像整体学习失败。

## [v0.9.12]

### 变更

- 新增 `exclude.gitignore` 配置，默认开启；学习、预览、项目结构摘要、样例文件收集和结构化预扫描会在 `exclude.paths` 之外叠加 Git ignore 规则过滤文件，可在需要分析被 `.gitignore` 忽略的源码时关闭。
- 将原有顶层 `exclude` 列表调整为 `exclude.paths`，并把 Git ignore 开关收敛为 `exclude.gitignore`，不再保留独立的 `file_filter` 配置块；旧配置结构会在解析阶段报错，避免静默迁移造成配置含义不清。

## [v0.9.11]

### 变更

- 新增全局 `file_filter.apply_git_ignore` 配置，默认开启；学习、预览、项目结构摘要、样例文件收集和结构化预扫描会在现有 `exclude` 之外叠加 Git ignore 规则过滤文件，可在需要分析被 `.gitignore` 忽略的源码时关闭。

## [v0.9.10]

### 修复

- 优化 workspace `learn current` / `sync` 的并发子仓学习输出：保留每个子仓独立进度条和步骤进度，对齐子仓名称与步骤列，并收敛穿插在进度面板中的子仓启动、跳过、完成等详细日志，让无变化场景输出更清爽。

## [v0.9.9]

### 修复

- 修复 workspace `learn current` / `sync` 在子仓无更新时仍可能因为 CLI 版本或 prompt 模板变化重新分析工作区画像和工作区规范的问题；工作区关系学习现在只以关系事实输入和本次一次性上下文作为跳过依据，旧指纹会在产物匹配时迁移为新指纹。

## [v0.9.8]

### 变更

- 扩展 `skills-seed patterns show <pattern-id>` 的详情输出，补齐正/反例、质量指标、合并/生成状态、workspace 归属、业务方法字段、代码位置历史和语言无关符号快照。
- 新增模式级证据位置字段；当学习到的模式没有绑定业务方法时，`patterns show` 概览会回退显示模式证据位置，避免新模式没有位置状态和当前位置。
- 优化 workspace `skills-seed sync`：当所有子项目和 workspace 关系产物都未产生 skills dirty 目标时，学习完成后直接跳过 `generate skills`。

### 文档

- 更新 README 和命令参考，明确 `patterns show` 无参数显示概览、传入 pattern ID 显示单条完整详情，并说明 `sync` 无变化时会跳过生成。

## [v0.9.7]

### 变更

- 扩展 `skills-seed patterns show <pattern-id>` 的详情输出，补齐正/反例、质量指标、合并/生成状态、workspace 归属、业务方法字段、代码位置历史和语言无关符号快照。

### 文档

- 更新 README 和命令参考，明确 `patterns show` 无参数显示概览、传入 pattern ID 显示单条完整详情。

## [v0.9.6]

### 变更

- 统一 `.skills-seed/runtime` 下调试记录的文件名前缀为 `YYYYMMDD-HHMMSS.NNNNNNNNN-<kind>-<name>`，让 rendered prompt、Agent 输出归档和 runtime 临时输入目录都能按时间排序定位。

### 维护

- 新增 `runtimefiles` 命名工具，集中处理 runtime 文件名安全片段和时间前缀，避免 prompt、Agent、workspace 流程各自维护命名逻辑。

## [v0.9.5]

### 修复

- 修复可重试 HTTP 状态码检测仍会把普通输出中的独立数字 `429` / `503` / `529` 误判为限流的问题。
- 修复 Codex 多段 `agent_message` 输出合并逻辑实际仍只返回最后一段内容的问题。
- 修复 `ExtractJSON` 在多语言项目输出中可能优先解析非 JSON 代码块、跳过后续 JSON 结果的问题。

### 维护

- 同步英文 `CHANGELOG.en.md` 的 `v0.9.4` 发布记录。
- 移除根目录中面向 scache 的项目特定分析报告，保持发布内容面向全语言、全项目通用工具定位。

## [v0.9.4]

### 修复

- 修复 `SaveAnalyzedFiles` / `DeleteAnalyzedFiles` 路径规范化不一致导致增量学习指纹无法清理的问题。
- 修复 `ExtractJSON` 非贪婪正则无法正确提取嵌套 JSON 的问题，改用括号计数方式。
- 修复 `TruncString` 按字节截断在多字节字符中间断开导致中文路径乱码的问题，改为按 rune 截断。
- 修复 `isRetryableError` 使用字符串匹配可能误判正常输出包含 "429" 为限流的问题，改为基于 HTTP status code 判断。
- 统一 Claude/Codex 的错误处理策略和限流提示信息。
- 修复 `repairUnescapedQuotesInStrings` 在字符串内部逗号处误分割的问题。
- 修复 `extractFinalContent` 只取最后一个 message event 导致多轮输出丢失内容的问题。
- 修复 Codex `LearnFromCommit` 未设置 `LearnedAt` 时间戳的问题。
- 修复 `safeRelativePath` 不完全阻止 `foo/..` 等路径遍历的问题。

## [v0.9.3]

### 修复

- 修复直接保存 Pattern 时分类大小写或空白可写入非规范 bucket 的问题，保存和按分类查询都会先归一化分类。
- 修复历史非规范分类 bucket 中同 ID Pattern 在重新保存后可能残留旧副本、导致统计重复的问题；删除 Pattern 时也会清理所有历史分类副本。
- 修复相似 Pattern 查找未归一化分类，导致兼容别名或大小写不同的分类无法命中已有规范分类模式的问题。
- 修复 `patterns compact --category` 对大小写、空白或兼容别名分类无法命中规范分类的问题。
- 修复 `learn current` 项目初始化 prompt 的 JSON 示例使用说明文字作为 `category` 值的问题，避免模型照抄非法分类字符串。

## [v0.9.2]

### 变更

- 模式分类契约集中到 domain 层，prompt、curator 校验和保存路径共用同一份合法分类列表。
- `learn history`、`learn current`、`patterns add` 和 `pattern-curate` 的中英文 prompt 统一展示合法分类，减少 AI 输出未支持分类。

### 修复

- 修复 AI 输出 `security` 分类时导致模式策展校验失败并回退的问题；该兼容别名现在归一为 `utils`。
- 修复 curator 校验失败日志误显示为“模式策展结果解析失败”的问题，现在区分解析失败和校验失败。

## [v0.9.1]

### 功能

- 新增 `learn current` 的 AI 相关文件筛选，可在候选文件较多时先根据文件树和变更元数据收敛分析范围。
- 新增 `skills-seed patterns delete`，支持按 pattern ID 删除模式，并在 workspace 根目录同步处理已关联子项目模式。
- 新增 skills dirty state 和 `generate skills --force`，生成阶段可跳过未变化目标，只重新生成受学习、pattern 或 workspace 关系影响的 skills。
- 新增更稳健的 AI JSON 修复流程，覆盖重复对象起始、非法转义、字符串内未转义引号和缺失闭合容器等常见模型输出问题。

### 变更

- 配置结构调整为 `learning.current` 和 `learning.history`：结构化上下文从 `analysis.structural` 移到 `learning.current.structural`，历史学习默认值移到 `learning.history`。
- `learn current --profile auto` 仅在缺少画像或本次实际写入/更新模式时刷新项目画像，减少无意义 Agent 调用。
- workspace 关系分析输入未变化且产物存在时会跳过重新分析，并只标记受影响的 workspace/子项目 skills 待生成。
- 生成的 skills/references 增加项目验证命令、模块与业务方法证据提示，减少硬编码项目指导。

### 修复

- 移除根命令中的 `completion` 命令，并删除命令文档中的 completion 章节。
- 修复中文 locale 下 `help`、`preview`、`review`、`patterns show/stats` 等命令露出英文描述、flag 或表头的问题。
- 修复英文 README 根示例仍使用旧 `skills-seed add .` 的问题，统一为 `skills-seed workspace add .`。

## [v0.9.0]

### 功能

- 新增模式策展服务 `curator`，作为候选模式写入本地模式库前的统一边界：检索相关历史模式、调用 AI 做去重/整合/丢弃、服务端校验输出，再写入数据库。
- 新增 `pattern-curate` prompt，要求 AI 在入库前验证候选覆盖、重复规则整合、代码证据来源、统计一致性和低质量候选丢弃。
- 新增显式维护命令 `skills-seed patterns compact`，用于人工触发已有模式库整理；支持 `--category` 和 `--dry-run`。

### 变更

- `learn current`、`learn history`、`learn staged/commit` 和 `patterns add` 现在只产出候选模式，所有新增、更新、合并或丢弃都由 curator 入库边界负责。
- `generate skills` 改为只读模式库，不再合并或修正 patterns；生成阶段只负责读取已沉淀的项目画像、workspace 画像/spec 和 patterns 并生成 skills。
- `sync` 流程简化为 `learn current -> generate skills` 或 `patterns add -> generate skills`，模式策展发生在学习/添加入库阶段。
- 项目结构摘要、样例文件收集和结构化预扫描统一走配置化文件选择策略，除内置安全边界和 `exclude` 外，不再在 analyzer 中维护额外目录关键字机制。
- Skills 模板和生成引用进一步收紧为语言无关、证据驱动表达，避免生成器合成硬编码项目指导。

### 破坏性变化

- 移除 `skills-seed generate skills --merge`。
- 移除旧命令 `skills-seed patterns merge`，请改用 `skills-seed patterns compact`。
- 移除旧的 `internal/service/merger`、`pattern-merge` prompt 和 `MergePatterns*` Agent API。

## [v0.8.1]

### 功能

- 业务模式 reference 改为索引 + 子域详情结构：`business.md` 只保留读取指引和子域链接，详细规则与代码证据写入 `references/patterns/business/*.md`，避免单文件上下文过大。
- 业务模式子域按代码位置、scope 和稳定目录名自动聚类；无法稳定归属的规则归入 `other`，避免在通用生成器中写死具体项目业务词。
- 生成的主 skill 和 project spec 会根据实际生成的 reference 条件化链接，稀疏项目或跳过 references 时不再产生坏链接。

### 变更

- 项目初始化、增量学习和模式合并 prompt 强制 `good_example` 只能来自已读取源码的完整语义片段，禁止合成或改写“正确示例”。
- Skills 模板中的示例标题从 “Good Example/正确示例” 调整为 “Code Evidence/代码证据”，降低模型把示例当成可自由创作代码的概率。
- 项目规范不再限制业务规则数量，保留所有可执行业务规则，由 reference 拆分控制上下文体积。

### 修复

- 修复 `GenerateSkillsWithOptions` 丢弃传入选项的问题，`SkipReferences` 现在会真正跳过 reference 文件生成。
- 修复生成输入未变化时只检查 `business.md` 而忽略业务详情文件的问题，避免业务详情缺失时误跳过重新生成。
- 修复旧模板中残留的 `skills-seed generate-skills` 命令引用，统一为 `skills-seed generate skills`。

## [v0.8.0]

### 功能

- Agent 调用输出会单独归档到 `.skills-seed/runtime/agent-outputs/`，包含最终内容、原始 CLI 输出、stderr 和 manifest，便于排查模型返回而不污染运行日志。
- 业务方法代码位置全面改为 `code_location` 结构化元数据，保留当前位置、历史位置、状态和语言无关符号快照；生成的 business methods reference 会展示位置状态。

### 变更

- 运行日志不再输出 Agent 回复预览、stdout/stderr 明文或 JSON 片段，只保留长度和 runtime 归档路径。
- 初始项目学习和模式合并等 prompt 示例统一使用 `code_location.current_location`，并把示例 JSON 包在说明用代码块内，同时继续强制实际回复不得使用 markdown。
- 生成的项目 skill 和 references 更紧凑：入口文档按任务读取最小必要参考，项目规范聚焦可执行规则，项目概览减少重复结构正文。
- Profile 保存前会清理不可用业务方法；业务方法必须有名称和可展示位置才进入最终画像。

### 修复

- 修复 `learn current` 在 Agent 输出末尾缺少 JSON 闭合容器时直接失败的问题；现在会对缺失的 `}` / `]` 做保守恢复，但不会修复半截字符串或真正非法 JSON。

## [v0.7.4]

### 修复

- 优化项目数据库被占用时的错误提示。当 BoltDB 无法在超时时间内获取 `.skills-seed/store/project.db` 锁时，CLI 会提示数据库可能正在被其他 `skills-seed` 命令使用，并给出等待或检查残留进程的处理建议。

## [v0.7.3]

### 功能

- 新增 `skills-seed patterns show`，可查看 DB 中 pattern 的时间字段、来源、代码位置状态和语言无关符号快照；支持单条详情和 JSON 输出。

### 变更

- Pattern、文件分析指纹、pattern 命中、评审评论和已分析提交记录会维护 `created_at/updated_at`。
- 业务方法代码位置新增结构化 DB 元数据，保留历史位置、当前位置、状态、变化类型和语言无关符号快照；生成文档优先展示当前位置，并保留历史位置和状态。

### 修复

- 修复 `learn current` 在 pattern 保存失败时仍提交文件分析指纹的问题，避免未成功学习的文件在后续增量学习中被误判为已学习。

## [v0.7.2]

### 修复

- 修复 `AnalyzeProject` 返回的 JSON 在对象数组中偶发出现重复对象起始片段时无法解析的问题，覆盖类似 `{"{"name": ...` 的模型输出畸形。
- 修复项目画像分析解析失败后仍保存 `unknown/解析失败` fallback 画像的问题；解析失败现在会返回错误，避免覆盖已有有效画像。
- 修复 `learn current` 控制台显示“已保存项目画像”但实际保存的是解析失败占位画像的误导性结果。

### 文档

- 更新 README 和更新日志，说明 0.7.2 的项目画像 JSON 恢复和解析失败保护。

## [v0.7.1]

### 功能

- Prompt 渲染会清理默认脚手架和生成元数据，只把用户实际填写的项目约束、工作区约束和指令片段合并进 Agent 输入。
- 渲染后的 prompt 会写入运行时目录，并附带 manifest 记录各片段是否参与合并、原始长度和最终长度，便于排查提示词上下文。
- `learn current` 的文件选择、排除、增量指纹和提交记录逻辑抽到 `fileanalysis` 服务，分析、预览和学习流程共用同一套策略。

### 变更

- 项目 prompt 模板默认正文改为空注释提示，避免初始化后把“通用说明”误当成用户自定义约束反复追加。
- 结构化分析和样本文件选择默认只纳入源码、构建配置和依赖配置，继续跳过文档、生成产物和已生成 Skills 输出目录。
- Skills 模板中的 skills-seed 生成说明改为受配置控制，默认不写入最终生成文件。
- 默认配置模板、源码注释和常量说明改为中文为主、必要处中英混合，保留 Agent、Skills、CLI、tree-sitter 等技术名。

### 文档

- 更新 README、配置说明和更新日志，补充 0.7.1 的 prompt 合并清理、运行时调试 manifest、统一文件选择策略和注释说明策略。

## [v0.7.0]

### 破坏性变更

- 移除 CodeGraph 集成和 `analysis.codegraph` 配置项，不保留旧字段兼容。
- 结构化分析配置改为 `analysis.structural`，仅保留 `enabled`、`max_symbols` 和 `max_file_size`。
- `max_nodes` 重命名为 `max_symbols`，含义明确为输出到结构化上下文的最大符号数。

### 功能

- 新增基于内嵌 tree-sitter 的轻量结构化预扫描，提取符号、导入、入口点和模块线索，不再依赖外部命令或本地索引。
- 结构化预扫描只在存在 focus、diff、sample 或入口文件等边界输入时运行，避免无边界全仓扫描。
- 当前代码学习支持新增、修改、删除三类文件状态；分析完成后会按作用范围覆盖快照，使下一次学习可以基于干净快照计算增量 diff。

### 文档

- 更新 README、命令参考和配置参考，说明 0.7.0 的内嵌结构化预扫描、`analysis.structural` 配置和 CodeGraph 移除。

## [v0.6.4]

### 功能

- 新增 `generate skills --no-references` 标志，跳过参考文档（`references/` 目录）生成；SKILL.md 和 Agent 元数据始终生成。

### 变更

- Generator 重构为纯编排层，非职责代码归还各层：
  - 提取 `SkillWriter`（`writer.go`）封装所有模板渲染与文件写入逻辑。
  - 纯函数移入 domain 层：`CleanProjectProfile`、`RankPatternsForGeneration`、`NewProjectSpecFromProfile` 等。
  - Workspace 生成流水线拆为独立子包 `internal/service/workspace/`，与单项目生成彻底解耦。
- `GeneratorService` 依赖从 10 个降至 5 个（`patternRepo`、`profileRepo`、`agent`、`configRepo`、`writer`）。

## [v0.6.3]

### 功能

- 新增 `--skills-locale` 参数，将工具输出/配置模板语言与生成 Skills、提示词语言分离。

### 变更

- 配置新增 `skills.locale`，默认生成英文 Skills；`profile.locale` 继续控制 CLI 输出和配置模板语言。
- Agent prompt、项目 prompt、Skills 模板和 workspace 生成流程统一读取 Skills 语言配置，减少工具界面语言对沉淀内容语言的影响。

### 文档

- 更新命令参考和配置参考，说明 `--locale` 与 `--skills-locale` 的职责差异。

## [v0.6.2]

### 修复

- 修复 workspace 根关系分析和 skills 生成在输入未变化时仍重复调用 Agent / 重写输出的问题；现在会记录输入 md5，输入不变且产物完整时直接跳过。
- 修复实际 CLI help 与命令参考不同步的问题，移除 `generate skills` 示例中已不存在的 `--context` 用法，并修正 `sync --context`、`patterns add --files` 等 flag 说明。

### 变更

- workspace 子项目快速跳过/完成步骤统一使用全局 `200ms` 短暂停顿，替代原先分散的固定等待，减少无变化场景下的终端空等。

### 文档

- 更新命令参考，说明 workspace 根关系分析和 `generate skills` 的输入 md5 跳过行为。
- 同步命令参考与实际 CLI help，修正 `init` / `reset` 默认值、`learn history --batch-size` 默认来源、`patterns add --files` 重复传参和 `sync --context` 作用范围说明。

## [v0.6.1]

### 修复

- 修复 workspace 学习阶段只把 `workspace.projects` 配置骨架写入 `workspace-profile.json`，导致根 workspace skill 无法继承子项目画像和用户学习说明的问题。
- 修复 workspace 模式下进入子项目学习/生成时仍可能在根工作区路径执行 Agent 的问题；Agent 调用会按当前子项目 `.skills-seed` 解析工作目录。
- 修复生成阶段可传入一次性用户说明并进入 skill 摘要的边界问题；`generate skills` 不再接收 `--context` / `--context-file`，只消费学习阶段已经沉淀的 profile/spec/patterns。
- 修复 workspace 子项目学习完成后，根仓 workspace profile/spec 分析阶段缺少终端进度输出、看起来像卡住的问题。
- 收紧 skills 输出目录校验，禁止 workspace 根或子项目把生成结果写出对应项目根目录，避免跨项目污染。

### 变更

- `learn current --context` / `--context-file` 仍作为学习阶段一次性输入；workspace 学习会把该说明传给 workspace profile/spec 分析，但提示词明确禁止把说明原文或长段转述写入持久化画像/规范。
- workspace 根学习现在会读取子项目已沉淀的 `project-profile.json` 摘要、框架和关键模块，生成并保存更完整的 `workspace-profile.json` 与 `workspace-spec.json`。
- workspace 画像/spec 合并逻辑提取到 `internal/workspace`，学习阶段和生成阶段共用同一套保底路由与合并规则。

### 文档

- 更新 README、命令参考和配置参考，说明 0.6.1 的一次性用户说明边界、workspace 学习沉淀流程，以及 `generate skills` 不再接收 context 参数。

## [v0.6.0]

### 破坏性变更

- 配置顶层 `project` 重命名为 `profile`，用于描述当前配置文件所属项目或工作区本身，避免和 `profile.mode: "project"` 混淆。
- 移除用户配置中的 `workspace.shared`、`workspace.contracts`、`workspace.infra`。workspace 公共路径、契约路径和基础设施路径改由学习/生成阶段根据仓库证据和用户上下文分析进入 workspace profile/spec，不再要求用户手填。
- workspace 子项目发现规则收紧为“第一层目录中拥有独立 `.git` 的目录才是子项目”。`go.mod`、`package.json`、安装脚本、Helm/Terraform 等文件只用于识别项目类型和语言，不再决定项目是否存在。

### 功能

- workspace 初始化会把根仓 `profile.language` 留空，适配一个工作区包含多种语言子项目的场景。
- `init` 自动写入 `profile.git_remote`，从当前仓库 `origin` 远程地址读取。
- Shell 安装/底座类仓库可被识别为 `type: "infra"`、`language: "shell"`，例如包含 `install.sh`、`_install.sh`、`install.ini` 的独立 Git 子仓。

### 体验

- 默认 `config.yaml` 改为大块模块注释和字段前置说明，模块之间保留空行，注释行不再使用句号结尾。
- `workspace.projects` 成为 workspace 配置中唯一需要用户关注的字段，减少 project/profile/workspace/shared/infra 概念混杂。
- 保存旧配置时会按新结构重写配置文件并移除已废弃的 workspace 路径字段。

### 文档

- 更新 README、命令参考和配置参考，说明 0.6.0 配置结构、workspace 子项目边界规则和已移除的路径配置项。

## [v0.5.0]

### 破坏性变更

- `skills-seed add` 迁移为 `skills-seed workspace add`
- `skills-seed generate-skills` 拆分为 `skills-seed generate skills`
- 移除旧的 `internal/command/add` 包，逻辑统一到 `internal/command/workspace`

### 功能

- 新增 `skills-seed patterns add <描述>`，支持用自然语言定义编码模式，AI 结合代码生成结构化 pattern
- 新增 `skills-seed sync` 一键同步命令：
  - `sync` = learn current → patterns merge → generate skills
  - `sync --add <描述>` = patterns add → patterns merge → generate skills
- 新增 `skills-seed generate` 父命令和 `generate skills` 子命令，为后续更多生成类型预留扩展
- 新增 `skills-seed workspace` 父命令和 `workspace add` 子命令，使命令结构更清晰
- AI Agent 新增指数退避重试机制（429 / 529 / overloaded），重试次数和间隔可在 `config.yaml` 的 `agent.retry` 中配置；当前进度行会区分正常、等待重试和重试中状态，并显示 Agent 错误、本次调用耗时和退避等待
- 新增 `UserPatternDefiner` Agent 接口，支持用户自定义模式生成
- 新增用户定义模式 prompt 模板（`user-define-pattern`），支持中英文
- 用户定义的模式自动标记 `source: user_defined`

### 变更

- 命令路由表更新：`generate/skills`、`sync`、`workspace/add`、`patterns/add` 需要项目运行时
- `commandNeedsProjectRuntime` 移除不可达代码

### 文档

- 更新 README、命令参考和配置参考，覆盖 0.5.0 命令结构、`patterns add`、`sync` 和 `agent.retry`

## [v0.4.4]

### 优化

- 优化运行时 prompt 的 JSON 输出约束，移除示例中的 markdown 代码块，降低 Agent 返回 fenced JSON 导致解析失败的概率。
- 收紧 `learn current`、`learn history`、`generate-skills` 和 `check` 修复生成相关 prompt 的读取范围：优先读取目标文件、变更文件、CodeGraph 结构化上下文和直接相关调用关系，避免提示 Agent 无差别扫描整个仓库。
- 优化项目初始化分析 prompt：不再列举固定框架/ORM/日志库清单，只提取项目实际使用的技术栈，减少模板示例诱导误判。

### 变更

- `fix-generate` 的 `summary` 和 `warnings` 字段现在会被解析并在 `check` 生成修复时输出；无法安全完整重写的文件可通过 `warnings` 提示人工审查。
- `skill-project-summary` 的 `key_insights` 和 `improvement_suggestions` 现在会进入生成的项目 `SKILL.md`，让 Agent 能看到摘要阶段提炼出的关键洞察和改进建议。
- `pattern-merge` 合并结果会保留正例、反例和业务方法信息，合并后的 pattern 不再丢失这些后续生成 skills 可用的字段。

### 修复

- 修复中文 `skill-project-summary` prompt 中 `concurrency` 分类拼写错误。

## [v0.4.3]

### 修复

- 修复未指定 `--locale` 时 Windows 默认生成英文配置的问题；未显式指定时稳定使用中文。
- 修复根项目 `init` 未自动识别前端/Node 项目语言、导致配置默认写成 `go` 的问题。
- 优化 Windows 路径兼容：支持 `~\path` 展开，并避免调用 Windows 不兼容的 Unix `tree` 参数。

### 发布

- 新增 Windows arm64 release 包。

## [v0.4.2]

### 修复

- 修复 Windows 未初始化目录中执行 `skills-seed help` 时路径上溯无法在盘符根目录退出，导致命令卡死的问题。
- 修复 `help`、`--version`、`completion`、`init`、`hook` 等不依赖项目运行时的命令在项目学习占用数据库时无法使用的问题；`reset` 仍需要项目运行时保护，避免学习过程中重置 `.skills-seed`。
- 修复 `skills-seed reset help` 会被当作 `reset` 执行的问题；不接收位置参数的命令现在会拒绝多余参数，避免误触发业务逻辑。

## [v0.4.1]

### 变更

- 优化 `.skills-seed/prompts/` 语义：用户文件现在作为项目上下文、workspace 约束和补充指令与内置 prompt 合并，不再表达为替换内置 prompt 的覆盖模板。
- 将用户补充指令目录调整为 `.skills-seed/prompts/instructions/<prompt-id>.md`，并将项目级 prompt 片段调整为 `.skills-seed/prompts/project/<prompt-id>.md`。
- workspace prompt 初始化文件名改为 canonical runtime prompt ID：`skill-workspace-profile.md` 和 `skill-workspace-spec.md`。
- `project-profile.md` 默认内容改为事实记录式“未记录”，避免把“请补充/请分析”类任务指令混入运行时 prompt。
- 新增内置 `output-contract-guard` prompt 模板，在用户补充指令后追加最终输出契约，保护 JSON / Markdown 输出格式。

### 文档

- README / README.en 新增 prompt 合并和一次性 `--context` / `--context-file` 说明。
- 更新命令参考与配置参考，说明 `.skills-seed/prompts/` 的目录用途、合并顺序、最终输出契约，以及一次性说明参数和持久补充指令的区别。

## [v0.4.0]

### 修复

- 优化 `generate-skills` 工作区进度输出：第一行显示子项目总完成进度，子项目行显示各自 5 步详细进度，避免旧的 `1/1 写入技能文件` 和根/子项目进度重叠。
- 修复快步骤进度缺少可见动画的问题，短耗时步骤也能看到稳定的 spinner 和耗时反馈。
- 修复 Agent 返回 JSON 中非法转义导致解析失败的问题，并统一 JSON 文件读写逻辑。

### 体验

- 优化 `.skills-seed/config.yaml` 注释排版，改为更清晰的块状注释，减少行尾注释噪音。
- `learn` 与 `generate-skills` 复用工作区子项目进度命名逻辑，保持输出风格一致。

## [v0.3.0]

### 破坏性变更

- 配置命名从 `agent.provider` / `output.skills_paths` 调整为 `agent.engine` / `skills.target` / `skills.paths`，明确区分“执行分析、学习和摘要的 Agent CLI”和“生成的 skills 目标格式”
- 移除 `workspace.init_children` 和 `init --children` / `init children` 语义；workspace 初始化时会直接初始化当时检测到的子项目

### 功能

- 新增 `skills-seed add .`，可在 workspace 根仓自动检测并添加所有当前子项目，同时初始化缺失 `.skills-seed` 的子仓
- 新增 `skills-seed add <child...>`，支持按子仓 ID 或路径添加指定子项目；`./frontend`、`frontend/`、`frontend\` 会归一化为同一目标
- `add` 会先初始化子仓，再同步更新根仓 `workspace.projects`；如果子仓初始化失败，不会污染根仓配置
- workspace 初始化现在默认同步初始化检测到的子项目，新建子项目继承根仓 Agent 和 Skills 配置，已有子项目配置保持不覆盖
- `generate-skills` 默认输出路径改为根据 `skills.target` 查询 `skills.paths`，支持用 `claude` 执行生成摘要并输出 `codex` skills

### 文档

- 重写 README / README.en，把项目定位、工作流、workspace 行为、`add` 命令、Agent engine 与 skills target 的关系整理为正式入口文档
- 更新命令参考、配置参考、CLI help 和 prompt 文案，移除旧 `provider` / `output.skills_paths` / `init children` 说明

## [v0.2.0]

### 变更

- 模板国际化约定翻转：中文模板文件名不再带 `.zh-CN` 后缀（如 `learn-analyze.txt.tmpl`），英文模板显式标注 `.en-US`（如 `learn-analyze.en-US.txt.tmpl`）；`zh-CN` 成为所有模板加载的默认 locale
- 所有 prompt 和 skills 模板统一使用 `域名-功能` kebab-case 命名，替换原先的 snake_case / 混合命名：
  `analyze` → `learn-analyze`、`batch-learn` → `learn-batch`、`generate_fixes` → `fix-generate`、`generate_skills_summary` → `skill-project-summary`、`merge-patterns` → `pattern-merge`、`project-analysis` → `project-analyze`、`init-skills` → `skill-project-init`、`workspace-profile` → `skill-workspace-profile`、`workspace-spec` → `skill-workspace-spec`、`skill` → `project-skill`、`workspace/SKILL` → `workspace-skill`
- Skills 模板引入中央目录（catalog）注册机制，通过 `TemplateEntry` 声明式定义模板 ID、路径和 provider 白名单，取代原有 `fs.WalkDir` 动态扫描

### 功能

- 新增 `DefaultExcludePatterns()` 提取为独立函数，初始化时写入完整的静态排除规则到配置文件
- 默认排除规则从 7 条扩展到 31 条，覆盖常见构建产物（`dist`、`build`、`out`、`target`）、临时文件（`*.tmp`、`*.bak`、`*.swp`）、压缩包（`*.zip`、`*.tar.gz`）、图片和视频资源等
- 文件过滤器新增基名 glob 匹配：不含 `/` 的模式（如 `*.log`）会同时对文件基名和完整路径进行匹配

### 文档

- 更新配置参考文档中 `exclude` 默认值表格，反映扩展后的排除规则列表

## [v0.1.0]

### 修复

- 修复 `skills-seed init --workspace --children` 在子项目初始化失败后仍保留根目录 `.skills-seed` 的问题，避免下次重试时误报“已初始化”
- 优化终端输出顺序：运行中的步骤先完整显示进度标题，普通日志和 Token 明细延迟到步骤完成后输出；workspace 子项目生成的 Token 明细会保留子项目归属

## [v0.0.9]

### 功能

- 新增 pattern 质量指标，保存和合并模式时自动计算项目特有性、证据数量、泛化惩罚和综合分
- `check` 会记录带 `PatternID` 的问题命中，沉淀每条模式是否在后续检查中真正被使用
- 新增 `skills-seed patterns stats`，展示模式分类、特有性、置信度、综合分、命中次数和最近命中时间
- 新增 `skills-seed review import --from-file` 和 `skills-seed review stats`，可导入本地评审评论并按文件与行号窗口统计已有模式命中的防漏效果

### 体验

- 已知 patterns 快照增加质量指标，后续学习可参考已有规则质量，降低泛化规则继续放大的概率
- 模式统计按命中次数和综合分排序，便于识别高价值规则和长期未命中的规则
- `generate-skills` 会按 `EffectiveScore*0.6 + normalized(HitCount)*0.3 + Confidence*0.1` 对 patterns 排序，并把质量指标与命中统计传给 Agent，优先沉淀项目特有且被实际命中的规则
- 评审评论统计默认使用 `±3` 行匹配窗口，并展示总评论数、已预防评论数、遗漏评论数和命中模式计数

### 文档

- 更新 README 和命令参考，说明 pattern 质量指标、`patterns stats`、review 评论导入统计，以及 `generate-skills` 的质量排序策略

## [v0.0.8]

### 文档

- 精简 README，把完整命令参考迁移到 `docs/COMMANDS.md` / `docs/COMMANDS.EN.md`
- 新增配置参考文档 `docs/CONFIGURATION.md` / `docs/CONFIGURATION.EN.md`，集中说明配置字段、默认值、路径语义和联动行为
- 命令参考按顶层命令组织，使用“命令概述 / 命令形式 / 参数 / 子命令参数 / 注意事项”等标准结构
- 补齐所有命令、子命令和参数说明，包括 `help`、`completion`、`--context`、`--profile`、workspace、hook、patterns 和 profile 等用法
- README 改为介绍页，重点说明核心能力、工作方式、Agent 支持和快速入门；文档入口指向独立命令参考和配置参考
- README 顶部改为居中展示区，集中展示项目定位、语言切换、支持的 Agent 和核心文档入口

### 体验

- 补齐所有业务子命令的 `Long`、`Example` 和参数 help，`skills-seed <command> --help` 可直接查看完整用法
- 精简根命令 help 顶部介绍，减少 `skills-seed help` 的冗余说明
- 增加双语 help 覆盖测试，防止新增命令缺失 help 或泄漏未翻译 i18n key
- `init` 成功输出改为同一行显示相对 `.skills-seed` 路径，并输出当前版本 tag 对应的 README 文档地址
- 移除 `init` 和 `learn current` 末尾的可选后续步骤提示，避免命令输出过长
- `init` 新增 `--agent` 参数，单项目和 workspace 根仓初始化时可直接指定 `claude`、`codex` 等 provider
- 新增 `skills-seed init --workspace --children`，根仓初始化后可同步初始化 `workspace.projects` 中缺失 `.skills-seed` 的子项目
- 新增 `workspace.init_children` 配置，默认 `false`；开启后 `learn current` 会在学习前补初始化缺失 `.skills-seed` 的子项目
- 新初始化的 workspace 子项目会继承根仓 `agent.provider`、`agent.commands` 和 `output.skills_paths`；已有不同 agent 的子仓只提示并跳过

## [v0.0.7]

### 变更

- `generate-skills` 固定调用当前 Agent 做摘要合并，移除 `generation.mode` 配置项
- CodeGraph 默认开启 `auto_init`，目标项目缺少索引时会自动初始化
- 精简默认 `config.yaml` 分区标题，降低配置文件阅读成本
- 修复 workspace 子项目并发任务取消语义，并复用 learn/generate 的子项目容器校验逻辑
- 收敛 learn current 排除规则：代码内置只保护 `.git/**`、`.skills-seed/**`、`.claude/**`、`.agents/**`，其他可选工具/项目产物放入默认 `exclude`
- 默认 `exclude` 使用 glob 风格的 `.*` 屏蔽任意层级点号开头文件/目录，覆盖 `.github`、`.cursor`、`.codegraph`、`.env` 等本地或工具产物
- 将源码和中文配置模板中的英文说明性注释改为中文，保留必要的代码标识、命令名和英文版模板内容

## [v0.0.6]

### 功能

- `learn current` 和 `generate-skills` 新增 `--context` / `--context-file`，支持为单次学习或生成传入用户补充说明
- workspace 根 skill 生成在 `generation.mode = ai` 或传入上下文时，会额外分析工作区事实画像和开发规范，再合并到根 skill references
- workspace AI 分析新增结构化项目职责、框架/运行时、子项目依赖、影响路由、工作区特定规则、改动顺序和并发边界
- Claude 和 Codex Agent 新增 workspace profile / spec 分析能力，并解析为 `WorkspaceProfile` / `WorkspaceSpec`

### 模板

- 精简 workspace 根 `SKILL.md`，将入口 skill 聚焦为路由、子项目 skill 选择和跨项目规则判断
- 扩展 `workspace-overview.md`，写入用户补充说明、AI 分析出的工作区事实、依赖关系、影响路由、职责和框架信息
- 扩展 `cross-project-rules.md`，写入工作区特定规则、路由、改动顺序、必须同时读取多个 skills 的场景和并发 Agent 约束
- 更新学习、画像和生成提示词，改为通过文件路径读取大型输入和一次性用户上下文

### 体验

- Agent 调用的大型输入改为写入 `.skills-seed/runtime` 下的临时文件，减少提示词正文体积
- workspace 生成对子项目执行时会屏蔽根级一次性上下文，避免根 workspace 说明误注入子项目 skill
- 当用户上下文存在时，即使默认模板生成模式也会要求可用 Agent，用于把上下文并入生成结果

### 文档

- 清理过期的项目架构、生成链路和增量学习设计/计划文档

## [v0.0.5]

### 功能

- `learn current` 新增文件 md5 增量学习，成功学习后记录普通项目文件指纹
- 未检测到可学习文件变化时，同时跳过 patterns 学习和项目画像刷新
- workspace 根仓 `learn current` 会进入各独立 Git 子仓，用子仓自己的 `.skills-seed` 执行增量学习
- workspace 根仓只刷新工作区画像和跨项目关系，不保存子仓 patterns 或文件指纹
- 删除文件只触发基于已有画像的增量画像刷新，不再无意义提取 patterns
- `generate-skills` 新增 `generation.mode` 配置，默认 `template` 不额外调用 AI，`ai` 模式保留生成前摘要合并
- workspace 根仓 `generate-skills` 会先进入各独立 Git 子仓，用子仓自己的 `.skills-seed` 生成子仓 skill，最后再生成根 workspace skill

### 体验

- 默认排除配置的 skills 输出目录以及 `.claude/skills/**`、`.agents/skills/**`，避免生成内容回流到下一轮学习
- 当前代码学习会把已有 patterns 摘要传给 Agent，降低同一规则换名重复输出的概率
- 学习日志补充增量文件统计和 generated skills 排除提示
- 已有手写 `SKILL.md` 没有 `generated-by: skills-seed` 标记时默认不覆盖；workspace 生成会跳过该子仓 skill 并继续生成根 skill

### 文档

- 更新 README、生成链路文档和配置模板，说明 md5 增量学习、workspace/子仓解耦、生成模式配置和 generated skills 默认排除

## [v0.0.4]

### 功能

- workspace 初始化只扫描第一层目录，并扩展常见项目标记识别范围
- workspace 模式下按当前 `agent.provider` 生成根入口 skill，子项目 skill 由子仓自己生成
- workspace 根 skill 路由引用子项目独立 skill 路径，避免根仓写入子仓输出目录
- workspace 根 skill 也生成 provider 元数据，Codex 输出时包含标准 `agents/openai.yaml`
- workspace 子项目存在 `.skills-seed/config.yaml` 时视为独立初始化，外层 workspace 不生成或覆盖该子项目 skill

### 模板

- 强化 workspace 根 skill 内容，补充工作区地图、影响范围判断、跨项目执行顺序、默认特殊路径识别和并发写入边界
- 强化 `workspace-overview.md` 和 `cross-project-rules.md`，未配置 contracts/shared/infra 时也会给出默认识别规则
- workspace 根 skill 和概览会标记独立初始化子项目，并提示按子项目自己的 `.skills-seed/config.yaml` 查找 provider 与 skill 路径

### 体验

- workspace 配置保存保持模板注释与双引号风格，避免回退到全文件 YAML marshal
- workspace 根仓只补齐/刷新根 workspace skill，避免覆盖子仓已有 agent 配置
- workspace 子项目学习日志对齐单项目模式，补充子项目开始、分析结果、保存模式、保存画像和跳过原因输出
- workspace 子项目学习的 Token 消耗延迟到子项目日志末尾输出，并标明对应子项目
- `learn current` 单项目模式下 Token 消耗固定作为学习输出最后一条日志，workspace 模式下按子项目完成顺序输出，避免并发日志错位

### 文档

- 重写 README 结构，补充单项目和 workspace 快速开始、初始化锁定、配置和常用命令
- 更新 `docs/` 架构与生成链路文档，并补充对应英文文档

## [v0.0.3]

### 功能

- 支持 `skills-seed init --mode workspace` / `--workspace` 初始化多子项目工作区
- 新增 `skills-seed reset --mode ...`，切换初始化模式时默认备份旧 `.skills-seed`
- 配置新增 `project.mode`、`workspace.projects` 和 `agent.parallelism`
- workspace 模式下支持按子项目并发学习，并为 patterns 写入 `project_id`、`scope_path`、`workspace_role`
- workspace 模式下生成根 `.claude/.agents` 入口 skills，并为子项目生成各自 `.claude/.agents` skills
- 生成项目级 `project-spec.json` 和 `references/project-spec.md`，workspace 子项目也拥有独立项目规范

### 模板

- 新增 `embedfs/templates/prompts/common/workspace-*` 工作区通用提示词
- 新增 `embedfs/templates/prompts/workspace/*` 工作区初始化提示词模板
- 新增 `embedfs/templates/skills/common/workspace/*` 工作区根 skills 与 references 模板
- 工作区通用提示词补充严格 JSON 输出、路由规则、影响半径、跨项目改动顺序和并发 Agent 约束
- 统一配置模板顶层模块注释风格，所有模块标题使用 `# ========================================` 包裹
- 子项目继续复用 `embedfs/templates/prompts/project/` 与现有 project skills 模板，并在生成内容中引用 `references/project-spec.md`

### 兼容性

- 开始学习或生成后会锁定初始化模式，避免在 project/workspace 之间直接切换导致数据结构混用

### 体验

- 调整 Agent Token 消耗的控制台输出顺序，避免打断正在执行的进度步骤完成日志

## [v0.0.2]

### 功能

- 支持 `learn current --focus ... --profile refresh` 基于已有项目画像和聚焦路径做增量项目画像刷新
- 项目画像分析 prompt 支持保留旧画像中的未变更模块、工具方法、业务方法、依赖和架构信息
- `learn current` 日志增加增量画像相关诊断信息，便于确认是否走增量刷新

### 文档

- README 增加精准学习、局部学习和项目画像刷新命令示例
- 整理中英文 Markdown 文档与 Go 注释风格

### 体验

- 初始化完成后的后续步骤提示改为可选后续步骤

## [v0.0.1]

Skills Seed 的首个公开版本

### 功能

- 支持从当前工作区或 Git 历史中学习项目专属编码模式
- 支持根据已学习的模式生成 Claude Code、Codex 和通用技能文档
- 支持检查暂存代码，并输出可执行的问题说明
- 支持交互式和自动化的 patch 修复流程
- 在 `.skills-seed` 下本地保存模式、项目画像、内存数据和日志，避免上传项目隐私数据
- 支持中文和英文 prompts、技能模板、配置模板和命令行文案
- 支持生成项目画像、模块参考、通用工具参考和业务方法参考
- 支持为 Claude 和 Codex 分别配置技能文档输出路径
- 支持统计 AI Agent 调用中的 token 用量
- 支持安装 Git pre-commit hook，在提交前自动检查代码

### CLI 命令

- `skills-seed init`
- `skills-seed learn current`
- `skills-seed learn history`
- `skills-seed check`
- `skills-seed generate-skills`
- `skills-seed patterns merge`
- `skills-seed profile refresh`
- `skills-seed hook install pre-commit`
- `skills-seed patterns show`

### 发布

- 添加 GitHub Actions CI，自动执行格式检查、依赖一致性检查、`go vet` 和单元测试
- 添加基于 GitHub Actions 原生命令的 Release 打包流程
- 发布 Linux、macOS 和 Windows 的 x86_64 / arm64 包（Windows 当前发布 x86_64）
- 在 GitHub Releases 中附带校验和与版本说明
