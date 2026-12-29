# Internal 能力入口

## AuditReadiness

- **当前位置**: `internal/service/skilloutput/readiness.go:31`
- **位置状态**: `valid`
- **归属模块**: `internal/service/skilloutput`
- **类型**: domain
- **功能**: 在 staging 发布前对 Skill 输出做确定性交付审计：ExpectedFiles 必须为普通文件、RequiredContent 投影片段必须出现、本地链接不得逃逸 skill 根目录（AllowedExternalRoots 提供受控放行）且指向存在的普通文件

**入口签名**

```go
func AuditReadiness(root string, requirements ReadinessRequirements) error
```

**前置条件**: root 可为真实目录或相对软链镜像目录；requirements 声明期望文件、必需内容与允许的外部回链根目录

**返回值**: 满足全部就绪条件返回 nil，否则返回描述具体缺口的 error

**使用场景**: 生成或修改 Skill 输出后在发布前调用此入口验收；调整链接语法或投影要求时在此处同步契约

---

## Cmd

- **当前位置**: `internal/command/rule/command.go:49`
- **位置状态**: `valid`
- **归属模块**: `internal/command/rule`
- **类型**: domain
- **功能**: rule 命令入口：解析规则内容与作用域目标，绑定重试进度与 seed 路径上下文后调用 RuleSvc.UpsertRule。

**入口签名**

```go
func Cmd(cont *container.Container) *cobra.Command
```

**前置条件**: 容器已初始化（cont 与 RuleSvc 非 nil），否则返回未初始化错误

**返回值**: *cobra.Command：执行错误经 RunE 返回

**使用场景**: 新增 rule 相关子命令或修改作用域处理时应在该命令流程内扩展，复用 resolveTarget 与重试进度绑定

---

## EnsureProjectContext

- **当前位置**: `internal/prompts/project.go:54`
- **位置状态**: `valid`
- **归属模块**: `internal/prompts`
- **类型**: domain
- **功能**: 项目级 context 文件初始化：自动补齐 ProgramVersion 与 SeedTemplatesHash，渲染内置 context 模板并以 writeIfNotExists 语义写入，不覆盖用户已有内容。

**入口签名**

```go
func EnsureProjectContext(seedPath string, data ProjectContextData) error
```

**前置条件**: seedPath 指向 .skills-seed 目录；data 可缺省 ProgramVersion 与 SeedTemplatesHash，由函数自动补齐。

**返回值**: 成功时返回 nil；目录创建、模板渲染或写入失败时返回带 i18n 包装的错误。

**使用场景**: init 命令初始化项目级 context 文件时调用，保证模板哈希与版本信息自动注入且不覆盖已有文件。

---

## FindSymbol

- **当前位置**: `internal/sourcecode/symbols.go:273`
- **位置状态**: `valid`
- **归属模块**: `internal/sourcecode`
- **类型**: common
- **功能**: 按短名（simpleSymbolName 取限定名后段）与兼容 kind 在已解析符号中定位符号：跳过 ZeroSymbolAnchor 锚点，名称与 compatibleKind 匹配后，line>0 时选取行号距离最近的匹配。

**入口签名**

```go
func FindSymbol(symbols []Symbol, name, kind string, line int) (Symbol, bool)
```

**前置条件**: 已有由结构化索引解析得到的 []Symbol；name 可为限定名（自动取短名）。

**返回值**: (Symbol, bool)：未命中返回零值与 false；命中返回最接近期望行号的真实结构化符号。

**使用场景**: 根据证据引用的符号名/kind/行号定位真实定义（证据锚定、模式提取）时复用，保持既定 kind 兼容语义，不要重新定义匹配规则。

---

## GetWithParams

- **当前位置**: `internal/i18n/i18n.go:67`
- **位置状态**: `valid`
- **归属模块**: `internal/i18n`
- **类型**: common
- **功能**: 全局国际化翻译的参数化查找入口，按当前全局语言渲染带动态参数的用户可见文案，是全仓库文案的统一出口。

**入口签名**

```go
func GetWithParams(key string, params map[string]interface{}) string
```

**前置条件**: 进程启动时已通过 Init(lang) 初始化（bootstrap.initI18n 与 container.NewContainer 会调用）；未显式语言时回退 DefaultLocale。

**返回值**: 返回按当前全局语言渲染参数化后的翻译字符串。

**使用场景**: 需要输出带动态参数（路径、名称等）的用户可见文案时复用此入口，key 来自翻译资源文件。

---

## NewContainer

- **当前位置**: `internal/container/container.go:105`
- **位置状态**: `valid`
- **归属模块**: `internal/container`
- **类型**: domain
- **功能**: 创建应用容器并装配配置、仓储、Agent 与服务依赖

**入口签名**

```go
func NewContainer(ctx context.Context, seedPath string) (*Container, error)
```

**前置条件**: seedPath 指向已初始化的 .skills-seed 目录；LLM 配置需可解析

**返回值**: 成功返回 *Container；配置加载、i18n 初始化、LLM 解析或 Agent 创建失败返回带 i18n 信息的 error 并清理已建资源

**使用场景**: bootstrap 与 commandutil.OpenWorkspaceChildContainer 等需要项目运行时的入口统一通过此函数获取依赖

---

## RegisterAgentFactoryForTest

- **当前位置**: `internal/container/container.go:84`
- **位置状态**: `valid`
- **归属模块**: `internal/container`
- **类型**: common
- **功能**: 注册测试 Agent 工厂并返回恢复先前注册的清理函数

**入口签名**

```go
func RegisterAgentFactoryForTest(engine string, factory AgentFactory) func()
```

**前置条件**: engine 非空且 factory 非 nil，否则返回空操作函数

**返回值**: 返回无参清理函数，调用后恢复之前的工厂注册

**使用场景**: 测试中替换指定 engine 的 Agent 实现

---

## Render

- **当前位置**: `internal/skillgen/renderer.go:23`
- **位置状态**: `valid`
- **归属模块**: `internal/skillgen`
- **类型**: domain
- **功能**: 按 Plan 声明式落盘 Skill 产物：校验 loader/plan 非空与 ctx 取消后 MkdirAll(plan.OutputPath, 0755)，逐个 renderFile，plan.AgentMetadataData 非空时额外渲染 agent 元数据文件。

**入口签名**

```go
func (r *Renderer) Render(ctx context.Context, plan *Plan) error
```

**前置条件**: 已通过 NewRenderer 注入非空 skills.Loader；plan 非空且 OutputPath 可创建。

**返回值**: error：loader/plan 缺失返回 i18n 错误（SkillRendererLoaderMissing/SkillRendererPlanMissing），ctx 取消或渲染失败原样返回；成功返回 nil。

**使用场景**: 任何需要把 Skill 生成计划落盘的改动都应通过 Plan.AddFile 声明文件并调用 Renderer.Render，不要另写落盘逻辑。

---

## RenderForRuntimeTask

- **当前位置**: `internal/prompts/loader.go:143`
- **位置状态**: `valid`
- **归属模块**: `internal/prompts`
- **类型**: domain
- **功能**: 运行时任务提示词渲染的核心链路：惰性加载模板、结构化输出启用时渲染 JSON 输出契约并追加 contract guard、拼接 seedPath 下 context 片段，并按 runtime 任务名保存调试渲染文件。

**入口签名**

```go
func (l *Loader) RenderForRuntimeTask(name string, data interface{}, task RuntimeTask) (string, error)
```

**前置条件**: Loader 已通过 prompts.New(agentName, locale, seedPath) 创建；模板未加载时按 locale 惰性 loadWithLocale。

**返回值**: 返回完整渲染的提示词字符串；模板加载或执行失败时记录 logger.DiagnosticError 并返回错误。

**使用场景**: agent 运行时（structuredtask.Runner、llm.Agent.optimizeContent）渲染任务提示词时调用，确保结构化输出约束与项目 context 片段一致。

---

## RenderRelative

- **当前位置**: `internal/templates/skills/loader.go:166`
- **位置状态**: `valid`
- **归属模块**: `internal/templates/skills`
- **类型**: domain
- **功能**: 按相对名称加载 skills 模板目录下任意模板并渲染，输出经 normalizeMarkdown 归一化。

**入口签名**

```go
func (l *Loader) RenderRelative(relativeName string, data interface{}) (string, error)
```

**前置条件**: 已通过 NewLoader 或 NewLoaderForAgent 创建 Loader，locale 与 provider 决定模板解析路径。

**返回值**: 返回渲染并归一化后的 Markdown 字符串；模板缺失或执行失败时返回空串与 error。

**使用场景**: skillgen、workflow 输出等需要渲染任意相对模板时调用此入口。

---

## ResolveChildSkillTarget

- **当前位置**: `internal/workspace/skill_target.go:22`
- **位置状态**: `valid`
- **归属模块**: `internal/workspace`
- **类型**: domain
- **功能**: 解析 workspace 子项目的 Skill 名与输出位置：项目路径先经 ResolveProjectRoot 校验位于 workspace root 之内（越界返回 WorkspaceProjectPathOutsideRoot）；存在子项目 .skills-seed/config.yaml 时以子配置为准（UsesChildConfig=true 并回传 ConfigPath），否则回退根配置并用 skillgen.GeneratedSkillName 派生名称，输出路径由 projectpath.ConfiguredSkillOutput 计算。

**入口签名**

```go
func ResolveChildSkillTarget(workspaceRoot string, project config.WorkspaceProjectConfig, rootConfig config.Reader) (ChildSkillTarget, error)
```

**前置条件**: project.Path 可解析且位于 workspace root 之内；根/子配置读取器可用。

**返回值**: (ChildSkillTarget{SkillName, OutputPath, UsesChildConfig, ConfigPath}, error)；路径越界或配置读取失败返回相应错误。

**使用场景**: 任何需要确定 workspace 子项目生成 Skill 的名称、输出目录或应读取哪份配置（子项目覆盖 vs 根配置）的改动都复用此入口；生成 Skill 名一律复用 skillgen.ConfiguredSkillName/GeneratedSkillName/GeneratedWorkspaceSkillName。

---

## ResolveLLMConfig

- **当前位置**: `internal/infra/config/llm_resolve.go:176`
- **位置状态**: `valid`
- **归属模块**: `internal/infra/config`
- **类型**: domain
- **功能**: 按「环境变量 > 项目 .skills-seed/config.yaml > 全局 ~/.skills-seed/config.yaml」三级优先级合并 LLM 运行配置，返回带来源标注的 ResolvedLLMConfig；全局 API Key 仅在同厂商且非跨主机时透传，跨主机透传被 CrossHostCredentialError 阻断

**入口签名**

```go
func ResolveLLMConfig(project LLMConfig, global *GlobalConfig, lookupEnv func(string) (string, bool)) ResolvedLLMConfig
```

**前置条件**: 传入项目 LLMConfig 与可选 GlobalConfig；lookupEnv 注入环境变量读取（便于测试）

**返回值**: 返回 ResolvedLLMConfig（含 Provider/APIKey/BaseURL/Model 及各自 *Source 字段）；凭据问题通过 CredentialError/CredentialError 与 HasCredentials 判断，本函数本身不返回 error

**使用场景**: 任何需要发起 LLM 调用或展示有效 LLM 配置的场景都应复用此入口（或其包装 ResolveCurrentLLMConfig），不要自行实现优先级合并；并发数用 ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism 单独解析

---

## ResolveOutput

- **当前位置**: `internal/projectpath/projectpath.go:136`
- **位置状态**: `valid`
- **归属模块**: `internal/projectpath`
- **类型**: domain
- **功能**: 解析项目输出路径并确保不逃出项目根目录：先经 Resolve 展开 ~ 与相对/绝对路径，再经 ResolveWithinRoot/CanonicalWithinRoot 做符号链接归一化校验；越界或等于根目录时返回 GenerateOutputPathOutsideProjectRoot 错误

**入口签名**

```go
func ResolveOutput(projectRoot, outputPath string) (string, error)
```

**前置条件**: projectRoot 非空时执行根目录约束；为空时仅返回清洗后的绝对路径

**返回值**: 成功返回安全绝对路径；越界或等于根目录返回 i18n 包装错误

**使用场景**: 任何解析或写入 Skill 输出位置的需求都应复用 ResolveOutput/ResolveCanonicalOutput/ConfiguredSkillOutput，禁止自行拼接路径或仅做字符串前缀判断

---

## Run

- **当前位置**: `internal/bootstrap/bootstrap.go:37`
- **位置状态**: `valid`
- **归属模块**: `internal/bootstrap`
- **类型**: domain
- **功能**: 初始化运行时依赖（信号、i18n、日志、可选 Container）并执行命令行入口

**入口签名**

```go
func Run() error
```

**前置条件**: 由 cmd/skills-seed/main.go 调用；依赖 projectpath.FindSeedPath 能定位项目路径

**返回值**: 成功返回 nil；i18n 初始化失败仅告警，容器创建或命令执行失败返回 error

**使用场景**: 进程唯一入口；仅当需要调整启动顺序、信号处理或容器生命周期时修改此处

---

## RunRetryingCall

- **当前位置**: `internal/agent/retry.go:192`
- **位置状态**: `valid`
- **归属模块**: `internal/agent`
- **类型**: common
- **功能**: 执行带策略重试的 Agent CLI 调用，并通过 context 中的 RetryReporter 统一上报重试进度。

**入口签名**

```go
func RunRetryingCall[T any](ctx context.Context, opts RetryingCallOptions[T]) (T, error)
```

**前置条件**: ctx 可通过 WithRetryReporter/WithAdditionalRetryReporter 绑定重试报告器；opts.Call 已配置

**返回值**: (T, error)：成功返回结果，失败或重试耗尽返回错误

**使用场景**: 任何需要带重试与进度上报的 Agent 运行时调用应复用该入口，而不是手写重试循环

---

## SafePart

- **当前位置**: `internal/runtimefiles/naming.go:65`
- **位置状态**: `valid`
- **归属模块**: `internal/runtimefiles`
- **类型**: common
- **功能**: 把业务片段收敛成文件名安全片段

**入口签名**

```go
func SafePart(value, fallback string) string
```

**前置条件**: 无外部依赖，纯函数

**返回值**: 小写字母数字及 -_. 组成的安全片段；清洗后为空或超长截断后为空时返回 fallback

**使用场景**: 生成 runtime/归档文件名、ID slug 等需要文件名安全的场景

---

## Scan

- **当前位置**: `internal/codegraph/index.go:68`
- **位置状态**: `valid`
- **归属模块**: `internal/codegraph`
- **类型**: domain
- **功能**: 在独立索引中同步精确路径集合并返回归一化、回填结构签名的 Index。

**入口签名**

```go
func Scan(ctx context.Context, root string, paths []string, runtime string) (*Index, error)
```

**前置条件**: root 为项目根目录；runtime 指定本地 CodeGraph 运行时选择

**返回值**: (*Index, error)：SDK 调用或 JSON 解码失败时返回错误

**使用场景**: 需要生成或刷新本地导航索引时使用；读取已生成索引用 Load，只读查询用 Query

---

## SelectFiles

- **当前位置**: `internal/service/fileanalysis/selection.go:29`
- **位置状态**: `valid`
- **归属模块**: `internal/service/fileanalysis`
- **类型**: domain
- **功能**: 以 root 为边界 WalkDir 收集文件：排除路径（目录级 SkipDir）、不可读、逃逸 root（ResolveWithinRoot 失败）、不在 focus 路径集合内（空集合=全选，精确或 path/ 前缀匹配）以及 Policy.Decide 拒绝的条目均记入 Skipped 及原因，最终 Files 与 Skipped 按 Path 升序返回。

**入口签名**

```go
func SelectFiles(opts SelectOptions) (*FileSelection, error)
```

**前置条件**: opts.Root 可遍历；opts.Policy 提供 IsExcluded/Decide；FocusAbsPaths 为绝对路径，内部转换为相对路径。

**返回值**: (*FileSelection, error)：Files 与 Skipped 均按 Path 升序；仅 root 本身出错才返回 error。

**使用场景**: 所有需要限定在 focus/策略边界内读取项目文件做分析（学习、盘点等）的任务应复用此入口，保持统一的选择与跳过原因记录，不要另写 WalkDir。

---

## SkillTemplateCatalog

- **当前位置**: `internal/templates/skills/catalog.go:96`
- **位置状态**: `valid`
- **归属模块**: `internal/templates/skills`
- **类型**: domain
- **功能**: 返回所有逻辑 Skills 模板条目，供目录查询与测试断言使用。

**入口签名**

```go
func SkillTemplateCatalog() []TemplateEntry
```

**前置条件**: 无外部依赖。

**返回值**: 返回全部逻辑模板条目切片。

**使用场景**: 需要枚举或校验模板集合时复用，配合 TemplateCatalogEntry 按 ID 查询。

---

## SkillsTemplatePath

- **当前位置**: `internal/metadata/metadata.go:93`
- **位置状态**: `valid`
- **归属模块**: `internal/metadata`
- **类型**: domain
- **功能**: 嵌入 Skills 模板的路径拼接契约：按 provider、locale 后缀与扩展名生成嵌入 FS 内的模板路径，供 templates/skills Loader 与 prompts 复用。

**入口签名**

```go
func SkillsTemplatePath(provider, relativeName, locale, ext string) string
```

**前置条件**: provider、相对模板名与 locale 已知；ext 为空时使用默认扩展名。

**返回值**: 返回嵌入 FS 内以斜杠分隔的 Skills 模板路径，locale 非默认时插入 locale 后缀。

**使用场景**: 加载或渲染内置 Skills/prompt 模板前定位其嵌入路径时复用（templates/skills Loader 与 prompts 均依赖此契约）。

---

## UpdateConfidence

- **当前位置**: `internal/domain/pattern_model.go:512`
- **位置状态**: `valid`
- **归属模块**: `internal/domain`
- **类型**: domain
- **功能**: 基于频率加权平均更新模式置信度并刷新质量指标。

**入口签名**

```go
func (p *Pattern) UpdateConfidence(newConfidence float64)
```

**前置条件**: p 为已加载的 Pattern，Frequency 字段有效

**返回值**: 无返回值；原地更新 Confidence、Frequency 与 Metrics

**使用场景**: 任何需要更新模式置信度或证据的代码必须调用该方法维护指标一致性

---

## VerifyProjectKnowledge

- **当前位置**: `internal/knowledge/verified.go:20`
- **位置状态**: `valid`
- **归属模块**: `internal/knowledge`
- **类型**: domain
- **功能**: 对可渲染知识执行统一的范围、路径和符号核验：经 resolver.Resolve 解析引用、sourcecode.NewVerifier 校验符号、EnforceBusinessPrimaryEvidenceWithOptions 保证业务模式主证据为真实源码；只保留 AllowsHardConstraint()、仍有证据或带 BusinessMethod 的 Pattern

**入口签名**

```go
func VerifyProjectKnowledge(ctx context.Context, profile *domain.ProjectProfile, patterns []domain.Pattern, projectRoot string, resolver sourcecode.Resolver, scope repositoryscope.Scope) (*domain.ProjectProfile, []domain.Pattern, error)
```

**前置条件**: projectRoot 非空时必须提供非 nil 的 sourcecode.Resolver；scope 用于知识路径范围过滤

**返回值**: 返回核验后的 (*domain.ProjectProfile, []domain.Pattern, error)；resolver 缺失返回错误；projectRoot 为空时原样返回

**使用场景**: 任何写入或更新 Pattern/ProjectProfile 的链路在持久化前都应调用此入口核验；能力（BusinessMethods）只从已评审 Pattern 投影，不在画像上维护第二事实源

---

## WithSeedPath

- **当前位置**: `internal/runtimecontext/context.go:39`
- **位置状态**: `valid`
- **归属模块**: `internal/runtimecontext`
- **类型**: common
- **功能**: 以类型化 key 向 context 注入当前 .skills-seed 路径，供下游一次性运行时输入输出文件定位（SeedPath/ProjectRoot 读取）。

**入口签名**

```go
func WithSeedPath(ctx context.Context, seedPath string) context.Context
```

**前置条件**: seedPath 非空时才写入；ctx 为 nil 时自动用 context.Background() 兜底。

**返回值**: 返回携带 seedPath 的新 context；seedPath 为空时原样返回 ctx。

**使用场景**: 任何需要一次性运行时输入文件定位的流程（sync、learn、generate、agent 输出保存）入口处注入，下游用 SeedPath/ProjectRoot 读取。

---
