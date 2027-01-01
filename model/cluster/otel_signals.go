package cluster

import "slices"

// OTel 各路在 OTelSnapshot.StaleSignals 里的名字
const (
	OTelSignalAPMServices = "apm_services" // 服务列表（APMServices）
	OTelSignalLogs        = "logs"         // 日志概要（LogsSummary）
	OTelSignalRuntime     = "runtime"      // 各服务运行时（RuntimeNow）
	OTelSignalNodeMetrics = "node_metrics" // 节点指标（MetricsNodes）
	OTelSignalIngressSLO  = "ingress_slo"  // 入口 SLO（SLOIngress）
	OTelSignalTopology    = "apm_topology" // 服务拓扑（APMTopology）
)

// Unread 这一路（OTelSignal*）这一轮没查到、也没有上一份可沿用：空着的那一份不是「一个都没有」
func (o *OTelSnapshot) Unread(signal string) bool {
	return o != nil && slices.ContainsFunc(o.StaleSignals, func(k StaleKind) bool { return k.Kind == signal && k.Unavailable })
}
