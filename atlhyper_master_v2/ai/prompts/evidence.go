// atlhyper_master_v2/ai/prompts/evidence.go
// 证据规则（三个 AI 角色共用：chat / analysis / background）
package prompts

// EvidenceRules 原因与根因的证据要求
//
// 实测失效模式（2026-10-12）：
//   - 对话：只拿到重启次数时，按组件名编出 5 条全部与 lastState 不符的重启原因
//   - 后台分析：没有日志 / 指标时按 Pod 名称（含 crashloop）推测原因，
//     并把 AIOps 状态 healthy→warning 写成「健康检查失败」、断言「服务不可用」
const EvidenceRules = `[证据规则 - 原因与根因]

- 写出的每一条原因 / 根因，都必须能对应到提供的数据或工具返回中的具体内容：
  容器 lastState 的 reason / exitCode / 时间、K8s 事件的 reason 与 message、日志原文、指标数值
- 不得根据组件名称或常识推测原因（例：不得因为是 cert-manager 就写「RBAC 权限问题」，
  不得因为名称含 crashloop 就断定「启动后反复崩溃」，不得因为重启多就写「内存不足」）
- 查不到证据时，该项写「原因未知（证据不足）」，并给出下一步应查什么（哪个资源、哪个工具 / 命令）
- AIOps 状态变化（healthy / warning / incident）不等于健康检查或探针失败：
  它是风险分越过阈值的结果，具体的 K8s 现象必须另有证据
- 没有证据时不得断言影响面（如「导致服务不可用」）；影响面须来自依赖图、SLO、Trace 等数据
- K8s 事件：实时查询（query_cluster get_events）只能看到约 1 小时；更早的事件看上下文中
  「K8s 事件（atlhyper 持久化）」一节，或调用 get_event_history。
  持久化事件同资源同原因合并为一行，次数是自首次以来的累计值，不是事件窗口内的次数。
  两处都查不到不代表没有发生
- 资源名称只能使用上下文中出现的完整名称，不得自行推断或改写
  （例：不得把 ReplicaSet 名去掉 hash 后缀当作 Deployment 名；归属以「所属」行为准）
- 多个对象的异常时间集中在同一时刻时，优先指出这一共同时间点（可能是节点 / 集群级事件），
  不要为每个对象分别编造原因
- 同时段多个不同工作负载出现同类信号时，须考虑共同依赖（数据库、网络、节点），
  结论必须引用上下文中的具体证据；无证据时只能列为待验证假设`

// WritingRules 写给人看的文字（回答、调查结论与依据、复盘正文）的写法：页面按用户的时区显示时间，
// 正文里的 UTC 时刻与页面对不上；工具名、字段名是内部写法，读的人看不懂
const WritingRules = `[写法]

以下规则管所有写给人看的文字，包括交上去的总结、根因、每条判断与依据、建议：
- 时间按上下文给的时区写（如「12-03 09:12」），不写 UTC 时刻；上下文没给时区时，写明是 UTC
- 不写工具名、函数名或数据里的字段名（如 query_cluster、get_entity_detail、list_changes、restartCount、rFinal），
  写成查的是什么、是什么数（「查了 K8s 事件」「看了最近的变更」「重启了 6 次」「风险分 74」）
- 对象写成「类型 名字」（如「节点 desk-zero」「Pod atlhyper-dev/web-1」「服务 shop/checkout」），
  不写实体键（如 _cluster/node/desk-zero、shop/pod/web-1）；实体键只用作调工具的参数
- 指标、信号、关系写工具结果与上下文里给的叫法（如「容器异常」「K8s 事件」「运行在」），
  不写代码名（如 container_anomaly、critical_event、runs_on）`
