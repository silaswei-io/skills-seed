# Internal / Service 能力入口

## AuditReadiness

- **当前位置**: `internal/service/skilloutput/readiness.go:31`
- **位置状态**: `valid`
- **归属模块**: `internal/service/skilloutput`
- **类型**: domain
- **功能**: 在 staging 发布前对 Skill 输出做确定性交付审计：ExpectedFiles 必须为普通文件、RequiredContent 投影片段必须出现、本地链接不得逃逸 skill 根目录（AllowedExternalRoots 提供受控放行）且指向存在的普通文件

**入口签名**

```go
func AuditReadiness(root string, requirements ReadinessRequirements) error
```

**前置条件**: root 可为真实目录或相对软链镜像目录；requirements 声明期望文件、必需内容与允许的外部回链根目录

**返回值**: 满足全部就绪条件返回 nil，否则返回描述具体缺口的 error

**使用场景**: 生成或修改 Skill 输出后在发布前调用此入口验收；调整链接语法或投影要求时在此处同步契约

---

## ReplaceWithinRoot

- **当前位置**: `internal/service/skilloutput/output.go:20`
- **位置状态**: `valid`
- **归属模块**: `internal/service/skilloutput`
- **类型**: common
- **功能**: 在项目根目录约束下原子替换 Skill 输出目录：将 outputPath 规范化到根目录内（projectpath.ResolveCanonicalOutput），替换时通过 Validate 钩子重新 CanonicalWithinRoot 并与初始规范路径比对（不一致报 SkillOutputPathChanged），以 staging 构建后整体替换（目录 Mode 0o755）；projectRoot 为空时退化为无约束的 Replace。

**入口签名**

```go
func ReplaceWithinRoot(projectRoot, outputPath string, build func(staging string) error) error
```

**前置条件**: projectRoot 为空时退化为 Replace（无根目录约束）；依赖 projectpath 的规范化能力。

**返回值**: 成功返回 nil；路径解析失败或替换过程中输出路径被外部改动时返回错误（SkillOutputPathChanged）。

**使用场景**: Skill 输出目录的生成/更新应复用此入口以获得原子替换与路径逃逸校验，避免直接调用 fileio.ReplaceDir。

---

## Reset

- **当前位置**: `internal/service/knowledge/reset.go:61`
- **位置状态**: `valid`
- **归属模块**: `internal/service/knowledge`
- **类型**: domain
- **功能**: 按 Scope 选择知识资源（patterns/rules/workflows/profiles/cache/history），校验 seed 目录与 config 存在后，逐项 os.Rename 到 <seed>.backup/<时间戳>/knowledge/，任一步失败按逆序回滚已移动资源

**入口签名**

```go
func Reset(seedPath string, scope Scope) (Result, error)
```

**前置条件**: seedPath 指向含 config 的合法 seed 目录；scope 至少选择一项，否则返回 ErrScopeRequired

**返回值**: 返回 Result{Resources, BackupPath} 与 error；seed 不存在返回 ErrSeedNotFound；移动失败自动回滚并返回包装错误

**使用场景**: 任务涉及重置/清空项目知识库（skills-seed 状态）时应调用此入口而非直接删除文件；删除类操作必须保留备份与回滚语义

---

## SelectFiles

- **当前位置**: `internal/service/fileanalysis/selection.go:29`
- **位置状态**: `valid`
- **归属模块**: `internal/service/fileanalysis`
- **类型**: domain
- **功能**: 以 root 为边界 WalkDir 收集文件：排除路径（目录级 SkipDir）、不可读、逃逸 root（ResolveWithinRoot 失败）、不在 focus 路径集合内（空集合=全选，精确或 path/ 前缀匹配）以及 Policy.Decide 拒绝的条目均记入 Skipped 及原因，最终 Files 与 Skipped 按 Path 升序返回。

**入口签名**

```go
func SelectFiles(opts SelectOptions) (*FileSelection, error)
```

**前置条件**: opts.Root 可遍历；opts.Policy 提供 IsExcluded/Decide；FocusAbsPaths 为绝对路径，内部转换为相对路径。

**返回值**: (*FileSelection, error)：Files 与 Skipped 均按 Path 升序；仅 root 本身出错才返回 error。

**使用场景**: 所有需要限定在 focus/策略边界内读取项目文件做分析（学习、盘点等）的任务应复用此入口，保持统一的选择与跳过原因记录，不要另写 WalkDir。

---
