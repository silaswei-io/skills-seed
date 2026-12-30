# Internal / Terminal 能力入口

## Diagnostic

- **当前位置**: `internal/terminal/logger/logger.go:165`
- **位置状态**: `valid`
- **归属模块**: `internal/terminal/logger`
- **类型**: common
- **功能**: 记录仅写入日志文件的关键诊断信息（阶段边界、耗时、提示词尺寸等），不输出终端。

**入口签名**

```go
func Diagnostic(msg string, args ...any)
```

**前置条件**: 已通过 logger.Init 或 InitWithRetention 初始化日志文件。

**返回值**: 无返回值；未初始化时静默跳过。

**使用场景**: 跨模块排障日志统一使用此入口，agent/prompts/skillgen/service 均已复用。

---

## RenderError

- **当前位置**: `internal/terminal/ui/error.go:26`
- **位置状态**: `valid`
- **归属模块**: `internal/terminal/ui`
- **类型**: common
- **功能**: 将错误渲染为结构化、无重复的终端错误块，cmd/skills-seed.execute 已在顶层复用。

**入口签名**

```go
func RenderError(w io.Writer, err error)
```

**前置条件**: w 通常为 ui.Stderr() 返回的输出流。

**返回值**: 无返回值；将 err 渲染为结构化错误块（标题、原因、诊断、提示）。

**使用场景**: 命令入口统一错误输出时复用。

---

## RunStep

- **当前位置**: `internal/terminal/progress/progress.go:587`
- **位置状态**: `valid`
- **归属模块**: `internal/terminal/progress`
- **类型**: common
- **功能**: 在执行回调期间显示该步骤的动态进度，完成后折叠为单行结果。

**入口签名**

```go
func (t *Tracker) RunStep(label string, fn func() error) error
```

**前置条件**: 已通过 progress.New 创建 Tracker。

**返回值**: 透传回调 fn 的 error；无论成败步骤均被折叠为单行输出。

**使用场景**: 命令执行多步骤任务时包裹每步以获得统一进度体验。

---
