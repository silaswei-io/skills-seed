# skills-seed 能力入口索引

按模块和当前位置定位可复用能力（同一模块或相邻路径下的能力入口已归并分组，优先按所属分组定位复用），仅打开相关入口详情，并在改动前确认当前源码。

相关业务规则见 [业务模式](./patterns/business.md)。

## Internal

- [Cmd](./business-methods/internal.md#cmd) - 新增 rule 相关子命令或修改作用域处理时应在该命令流程内扩展，复用 resolveTarget 与重试进度绑定 - `internal/command/rule/command.go:49`
- [EnsureProjectContext](./business-methods/internal.md#ensureprojectcontext) - init 命令初始化项目级 context 文件时调用，保证模板哈希与版本信息自动注入且不覆盖已有文件。 - `internal/prompts/project.go:54`
- [FindSymbol](./business-methods/internal.md#findsymbol) - 根据证据引用的符号名/kind/行号定位真实定义（证据锚定、模式提取）时复用，保持既定 kind 兼容语义，不要重新定义匹配规则。 - `internal/sourcecode/symbols.go:273`
- [GetWithParams](./business-methods/internal.md#getwithparams) - 需要输出带动态参数（路径、名称等）的用户可见文案时复用此入口，key 来自翻译资源文件。 - `internal/i18n/i18n.go:67`
- [NewContainer](./business-methods/internal.md#newcontainer) - bootstrap 与 commandutil.OpenWorkspaceChildContainer 等需要项目运行时的入口统一通过此函数获取依赖 - `internal/container/container.go:112`
- [RegisterAgentFactoryForTest](./business-methods/internal.md#registeragentfactoryfortest) - 测试中替换指定 engine 的 Agent 实现 - `internal/container/container.go:86`
- [Render](./business-methods/internal.md#render) - 任何需要把 Skill 生成计划落盘的改动都应通过 Plan.AddFile 声明文件并调用 Renderer.Render，不要另写落盘逻辑。 - `internal/skillgen/renderer.go:23`
- [RenderForRuntimeTask](./business-methods/internal.md#renderforruntimetask) - agent 运行时（structuredtask.Runner、llm.Agent.optimizeContent）渲染任务提示词时调用，确保结构化输出约束与项目 context 片段一致。 - `internal/prompts/loader.go:143`
- [RenderRelative](./business-methods/internal.md#renderrelative) - skillgen、workflow 输出等需要渲染任意相对模板时调用此入口。 - `internal/templates/skills/loader.go:166`
- [ResolveChildSkillTarget](./business-methods/internal.md#resolvechildskilltarget) - 任何需要确定 workspace 子项目生成 Skill 的名称、输出目录或应读取哪份配置（子项目覆盖 vs 根配置）的改动都复用此入口；生成 Skill 名一律复用 skillgen.ConfiguredSkillName/GeneratedSkillName/GeneratedWorkspaceSkillName。 - `internal/workspace/skill_target.go:22`
- [ResolveLLMConfig](./business-methods/internal.md#resolvellmconfig) - 任何需要发起 LLM 调用或展示有效 LLM 配置的场景都应复用此入口（或其包装 ResolveCurrentLLMConfig），不要自行实现优先级合并；并发数用 ResolveCurrentLLMParallelism/ResolveWorkspaceParallelism 单独解析 - `internal/infra/config/llm_resolve.go:177`
- [ResolveOutput](./business-methods/internal.md#resolveoutput) - 任何解析或写入 Skill 输出位置的需求都应复用 ResolveOutput/ResolveCanonicalOutput/ConfiguredSkillOutput，禁止自行拼接路径或仅做字符串前缀判断 - `internal/projectpath/projectpath.go:398`
- [Run](./business-methods/internal.md#run) - 进程唯一入口；仅当需要调整启动顺序、信号处理或容器生命周期时修改此处 - `internal/bootstrap/bootstrap.go:38`
- [RunProjectTasks](./business-methods/internal.md#runprojecttasks) - 需要在 workspace 内对每个子项目并行执行学习/生成等任务并要求 fail-fast 语义时复用，不要另写并发调度（会丢失排序、取消传播与首个失败项目定位）。 - `internal/workspace/executor.go:76`
- [RunRetryingCall](./business-methods/internal.md#runretryingcall) - 任何需要带重试与进度上报的 Agent 运行时调用应复用该入口，而不是手写重试循环 - `internal/agent/retry.go:193`
- [SafePart](./business-methods/internal.md#safepart) - 生成 runtime/归档文件名、ID slug 等需要文件名安全的场景 - `internal/runtimefiles/naming.go:65`
- [Scan](./business-methods/internal.md#scan) - 需要生成或刷新本地导航索引时使用；读取已生成索引用 Load，只读查询用 Query - `internal/codegraph/index.go:68`
- [SkillTemplateCatalog](./business-methods/internal.md#skilltemplatecatalog) - 需要枚举或校验模板集合时复用，配合 TemplateCatalogEntry 按 ID 查询。 - `internal/templates/skills/catalog.go:89`
- [SkillsTemplatePath](./business-methods/internal.md#skillstemplatepath) - 加载或渲染内置 Skills/prompt 模板前定位其嵌入路径时复用（templates/skills Loader 与 prompts 均依赖此契约）。 - `internal/metadata/metadata.go:93`
- [UpdateConfidence](./business-methods/internal.md#updateconfidence) - 任何需要更新模式置信度或证据的代码必须调用该方法维护指标一致性 - `internal/domain/pattern_model.go:512`
- [VerifyProjectKnowledge](./business-methods/internal.md#verifyprojectknowledge) - 任何写入或更新 Pattern/ProjectProfile 的链路在持久化前都应调用此入口核验；能力（BusinessMethods）只从已评审 Pattern 投影，不在画像上维护第二事实源 - `internal/knowledge/verified.go:20`
- [WithSeedPath](./business-methods/internal.md#withseedpath) - 任何需要一次性运行时输入文件定位的流程（sync、learn、generate、agent 输出保存）入口处注入，下游用 SeedPath/ProjectRoot 读取。 - `internal/runtimecontext/context.go:39`

## Internal / Service

- [AuditReadiness](./business-methods/internal-service.md#auditreadiness) - 生成或修改 Skill 输出后在发布前调用此入口验收；调整链接语法或投影要求时在此处同步契约 - `internal/service/skilloutput/readiness.go:31`
- [ReplaceWithinRoot](./business-methods/internal-service.md#replacewithinroot) - Skill 输出目录的生成/更新应复用此入口以获得原子替换与路径逃逸校验，避免直接调用 fileio.ReplaceDir。 - `internal/service/skilloutput/output.go:20`
- [Reset](./business-methods/internal-service.md#reset) - 任务涉及重置/清空项目知识库（skills-seed 状态）时应调用此入口而非直接删除文件；删除类操作必须保留备份与回滚语义 - `internal/service/knowledge/reset.go:61`
- [SelectFiles](./business-methods/internal-service.md#selectfiles) - 所有需要限定在 focus/策略边界内读取项目文件做分析（学习、盘点等）的任务应复用此入口，保持统一的选择与跳过原因记录，不要另写 WalkDir。 - `internal/service/fileanalysis/selection.go:29`

## Internal / Terminal

- [Diagnostic](./business-methods/internal-terminal.md#diagnostic) - 跨模块排障日志统一使用此入口，agent/prompts/skillgen/service 均已复用。 - `internal/terminal/logger/logger.go:165`
- [RenderError](./business-methods/internal-terminal.md#rendererror) - 命令入口统一错误输出时复用。 - `internal/terminal/ui/error.go:26`
- [RunStep](./business-methods/internal-terminal.md#runstep) - 命令执行多步骤任务时包裹每步以获得统一进度体验。 - `internal/terminal/progress/progress.go:587`

## Internal / Utils

- [CleanEvidenceLocationPath](./business-methods/internal-utils.md#cleanevidencelocationpath) - 需要对证据位置做路径级分组、匹配或去重时调用。 - `internal/utils/pathx/pathx.go:45`
- [UniqueNonEmpty](./business-methods/internal-utils.md#uniquenonempty) - 合并来源列表、工作区目录、规则路径等需要稳定去重时调用。 - `internal/utils/stringx/stringx.go:50`
- [UnmarshalFromTextStrict](./business-methods/internal-utils.md#unmarshalfromtextstrict) - 解析 Agent 结构化输出（如 parser.parseJSONPayload 场景）时复用。 - `internal/utils/jsonx/jsonx.go:21`
