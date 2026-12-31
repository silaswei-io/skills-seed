# internal/knowledge

**分类**: business
**最后更新**: 2026-12-29 18:48:22

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### Pattern claim 强度判定：硬约束优先，证据计数决定 solution/observation

**适用边界**: EvaluatePatternClaim：若 pattern.AllowsHardConstraint() 为真则 ClaimStrengthRule；否则 PatternEvidenceCount >= 1 时为 ClaimStrengthSolution，否则 ClaimStrengthObservation。PatternEvidenceCount 以 domain.PatternEvidenceFileCount 为准，为 0 时若 BusinessMethod.DisplayLocation() 非空则计为 1。DisplayPatternText 对非硬约束 pattern 优先 Description。

**已验证源码**

- `internal/knowledge/policy.go:22` - EvaluatePatternClaim
- `internal/knowledge/policy.go:48` - PatternEvidenceCount

---

### 项目知识源码校验与能力单一事实源

**适用边界**: 项目知识落库前的统一校验门：resolver 解析符号引用，路径须经 scope.AllowsKnowledge 与 projectpath.CanonicalWithinRoot，业务模式主证据经 EnforceBusinessPrimaryEvidenceWithOptions 按优先级分层（0 真实源码 / 1 声明式配置 / 2 生成或演示）补位或降级；纯演示支撑且无源码锚点的业务模式被丢弃，仅当 AllowsHardConstraint()、仍有证据或带 BusinessMethod 时保留。

**已验证源码**

- `internal/knowledge/verified.go:20` - VerifyProjectKnowledge
- `internal/knowledge/business_primary_evidence.go:64` - EnforceBusinessPrimaryEvidenceWithOptions

**已验证入口**: `internal/knowledge/verified.go:20` - VerifyProjectKnowledge

---

## 未覆盖子包与导出入口（CodeGraph）

以下直属子包与入口尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `business.go` — `SplitIdentifierWords`、`TitleFromWords`
- `patternview/` — `WithSources`（`patternview.go`）、`Relate`（`relation.go`）
- `maintained/` — `Provider`（`provider.go`）、`WithScopedRules`（`provider.go`）
- `claim.go` — `ClaimGroups`、`ClaimFromPattern`
