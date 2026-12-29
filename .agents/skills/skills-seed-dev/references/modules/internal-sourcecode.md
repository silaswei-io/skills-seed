# internal/sourcecode

**分类**: business
**最后更新**: 2026-12-29 18:48:22

本页记录已审查的业务判断。按需求和证据入口核对当前实现及适用边界。

## 相关参考

本页只覆盖产品/领域规则；如果任务涉及接口/消息返回、状态/持久化边界或失败语义等跨边界约定，继续读取对应 reference。

- [接口 / 契约模式](../patterns/api.md): 涉及接口、消息、事件、共享 schema、输入输出或适配层返回时继续阅读。

- [错误处理](../patterns/error.md): 涉及错误码、错误包装、失败分支或用户可见错误语义时继续阅读。

## 可复用解决方案与证据

按证据定位并优先复用已有实现；权威规则见项目规范。

### 证据摘要以文件 sha256 计算并强制路径不能逃逸项目根

**适用边界**: resolver 将领域证据位置映射为 {Path, Line, Name, Kind} 引用；EvidenceDigest 通过 projectpath.CanonicalWithinRoot 将路径限制在项目根内，逃逸（如绝对路径或 ../ 越界）返回 "evidence leaves project: <path>"，成功则返回整文件内容的 sha256 十六进制摘要。

**已验证源码**

- `internal/sourcecode/resolver.go:383` - EvidenceDigest
- `internal/sourcecode/resolver.go:364` - resolveProjectFile

---
