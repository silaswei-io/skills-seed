# skills-seed 业务约束与模式详情

**语言**: go | **更新**: 2026-12-30 16:59:56

本页汇总项目的全部业务约束、高风险边界与分类源码模式（含源码锚点、硬约束规则与反例），改动触及相关模块前请回源码核对；显式权威规则高于代码观察。

## 产品 / 领域模式

- **[高风险]** **reset 命令的知识范围解析与备份语义**：reset [all|patterns|rules|workflows]：all 与其他 scope 互斥；patterns 隐含同时重置 profiles、cache、history；scope 参数与 locale/mode 等 flag 混用时报错；未初始化（.skills-seed 缺失）时返回特定错误。隐式 reset（无 scope 参数）走 resetSkillWithOptions：若已存在 .skills-seed，先重命名到 .skills-seed.backup/<时间戳> 再重新初始化。
  - 源码锚点：`internal/command/init/command.go:286` (`parseKnowledgeResetScope`)、`internal/command/init/command.go:324` (`runKnowledgeReset`)、`internal/command/init/command.go:987` (`resetSkillWithOptions`)
- **[高风险]** **初始化 .skills-seed 的前置校验与失败回滚**：init 命令的初始化流程：要求项目根目录存在 .git、.skills-seed 尚未创建（否则报已初始化错误）；初始化失败且本次创建了 seed 目录时回滚删除整个 .skills-seed；成功后写入运行时状态 RuntimeState{Mode, ModeLocked:false}。Workspace 模式还会为每个发现的子项目以 project 模式初始化并继承 workspace 根配置（agent、skills、learning 配置），子项目 agent 并行度清零。
  - 源码锚点：`internal/command/init/command.go:482` (`initializeSkillWithOptions`)、`internal/command/init/command.go:599` (`createInitSeedDirectories`)、`internal/command/init/command.go:583` (`ensureInitProjectRoot`)、`internal/command/init/command.go:768` (`saveInitialRuntimeState`)、`internal/command/init/command.go:890` (`initializeWorkspaceChildAt`)、`internal/command/init/command.go:944` (`inheritWorkspaceChildSkills`)
- **[高风险]** **Skill 输出目录的受限根目录原子替换**（范围 `internal/service/skilloutput`）：ReplaceWithinRoot 通过 staging 构建 + Validate 钩子（替换前重新 CanonicalWithinRoot 并与初始规范路径比对，不一致报 SkillOutputPathChanged）实现输出目录的原子替换与并发/路径漂移防护；projectRoot 为空时退化为无约束的 Replace。Remove 则直接 os.RemoveAll。
  - 源码锚点：`internal/service/skilloutput/output.go:20` (`ReplaceWithinRoot`)、`internal/service/skilloutput/output.go:15` (`Replace`)
- **[高风险]** **Workflow Skill 输出整体重建契约**：Workflow 输出采用整体重建策略：Write 先 RemoveAll workflows 输出目录与 scripts 根目录再重建；每个 workflow 渲染为 workflows/<id>.md（模板 shared/workflow-reference），脚本复制到 scripts/workflows/<id>/，markdown 中以 ../scripts/workflows/<id>/<path> 引用。空白 ID 的 workflow 被跳过；渲染文件使用 WriteFileAtomic 原子写入；脚本目录不存在时仅创建目标目录。
  - 源码锚点：`internal/service/workflow/output.go:64` (`Write`)、`internal/service/workflow/output.go:138` (`copyWorkflowScripts`)、`internal/service/workflow/output.go:401` (`workflowScriptReferencePath`)
- **[高风险]** **sync --restart 会清除所有 seed 路径的命令状态，--resume 与 --restart 互斥**：syncModeFromFlags 规定 --resume 与 --restart 互斥（同时给出报 SyncRunModeConflict）。restart 模式下 clearSyncCommandStates 会清除命令状态：单项目清 cont.SeedPath；workspace 模式通过 syncCommandStateSeedPaths 遍历 GetWorkspaceConfig().Projects，经 workspacediscovery.ResolveProjectRoot 解析每个子项目根并追加 <root>/.skills-seed，逐个调用 commandstate.NewRepository(seedPath, stateScope).Clear()。resume 模式要求存在可恢复状态，否则报 SyncResumeStateMissing。
  - 源码锚点：`internal/command/sync/command.go:181` (`syncModeFromFlags`)、`internal/command/sync/command.go:232` (`clearSyncCommandStates`)、`internal/command/sync/command.go:203` (`syncCommandStateSeedPaths`)
- **项目知识源码校验与能力单一事实源**（范围 `internal/knowledge`）：项目知识落库前的统一校验门：resolver 解析符号引用，路径须经 scope.AllowsKnowledge 与 projectpath.CanonicalWithinRoot，业务模式主证据经 EnforceBusinessPrimaryEvidenceWithOptions 按优先级分层（0 真实源码 / 1 声明式配置 / 2 生成或演示）补位或降级；纯演示支撑且无源码锚点的业务模式被丢弃，仅当 AllowsHardConstraint()、仍有证据或带 BusinessMethod 时保留。
  - 源码锚点：`internal/knowledge/verified.go:20` (`VerifyProjectKnowledge`)、`internal/knowledge/business_primary_evidence.go:64` (`EnforceBusinessPrimaryEvidenceWithOptions`)
- **Rule 落库前必须经 optimizer 优化并按非覆盖模式合并既有元数据**（范围 `internal/service/rule`）：用户维护 Rule 的唯一写入口。规则 ID 由名称经 runtimefiles.SafePart 派生（非用户指定）；名称与内容必填。已存在且未显式 Overwrite 时，优化结果与既有 Rule 合并：AffectedProjects/Paths 取并集去重，summary 为空时沿用旧值，RouteTerms 追加去重，CreatedAt 保留。内容必须经 optimizer.OptimizeRule 产出且非空，否则报错。最终 Save 后重新 repo.Get 返回最新持久化结果。
  - 源码锚点：`internal/service/rule/service.go:44` (`UpsertRule`)
- **Skill 输出就绪审计：frontmatter、必备文件、投影内容与本地链接完整性**（范围 `internal/service`）：Skill 输出的验收契约：AuditReadiness 要求 SKILL.md 合法 frontmatter（name/description 非空）、ExpectedFiles 均为普通文件、RequiredContent 投影片段出现在对应文件、markdown 本地链接不逃逸 skill 根目录且目标存在；AllowedExternalRoots 允许工作区级受控外部目录回链。
  - 源码锚点：`internal/service/skilloutput/readiness.go:31` (`AuditReadiness`)、`internal/service/skilloutput/readiness.go:23` (`ReadinessRequirements`)
- **Workflow 落库前经 optimizer 优化并保留既有 Scripts 与摘要合并语义**（范围 `internal/service/workflow`）：Workflow 与 Rule 同构的写入口：ID 由名称派生，名称/内容必填，必须经 optimizer.OptimizeWorkflow 且产出内容非空。非 Overwrite 模式下 summary 为空沿用旧值、RouteTerms 追加去重、CreatedAt 保留；与 Rule 不同的是还额外保留 existing.Scripts 字段，且 AffectedProjects/Paths 不参与合并。
  - 源码锚点：`internal/service/workflow/service.go:42` (`UpsertWorkflow`)
- **agent 并行度在 project 与 workspace 模式下的不同分配规则**：agent 平行度配置仅对 project 模式直接写入 cfg.Agent.Parallelism；workspace 模式经 allocateWorkspaceParallelism 将总并行度裁剪到不超过子项目数且至少为 1。修改并行度分配行为需同时覆盖这两条路径。
  - 源码锚点：`internal/command/init/command.go:721` (`applyInitProjectParallelism`)、`internal/command/init/command.go:750` (`configureInitializedWorkspace`)、`internal/command/init/command.go:833` (`allocateWorkspaceParallelism`)
- **项目画像清洗不变量（CleanProjectProfile）**（范围 `internal/domain`）：画像清洗的领域不变量：模块以 path（小写）优先、否则 name 作为身份键去重并合并字段；BusinessMethod 必须有非空 Name 且 NormalizeCodeLocation 后有位置；CommonUtility 必须有 Name 和 File；EngineeringRule 必须有 Title、Rule、Source 且按 Source+Title+Rule 去重，CommandPolicy 必须是四个合法枚举之一否则置空；所有含 TODO/unconfirmed/待确认 等占位值被丢弃；FrameworkPatterns/ConfigPatterns 上限 30 条。
  - 源码锚点：`internal/domain/profile_cleaner.go:11` (`CleanProjectProfile`)、`internal/domain/profile_cleaner.go:109` (`normalizeCommandPolicy`)、`internal/domain/profile_cleaner.go:193` (`isUnconfirmedProfileValue`)、`internal/domain/profile_cleaner.go:207` (`moduleIdentityKey`)
- **Pattern claim 强度判定：硬约束优先，证据计数决定 solution/observation**：EvaluatePatternClaim：若 pattern.AllowsHardConstraint() 为真则 ClaimStrengthRule；否则 PatternEvidenceCount >= 1 时为 ClaimStrengthSolution，否则 ClaimStrengthObservation。PatternEvidenceCount 以 domain.PatternEvidenceFileCount 为准，为 0 时若 BusinessMethod.DisplayLocation() 非空则计为 1。DisplayPatternText 对非硬约束 pattern 优先 Description。
  - 源码锚点：`internal/knowledge/policy.go:22` (`EvaluatePatternClaim`)、`internal/knowledge/policy.go:48` (`PatternEvidenceCount`)
- **Pattern 置信度增量更新与指标计算契约**（范围 `internal/domain`）：Pattern 指标契约：UpdateConfidence 基于频率加权平均更新置信度；RefreshMetrics 中 specificity=evidence/(evidence+1)，effective 为 specificity 与 clamp01(Confidence) 的均值，分数四舍五入；NormalizePatternStatus 归一化生命周期状态未知值。
  - 源码锚点：`internal/domain/pattern_model.go:512` (`UpdateConfidence`)、`internal/domain/pattern_model.go:562` (`RefreshMetrics`)、`internal/domain/pattern_model.go:217` (`NormalizePatternStatus`)
- **repositoryscope 知识采集路径边界**（范围 `internal`）：repositoryscope.Scope 是所有知识扫描器共享的仓库路径边界：New/NewWithGitIgnore 装配排除规则与 gitignore.Matcher，Classify 返回路径归属 PathClass，AllowsKnowledge 仅在归属为 PathClassProject 时允许路径作为知识证据；配置到范围的编译由 infra 的 repositoryscopeconfig 完成，范围核心不依赖配置仓储。
  - 源码锚点：`internal/repositoryscope/scope.go:55` (`AllowsKnowledge`)、`internal/repositoryscope/scope.go:23` (`Scope`)
- **sync 生成触发条件：学习发生变化或生成产物缺失/哈希过期**：syncLearn 对单项目调用 syncflow.Service.Run：仅当学习产生变化（ShouldGenerateAfterLearn）或生成产物缺失时才重新生成。syncGeneratedSkillMissing 对单项目通过 navigation.Hash 对比 skilloutput.RuntimeManifestPath 的 Manifest.NavigationHash 判断产物是否过期（hash 或 manifest 缺失即视为需要生成）；workspace 模式下逐项目检查子项目输出及根输出中 SKILL.md 是否存在（syncSkillFileMissing）。
  - 源码锚点：`internal/command/sync/command.go:853` (`syncGeneratedSkillMissing`)、`internal/command/sync/command.go:1206` (`syncSkillFileMissing`)、`internal/command/sync/command.go:346` (`syncLearn`)
- **提示词模板加载与运行时渲染**（范围 `internal/prompts`）：prompts.Loader 加载内置提示词模板并按 Skills 目标语言约束输出；RenderForRuntimeTask 在渲染基础上，当 RuntimeTask.StructuredOutput 启用时通过 aicontract（StructuredOutputSchemaWithOptions/StrictStructuredOutputSchemaWithOptions）渲染 JSON 输出契约并追加 output contract guard，再拼接 seedPath 下 context 提示词片段，最后按 runtime 任务名保存调试渲染文件（runtimefiles.NameWithID + layout.Runtime）。被 internal/agent（structuredtask.Runner.RunResult、llm.Agent.optimizeContent）消费，container.NewContainer 负责构造。
  - 源码锚点：`internal/prompts/loader.go:143` (`RenderForRuntimeTask`)、`internal/prompts/loader.go:35` (`Renderer`)、`internal/prompts/loader.go:75` (`RuntimeTask`)
- **知识标志闭集：仅允许 operational_risk**（范围 `internal/domain/pattern_classification.go`）：知识标志收敛规则：唯一合法值为 KnowledgeFlagOperationalRisk（operational_risk）；ValidKnowledgeFlags 拒绝任何其他值，CanonicalKnowledgeFlags 去重排序，MergeKnowledgeFlags 合并多组后再规范化。
  - 源码锚点：`internal/domain/pattern_classification.go:24` (`CanonicalKnowledgeFlags`)、`internal/domain/pattern_classification.go:14` (`ValidKnowledgeFlags`)、`internal/domain/pattern_classification.go:42` (`MergeKnowledgeFlags`)
- **证据摘要以文件 sha256 计算并强制路径不能逃逸项目根**（范围 `internal/sourcecode`）：resolver 将领域证据位置映射为 {Path, Line, Name, Kind} 引用；EvidenceDigest 通过 projectpath.CanonicalWithinRoot 将路径限制在项目根内，逃逸（如绝对路径或 ../ 越界）返回 "evidence leaves project: <path>"，成功则返回整文件内容的 sha256 十六进制摘要。
  - 源码锚点：`internal/sourcecode/resolver.go:383` (`EvidenceDigest`)、`internal/sourcecode/resolver.go:364` (`resolveProjectFile`)
- **路径分类规则：过程源（测试/CI/操作目录）与用户规则权威路径的判定边界**（范围 `internal/sourcecode`）：源码路径分类决定学习链路路由：.github/workflows/** 属于过程源；路径含测试段或命中 procedure/operation 根目录（且文件名不是声明式配置 yaml/json/toml 等）也属于过程源。IsAnalyzable 只接受构建/依赖清单文件和源码扩展名，文档（IsDocument：文档扩展名或 readme/changelog 等前缀）显式不可分析。IsEngineeringKnowledge 认定固定工程知识文件、GitHub workflow yaml 与用户规则文件；IsUserRuleAuthority 精确匹配 `.skills-seed/rules/<id>/rule.md` 四段路径；IsInstructionAuthority 匹配 AGENTS.md/CLAUDE.md 及用户规则。
  - 源码锚点：`internal/sourcecode/file_kind.go:251` (`IsProcedureSource`)、`internal/sourcecode/file_kind.go:233` (`IsAnalyzable`)、`internal/sourcecode/file_kind.go:338` (`IsUserRuleAuthority`)、`internal/sourcecode/file_kind.go:332` (`IsInstructionAuthority`)、`internal/sourcecode/file_kind.go:316` (`IsEngineeringKnowledge`)
- **项目/工作区 context 文件初始化**（范围 `internal/prompts`）：EnsureProjectContext/EnsureWorkspaceContext 在 seedPath 的 context 目录下渲染并写入项目级或工作区级 context 文件（writeIfNotExists，不覆盖用户已有内容），自动填充 ProgramVersion 与 SeedTemplatesHash（metadata.HashOrUnavailable(metadata.SeedTemplatesHash(embedfs.FS))），并清理废弃的 context/prompts 目录。由 command 的 init 流程（ensureInitializedProjectContext/ensureWorkspaceContextFiles）调用。
  - 源码锚点：`internal/prompts/project.go:54` (`EnsureProjectContext`)、`internal/prompts/project.go:83` (`EnsureWorkspaceContext`)
- **子项目 Skill 目标解析与生成命名规则**（范围 `internal/workspace`）：workspace 子项目 Skill 命名与输出路径解析契约：ResolveChildSkillTarget 先经 ResolveProjectRoot（executor.go:162，越界返回 WorkspaceProjectPathOutsideRoot）校验项目根，再按子项目 .skills-seed/config.yaml 是否存在决定使用子配置（skillgen.ConfiguredSkillName）还是回退根配置派生（skillgen.GeneratedSkillName），输出路径经 projectpath.ConfiguredSkillOutput 计算，legacy 目录经 normalizeLegacySkillPath 规范化。
  - 源码锚点：`internal/workspace/skill_target.go:22` (`ResolveChildSkillTarget`)、`internal/workspace/executor.go:162` (`ResolveProjectRoot`)、`internal/skillgen/naming.go:13` (`GeneratedSkillName`)
- **codegraph CLI 子命令统一入口**（范围 `internal/command/codegraph/command.go`）：CLI 子命令：每个动作先 navigation.Refresh 刷新本地索引，再 graph.Query 执行并将 JSON 结果缩进输出到 stdout；trace 需要 2 个参数，query 接受搜索文本，其余动作接受 1 个 symbol-id。
  - 源码锚点：`internal/command/codegraph/command.go:96` (`Cmd`)、`internal/codegraph/index.go:158` (`Query`)
- **Skill 输出路径必须限制在项目根目录内（符号链接安全）**（范围 `internal/projectpath`）：Skill 输出路径必须位于项目根目录内且不得等于根目录：CanonicalWithinRoot 对根与目标都从最近存在祖先执行符号链接消解，再以 filepath.Rel 判断 relPath 为 ".."、以 ../ 开头或绝对路径即拒绝，防符号链接逃逸。
  - 源码锚点：`internal/projectpath/projectpath.go:398` (`ResolveOutput`)、`internal/projectpath/projectpath.go:455` (`CanonicalWithinRoot`)、`internal/projectpath/projectpath.go:506` (`ConfiguredSkillOutput`)
- **文件选择：focus 过滤与跳过原因语义**（范围 `internal/service/fileanalysis/selection.go`）：文件分析范围选择契约：排除目录整体跳过（SkipDir），文件按 可读性→策略排除→root 内解析→focus 匹配→策略决策 顺序过滤；FocusAbsPaths 为空表示全选；所有未入选项以 SkippedFile（含原因）记录并排序；focus 匹配采用精确或前缀（path 或 path/...）规则。
  - 源码锚点：`internal/service/fileanalysis/selection.go:29` (`SelectFiles`)、`internal/service/fileanalysis/selection.go:131` (`pathInFocus`)
- **Skills 模板加载与渲染入口**（范围 `internal/templates/skills`）：skills.Loader 提供 Skills 模板的统一加载与渲染能力（Load/Render/RenderRelative/RenderReferenceFile 等），渲染结果经 normalizeMarkdown 归一化，供 skillgen.Renderer、workflow.renderWorkflowOutput 等生成链路复用。
  - 源码锚点：`internal/templates/skills/loader.go:39` (`NewLoader`)、`internal/templates/skills/loader.go:83` (`RenderRelative`)
- **本地 CodeGraph 扫描/查询/加载入口契约**（范围 `internal/codegraph`）：本地 CodeGraph 三入口契约：Scan 同步精确路径集合并执行 MergeContractIndex、normalizeIndex、PopulateStructuralSignatures 流水线；Query 只读查询已扫描结构（调用方负责先更新索引）；Load 读取 navigation.json 且缺失时报错提示先 sync，不伪装空项目或隐式扫描。被 service/navigation、command/codegraph、sourcecode 复用。
  - 源码锚点：`internal/codegraph/index.go:68` (`Scan`)、`internal/codegraph/index.go:158` (`Query`)、`internal/codegraph/index.go:266` (`Load`)
- **bootstrap.Run 运行时初始化与命令注册编排**（范围 `internal`）：bootstrap.Run 是进程入口编排链：signal.NotifyContext 建立 SIGINT/SIGTERM 取消上下文，projectpath.FindSeedPath 定位 .skills-seed 目录，initI18n 初始化本地化，ui.SetNoColor 应用 CLI 颜色参数；无需项目运行时的命令以 nil 容器注册，需要时经 initContainerWithArgs 构建 Container 并在退出时关闭容器与 logger。
  - 源码锚点：`internal/bootstrap/bootstrap.go:38` (`Run`)、`internal/bootstrap/bootstrap.go:240` (`registerCommands`)
- **rule 命令作用域解析与重试进度绑定流程**（范围 `internal/command`）：rule 命令主流程：RunE 内先经 resolveRuleContent 解析内容、resolveTarget 解析作用域目标（子项目容器由调用方 defer 关闭），再通过 agent.NewRetryProgressBinder 与 runtimecontext.WithSeedPath 构造 ctx，在 tracker 步骤内调用 RuleSvc.UpsertRule 并基于已有规则计算保存差异。
  - 源码锚点：`internal/command/rule/command.go:49` (`Cmd`)
- **统一重试执行器与重试进度 context 绑定**（范围 `internal/agent`）：所有 agent 调用的统一重试执行器：RunRetryingCall 执行带重试的调用并统一上报重试进度；重试报告器通过 WithRetryReporter/WithAdditionalRetryReporter 绑定到 context，可同时投影到通用进度与任务级展示；学习补充（LearningSupplement）模式输入经 CloneWithQualityFeedback 复制追加反馈而不修改原始输入。
  - 源码锚点：`internal/agent/retry.go:193` (`RunRetryingCall`)、`internal/agent/retry.go:151` (`WithRetryReporter`)、`internal/agent/supplement.go:27` (`CloneWithQualityFeedback`)
- **Renderer 按 Plan 声明式执行 Skill 落盘渲染**（范围 `internal/skillgen`）：Skill 生成的统一落盘入口：Renderer.Render 对 plan.OutputPath 执行 MkdirAll(0755)，按 plan.Files 逐个经 renderFile→renderContent 分发到 skills.Loader 的不同模板渲染方法（Render/RenderRelative/RenderReferenceFile/RenderPattern），plan.AgentMetadataData 非空时额外渲染 agent 元数据文件；每个文件前检查 ctx 取消，并用 logger.Diagnostic 记录开始/完成。当前 Plan 结构仅含 OutputPath、Files、AgentMetadataData，不含目录创建或路径删除声明。
  - 源码锚点：`internal/skillgen/renderer.go:23` (`Render`)、`internal/skillgen/plan.go:17` (`Plan`)、`internal/skillgen/renderer.go:62` (`renderFile`)

## 接口 / 契约模式

- **Agent 工厂注册表（含测试注入）**（范围 `internal/container`）：RegisterAgentFactory 以互斥锁保护的 engine→AgentFactory 映射注册自定义 LLM Provider Agent 工厂；RegisterAgentFactoryForTest 在注册测试工厂的同时返回清理函数，可恢复先前注册，便于测试隔离替换 Agent 实现。
  - 源码锚点：`internal/container/container.go:86` (`RegisterAgentFactoryForTest`)

## 状态 / 持久化模式

- **[高风险]** **知识库重置采用备份迁移并支持失败回滚**（范围 `internal/service/knowledge`）：重置知识库时不是直接删除，而是把选中资源移动到 <seed>.backup/<时间戳>/knowledge/ 下；任何一步失败按逆序回滚已移动项。资源映射固定：patterns->store/project.db，rules->rules，workflows->workflows，profiles 含 project/workspace-profile、workspace-spec、子项目 profiles 目录，cache 含 snapshots 与 commands，history->store/documents/change-log.json。空 Scope 返回 ErrScopeRequired；seed 目录或其 config 缺失返回 ErrSeedNotFound。
  - 源码锚点：`internal/service/knowledge/reset.go:61` (`Reset`)、`internal/service/knowledge/reset.go:191` (`selectedResources`)、`internal/service/knowledge/reset.go:229` (`rollbackMovedResources`)

## 错误处理

- **结构化终端错误渲染**（范围 `internal/terminal`）：ui 通过 ErrorDetailProvider 接口让业务错误在不反向依赖 ui 包的情况下提供结构化展示信息，ClassifyError 优先采用该接口、其次做启发式归类，RenderError 输出无重复的错误块到 stderr。
  - 源码锚点：`internal/terminal/ui/error.go:21` (`ErrorDetailProvider`)、`internal/terminal/ui/error.go:26` (`RenderError`)、`internal/terminal/ui/error.go:85` (`ClassifyError`)

## 并发 / 生命周期模式

- **workspace 项目并发执行与 fail-fast 取消**（范围 `internal/workspace/executor.go`）：workspace 项目任务并发执行器：项目按 Path 排序，并行度经 EffectiveParallelism 限定（workspace 模式默认=项目数、上限 defaultWorkspaceParallelismCap，配置值优先）；任一任务返回错误即 cancel 取消其余 worker，最终返回首个失败项目（以 ID 或 Path 标识）的错误。
  - 源码锚点：`internal/workspace/executor.go:76` (`RunProjectTasks`)、`internal/workspace/executor.go:20` (`EffectiveParallelism`)、`internal/workspace/executor.go:131` (`firstProjectTaskError`)

## 配置模式

- **LLM 配置三级合并解析（环境变量 > 项目 > 全局）**（范围 `internal/infra`）：LLM 运行配置的唯一解析入口：环境变量 > 项目配置 > 全局配置三级合并，全局凭据受同厂商且非跨主机保护；项目配置严禁持久化明文 api_key，只允许 api_key_env 指定环境变量名。回环 Base URL（如本地 Ollama）允许免 API Key（IsLoopbackBaseURL）。
  - 源码锚点：`internal/infra/config/llm_resolve.go:177` (`ResolveLLMConfig`)、`internal/infra/config/llm_resolve.go:26` (`ResolvedLLMConfig`)、`internal/infra/config/llm_resolve.go:84` (`CrossHostCredentialError`)

## 结构模式

- **Container 应用容器统一装配依赖**（范围 `internal/container`）：internal/container.NewContainer 按固定顺序装配全部运行时依赖：config.NewRepository 加载配置并清理过期 snapshots 缓存，i18n.Init 初始化本地化，newLazyPatternStore 延迟打开 Pattern 库，随后构造 profile/state/workspace/workflow/rule 仓储、解析 LLM 配置、创建 promptLoader 与 skillsLoader，最后构建 analyzer/workspace/workflow/rule 服务；失败路径逐一关闭已建资源。
  - 源码锚点：`internal/container/container.go:112` (`NewContainer`)、`internal/container/container.go:36` (`Container`)
- **模板路径与版本元数据契约**（范围 `internal/metadata`）：internal/metadata 集中定义嵌入模板的路径约定：PromptTemplatePath/PromptAppendTemplatePath/SeedContextTemplatePath/SkillsTemplatePath 按 provider、locale 后缀（经 config.TemplateLocaleSuffix）拼接嵌入模板路径；TemplateProviderFallbacks 定义 provider 模板查找顺序；PromptTemplatesHash/SeedTemplatesHash/SkillsTemplatesHash 基于 EmbeddedTreeHash 计算嵌入模板树哈希，HashOrUnavailable 将失败折叠为 UnavailableHash 占位。
  - 源码锚点：`internal/metadata/metadata.go:93` (`SkillsTemplatePath`)、`internal/metadata/metadata.go:124` (`EmbeddedTreeHash`)、`internal/metadata/metadata.go:157` (`HashOrUnavailable`)
- **逻辑模板目录与 provider fallback 契约**（范围 `internal/templates/skills`）：catalog.go 以 TemplateEntry（ID、RelativeName、Ext、OutputPath、Providers）声明所有逻辑 Skills 模板及其输出路径与 provider 优先级，SkillTemplateCatalog/TemplateCatalogEntry 提供目录查询。
  - 源码锚点：`internal/templates/skills/catalog.go:6` (`TemplateEntry`)、`internal/templates/skills/catalog.go:68` (`SkillTemplateCatalog`)

## 可复用工具模式

- **runtimefiles 统一运行时文件命名与安全片段**（范围 `internal`）：runtimefiles 提供 runtime 记录文件名生成的统一约定：Name/NameWithID 以时间或短 ID 开头生成前缀便于排序，SafePart 将任意业务片段收敛为小写字母数字与 -_. 的文件名安全片段并截断到 MaxSafePartLength，空结果回退 fallback。被 agent、infra（rule/workflow ID）、service、prompts 广泛复用。
  - 源码锚点：`internal/runtimefiles/naming.go:65` (`SafePart`)、`internal/runtimefiles/naming.go:42` (`NameWithID`)
- **折叠式多任务进度跟踪**（范围 `internal/terminal`）：progress 包提供统一输出到 stderr 的进度渲染：Tracker.RunStep/CompleteStep 将完成步骤折叠为单行 ✓+耗时，MultiTracker 管理工作区多任务，Fail 明确渲染失败态而非满格成功。
  - 源码锚点：`internal/terminal/progress/progress.go:587` (`RunStep`)、`internal/terminal/progress/progress.go:229` (`Fail`)
- **全局国际化翻译查找**（范围 `internal/i18n`）：internal/i18n 提供全局单例翻译查找：Init(lang) 初始化 bundle 与 localizer（互斥锁保护），Get/GetWithParams 按全局语言取翻译，GetForLocale/GetForLocaleWithParams 按指定语言取翻译且不改变全局语言状态。被 command、service、infra、agent 等几乎所有模块调用，是用户可见文案的统一出口。
  - 源码锚点：`internal/i18n/i18n.go:30` (`Init`)、`internal/i18n/i18n.go:67` (`GetWithParams`)、`internal/i18n/i18n.go:72` (`GetForLocaleWithParams`)
- **终端日志分级输出契约**（范围 `internal/terminal`）：logger 包约定控制台与文件输出边界：Diagnostic 系列仅写文件用于排障，Info/Warn 同步写 stderr 与文件，AfterProgress 系列等待进度刷新后再输出终端，避免打断进度渲染。
  - 源码锚点：`internal/terminal/logger/logger.go:165` (`Diagnostic`)、`internal/terminal/logger/logger.go:196` (`InfoAfterProgress`)
- **运行时 seed 路径与用户上下文传播**（范围 `internal/runtimecontext`）：runtimecontext 通过 context.Value 传播一次运行的 .skills-seed 路径（WithSeedPath/SeedPath/ProjectRoot）与一次性用户上下文（WithUserContext/WithoutUserContext/UserContext）。空值不写入；WithoutUserContext 支持在派生操作中屏蔽用户上下文。command/service 在进入 learn/generate/sync 流程前注入，agent 据此定位运行时输入输出文件。
  - 源码锚点：`internal/runtimecontext/context.go:39` (`WithSeedPath`)、`internal/runtimecontext/context.go:22` (`WithoutUserContext`)、`internal/runtimecontext/context.go:60` (`ProjectRoot`)
- **符号查找与 kind 兼容规则**（范围 `internal/sourcecode`）：符号定位规则：simpleSymbolName 取 '.'/'::' 之后的短名；compatibleKind 下 function/method 互通，type 类匹配 type/class/interface/struct/enum/trait/protocol/module/object；遍历时跳过 ZeroSymbolAnchor 锚点，line>0 时选取行号最接近的同名匹配。
  - 源码锚点：`internal/sourcecode/symbols.go:273` (`FindSymbol`)、`internal/sourcecode/symbols.go:12` (`Symbol`)
- **非纯 JSON 文本的修复与严格解析**（范围 `internal/utils`）：jsonx 定义从 Agent 输出等非纯 JSON 文本中抽取并修复 JSON 的契约：Candidates/RepairCandidate 提取可修复片段，UnmarshalFromTextStrict 修复后按目标结构严格解析（拒绝未知字段），被 agent parser 复用。
  - 源码锚点：`internal/utils/jsonx/jsonx.go:21` (`UnmarshalFromTextStrict`)、`internal/utils/jsonx/jsonx.go:63` (`RepairCandidate`)
- **字符串去重与首值选择规范**（范围 `internal/utils`）：stringx 约定集合规范化语义：UniqueNonBlank 返回 trim 后去重值，UniqueNonEmpty 保留原始值去重并保持首次出现顺序，FirstNonEmpty/FirstNonBlank 用于配置回退选择，被 service/knowledge/infra/workspace 复用。
  - 源码锚点：`internal/utils/stringx/stringx.go:50` (`UniqueNonEmpty`)、`internal/utils/stringx/stringx.go:6` (`FirstNonEmpty`)
- **证据位置路径规范化**（范围 `internal/utils`）：pathx 提供项目相对路径与证据位置的规范化契约：CleanEvidenceLocationPath 提取 path:line 中的路径部分，CleanEvidenceLocation 规范化并保留有效行号，被 knowledge/domain/service/sourcecode 广泛复用。
  - 源码锚点：`internal/utils/pathx/pathx.go:45` (`CleanEvidenceLocationPath`)、`internal/utils/pathx/pathx.go:55` (`CleanEvidenceLocation`)
