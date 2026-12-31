# internal/command/sync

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

### sync --restart 会清除所有 seed 路径的命令状态，--resume 与 --restart 互斥

**风险标签**: `operational_risk`（核对源码保护边界）

**适用边界**: syncModeFromFlags 规定 --resume 与 --restart 互斥（同时给出报 SyncRunModeConflict）。restart 模式下 clearSyncCommandStates 会清除命令状态：单项目清 cont.SeedPath；workspace 模式通过 syncCommandStateSeedPaths 遍历 GetWorkspaceConfig().Projects，经 workspacediscovery.ResolveProjectRoot 解析每个子项目根并追加 <root>/.skills-seed，逐个调用 commandstate.NewRepository(seedPath, stateScope).Clear()。resume 模式要求存在可恢复状态，否则报 SyncResumeStateMissing。

**已验证源码**

- `internal/command/sync/command.go:181` - syncModeFromFlags
- `internal/command/sync/command.go:232` - clearSyncCommandStates
- `internal/command/sync/command.go:203` - syncCommandStateSeedPaths

---

### sync 生成触发条件：学习发生变化或生成产物缺失/哈希过期

**适用边界**: syncLearn 对单项目调用 syncflow.Service.Run：仅当学习产生变化（ShouldGenerateAfterLearn）或生成产物缺失时才重新生成。syncGeneratedSkillMissing 对单项目通过 navigation.Hash 对比 skilloutput.RuntimeManifestPath 的 Manifest.NavigationHash 判断产物是否过期（hash 或 manifest 缺失即视为需要生成）；workspace 模式下逐项目检查子项目输出及根输出中 SKILL.md 是否存在（syncSkillFileMissing）。

**已验证源码**

- `internal/command/sync/command.go:853` - syncGeneratedSkillMissing
- `internal/command/sync/command.go:1206` - syncSkillFileMissing
- `internal/command/sync/command.go:346` - syncLearn

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `generate.go` — `RunGenerateWorkspaceRoot`、`RunGenerateChild`
