# internal/workspace

**分类**: business
**最后更新**: 2026-12-29 19:06:20

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 子项目 Skill 目标解析与生成命名规则

**适用边界**: workspace 子项目 Skill 命名与输出路径解析契约：ResolveChildSkillTarget 先经 ResolveProjectRoot（executor.go:162，越界返回 WorkspaceProjectPathOutsideRoot）校验项目根，再按子项目 .skills-seed/config.yaml 是否存在决定使用子配置（skillgen.ConfiguredSkillName）还是回退根配置派生（skillgen.GeneratedSkillName），输出路径经 projectpath.ConfiguredSkillOutput 计算，legacy 目录经 normalizeLegacySkillPath 规范化。

**已验证源码**

- `internal/workspace/skill_target.go:22` - ResolveChildSkillTarget
- `internal/workspace/executor.go:162` - ResolveProjectRoot
- `internal/skillgen/naming.go:13` - GeneratedSkillName

**已验证入口**: `internal/workspace/skill_target.go:22` - ResolveChildSkillTarget

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `artifacts.go` — `SpecFromProfile`、`ReconcileProfile`
- `dependencies.go` — `EnrichProfileWithStaticDependencies`、`MergeStoredWorkspaceSpec`
- `discovery.go` — `ProfileFromConfig`、`DetectProjectKindAndLanguage`
- `language_heal.go` — `IsUnknownLanguage`、`InferLanguageFromNavigation`
- `sibling_skills.go` — `DiscoverSiblingRootSkills`、`SiblingSkill`
- `validation.go` — `ValidationOptions`、`ValidationIssue`
