# internal/service/skilloutput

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

### Skill 输出目录的受限根目录原子替换

**风险标签**: `operational_risk`（核对源码保护边界）

**适用边界**: ReplaceWithinRoot 通过 staging 构建 + Validate 钩子（替换前重新 CanonicalWithinRoot 并与初始规范路径比对，不一致报 SkillOutputPathChanged）实现输出目录的原子替换与并发/路径漂移防护；projectRoot 为空时退化为无约束的 Replace。Remove 则直接 os.RemoveAll。

**已验证源码**

- `internal/service/skilloutput/output.go:20` - ReplaceWithinRoot
- `internal/service/skilloutput/output.go:15` - Replace

**已验证入口**: `internal/service/skilloutput/output.go:20` - ReplaceWithinRoot

---

## 未覆盖导出入口（CodeGraph）

以下同目录文件尚未被上方已学模式覆盖，按跨文件引用与导出重要度排序（改动前先读源码或执行 `skills-seed codegraph query` 核对）：

- `manifest.go` — `ReadManifest`、`ManifestPath`
- `symlinks.go` — `ValidateLinkDirs`、`SyncManagedSymlinks`
- `readiness.go` — `LocalMarkdownLinkTargets`、`AllocateGFMHeadingAnchor`
- `quality_audit.go` — `QualityAudit`、`AuditGeneratedQuality`
- `markdown_fence.go` — `DetectCodeFenceStart`、`IsCodeFenceClose`
