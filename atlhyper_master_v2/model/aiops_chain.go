// atlhyper_master_v2/model/aiops_chain.go
// 故障链（GET /api/v2/aiops/incidents/{id}/chain）：一起事件涉及的实体，一环一行，共用时间轴
package model

import (
	"errors"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// ErrIncidentNotFound 没有这起事件
var ErrIncidentNotFound = errors.New("找不到这起事件")

// IncidentChain 一起事件的故障链
type IncidentChain struct {
	IncidentID string      `json:"incidentId"`
	Window     ChainWindow `json:"window"`
	// Timestamps 所有环共用的时间点（UTC 的 RFC 3339）
	Timestamps []string `json:"timestamps"`
	// PropagationSeconds 最早出问题的一环到最晚的一环隔了多久；不到两环有起点时为 null
	PropagationSeconds *int        `json:"propagationSeconds"`
	Lanes              []ChainLane `json:"lanes"`
	// Changes 时间轴内与开始前 ChangesBeforeSeconds 之内、与这起事件有关的变更与作业（对象是事件的主体、成员所属的工作负载、依赖的工作负载；入口事件还有入口路径上的组件，带 Related），时间倒序；
	// OtherChanges 同一段时间里其余的（页面默认折叠）；同一个对象一次同步出的几次发布已合成一行。ChangeSummary 关于变更的结论句（按全部变更判）
	Changes       []ChangeItem `json:"changes"`
	OtherChanges  []ChangeItem `json:"otherChanges"`
	ChangeSummary []Phrase     `json:"changeSummary"`
	// RootDisagreement 源头不是事件记下的根因实体：另有成员开始出问题更早，以最早的为准（页面不显示）
	RootDisagreement bool `json:"rootDisagreement"`
	// EmptyReason 链为空的原因：no_drawable_members = 成员都是画不成曲线的种类（Job、定时任务等），页面指到下面的关键证据；
	// 有行或没有成员时为空串
	EmptyReason string `json:"emptyReason"`
	// Round 复发过的事件：时间轴是这一轮（从第 FirstEpisode 段到最后一段），各段的起止；没复发过为 nil
	Round *ChainRound `json:"round"`
	// ChangesBeforeSeconds 时间轴起点之前，开始前多久之内的变更也列出来：有关的进 Changes、无关的进 OtherChanges（= ChainChangesBeforeSeconds）
	ChangesBeforeSeconds int `json:"changesBeforeSeconds"`
	// Brief 第一屏要的归纳；Timeline 事件的变化与 Changes 按时间排在一起（早的在前，按看的人的权限裁过，网关填）
	Brief    ChainBrief              `json:"brief"`
	Timeline []IncidentTimelineEntry `json:"timeline"`
	// Spread 怎么传开的：每一处真的坏着的起止
	Spread ChainSpread `json:"spread"`
}

// ChainChangesBeforeSeconds 开始（复发过的是这一轮的起点）前多久之内的变更算「不久前」：列进故障链的变更（写出早多久；与事件无关的折叠），
// 源头所在命名空间的发布另给一句结论
const ChainChangesBeforeSeconds = 30 * 60

// ChainRound 故障链时间轴覆盖的这一轮
type ChainRound struct {
	FirstEpisode int                 `json:"firstEpisode"`
	LastEpisode  int                 `json:"lastEpisode"`
	Segments     []ChainRoundSegment `json:"segments"`
}

// ChainRoundSegment 这一轮里的一段：第几段（从 1 算）、起止（UTC 的 RFC 3339；还在异常中的 EndedAt 为 nil）
type ChainRoundSegment struct {
	Episode   int     `json:"episode"`
	StartedAt string  `json:"startedAt"`
	EndedAt   *string `json:"endedAt"`
}

// ChainEmptyNoDrawableMembers 链为空：成员都是画不成曲线的种类（IncidentChain.EmptyReason）
const ChainEmptyNoDrawableMembers = "no_drawable_members"

// ChainWindow 时间轴的范围与步长
type ChainWindow struct {
	From        string `json:"from"`
	To          string `json:"to"`
	StepSeconds int    `json:"stepSeconds"`
}

// 环的角色
const (
	ChainRoleRoot       = "root"       // 源头（事件的根因实体；另有成员开始出问题更早时取最早的）
	ChainRolePropagated = "propagated" // 有异常信号、在源头之后出问题的
	ChainRoleContext    = "context"    // 事件成员，但没有自己的异常信号
)

// 拓扑归并带出来的行（ChainLane.Role；这几种的 ChainLane.Linked 不为空）：源头页在本事件的行之后列受影响的事件与被连带的对象，
// 组员页在最上面列归到的源头。各最多 ChainLinkedMaxLanes 行，其余合成一行「另有 N 起 / 个」
const (
	ChainRoleLinkedRoot   = "linked_root"   // 组员页顶上：这一起归到的源头事件（取它的根因实体）
	ChainRoleLocalRoot    = "local_root"    // 组员页：本事件原本标「源头」的那一环，改叫「这一起的起点」（源头是最上面一行）
	ChainRoleImpacted     = "impacted"      // 源头页：归到它下面的受影响事件，一起一行（取它的根因实体），按开始先后
	ChainRoleImpactedMore = "impacted_more" // 受影响事件超出上限的合成一行（Linked.More 起）
	ChainRoleAffected     = "affected"      // 被这一起连带、自己没开事件的对象，按首次先后
	ChainRoleAffectedMore = "affected_more" // 被连带对象超出上限的合成一行（Linked.More 个）
)

// ChainLinkedMaxLanes 受影响、被连带的行各最多几行（被连带的服务、入口行查看时各取一次曲线，行数上限即查询上限）
const ChainLinkedMaxLanes = 8

// ChainLaneTypeMore 合成一行「另有 N 起 / 个」的类型（没有对象，不能点开看证据）
const ChainLaneTypeMore = "more"

// ChainLinked 拓扑归并带出来的一行的说明
type ChainLinked struct {
	// IncidentID linked_root / impacted：那一起事件；其余为空串
	IncidentID string `json:"incidentId"`
	// State、Severity linked_root / impacted：那一起现在的状态与严重度；其余为空串
	State    string `json:"state"`
	Severity string `json:"severity"`
	// StartedAt linked_root / impacted：那一起的根因实体的信号开始变坏的时刻（与本事件各环同一种时刻），取不到信号时为那一起的开立时刻（此时不给起点）；
	// affected：首次被连带（UTC 的 RFC 3339）；合成的一行为 null
	StartedAt *string `json:"startedAt"`
	// ComparedBy impacted：与源头的先后按哪种时刻比（ChainComparedBy*）：onset = 两边的信号开始变坏；opening = 那一起没存下信号，
	// 改用两起各自的开立时刻（只比先后、不画起点）；没比先后与其余行为空串
	ComparedBy string `json:"comparedBy"`
	// Via、Edge、Source、FailedCalls、PeakErrorPct affected：经哪个对象、哪种边连带上的，证据来源，各轮里最多的失败次数与最高错误率（同详情的 impacts）
	Via string `json:"via"`
	// ViaName、ViaEnvironment affected：Via 显示用的名字与环境（页面不拆键）；其余为空串
	ViaName        string   `json:"viaName"`
	ViaEnvironment string   `json:"viaEnvironment"`
	Edge           string   `json:"edge"`
	Source         string   `json:"source"`
	FailedCalls    *int64   `json:"failedCalls"`
	PeakErrorPct   *float64 `json:"peakErrorPct"`
	// More impacted_more / affected_more：合掉了几起 / 几个；其余为 0
	More int `json:"more"`
}

// 受影响那一行与源头的先后按哪种时刻比（ChainLinked.ComparedBy）
const (
	ChainComparedByOnset   = "onset"   // 两边各自根因信号开始变坏的时刻
	ChainComparedByOpening = "opening" // 那一起没存下信号：两起各自的开立时刻
)

// 取不到曲线的原因（status = unavailable 时）
const (
	ChainReasonNoPodMetrics    = "no_pod_metrics"   // 这段时间里没有这个 Pod 的资源数据（采集器没采到，或超过保留期）
	ChainReasonNoSeries        = "no_series"        // 查到了，但这段时间里没有它的数据（没有请求，或没采到）
	ChainReasonNoHistory       = "no_history"       // 这一类只有快照里最近 1 小时的曲线（节点），事件那一段已经不在了
	ChainReasonTooLong         = "too_long"         // 时间轴超过一次能取的格数（约 5 天）
	ChainReasonBeyondRetention = "beyond_retention" // 事件那一段早于遥测数据的保留期（约 7 天）
	ChainReasonQueryFailed     = "query_failed"     // 取曲线失败（经 Agent 查询出错），不是没有数据
	ChainReasonTimeout         = "timeout"          // 等 Agent 的结果超时
	ChainReasonAgentOffline    = "agent_offline"    // 集群的 Agent 不在线，取不了
)

// 环画的指标（ChainMetric.Key）
const (
	ChainMetricServiceP95       = "service.p95"
	ChainMetricServiceErrorRate = "service.error_rate" // 错误率异常的服务行：请求失败的比例（百分数）
	ChainMetricIngressErrorRate = "ingress.error_rate" // 入口行：经这个入口到后端服务的请求错误率（百分数）
	ChainMetricExternalTotal    = "external.total_ms"  // 外部行：从外面打开这个域名的总耗时（毫秒，S1 探测）
	ChainMetricNodeMemory       = "node.memory"
	ChainMetricDependencyP95    = "dependency.p95"   // 依赖行：调用这个下游的 P95（毫秒）
	ChainMetricPodMemoryLimit   = "pod.memory_limit" // Pod 内存占上限的百分比（所有容器都设了上限时）
	ChainMetricPodMemory        = "pod.memory"       // Pod 内存（字节，没有上限时）
	ChainMetricCallErrorRate    = "call.error_rate"  // 被连带的服务行：它调那个对象失败的比例（百分数，调用一侧的记录）
)

// ChainLane 一环
type ChainLane struct {
	Key    string      `json:"key"`
	Type   string      `json:"type"` // external / ingress / service / dependency / pod / node
	Entity ChainEntity `json:"entity"`
	// Via 依赖行：调用它的服务在拓扑里的节点 Id（apm.ServiceNodeID）；其余行为空串
	Via string `json:"via,omitempty"`
	// ViaName、ViaEnvironment 依赖行：Via 显示用的服务名与环境（页面不拆节点 Id）；其余行不给
	ViaName        string `json:"viaName,omitempty"`
	ViaEnvironment string `json:"viaEnvironment,omitempty"`
	// Blamed 依赖行：这起事件多出来的时间或失败都花在它身上，它是源头；别的行为 nil（只在服务端用，说法在证据的「为什么」里）
	Blamed *aiops.DependencyBlame `json:"-"`
	// Metric 这一行画的是什么；取不到曲线时为 null
	Metric *ChainMetric `json:"metric"`
	// Values 与 Timestamps 一一对应，缺的点为 null
	Values []*float64 `json:"values"`
	// OnsetIndex 这一环开始出问题的时间点下标（最早的异常信号）；没有信号或在时间轴外时为 null
	OnsetIndex *int `json:"onsetIndex"`
	// DelayFromRootSeconds 比源头晚多久开始出问题；源头自己为 0，没有起点为 null
	DelayFromRootSeconds *int        `json:"delayFromRootSeconds"`
	Role                 string      `json:"role"`
	Marks                []ChainMark `json:"marks"`
	// Current 最后一个有值的点；没有曲线时为 null
	Current *ChainCurrent `json:"current"`
	// Peak 起点前一格到现在（没有起点的是整条时间轴）最高的点；没有曲线时为 null
	Peak *ChainCurrent `json:"peak"`
	// Health 这一环算有问题、没发现异常，还是说不准（ChainHealth*）
	Health string `json:"health"`
	// Note 右侧那句话的代码（见 ChainNote*）
	Note   string `json:"note"`
	Status string `json:"status"` // ok / unavailable
	Reason string `json:"reason"` // status = unavailable 时的原因，否则空串
	// Linked 拓扑归并带出来的行（Role 是 linked_root / impacted / impacted_more / affected / affected_more）的说明；本事件自己的行为 null
	Linked *ChainLinked `json:"linked"`

	// 以下只供组装时用，不出接口：服务行画错误率而不是时延；这一环出问题期间的请求数；外部行探测失败了几次
	DrawErrorRate bool          `json:"-"`
	Requests      *LaneRequests `json:"-"`
	ProbeFailures int           `json:"-"`
}

// ChainEntity 一环对应的实体
type ChainEntity struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	// Environment 服务（及其运行时、依赖）一行：键里带的环境（显示用；页面不拆键）；没报环境与其余类型为空串
	Environment string `json:"environment,omitempty"`
	// Host 入口行：经过它的对外域名（字母序第一个）；对不上域名时为空
	Host string `json:"host,omitempty"`
	// Present 这个对象现在还在集群里（按快照：Pod、节点、K8s Service）；不在时页面不把名字做成链接、不给看日志。
	// 没有快照时说不准，为 true；不是 K8s 对象的环（外部、依赖、运行时）总为 true
	Present bool `json:"present"`
}

// ChainMetric 画的指标与单位
type ChainMetric struct {
	Key  string `json:"key"`  // 见 ChainMetric* 常量
	Unit string `json:"unit"` // ms / percent / bytes
}

// ChainMark 时间轴上的标记（Pod 被终止、退避等，来自 K8s 事件）
type ChainMark struct {
	Index int    `json:"index"`
	Kind  string `json:"kind"` // oom_killed / killed / backoff / unhealthy
	// Count 这条 K8s 事件记了几次（同一个事件对象会合并多次发生）
	Count int `json:"count"`
}

// ChainCurrent 一环最后一个有值的点（每行右侧「现在的值」）
type ChainCurrent struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit"`
	At    string  `json:"at"`
}

// 每行右侧那句话的代码（ChainLane.Note）
const (
	ChainNoteOnset       = "onset"       // 有起点：前端写「HH:MM 起」与比源头晚 / 早多久
	ChainNoteKilled      = "killed"      // 这段时间里被终止过
	ChainNoteNoSignal    = "no_signal"   // 事件成员，但自己没有异常信号
	ChainNoteUnavailable = "unavailable" // 取不到曲线（原因见 Reason）
	ChainNoteLinked      = "linked"      // 拓扑归并带出来的行：按角色与 Linked 写
)
