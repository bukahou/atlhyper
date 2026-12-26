// topology.go 服务拓扑：节点、调用关系、只有调用一侧上报的对端。

package apm

import (
	"time"

	model_v3 "AtlHyper/model_v3"
)

// ============================================================
// APM 服务拓扑
// ============================================================

type TopologyNode struct {
	// Id 服务节点为 ServiceNodeID（命名空间/名字段，没有环境时就是「命名空间/服务名」）；数据库节点为「种类:库名」
	Id        string `json:"id"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 服务节点的环境；空串 = 未标环境（旧版 Agent 不带）
	Environment string                `json:"environment,omitempty"`
	Type        string                `json:"type"` // "service", "database", "external"
	RPS         float64               `json:"rps"`
	SuccessRate float64               `json:"successRate"`
	P95Ms       float64               `json:"p95Ms"`
	P99Ms       float64               `json:"p99Ms"`
	Status      model_v3.HealthStatus `json:"status"`
}

type TopologyEdge struct {
	Source    string  `json:"source"`
	Target    string  `json:"target"`
	CallCount int64   `json:"callCount"`
	RPS       float64 `json:"rps"`
	AvgMs     float64 `json:"avgMs"`
	P95Ms     float64 `json:"p95Ms"` // 下游 span 耗时的 P95
	// MaxMs 最慢的一次（平均与 P95 盖得住偶尔很慢的一次）；旧版 Agent、由存下的小时合成的不带（0）
	MaxMs     float64 `json:"maxMs,omitempty"`
	ErrorRate float64 `json:"errorRate"` // 比率（0-1）
	// TimeSharePct 调用方处理请求的时间里，花在这个下游上的占比（0–100）：下游 span 时长之和 / 调用方服务端 span 时长之和
	TimeSharePct float64 `json:"timeSharePct"`
}

// Topology 服务拓扑。Edges 里服务之间的边由父段 JOIN 子段得出，数取子段（被调方自己记的）；
// 服务调数据库的边取调用一侧的段。CallerEdges 是调用一侧的段按（调用方、对端）的聚合，与 Edges 并存
type Topology struct {
	Nodes []TopologyNode `json:"nodes"`
	Edges []TopologyEdge `json:"edges"`
	// CallerEdges 调用一侧的段（不含数据库调用）按调用方的命名空间、服务名与对端的原始属性分组；对端由主控解析
	CallerEdges []CallerEdge `json:"callerEdges,omitempty"`
	// CallerSide 这一轮取到了调用一侧的聚合。旧版 Agent、或那条查询失败时为 false：服务之间的边只能按被调方的记录算
	CallerSide bool `json:"callerSide,omitempty"`
	// CallerEdgesTruncated 调用一侧的聚合行数到了上限，调用次数少的那些没有取
	CallerEdgesTruncated bool `json:"callerEdgesTruncated,omitempty"`
	// CallerK8s 调用一侧的聚合带了调用方的 K8s 命名空间（CallerEdge.K8sNamespace；为空 = 调用方不在 K8s 里）。
	// 旧版 Agent 为 false：调用方的 K8s 命名空间只能按它的服务命名空间算
	CallerK8s bool `json:"callerK8s,omitempty"`

	// CallMinutes 调数据库、集群外面的地址，每一分钟自己的数（只有快照里的那一份带）；CallMinutesAt 查到哪一刻为止。
	// 另外上报（cluster.ServiceMinutes），不随拓扑给页面
	CallMinutes   []CallMinutes `json:"-"`
	CallMinutesAt time.Time     `json:"-"`
}

// CallerEdge 调用方（Namespace/Service）记下的、调一个对端的段的统计。
// 对端只记段上的结构化属性（PeerOf 的那几项，新旧名都认），Agent 不把它解析成服务
type CallerEdge struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 调用方的环境；K8sNamespace 调用方的段实际来自哪个 K8s 命名空间（k8s.namespace.name，认短主机名用）。
	// 旧版 Agent 都不带
	Environment  string `json:"environment,omitempty"`
	K8sNamespace string `json:"k8sNamespace,omitempty"`
	// PeerService 埋点写明的被调服务名（peer.service）
	PeerService string `json:"peerService"`
	// PeerHost / PeerPort 被调方的主机与端口：server.address / server.port（旧 net.peer.*），没有时取 url.full（旧 http.url）里的
	PeerHost string `json:"peerHost"`
	PeerPort string `json:"peerPort"`
	Calls    int64  `json:"calls"`
	// Errors 失败的段：标了出错且不是调用方的问题（与服务的错误率同一条规则；连不上、超时都算）
	Errors int64   `json:"errors"`
	RPS    float64 `json:"rps"`
	P95Ms  float64 `json:"p95Ms"`
	// MaxMs 最慢的一次；旧版 Agent、由存下的小时合成的不带（0）
	MaxMs float64 `json:"maxMs,omitempty"`
	// DurationNs 这些段的时长之和（纳秒），合并几组时算平均耗时用
	DurationNs float64 `json:"durationNs"`
	// TimeSharePct 调用方处理请求的时间里花在这一组上的占比（0–100，分母是调用方服务端段的时长之和）；同一个被调方的几组可以相加
	TimeSharePct float64 `json:"timeSharePct"`
}
