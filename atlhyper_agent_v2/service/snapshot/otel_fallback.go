// atlhyper_agent_v2/service/snapshot/otel_fallback.go
// OTel 快照的逐信号回退
package snapshot

import "AtlHyper/model_v3/cluster"

// 概览列表里主控不按它们判断的几路：没查到时照样沿用上一份，只是不标进 StaleSignals（那里的几路见 trackedOTelSignals）
const (
	listOperations        = "apm_operations"
	listRecentTraces      = "recent_traces"
	listMachines          = "machines"
	listMachineScripts    = "machine_scripts"
	listMachineContainers = "machine_containers"
	listVolumes           = "volumes"
	listPacketDrops       = "packet_drops"
	listIntake            = "intake"
)

// restoreFailedFromPrev 这一轮没查到的几路（failed）换成上一份的，别的不动。
//
// 几路查询各自独立，一路失败不该丢弃别的；没查到的那一路沿用上一次的（带着沿用标记），好过让它空着：
// 这一份会进列表缓存，空着的话主控在整个缓存期里都当成数据还没来。
//
// 按「没查到」补，不按「空着」补：查到了、一行都没有也是结论（没有请求了、采集器不再报了），
// 拿上一份盖住它就会一直停在最后一次有数的样子，而且不标沿用。
//
// Freshness 不回退：它说的是数据有多新，必须是这一轮实测的。预聚合时序由 Concentrator 每轮重算，也不回退。
func restoreFailedFromPrev(fresh, prev *cluster.OTelSnapshot, failed map[string]bool) {
	if fresh == nil || prev == nil {
		return
	}
	for list, restore := range map[string]func(){
		cluster.OTelSignalNodeMetrics: func() { fresh.MetricsNodes, fresh.MetricsSummary = prev.MetricsNodes, prev.MetricsSummary },
		cluster.OTelSignalAPMServices: func() { fresh.APMServices, fresh.APMServicesAt = prev.APMServices, prev.APMServicesAt },
		cluster.OTelSignalIngressSLO:  func() { fresh.SLOIngress, fresh.SLOSummary = prev.SLOIngress, prev.SLOSummary },
		cluster.OTelSignalTopology:    func() { fresh.APMTopology = prev.APMTopology },
		cluster.OTelSignalRuntime:     func() { fresh.RuntimeNow = prev.RuntimeNow },
		cluster.OTelSignalLogs:        func() { fresh.LogsSummary = prev.LogsSummary },
		listOperations:                func() { fresh.APMOperations = prev.APMOperations },
		listRecentTraces:              func() { fresh.RecentTraces = prev.RecentTraces },
		listMachines:                  func() { fresh.Machines = prev.Machines },
		listMachineScripts:            func() { fresh.MachineScripts = prev.MachineScripts },
		listMachineContainers:         func() { fresh.MachineContainers = prev.MachineContainers },
		listVolumes:                   func() { fresh.VolumesNow = prev.VolumesNow },
		listPacketDrops:               func() { fresh.PacketDrops = prev.PacketDrops },
		listIntake:                    func() { fresh.Intake = prev.Intake },
	} {
		if failed[list] {
			restore()
		}
	}
}

// reuseLists 列表缓存还没过期：各路原样用缓存里的那一份，沿用标记也照带
func reuseLists(fresh, cached *cluster.OTelSnapshot) {
	fresh.MetricsSummary, fresh.MetricsNodes = cached.MetricsSummary, cached.MetricsNodes
	fresh.APMServices, fresh.APMServicesAt = cached.APMServices, cached.APMServicesAt
	fresh.APMTopology, fresh.APMOperations, fresh.RecentTraces = cached.APMTopology, cached.APMOperations, cached.RecentTraces
	fresh.RuntimeNow, fresh.VolumesNow = cached.RuntimeNow, cached.VolumesNow
	fresh.Machines, fresh.MachineScripts, fresh.MachineContainers = cached.Machines, cached.MachineScripts, cached.MachineContainers
	fresh.MachineLogDrops, fresh.MachineAppDrops = cached.MachineLogDrops, cached.MachineAppDrops
	fresh.PacketDrops, fresh.Intake = cached.PacketDrops, cached.Intake
	fresh.SLOSummary, fresh.SLOIngress = cached.SLOSummary, cached.SLOIngress
	fresh.LogsSummary = cached.LogsSummary
	fresh.StaleSignals = cached.StaleSignals
}
