package aiops

import "time"

// 集群底层的证据用的指标名（platformhealth 写，各归到一种信号）
const (
	MetricPodNetwork = "platform_pod_network"
	MetricDiskWrite  = "platform_disk_write"
	MetricEtcd       = "platform_etcd"
	MetricDatastore  = "platform_datastore" // 同一项，k3s 不用 etcd 的
	MetricClusterDNS = "platform_dns"
)

// 集群底层各项的原因码
const (
	PlatformPodsUnreachable = "pods_unreachable" // 节点本身是通的，上面的 Pod 连不上
	PlatformNodeIsolated    = "node_isolated"    // Agent 所在的那台连不上别的每一台
	PlatformWriteSlow       = "write_slow"       // 写入过了「高」那条线
	PlatformWriteStalled    = "write_stalled"    // 写入过了「严重」那条线
	PlatformEtcdFailed      = "etcd_failed"      // API server 说 etcd 没答
	PlatformEtcdSlow        = "etcd_slow"        // 答了，但很慢
	PlatformDatastoreFailed = "datastore_failed" // 同上两种，k3s 不用 etcd 的
	PlatformDatastoreSlow   = "datastore_slow"
	PlatformAPIUnreachable  = "api_unreachable"   // API server 自己连不上
	PlatformAPIUnhealthy    = "api_unhealthy"     // API server 说自己不正常，不是 etcd 的事
	PlatformAPINotDatastore = "api_not_datastore" // 同上，k3s 不用 etcd 的：不是集群数据库的事
	PlatformDNSOnePod       = "dns_one_pod"       // 有的 DNS Pod 答不上来
	PlatformDNSAll          = "dns_all"           // 全都答不上来（不答，或说没有集群里的名字）
	PlatformDNSSlow         = "dns_slow"          // 答得出，但很慢
	PlatformDNSService      = "dns_service"       // 每个 Pod 都答，走 Service 地址不答
	PlatformDNSOnBadNode    = "dns_on_bad_node"   // 不答的 DNS Pod 在出事的节点上：只作那台节点的证据
	PlatformAPIBeyondBreak  = "api_beyond_break"  // Agent 那台和别人之间不通时，别的节点上的 API server 也连不上：只作证据
)

// IsPlatformSignal 这类证据说的是不是集群底层的事
func IsPlatformSignal(signal string) bool {
	switch signal {
	case SignalPodNetwork, SignalDiskSlow, SignalEtcd, SignalDatastore, SignalClusterDNS:
		return true
	}
	return false
}

// PlatformFault 集群底层的一处不正常，挂在一个 K8s 对象上（多数是节点）
type PlatformFault struct {
	SubjectKey string
	// Node 是哪台节点的事；不是节点的为空
	Node   string
	Metric string
	Reason string
	Since  time.Time // 从什么时候开始不正常
	Risk   float64
	Detail string // 给人看的一句；程序按 Metric 与 Reason 判
	// Held 这一轮没查到、接着用上一次的：不算新证据
	Held bool
}

// NodeTrouble 这一处算不算「这台节点出事」：同时出问题的别的几起按它归组。只作证据的不算
func (f PlatformFault) NodeTrouble() bool {
	return f.Node != "" && f.Reason != PlatformDNSOnBadNode && f.Reason != PlatformAPIBeyondBreak
}
