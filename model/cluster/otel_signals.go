package cluster

import (
	"slices"
	"time"
)

// OTel 各路在 OTelSnapshot.StaleSignals 里的名字
const (
	OTelSignalAPMServices = "apm_services" // 服务列表（APMServices）
	OTelSignalLogs        = "logs"         // 日志概要（LogsSummary）
	OTelSignalRuntime     = "runtime"      // 各服务运行时（RuntimeNow）
	OTelSignalNodeMetrics = "node_metrics" // 节点指标（MetricsNodes）
	OTelSignalIngressSLO  = "ingress_slo"  // 入口 SLO（SLOIngress）
	OTelSignalTopology    = "apm_topology" // 服务拓扑（APMTopology）

	OTelSignalAPMOperations     = "apm_operations"     // 接口统计（APMOperations）
	OTelSignalRecentTraces      = "recent_traces"      // 最近的请求（RecentTraces）
	OTelSignalVolumes           = "volumes"            // 各 PVC 的用量（VolumesNow）
	OTelSignalMachines          = "machines"           // 不在 K8s 里的机器的指标（Machines）
	OTelSignalMachineScripts    = "machine_scripts"    // 它们上面的脚本（MachineScripts）
	OTelSignalMachineContainers = "machine_containers" // 它们上面的容器（MachineContainers）
	OTelSignalIntake            = "intake"             // 采集器收与写的情况（Intake）
	OTelSignalPacketDrops       = "packet_drops"       // 各节点的丢包（PacketDrops）
)

// Unread 这一路（OTelSignal*）这一轮没查到、也没有上一份可沿用：空着的那一份不是「一个都没有」
func (o *OTelSnapshot) Unread(signal string) bool {
	return o != nil && slices.ContainsFunc(o.StaleSignals, func(k StaleKind) bool { return k.Kind == signal && k.Unavailable })
}

// ReusedFrom 这一路（OTelSignal*）这一轮没查到、沿用着上一份时，那一份是什么时候查到的；查到了的、没有可沿用的 reused 为假
func (o *OTelSnapshot) ReusedFrom(signal string) (at time.Time, reused bool) {
	if o == nil {
		return at, false
	}
	i := slices.IndexFunc(o.StaleSignals, func(k StaleKind) bool { return k.Kind == signal && !k.Unavailable })
	if i < 0 {
		return at, false
	}
	return o.StaleSignals[i].LastSuccessAt, true
}

// ReusedMax 沿用着的一份最多当成现在的多久；再久的说的已经是另一个时候
const ReusedMax = 5 * time.Minute

// Outdated 这一路（OTelSignal*）沿用着的那一份比 now 早 ReusedMax 以上：拿它说「现在」的地方当成没查到。
// now 用站点自己的时刻（快照的 FetchedAt），与那一份的时刻是同一个时钟
func (o *OTelSnapshot) Outdated(signal string, now time.Time) bool {
	at, reused := o.ReusedFrom(signal)
	return reused && now.Sub(at) > ReusedMax
}
