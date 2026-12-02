// atlhyper_master_v2/model/aiops_chain.go
// 故障链（GET /api/v2/aiops/incidents/{id}/chain）：一起事件涉及的实体，一环一行，共用时间轴
package model

import "errors"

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
}

// ChainWindow 时间轴的范围与步长
type ChainWindow struct {
	From        string `json:"from"`
	To          string `json:"to"`
	StepSeconds int    `json:"stepSeconds"`
}

// 环的角色
const (
	ChainRoleRoot       = "root"       // 源头（事件的根因实体）
	ChainRolePropagated = "propagated" // 有异常信号、在源头之后出问题的
	ChainRoleContext    = "context"    // 事件成员，但没有自己的异常信号
)

// 取不到曲线的原因（status = unavailable 时）
const (
	ChainReasonNoPodMetrics = "no_pod_metrics" // 这段时间里没有这个 Pod 的资源数据（采集器没采到，或超过保留期）
	ChainReasonNoSeries     = "no_series"      // 这类实体还没有对应的序列
	ChainReasonOutOfWindow  = "out_of_window"  // 事件早于快照里保留的 1 小时（Pod：时间轴超过一次能取的长度），历史要另取
	ChainReasonQueryFailed  = "query_failed"   // 取曲线失败（经 Agent 查询出错），不是没有数据
)

// 环画的指标（ChainMetric.Key）
const (
	ChainMetricServiceP95     = "service.p95"
	ChainMetricNodeMemory     = "node.memory"
	ChainMetricPodMemoryLimit = "pod.memory_limit" // Pod 内存占上限的百分比（所有容器都设了上限时）
	ChainMetricPodMemory      = "pod.memory"       // Pod 内存（字节，没有上限时）
)

// ChainLane 一环
type ChainLane struct {
	Key    string      `json:"key"`
	Type   string      `json:"type"` // ingress / service / pod / node
	Entity ChainEntity `json:"entity"`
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
	Status               string      `json:"status"` // ok / unavailable
	Reason               string      `json:"reason"` // status = unavailable 时的原因，否则空串
}

// ChainEntity 一环对应的实体
type ChainEntity struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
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
}
