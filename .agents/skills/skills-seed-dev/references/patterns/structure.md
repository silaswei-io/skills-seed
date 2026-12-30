# structure 模式概览

**分类**: structure
**模式数量**: 3
**最后更新**: 2026-12-29 19:06:20

---

## 概述

本页用于定位 structure 分类下的 3 个源码证据模式。

## 相关参考

本页只覆盖 structure 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [产品 / 领域模式](./business.md): 结构调整影响领域边界、入口编排或跨模块业务流时继续阅读。

- [接口 / 契约模式](./api.md): 结构调整影响接口/契约层、消息/事件适配、生成目录或契约文件时继续阅读。

- [配置模式](./config.md): 结构调整需要同步配置路径、注册点或加载约定时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 用户规则与可复用解决方案

### 可复用解决方案

由当前源码证据支撑的可复用实现，按位置回源码确认适用边界。

- **模板路径与版本元数据契约**: internal/metadata 集中定义嵌入模板的路径约定：PromptTemplatePath/PromptAppendTemplatePath/SeedContextTemplatePath/SkillsTemplatePath 按 provider、locale 后缀（经 config.TemplateLocaleSuffix）拼接嵌入模板路径；TemplateProviderFallbacks 定义 provider 模板查找顺序；PromptTemplatesHash/SeedTemplatesHash/SkillsTemplatesHash 基于 EmbeddedTreeHash 计算嵌入模板树哈希，HashOrUnavailable 将失败折叠为 UnavailableHash 占位。
  - 证据：1 个源码文件，范围 `internal/metadata`
  - 位置：`internal/metadata/metadata.go:93 - SkillsTemplatePath` `internal/metadata/metadata.go:124 - EmbeddedTreeHash` `internal/metadata/metadata.go:157 - HashOrUnavailable` 

- **Container 应用容器统一装配依赖**: internal/container.NewContainer 按固定顺序装配全部运行时依赖：config.NewRepository 加载配置并清理过期 snapshots 缓存，i18n.Init 初始化本地化，newLazyPatternStore 延迟打开 Pattern 库，随后构造 profile/state/workspace/workflow/rule 仓储、解析 LLM 配置、创建 promptLoader 与 skillsLoader，最后构建 analyzer/workspace/workflow/rule 服务；失败路径逐一关闭已建资源。
  - 证据：1 个源码文件，范围 `internal/container`
  - 位置：`internal/container/container.go:112 - NewContainer` `internal/container/container.go:36 - Container` 

- **逻辑模板目录与 provider fallback 契约**: catalog.go 以 TemplateEntry（ID、RelativeName、Ext、OutputPath、Providers）声明所有逻辑 Skills 模板及其输出路径与 provider 优先级，SkillTemplateCatalog/TemplateCatalogEntry 提供目录查询。
  - 证据：1 个源码文件，范围 `internal/templates/skills`
  - 位置：`internal/templates/skills/catalog.go:89 - SkillTemplateCatalog` `internal/templates/skills/catalog.go:6 - TemplateEntry` 
