package cluster

import "time"

// 集群底层检查的节奏与「慢」的线：Agent 按它查、按它数连续不正常的轮数，Master 按它判数据旧没旧
const (
	// PlatformCheckInterval 多久查一轮
	PlatformCheckInterval = 30 * time.Second
	// PlatformSlowMs etcd、DNS 答得比这更慢（毫秒）的一轮按不正常算
	PlatformSlowMs = 1000.0
	// PlatformBadRounds 连续几轮不正常才算出事
	PlatformBadRounds = 3
)

// PlatformChecks 集群底层的检查：节点之间通不通、每个 API server 背后的 etcd、每个 DNS 的 Pod。
// 从 Agent 所在的那台节点往外看，随快照直接交给 Master（不经采集器与 ClickHouse）。
// 这里只有事实（连上没有、连着几轮不正常），出没出事由 Master 判。
// 快照里没有这一段（nil）= 旧版 Agent，不知道，⛔ 不当成正常
type PlatformChecks struct {
	// CheckedAt 最近一轮查完的时刻；还没查完第一轮时为零值
	CheckedAt time.Time `json:"checkedAt"`
	// StartedAt Agent 从什么时候开始查（「从启动起一次都没连上过」从它算）
	StartedAt time.Time `json:"startedAt"`
	// FromNode Agent 在哪台节点；不知道（不在集群里跑）为空
	FromNode string      `json:"fromNode"`
	Nodes    []NodeReach `json:"nodes"`
	// Etcd 每个 API server 一条；EtcdSkip 非空时没有东西可查（PlatformSkip*）
	Etcd     []EndpointCheck `json:"etcd"`
	EtcdSkip string          `json:"etcdSkip,omitempty"`
	// DNS 每个 DNS 的 Pod 一条，另有一条走 Service 地址的；DNSSkip 同上
	DNS     []EndpointCheck `json:"dns"`
	DNSSkip string          `json:"dnsSkip,omitempty"`
}

// 没法查、或查了也不能当依据的原因
const (
	// PlatformSkipNoTarget 这台节点上没有能当目标的 Pod（没有就绪的、或没有 kubelet 用 HTTP / TCP 探的端口）
	PlatformSkipNoTarget = "no_target"
	// PlatformSkipNeverConnected 有目标，但从 Agent 启动起一次都没连上过：分不清是网络策略不让连还是坏了
	PlatformSkipNeverConnected = "never_connected"
	// PlatformSkipOneNamespace 连不上的全在同一个命名空间，这个命名空间在别的节点上也没有连得上的：可能是网络策略
	PlatformSkipOneNamespace = "one_namespace"
	// PlatformSkipOneWorkload 连不上的只有一个工作负载，它在别的节点上也没有连得上的：可能是它自己、或只对它的网络策略
	PlatformSkipOneWorkload = "one_workload"
	// PlatformSkipNoEndpoints 集群里没有要查的那个 Service（default/kubernetes、DNS）或它没有端点
	PlatformSkipNoEndpoints = "no_endpoints"
	// PlatformSkipNoClusterDomain 从 /etc/resolv.conf 认不出集群域名（不在集群里跑、或 Pod 不用集群 DNS）
	PlatformSkipNoClusterDomain = "no_cluster_domain"
)

// NodeReach 从 Agent 那台看一台节点：节点本身（kubelet 端口）与上面的 Pod 连不连得上
type NodeReach struct {
	Node string `json:"node"`
	// NodeKnown kubelet 端口连上过；没连上过（防火墙、托管集群）时 NodeOK 不能当依据
	NodeKnown bool `json:"nodeKnown"`
	NodeOK    bool `json:"nodeOk"`
	// PodsTried 这一轮能当依据的目标有几个（同一个工作负载的同一个端口连上过）、连上几个；0 = 不知道，原因见 Skip
	PodsTried int    `json:"podsTried"`
	PodsOK    int    `json:"podsOk"`
	Skip      string `json:"skip,omitempty"`
	// FailStreak 连着几轮「节点本身没有不通、能当依据的目标一个都连不上」；FailingSince 第一轮的时刻
	FailStreak   int        `json:"failStreak"`
	FailingSince *time.Time `json:"failingSince,omitempty"`
	// NodeFailStreak 连着几轮节点本身（kubelet 端口）连不上，以前连上过；NodeFailingSince 第一轮的时刻。旧版 Agent 不带
	NodeFailStreak   int        `json:"nodeFailStreak,omitempty"`
	NodeFailingSince *time.Time `json:"nodeFailingSince,omitempty"`
	// LastOKAt 最近一次连上这台节点上任何一个 Pod 的时刻；从启动起没连上过为 nil
	LastOKAt *time.Time `json:"lastOkAt,omitempty"`
}

// EndpointCheck 的种类
const (
	EndpointAPIServer  = "api_server"  // 一个 API server，问它的 etcd
	EndpointDNSPod     = "dns_pod"     // 一个 DNS 的 Pod
	EndpointDNSService = "dns_service" // 走 DNS 的 Service 地址
)

// EndpointCheck 一个 API server 背后的 etcd，或一个 DNS 地址答不答、多快
type EndpointCheck struct {
	Kind string `json:"kind"`
	// Target 节点名 / Pod 名 / Service 名；API server 对不上节点时为空。⛔ 不放地址
	Target    string `json:"target"`
	Namespace string `json:"namespace,omitempty"`
	Node      string `json:"node,omitempty"`
	OK        bool   `json:"ok"`
	// LatencyMs 这一次用了多久；没答时是等了多久
	LatencyMs float64 `json:"latencyMs"`
	// ErrorType 没答成的原因（EndpointError*）；答成了为空
	ErrorType string `json:"errorType,omitempty"`
	// BadStreak 连着几轮没答成、或慢过 PlatformSlowMs；BadSince 第一轮的时刻
	BadStreak int        `json:"badStreak"`
	BadSince  *time.Time `json:"badSince,omitempty"`
	LastOKAt  *time.Time `json:"lastOkAt,omitempty"`
}

// 没答成的原因
const (
	EndpointErrorTimeout     = "timeout"     // 等到时限没答
	EndpointErrorRefused     = "refused"     // 端口没人听
	EndpointErrorUnreachable = "unreachable" // 连不上（没有路由等）
	EndpointErrorBadAnswer   = "bad_answer"  // 答了，说自己不正常（etcd 检查没过、DNS 说没有这个名字）
	EndpointErrorForbidden   = "forbidden"   // 没有权限问：不知道
	EndpointErrorUnhealthy   = "unhealthy"   // API server 说自己不正常，但不是 etcd 的事
	EndpointErrorOther       = "other"       // 没答成，说不出是哪一种（证书对不上、连接被断开等）
)

// IsBad 这一次算不算不正常：没答成（没权限问的不算），或答得比 PlatformSlowMs 慢
func (c EndpointCheck) IsBad() bool {
	if c.ErrorType == EndpointErrorForbidden {
		return false
	}
	return !c.OK || c.LatencyMs >= PlatformSlowMs
}
