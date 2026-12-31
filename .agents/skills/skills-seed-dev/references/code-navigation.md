# 本地代码导航

这是 CodeGraph 查询入口，不是业务规则或语义学习完成声明。共索引 238 个文件。目录名只用于源码定位，不代表已确认的业务域。

## 先检索，再复用

已审查的能力契约可从[能力入口索引](./business-methods.md)按需打开；其他符号直接查询 CodeGraph。

1. 阅读项目及目标路径适用的 `AGENTS.md`、明确规则和用户指令，确认修改与命令边界。
2. 将需求转成能力词、已有类型或接口名，运行 `skills-seed codegraph query "关键词"`。查询会先在本地增量同步，不调用 AI。CodeGraph 不可用时，用当前源码的符号检索与调用实例继续核对。
3. 根据返回的符号 ID 使用 `skills-seed codegraph callers <id>`、`callees <id>` 或 `impact <id>`，查看真实调用位置，并读取对应源码和测试。
4. 追踪两个已知符号间的静态调用链时，使用 `skills-seed codegraph trace <from-id> <to-id>`。动态分派、反射、消息和跨服务边界可能不完整；没有路径不能证明没有业务联系。
5. 优先复用或扩展现有实现及已有依赖。仅在不满足需求时新增组件，并说明检索过的候选、不能复用的具体原因和新增边界；不要只凭名字相似或检索无结果下结论。

## 常用查询命令

- 搜符号与入口：`skills-seed codegraph query "<关键词>"`
- 看签名与位置：`skills-seed codegraph node <symbol-id>`
- 查上游调用方：`skills-seed codegraph callers <symbol-id>` / `callees <symbol-id>`
- 析影响与链路：`skills-seed codegraph impact <symbol-id>` / `trace <from-id> <to-id>`

未得到结构索引的文件：62。不能把索引缺失当成没有业务能力；必要时直接阅读源码。完整结构保存在本地索引中，不复制到 Skill。

## 仓内指令与规则原文

修改前直接阅读适用范围内的原文；显式编辑与命令边界须遵守，对目录结构或实现细节的描述须以当前源码核对为准。下列路径不代表规则自动扩展到其他项目。
- `AGENTS.md`
