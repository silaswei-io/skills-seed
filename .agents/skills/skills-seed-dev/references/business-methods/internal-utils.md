# Internal / Utils 能力入口

## CleanEvidenceLocationPath

- **当前位置**: `internal/utils/pathx/pathx.go:57`
- **位置状态**: `valid`
- **归属模块**: `internal/utils/pathx`
- **类型**: common
- **功能**: 从 path:line 格式的证据位置中提取并规范化项目相对路径。

**入口签名**

```go
func CleanEvidenceLocationPath(value string) string
```

**前置条件**: 无外部依赖。

**返回值**: 返回规范化后的项目相对路径；输入为空或路径无效时返回空串。

**使用场景**: 需要对证据位置做路径级分组、匹配或去重时调用。

---

## UniqueNonEmpty

- **当前位置**: `internal/utils/stringx/stringx.go:50`
- **位置状态**: `valid`
- **归属模块**: `internal/utils/stringx`
- **类型**: common
- **功能**: 去重并过滤空字符串，保持首次出现顺序，广泛用于 source/path 列表规范化。

**入口签名**

```go
func UniqueNonEmpty(values []string) []string
```

**前置条件**: 无外部依赖。

**返回值**: 返回去重后的非空字符串切片，保留原始值与首次出现顺序。

**使用场景**: 合并来源列表、工作区目录、规则路径等需要稳定去重时调用。

---

## UnmarshalFromTextStrict

- **当前位置**: `internal/utils/jsonx/jsonx.go:21`
- **位置状态**: `valid`
- **归属模块**: `internal/utils/jsonx`
- **类型**: common
- **功能**: 从非纯 JSON 文本中抽取并修复 JSON 候选片段，再按目标结构严格解析。

**入口签名**

```go
func UnmarshalFromTextStrict(text string, target any) error
```

**前置条件**: target 为可被 json.Unmarshal 的指针目标。

**返回值**: 成功时填充 target；无可修复 JSON 或字段不匹配时返回 error。

**使用场景**: 解析 Agent 结构化输出（如 parser.parseJSONPayload 场景）时复用。

---
