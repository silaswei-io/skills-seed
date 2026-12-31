# internal/service

**分类**: business
**最后更新**: 2026-12-29 15:34:19

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### Skill 输出就绪审计：frontmatter、必备文件、投影内容与本地链接完整性

**适用边界**: Skill 输出的验收契约：AuditReadiness 要求 SKILL.md 合法 frontmatter（name/description 非空）、ExpectedFiles 均为普通文件、RequiredContent 投影片段出现在对应文件、markdown 本地链接不逃逸 skill 根目录且目标存在；AllowedExternalRoots 允许工作区级受控外部目录回链。

**已验证源码**

- `internal/service/skilloutput/readiness.go:31` - AuditReadiness
- `internal/service/skilloutput/readiness.go:23` - ReadinessRequirements

**已验证入口**: `internal/service/skilloutput/readiness.go:31` - AuditReadiness

---

## 未覆盖子包与导出入口（CodeGraph）

以下直属子包与入口尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `workspace/` — `WorkspaceGenerator`（`service.go`）、`WorkspaceGenerateOptions`（`types.go`）
- `analyzer/` — `AnalyzerService`（`service.go`）、`EngineeringKnowledgeRevisionWithExcludes`（`engineering_knowledge.go`）
- `generator/` — `GeneratorService`（`service.go`）、`ScanCollector`（`types.go`）
- `navigation/` — `Hash`（`service.go`）、`SnapshotPath`（`service.go`）
- `repositoryscopeconfig/` — `KnowledgeScope`（`scope.go`）、`WorkspaceProjectDirs`（`scope.go`）
- `patternnorm/` — `Service`（`service.go`）、`DefaultAdmissionPolicy`（`types.go`）
- `learncurrent/` — `EffectiveSemanticMode`（`api.go`）、`PreviewSemanticDryRun`（`semantic_dryrun.go`）
- `syncflow/` — `ShouldGenerateAfterLearn`（`service.go`）、`Service`（`service.go`）
- `selfupdate/` — `Service`（`service.go`）、`New`（`service.go`）
- `knowledge/` — `Reset`（`reset.go`）、`AllScope`（`reset.go`）
