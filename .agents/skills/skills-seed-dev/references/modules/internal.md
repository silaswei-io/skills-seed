# internal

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

### bootstrap.Run 运行时初始化与命令注册编排

**适用边界**: bootstrap.Run 是进程入口编排链：signal.NotifyContext 建立 SIGINT/SIGTERM 取消上下文，projectpath.FindSeedPath 定位 .skills-seed 目录，initI18n 初始化本地化，ui.SetNoColor 应用 CLI 颜色参数；无需项目运行时的命令以 nil 容器注册，需要时经 initContainerWithArgs 构建 Container 并在退出时关闭容器与 logger。

**已验证源码**

- `internal/bootstrap/bootstrap.go:36` - Run
- `internal/bootstrap/bootstrap.go:210` - registerCommands

**已验证入口**: `internal/bootstrap/bootstrap.go:36` - Run

---

### repositoryscope 知识采集路径边界

**适用边界**: repositoryscope.Scope 是所有知识扫描器共享的仓库路径边界：New/NewWithGitIgnore 装配排除规则与 gitignore.Matcher，Classify 返回路径归属 PathClass，AllowsKnowledge 仅在归属为 PathClassProject 时允许路径作为知识证据；配置到范围的编译由 infra 的 repositoryscopeconfig 完成，范围核心不依赖配置仓储。

**已验证源码**

- `internal/repositoryscope/scope.go:55` - AllowsKnowledge
- `internal/repositoryscope/scope.go:23` - Scope

---
