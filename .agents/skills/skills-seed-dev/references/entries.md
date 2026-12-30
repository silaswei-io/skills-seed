# skills-seed 能力入口完整清单

**语言**: go | **更新**: 2026-12-30 16:59:56

本页汇总 `SKILL.md` 未内联的其余复用能力入口及全部入口的完整契约（功能说明、使用场景、签名、前置条件与返回语义），调用或扩展前请回读对应源码核对。

## 其余复用入口

| 入口 | 源码位置 | 何时复用 / 禁另写 |
| --- | --- | --- |
| `Run` | `internal/bootstrap/bootstrap.go:38` | 进程唯一入口；仅当需要调整启动顺序、信号处理或容器生命周期时修改此处 |
| `Scan` | `internal/codegraph/index.go:68` | 需要生成或刷新本地导航索引时使用；读取已生成索引用 Load，只读查询用 Query |
| `Cmd` | `internal/command/rule/command.go:49` | 新增 rule 相关子命令或修改作用域处理时应在该命令流程内扩展，复用 resolveTarget 与重试进度绑定 |
| `NewContainer` | `internal/container/container.go:112` | bootstrap 与 commandutil.OpenWorkspaceChildContainer 等需要项目运行时的入口统一通过此函数获取依赖 |
| `RegisterAgentFactoryForTest` | `internal/container/container.go:86` | 测试中替换指定 engine 的 Agent 实现 |
| `UpdateConfidence` | `internal/domain/pattern_model.go:512` | 任何需要更新模式置信度或证据的代码必须调用该方法维护指标一致性 |
| `VerifyProjectKnowledge` | `internal/knowledge/verified.go:20` | 任何写入或更新 Pattern/ProjectProfile 的链路在持久化前都应调用此入口核验；能力（BusinessMethods）只从已评审 Pattern 投影，不在画像上维护第二事实源 |
| `RenderForRuntimeTask` | `internal/prompts/loader.go:143` | agent 运行时（structuredtask.Runner、llm.Agent.optimizeContent）渲染任务提示词时调用，确保结构化输出约束与项目 context 片段一致。 |
| `EnsureProjectContext` | `internal/prompts/project.go:54` | init 命令初始化项目级 context 文件时调用，保证模板哈希与版本信息自动注入且不覆盖已有文件。 |
| `SafePart` | `internal/runtimefiles/naming.go:65` | 生成 runtime/归档文件名、ID slug 等需要文件名安全的场景 |
| `AuditReadiness` | `internal/service/skilloutput/readiness.go:31` | 生成或修改 Skill 输出后在发布前调用此入口验收；调整链接语法或投影要求时在此处同步契约 |
| `FindSymbol` | `internal/sourcecode/symbols.go:273` | 根据证据引用的符号名/kind/行号定位真实定义（证据锚定、模式提取）时复用，保持既定 kind 兼容语义，不要重新定义匹配规则。 |
| `SkillTemplateCatalog` | `internal/templates/skills/catalog.go:68` | 需要枚举或校验模板集合时复用，配合 TemplateCatalogEntry 按 ID 查询。 |
| `RenderRelative` | `internal/templates/skills/loader.go:83` | skillgen、workflow 输出等需要渲染任意相对模板时调用此入口。 |
| `RunStep` | `internal/terminal/progress/progress.go:587` | 命令执行多步骤任务时包裹每步以获得统一进度体验。 |
| `RenderError` | `internal/terminal/ui/error.go:26` | 命令入口统一错误输出时复用。 |
| `UnmarshalFromTextStrict` | `internal/utils/jsonx/jsonx.go:21` | 解析 Agent 结构化输出（如 parser.parseJSONPayload 场景）时复用。 |

## 入口契约详情

- **RunRetryingCall** (`internal/agent/retry.go:193`，模块 `internal/agent`) — `func RunRetryingCall[T any](ctx context.Context, opts RetryingCallOptions[T]) (T, error)`
  - 功能：执行带策略重试的 Agent CLI 调用，并通过 context 中的 RetryReporter 统一上报重试进度。
  - 前置：ctx 可通过 WithRetryReporter/WithAdditionalRetryReporter 绑定重试报告器；opts.Call 已配置
  - 返回：(T, error)：成功返回结果，失败或重试耗尽返回错误
- **Run** (`internal/bootstrap/bootstrap.go:38`，模块 `internal/bootstrap`) — `func Run() error`
  - 功能：初始化运行时依赖（信号、i18n、日志、可选 Container）并执行命令行入口
  - 前置：由 cmd/skills-seed/main.go 调用；依赖 projectpath.FindSeedPath 能定位项目路径
  - 返回：成功返回 nil；i18n 初始化失败仅告警，容器创建或命令执行失败返回 error
- **Scan** (`internal/codegraph/index.go:68`，模块 `internal/codegraph`) — `func Scan(ctx context.Context, root string, paths []string, runtime string) (*Index, error)`
  - 功能：在独立索引中同步精确路径集合并返回归一化、回填结构签名的 Index。
  - 前置：root 为项目根目录；runtime 指定本地 CodeGraph 运行时选择
  - 返回：(*Index, error)：SDK 调用或 JSON 解码失败时返回错误
- **Cmd** (`internal/command/rule/command.go:49`，模块 `internal/command/rule`) — `func Cmd(cont *container.Container) *cobra.Command`
  - 功能：rule 命令入口：解析规则内容与作用域目标，绑定重试进度与 seed 路径上下文后调用 RuleSvc.UpsertRule。
  - 前置：容器已初始化（cont 与 RuleSvc 非 nil），否则返回未初始化错误
  - 返回：*cobra.Command：执行错误经 RunE 返回
- **NewContainer** (`internal/container/container.go:112`，模块 `internal/container`) — `func NewContainer(ctx context.Context, seedPath string) (*Container, error)`
  - 功能：创建应用容器并装配配置、仓储、Agent 与服务依赖
  - 前置：seedPath 指向已初始化的 .skills-seed 目录；LLM 配置需可解析
  - 返回：成功返回 *Container；配置加载、i18n 初始化、LLM 解析或 Agent 创建失败返回带 i18n 信息的 error 并清理已建资源
- **RegisterAgentFactoryForTest** (`internal/container/container.go:86`，模块 `internal/container`) — `func RegisterAgentFactoryForTest(engine string, factory AgentFactory) func()`
  - 功能：注册测试 Agent 工厂并返回恢复先前注册的清理函数
  - 前置：engine 非空且 factory 非 nil，否则返回空操作函数
  - 返回：返回无参清理函数，调用后恢复之前的工厂注册
- **UpdateConfidence** (`internal/domain/pattern_model.go:512`，模块 `internal/domain`) — `func (p *Pattern) UpdateConfidence(newConfidence float64)`
  - 功能：基于频率加权平均更新模式置信度并刷新质量指标。
  - 前置：p 为已加载的 Pattern，Frequency 字段有效
  - 返回：无返回值；原地更新 Confidence、Frequency 与 Metrics
- **GetWithParams** (`internal/i18n/i18n.go:67`，模块 `internal/i18n`) — `func GetWithParams(key string, params map[string]interface{}) string`
  - 功能：全局国际化翻译的参数化查找入口，按当前全局语言渲染带动态参数的用户可见文案，是全仓库文案的统一出口。
  - 前置：进程启动时已通过 Init(lang) 初始化（bootstrap.initI18n 与 container.NewContainer 会调用）；未显式语言时回退 DefaultLocale。
  - 返回：返回按当前全局语言渲染参数化后的翻译字符串。
- **ResolveLLMConfig** (`internal/infra/config/llm_resolve.go:177`，模块 `internal/infra/config`) — `func ResolveLLMConfig(project LLMConfig, global *GlobalConfig, lookupEnv func(string) (string, bool)) ResolvedLLMConfig`
  - 功能：按「环境变量 > 项目 .skills-seed/config.yaml > 全局 ~/.skills-seed/config.yaml」三级优先级合并 LLM 运行配置，返回带来源标注的 ResolvedLLMConfig；全局 API Key 仅在同厂商且非跨主机时透传，跨主机透传被 CrossHostCredentialError 阻断
  - 使用场景：任何需要发起 LLM 调用或展示有效 LLM 配置的场景都应复用此入口（或其包装 ResolveCurrentLLMConfig），不要自行实现优先级合并；并发数用 ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism 单独解析
  - 前置：传入项目 LLMConfig 与可选 GlobalConfig；lookupEnv 注入环境变量读取（便于测试）
  - 返回：返回 ResolvedLLMConfig（含 Provider/APIKey/BaseURL/Model 及各自 *Source 字段）；凭据问题通过 CredentialError/CredentialError 与 HasCredentials 判断，本函数本身不返回 error
- **VerifyProjectKnowledge** (`internal/knowledge/verified.go:20`，模块 `internal/knowledge`) — `func VerifyProjectKnowledge(ctx context.Context, profile *domain.ProjectProfile, patterns []domain.Pattern, projectRoot string, resolver sourcecode.Resolver, scope repositoryscope.Scope) (*domain.ProjectProfile, []domain.Pattern, error)`
  - 功能：对可渲染知识执行统一的范围、路径和符号核验：经 resolver.Resolve 解析引用、sourcecode.NewVerifier 校验符号、EnforceBusinessPrimaryEvidenceWithOptions 保证业务模式主证据为真实源码；只保留 AllowsHardConstraint()、仍有证据或带 BusinessMethod 的 Pattern
  - 前置：projectRoot 非空时必须提供非 nil 的 sourcecode.Resolver；scope 用于知识路径范围过滤
  - 返回：返回核验后的 (*domain.ProjectProfile, []domain.Pattern, error)；resolver 缺失返回错误；projectRoot 为空时原样返回
- **SkillsTemplatePath** (`internal/metadata/metadata.go:93`，模块 `internal/metadata`) — `func SkillsTemplatePath(provider, relativeName, locale, ext string) string`
  - 功能：嵌入 Skills 模板的路径拼接契约：按 provider、locale 后缀与扩展名生成嵌入 FS 内的模板路径，供 templates/skills Loader 与 prompts 复用。
  - 前置：provider、相对模板名与 locale 已知；ext 为空时使用默认扩展名。
  - 返回：返回嵌入 FS 内以斜杠分隔的 Skills 模板路径，locale 非默认时插入 locale 后缀。
- **ResolveOutput** (`internal/projectpath/projectpath.go:398`，模块 `internal/projectpath`) — `func ResolveOutput(projectRoot, outputPath string) (string, error)`
  - 功能：解析项目输出路径并确保不逃出项目根目录：先经 Resolve 展开 ~ 与相对/绝对路径，再经 ResolveWithinRoot/CanonicalWithinRoot 做符号链接归一化校验；越界或等于根目录时返回 GenerateOutputPathOutsideProjectRoot 错误
  - 前置：projectRoot 非空时执行根目录约束；为空时仅返回清洗后的绝对路径
  - 返回：成功返回安全绝对路径；越界或等于根目录返回 i18n 包装错误
- **RenderForRuntimeTask** (`internal/prompts/loader.go:143`，模块 `internal/prompts`) — `func (l *Loader) RenderForRuntimeTask(name string, data interface{}, task RuntimeTask) (string, error)`
  - 功能：运行时任务提示词渲染的核心链路：惰性加载模板、结构化输出启用时渲染 JSON 输出契约并追加 contract guard、拼接 seedPath 下 context 片段，并按 runtime 任务名保存调试渲染文件。
  - 前置：Loader 已通过 prompts.New(agentName, locale, seedPath) 创建；模板未加载时按 locale 惰性 loadWithLocale。
  - 返回：返回完整渲染的提示词字符串；模板加载或执行失败时记录 logger.DiagnosticError 并返回错误。
- **EnsureProjectContext** (`internal/prompts/project.go:54`，模块 `internal/prompts`) — `func EnsureProjectContext(seedPath string, data ProjectContextData) error`
  - 功能：项目级 context 文件初始化：自动补齐 ProgramVersion 与 SeedTemplatesHash，渲染内置 context 模板并以 writeIfNotExists 语义写入，不覆盖用户已有内容。
  - 前置：seedPath 指向 .skills-seed 目录；data 可缺省 ProgramVersion 与 SeedTemplatesHash，由函数自动补齐。
  - 返回：成功时返回 nil；目录创建、模板渲染或写入失败时返回带 i18n 包装的错误。
- **WithSeedPath** (`internal/runtimecontext/context.go:39`，模块 `internal/runtimecontext`) — `func WithSeedPath(ctx context.Context, seedPath string) context.Context`
  - 功能：以类型化 key 向 context 注入当前 .skills-seed 路径，供下游一次性运行时输入输出文件定位（SeedPath/ProjectRoot 读取）。
  - 前置：seedPath 非空时才写入；ctx 为 nil 时自动用 context.Background() 兜底。
  - 返回：返回携带 seedPath 的新 context；seedPath 为空时原样返回 ctx。
- **SafePart** (`internal/runtimefiles/naming.go:65`，模块 `internal/runtimefiles`) — `func SafePart(value, fallback string) string`
  - 功能：把业务片段收敛成文件名安全片段
  - 前置：无外部依赖，纯函数
  - 返回：小写字母数字及 -_. 组成的安全片段；清洗后为空或超长截断后为空时返回 fallback
- **SelectFiles** (`internal/service/fileanalysis/selection.go:29`，模块 `internal/service/fileanalysis`) — `func SelectFiles(opts SelectOptions) (*FileSelection, error)`
  - 功能：以 root 为边界 WalkDir 收集文件：排除路径（目录级 SkipDir）、不可读、逃逸 root（ResolveWithinRoot 失败）、不在 focus 路径集合内（空集合=全选，精确或 path/ 前缀匹配）以及 Policy.Decide 拒绝的条目均记入 Skipped 及原因，最终 Files 与 Skipped 按 Path 升序返回。
  - 前置：opts.Root 可遍历；opts.Policy 提供 IsExcluded/Decide；FocusAbsPaths 为绝对路径，内部转换为相对路径。
  - 返回：(*FileSelection, error)：Files 与 Skipped 均按 Path 升序；仅 root 本身出错才返回 error。
- **Reset** (`internal/service/knowledge/reset.go:61`，模块 `internal/service/knowledge`) — `func Reset(seedPath string, scope Scope) (Result, error)`
  - 功能：按 Scope 选择知识资源（patterns/rules/workflows/profiles/cache/history），校验 seed 目录与 config 存在后，逐项 os.Rename 到 <seed>.backup/<时间戳>/knowledge/，任一步失败按逆序回滚已移动资源
  - 前置：seedPath 指向含 config 的合法 seed 目录；scope 至少选择一项，否则返回 ErrScopeRequired
  - 返回：返回 Result{Resources, BackupPath} 与 error；seed 不存在返回 ErrSeedNotFound；移动失败自动回滚并返回包装错误
- **ReplaceWithinRoot** (`internal/service/skilloutput/output.go:20`，模块 `internal/service/skilloutput`) — `func ReplaceWithinRoot(projectRoot, outputPath string, build func(staging string) error) error`
  - 功能：在项目根目录约束下原子替换 Skill 输出目录：将 outputPath 规范化到根目录内（projectpath.ResolveCanonicalOutput），替换时通过 Validate 钩子重新 CanonicalWithinRoot 并与初始规范路径比对（不一致报 SkillOutputPathChanged），以 staging 构建后整体替换（目录 Mode 0o755）；projectRoot 为空时退化为无约束的 Replace。
  - 前置：projectRoot 为空时退化为 Replace（无根目录约束）；依赖 projectpath 的规范化能力。
  - 返回：成功返回 nil；路径解析失败或替换过程中输出路径被外部改动时返回错误（SkillOutputPathChanged）。
- **AuditReadiness** (`internal/service/skilloutput/readiness.go:31`，模块 `internal/service/skilloutput`) — `func AuditReadiness(root string, requirements ReadinessRequirements) error`
  - 功能：在 staging 发布前对 Skill 输出做确定性交付审计：ExpectedFiles 必须为普通文件、RequiredContent 投影片段必须出现、本地链接不得逃逸 skill 根目录（AllowedExternalRoots 提供受控放行）且指向存在的普通文件
  - 前置：root 可为真实目录或相对软链镜像目录；requirements 声明期望文件、必需内容与允许的外部回链根目录
  - 返回：满足全部就绪条件返回 nil，否则返回描述具体缺口的 error
- **Render** (`internal/skillgen/renderer.go:23`，模块 `internal/skillgen`) — `func (r *Renderer) Render(ctx context.Context, plan *Plan) error`
  - 功能：按 Plan 声明式落盘 Skill 产物：校验 loader/plan 非空与 ctx 取消后 MkdirAll(plan.OutputPath, 0755)，逐个 renderFile，plan.AgentMetadataData 非空时额外渲染 agent 元数据文件。
  - 前置：已通过 NewRenderer 注入非空 skills.Loader；plan 非空且 OutputPath 可创建。
  - 返回：error：loader/plan 缺失返回 i18n 错误（SkillRendererLoaderMissing/SkillRendererPlanMissing），ctx 取消或渲染失败原样返回；成功返回 nil。
- **FindSymbol** (`internal/sourcecode/symbols.go:273`，模块 `internal/sourcecode`) — `func FindSymbol(symbols []Symbol, name, kind string, line int) (Symbol, bool)`
  - 功能：按短名（simpleSymbolName 取限定名后段）与兼容 kind 在已解析符号中定位符号：跳过 ZeroSymbolAnchor 锚点，名称与 compatibleKind 匹配后，line>0 时选取行号距离最近的匹配。
  - 前置：已有由结构化索引解析得到的 []Symbol；name 可为限定名（自动取短名）。
  - 返回：(Symbol, bool)：未命中返回零值与 false；命中返回最接近期望行号的真实结构化符号。
- **SkillTemplateCatalog** (`internal/templates/skills/catalog.go:68`，模块 `internal/templates/skills`) — `func SkillTemplateCatalog() []TemplateEntry`
  - 功能：返回所有逻辑 Skills 模板条目，供目录查询与测试断言使用。
  - 前置：无外部依赖。
  - 返回：返回全部逻辑模板条目切片。
- **RenderRelative** (`internal/templates/skills/loader.go:83`，模块 `internal/templates/skills`) — `func (l *Loader) RenderRelative(relativeName string, data interface{}) (string, error)`
  - 功能：按相对名称加载 skills 模板目录下任意模板并渲染，输出经 normalizeMarkdown 归一化。
  - 前置：已通过 NewLoader 或 NewLoaderForAgent 创建 Loader，locale 与 provider 决定模板解析路径。
  - 返回：返回渲染并归一化后的 Markdown 字符串；模板缺失或执行失败时返回空串与 error。
- **Diagnostic** (`internal/terminal/logger/logger.go:165`，模块 `internal/terminal/logger`) — `func Diagnostic(msg string, args ...any)`
  - 功能：记录仅写入日志文件的关键诊断信息（阶段边界、耗时、提示词尺寸等），不输出终端。
  - 前置：已通过 logger.Init 或 InitWithRetention 初始化日志文件。
  - 返回：无返回值；未初始化时静默跳过。
- **RunStep** (`internal/terminal/progress/progress.go:587`，模块 `internal/terminal/progress`) — `func (t *Tracker) RunStep(label string, fn func() error) error`
  - 功能：在执行回调期间显示该步骤的动态进度，完成后折叠为单行结果。
  - 前置：已通过 progress.New 创建 Tracker。
  - 返回：透传回调 fn 的 error；无论成败步骤均被折叠为单行输出。
- **RenderError** (`internal/terminal/ui/error.go:26`，模块 `internal/terminal/ui`) — `func RenderError(w io.Writer, err error)`
  - 功能：将错误渲染为结构化、无重复的终端错误块，cmd/skills-seed.execute 已在顶层复用。
  - 前置：w 通常为 ui.Stderr() 返回的输出流。
  - 返回：无返回值；将 err 渲染为结构化错误块（标题、原因、诊断、提示）。
- **UnmarshalFromTextStrict** (`internal/utils/jsonx/jsonx.go:21`，模块 `internal/utils/jsonx`) — `func UnmarshalFromTextStrict(text string, target any) error`
  - 功能：从非纯 JSON 文本中抽取并修复 JSON 候选片段，再按目标结构严格解析。
  - 前置：target 为可被 json.Unmarshal 的指针目标。
  - 返回：成功时填充 target；无可修复 JSON 或字段不匹配时返回 error。
- **CleanEvidenceLocationPath** (`internal/utils/pathx/pathx.go:45`，模块 `internal/utils/pathx`) — `func CleanEvidenceLocationPath(value string) string`
  - 功能：从 path:line 格式的证据位置中提取并规范化项目相对路径。
  - 前置：无外部依赖。
  - 返回：返回规范化后的项目相对路径；输入为空或路径无效时返回空串。
- **UniqueNonEmpty** (`internal/utils/stringx/stringx.go:50`，模块 `internal/utils/stringx`) — `func UniqueNonEmpty(values []string) []string`
  - 功能：去重并过滤空字符串，保持首次出现顺序，广泛用于 source/path 列表规范化。
  - 前置：无外部依赖。
  - 返回：返回去重后的非空字符串切片，保留原始值与首次出现顺序。
- **RunProjectTasks** (`internal/workspace/executor.go:76`，模块 `internal/workspace`) — `func RunProjectTasks(ctx context.Context, projects []config.WorkspaceProjectConfig, parallelism int, task ProjectTask) error`
  - 功能：workspace 模式下将项目按 Path 排序后并发执行任务：并行度<=0 按 1 处理并截断到项目数；任一任务失败即通过 context.WithCancelCause 取消其余 worker；firstProjectTaskError 中父 ctx 错误优先，否则返回首个失败项目（以 ID 或 Path 标识）的格式化错误。
  - 前置：parallelism<=0 时按 1 处理；task 回调接收派生 ctx 以响应取消；并行度决策复用 EffectiveParallelism（workspace 模式默认=项目数、上限 defaultWorkspaceParallelismCap，配置值优先）。
  - 返回：error：父 ctx 错误优先，否则返回 "项目ID(或Path): 首个任务错误"；无失败返回 nil。
- **ResolveChildSkillTarget** (`internal/workspace/skill_target.go:22`，模块 `internal/workspace`) — `func ResolveChildSkillTarget(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfig config.Reader) (ChildSkillTarget, error)`
  - 功能：解析 workspace 子项目的 Skill 名与输出位置：项目路径先经 ResolveProjectRoot 校验位于 workspace root 之内（越界返回 WorkspaceProjectPathOutsideRoot）；存在子项目 .skills-seed/config.yaml 时以子配置为准（UsesChildConfig=true 并回传 ConfigPath），否则回退根配置并用 skillgen.GeneratedSkillName 派生名称，输出路径由 projectpath.ConfiguredSkillOutput 计算。
  - 使用场景：任何需要确定 workspace 子项目生成 Skill 的名称、输出目录或应读取哪份配置（子项目覆盖 vs 根配置）的改动都复用此入口；生成 Skill 名一律复用 skillgen.ConfiguredSkillName/GeneratedSkillName/GeneratedWorkspaceSkillName。
  - 前置：project.Path 可解析且位于 workspace root 之内；根/子配置读取器可用。
  - 返回：(ChildSkillTarget{SkillName, OutputPath, UsesChildConfig, ConfigPath}, error)；路径越界或配置读取失败返回相应错误。
