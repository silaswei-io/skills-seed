# utils 模式概览

**分类**: utils
**模式数量**: 9
**最后更新**: 2026-12-29 15:34:48

---

## 概述

本页用于定位 utils 分类下的 9 个源码证据工具模式。

## 相关参考

本页只覆盖 utils 分类约定；如果任务跨到下列边界，继续读取对应 reference。

- [产品 / 领域模式](./business.md): 工具函数承载领域规则、审计数据或业务字段格式时继续阅读。

- [接口 / 契约模式](./api.md): 工具函数用于接口、消息、事件、模型转换或外部契约时继续阅读。

- [能力入口索引](../business-methods.md): 产品/领域行为、交互动作、模块扩展、跨边界编排和高价值工具入口索引

## 目录

- [全局国际化翻译查找](#全局国际化翻译查找)
- [证据位置路径规范化](#证据位置路径规范化)
- [字符串去重与首值选择规范](#字符串去重与首值选择规范)
- [非纯 JSON 文本的修复与严格解析](#非纯-json-文本的修复与严格解析)
- [运行时 seed 路径与用户上下文传播](#运行时-seed-路径与用户上下文传播)
- [终端日志分级输出契约](#终端日志分级输出契约)
- [折叠式多任务进度跟踪](#折叠式多任务进度跟踪)
- [runtimefiles 统一运行时文件命名与安全片段](#runtimefiles-统一运行时文件命名与安全片段)
- [符号查找与 kind 兼容规则](#符号查找与-kind-兼容规则)

## 可复用解决方案

### 全局国际化翻译查找

**适用边界**: internal/i18n 提供全局单例翻译查找：Init(lang) 初始化 bundle 与 localizer（互斥锁保护），Get/GetWithParams 按全局语言取翻译，GetForLocale/GetForLocaleWithParams 按指定语言取翻译且不改变全局语言状态。被 command、service、infra、agent 等几乎所有模块调用，是用户可见文案的统一出口。

**证据**: 3 个已验证源码符号，来源 learned_current
**位置**
- `internal/i18n/i18n.go:30` - Init（function）
- `internal/i18n/i18n.go:67` - GetWithParams（function）
- `internal/i18n/i18n.go:72` - GetForLocaleWithParams（function）

---

### 证据位置路径规范化

**适用边界**: pathx 提供项目相对路径与证据位置的规范化契约：CleanEvidenceLocationPath 提取 path:line 中的路径部分，CleanEvidenceLocation 规范化并保留有效行号，被 knowledge/domain/service/sourcecode 广泛复用。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/utils/pathx/pathx.go:57` - CleanEvidenceLocationPath（function）
- `internal/utils/pathx/pathx.go:67` - CleanEvidenceLocation（function）

---

### 字符串去重与首值选择规范

**适用边界**: stringx 约定集合规范化语义：UniqueNonBlank 返回 trim 后去重值，UniqueNonEmpty 保留原始值去重并保持首次出现顺序，FirstNonEmpty/FirstNonBlank 用于配置回退选择，被 service/knowledge/infra/workspace 复用。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/utils/stringx/stringx.go:50` - UniqueNonEmpty（function）
- `internal/utils/stringx/stringx.go:6` - FirstNonEmpty（function）

---

### 非纯 JSON 文本的修复与严格解析

**适用边界**: jsonx 定义从 Agent 输出等非纯 JSON 文本中抽取并修复 JSON 的契约：Candidates/RepairCandidate 提取可修复片段，UnmarshalFromTextStrict 修复后按目标结构严格解析（拒绝未知字段），被 agent parser 复用。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/utils/jsonx/jsonx.go:21` - UnmarshalFromTextStrict（function）
- `internal/utils/jsonx/jsonx.go:63` - RepairCandidate（function）

---

### 运行时 seed 路径与用户上下文传播

**适用边界**: runtimecontext 通过 context.Value 传播一次运行的 .skills-seed 路径（WithSeedPath/SeedPath/ProjectRoot）与一次性用户上下文（WithUserContext/WithoutUserContext/UserContext）。空值不写入；WithoutUserContext 支持在派生操作中屏蔽用户上下文。command/service 在进入 learn/generate/sync 流程前注入，agent 据此定位运行时输入输出文件。

**证据**: 3 个已验证源码符号，来源 learned_current
**位置**
- `internal/runtimecontext/context.go:39` - WithSeedPath（function）
- `internal/runtimecontext/context.go:22` - WithoutUserContext（function）
- `internal/runtimecontext/context.go:60` - ProjectRoot（function）

---

### 终端日志分级输出契约

**适用边界**: logger 包约定控制台与文件输出边界：Diagnostic 系列仅写文件用于排障，Info/Warn 同步写 stderr 与文件，AfterProgress 系列等待进度刷新后再输出终端，避免打断进度渲染。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/terminal/logger/logger.go:164` - Diagnostic（function）
- `internal/terminal/logger/logger.go:195` - InfoAfterProgress（function）

---

### 折叠式多任务进度跟踪

**适用边界**: progress 包提供统一输出到 stderr 的进度渲染：Tracker.RunStep/CompleteStep 将完成步骤折叠为单行 ✓+耗时，MultiTracker 管理工作区多任务，Fail 明确渲染失败态而非满格成功。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/terminal/progress/progress.go:583` - RunStep（method）
- `internal/terminal/progress/progress.go:225` - Fail（method）

---

### runtimefiles 统一运行时文件命名与安全片段

**适用边界**: runtimefiles 提供 runtime 记录文件名生成的统一约定：Name/NameWithID 以时间或短 ID 开头生成前缀便于排序，SafePart 将任意业务片段收敛为小写字母数字与 -_. 的文件名安全片段并截断到 MaxSafePartLength，空结果回退 fallback。被 agent、infra（rule/workflow ID）、service、prompts 广泛复用。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/runtimefiles/naming.go:65` - SafePart（function）
- `internal/runtimefiles/naming.go:42` - NameWithID（function）

---

### 符号查找与 kind 兼容规则

**适用边界**: 符号定位规则：simpleSymbolName 取 '.'/'::' 之后的短名；compatibleKind 下 function/method 互通，type 类匹配 type/class/interface/struct/enum/trait/protocol/module/object；遍历时跳过 ZeroSymbolAnchor 锚点，line>0 时选取行号最接近的同名匹配。

**证据**: 2 个已验证源码符号，来源 learned_current
**位置**
- `internal/sourcecode/symbols.go:273` - FindSymbol（function）
- `internal/sourcecode/symbols.go:12` - Symbol（struct）

---
