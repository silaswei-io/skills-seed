# internal/sourcecode

**分类**: business
**最后更新**: 2026-12-30 11:24:12

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 证据摘要以文件 sha256 计算并强制路径不能逃逸项目根

**适用边界**: resolver 将领域证据位置映射为 {Path, Line, Name, Kind} 引用；EvidenceDigest 通过 projectpath.CanonicalWithinRoot 将路径限制在项目根内，逃逸（如绝对路径或 ../ 越界）返回 "evidence leaves project: <path>"，成功则返回整文件内容的 sha256 十六进制摘要。

**已验证源码**

- `internal/sourcecode/resolver.go:383` - EvidenceDigest
- `internal/sourcecode/resolver.go:364` - resolveProjectFile

---

### 路径分类规则：过程源（测试/CI/操作目录）与用户规则权威路径的判定边界

**适用边界**: 源码路径分类决定学习链路路由：.github/workflows/** 属于过程源；路径含测试段或命中 procedure/operation 根目录（且文件名不是声明式配置 yaml/json/toml 等）也属于过程源。IsAnalyzable 只接受构建/依赖清单文件和源码扩展名，文档（IsDocument：文档扩展名或 readme/changelog 等前缀）显式不可分析。IsEngineeringKnowledge 认定固定工程知识文件、GitHub workflow yaml 与用户规则文件；IsUserRuleAuthority 精确匹配 `.skills-seed/rules/<id>/rule.md` 四段路径；IsInstructionAuthority 匹配 AGENTS.md/CLAUDE.md 及用户规则。

**已验证源码**

- `internal/sourcecode/file_kind.go:251` - IsProcedureSource
- `internal/sourcecode/file_kind.go:233` - IsAnalyzable
- `internal/sourcecode/file_kind.go:338` - IsUserRuleAuthority
- `internal/sourcecode/file_kind.go:332` - IsInstructionAuthority
- `internal/sourcecode/file_kind.go:316` - IsEngineeringKnowledge

---

## 同目录其他已学模式

同源码目录下归属其他分类的活跃模式，按链接查阅对应分类页：

- `utils` [符号查找与 kind 兼容规则](../patterns/utils.md#符号查找与-kind-兼容规则) — `internal/sourcecode/symbols.go:273`（`FindSymbol`）

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `profile_entries.go` — `Verifier`
- `zero_symbol.go` — `MatchZeroSymbolLineWindow`
