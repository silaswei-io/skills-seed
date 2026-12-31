# internal/service/fileanalysis

**分类**: business
**最后更新**: 2026-10-27 17:39:08

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [状态 / 持久化模式](../patterns/database.md): 涉及状态结构、持久化、事务、查询、缓存或索引边界时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 文件选择：focus 过滤与跳过原因语义

**适用边界**: 文件分析范围选择契约：排除目录整体跳过（SkipDir），文件按 可读性→策略排除→root 内解析→focus 匹配→策略决策 顺序过滤；FocusAbsPaths 为空表示全选；所有未入选项以 SkippedFile（含原因）记录并排序；focus 匹配采用精确或前缀（path 或 path/...）规则。

**已验证源码**

- `internal/service/fileanalysis/selection.go:29` - SelectFiles
- `internal/service/fileanalysis/selection.go:131` - pathInFocus

**已验证入口**: `internal/service/fileanalysis/selection.go:29` - SelectFiles

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `policy.go` — `NewConfiguredSelectionPolicy`、`SelectionPolicy`
- `changes.go` — `PrepareCurrentChangesWithOptions`、`CommitCurrentChanges`
