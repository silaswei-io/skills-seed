# internal/domain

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

### Pattern 置信度增量更新与指标计算契约

**适用边界**: Pattern 指标契约：UpdateConfidence 基于频率加权平均更新置信度；RefreshMetrics 中 specificity=evidence/(evidence+1)，effective 为 specificity 与 clamp01(Confidence) 的均值，分数四舍五入；NormalizePatternStatus 归一化生命周期状态未知值。

**已验证源码**

- `internal/domain/pattern_model.go:512` - UpdateConfidence
- `internal/domain/pattern_model.go:562` - RefreshMetrics
- `internal/domain/pattern_model.go:217` - NormalizePatternStatus

**已验证入口**: `internal/domain/pattern_model.go:512` - UpdateConfidence

---

### 知识标志闭集：仅允许 operational_risk

**适用边界**: 知识标志收敛规则：唯一合法值为 KnowledgeFlagOperationalRisk（operational_risk）；ValidKnowledgeFlags 拒绝任何其他值，CanonicalKnowledgeFlags 去重排序，MergeKnowledgeFlags 合并多组后再规范化。

**已验证源码**

- `internal/domain/pattern_classification.go:24` - CanonicalKnowledgeFlags
- `internal/domain/pattern_classification.go:14` - ValidKnowledgeFlags
- `internal/domain/pattern_classification.go:42` - MergeKnowledgeFlags

---

### 项目画像清洗不变量（CleanProjectProfile）

**适用边界**: 画像清洗的领域不变量：模块以 path（小写）优先、否则 name 作为身份键去重并合并字段；BusinessMethod 必须有非空 Name 且 NormalizeCodeLocation 后有位置；CommonUtility 必须有 Name 和 File；EngineeringRule 必须有 Title、Rule、Source 且按 Source+Title+Rule 去重，CommandPolicy 必须是四个合法枚举之一否则置空；所有含 TODO/unconfirmed/待确认 等占位值被丢弃；FrameworkPatterns/ConfigPatterns 上限 30 条。

**已验证源码**

- `internal/domain/profile_cleaner.go:11` - CleanProjectProfile
- `internal/domain/profile_cleaner.go:109` - normalizeCommandPolicy
- `internal/domain/profile_cleaner.go:193` - isUnconfirmedProfileValue
- `internal/domain/profile_cleaner.go:207` - moduleIdentityKey

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `pattern.go` — `AllowsHardConstraint`、`RetainedPatterns`
- `file_analysis.go` — `FileAnalysisScope`、`FileAnalysisRecord`
- `profile.go` — `IsRouteableBusinessMethod`、`ProjectProfile`
- `fingerprint.go` — `InputFingerprintDecision`、`PrepareInputFingerprint`
- `knowledge_change.go` — `KnowledgeChange`、`KnowledgeFocusAction`
- `errors.go` — `DomainError`、`ErrorCode`
- `models.go` — `FileInfo`、`PatternStats`
- `workspace.go` — `WorkspaceProject`、`WorkspaceProfile`
- `spec_mapper.go` — `NewProjectSpecFromProfile`、`WorkspaceProjectOverride`
- `repository.go` — `PatternRepository`、`PatternMutation`

- 另有 5 个未覆盖文件已省略，按需执行 `skills-seed codegraph query` 检索。
