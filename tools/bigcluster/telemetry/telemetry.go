// Package telemetry 造主控收到的遥测（快照里的 otel 一段）：没有 ClickHouse 时 Agent 不带这一段，
// 量主控处理服务统计要花多少时，把它接在 Agent 推来的快照后面。
package telemetry

import (
	"fmt"
	"math"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/tools/bigcluster/world"
)

const (
	seriesPoints  = 60 // 每条曲线：每分钟一点，最近一小时
	opsPerService = 8
	callsPerNode  = 3 // 每个服务调几个下游
	environment   = "prod"
)

// Build 有 services 个服务在报链路时的遥测：服务统计、操作、拓扑、各条曲线、节点指标
func Build(w *world.World, services int, now time.Time) *cluster.OTelSnapshot {
	names := w.ServiceNames(services)
	out := &cluster.OTelSnapshot{TotalServices: len(names), HealthyServices: len(names), AvgSuccessRate: 0.999, MonitoredNodes: w.Size.Nodes,
		APMTopology: &apm.Topology{CallerSide: true, CallerK8s: true}, Freshness: &cluster.SignalFreshness{MetricsAt: now, TracesAt: now, LogsAt: now}}
	id := func(s world.ServiceName) string { return s.Namespace + "/" + s.Name + "@" + environment }
	for i, s := range names {
		load := wave(i, now)
		out.APMServices = append(out.APMServices, apm.APMService{Namespace: s.Namespace, Name: s.Name, Environment: environment, K8sNamespace: s.Namespace, WorkloadKind: s.Kind, WorkloadName: s.Name,
			SpanCount: int64(18000 * load), ErrorCount: int64(9 * load), SuccessRate: 0.9995, AvgDurationMs: 12 * load, P50Ms: 9 * load, P95Ms: 40 * load, P99Ms: 90 * load, RPS: 20 * load, LatestSpanUnixNano: now.UnixNano(), LatestSlowUnixNano: now.UnixNano()})
		out.ServiceWorkloads = append(out.ServiceWorkloads, apm.ServiceWorkload{Namespace: s.Namespace, Service: s.Name, Environment: environment, K8sNamespace: s.Namespace, Workload: s.Name, LastSeen: now})
		for op := range opsPerService {
			out.APMOperations = append(out.APMOperations, apm.OperationStats{ServiceName: s.Name, Namespace: s.Namespace, Environment: environment, OperationName: fmt.Sprintf("GET /api/v1/%s/items/%d", s.Name, op), SpanCount: 2000, SuccessRate: 0.999, AvgDurationMs: 11.25, P50Ms: 8.75})
		}
		out.APMTopology.Nodes = append(out.APMTopology.Nodes, apm.TopologyNode{Id: id(s), Name: s.Name, Namespace: s.Namespace, Environment: environment, Type: "service", RPS: 20 * load, SuccessRate: 0.9995, P95Ms: 40 * load, P99Ms: 90 * load})
		series := cluster.APMServiceTimeSeries{ServiceName: s.Name, Namespace: s.Namespace, Environment: environment}
		for p := range seriesPoints {
			at := now.Truncate(time.Minute).Add(time.Duration(p-seriesPoints) * time.Minute)
			v := wave(i, at)
			series.Points = append(series.Points, cluster.APMTimePoint{Timestamp: at, RPS: 20 * v, SuccessRate: 0.9995, AvgMs: 12 * v, P50Ms: 9 * v, P95Ms: 40 * v, P99Ms: 90 * v, ErrorCount: 9})
		}
		out.APMTimeSeries = append(out.APMTimeSeries, series)
		for c := 1; c <= callsPerNode && len(names) > callsPerNode; c++ {
			callee := names[(i*callsPerNode+c)%len(names)]
			if callee == s {
				continue
			}
			out.APMTopology.Edges = append(out.APMTopology.Edges, apm.TopologyEdge{Source: id(s), Target: id(callee), CallCount: 6000, RPS: 6.5 * load, AvgMs: 11.5 * load, P95Ms: 38.25 * load, ErrorRate: 0.0005, TimeSharePct: 22.5})
			out.APMTopology.CallerEdges = append(out.APMTopology.CallerEdges, apm.CallerEdge{Namespace: s.Namespace, Service: s.Name, Environment: environment, K8sNamespace: s.Namespace, PeerHost: callee.Name + "." + callee.Namespace + ".svc.cluster.local", Calls: 6000, Errors: 3})
			edge := cluster.APMEdgeTimeSeries{Source: id(s), Target: id(callee)}
			for _, p := range series.Points {
				edge.Points = append(edge.Points, cluster.APMEdgePoint{Timestamp: p.Timestamp, RPS: p.RPS / 3, AvgMs: p.AvgMs, P95Ms: p.P95Ms, ErrorRate: 0.0005})
			}
			out.APMEdgeSeries = append(out.APMEdgeSeries, edge)
		}
	}
	for i := range w.Size.Nodes {
		out.MetricsNodes = append(out.MetricsNodes, nodeMetrics(i, now))
		series := cluster.NodeMetricsTimeSeries{NodeName: world.NodeName(i)}
		for p := range seriesPoints {
			v := wave(i, now.Add(time.Duration(p-seriesPoints)*time.Minute))
			series.Points = append(series.Points, cluster.NodeMetricsPoint{Timestamp: now.Truncate(time.Minute).Add(time.Duration(p-seriesPoints) * time.Minute), CPUPct: 30 * v, UserPct: 20 * v, SystemPct: 8 * v, Load1: 2 * v, Load5: 2 * v, Load15: 2 * v, MemPct: 55 * v, DiskPct: 41.5, DiskReadBps: 1e5 * v, DiskWriteBps: 3e5 * v, DiskIOUtilPct: 4 * v})
		}
		out.NodeMetricsSeries = append(out.NodeMetricsSeries, series)
	}
	return out
}

func nodeMetrics(i int, now time.Time) metrics.NodeMetrics {
	v := wave(i, now)
	return metrics.NodeMetrics{Health: hostHealth(i, now), NodeName: world.NodeName(i), Timestamp: now, Kernel: "6.8.0-45-generic", Uptime: 5000000,
		CPU:      metrics.NodeCPU{UsagePct: 30 * v, UserPct: 20 * v, SystemPct: 8 * v, Load1: 2 * v, Load5: 2 * v, Load15: 2 * v, Cores: 8},
		Memory:   metrics.NodeMemory{TotalBytes: 32 << 30, AvailableBytes: 14 << 30, FreeBytes: 6 << 30, UsagePct: 55 * v},
		Disks:    []metrics.NodeDisk{{Device: "nvme0n1", MountPoint: "/", FSType: "ext4", TotalBytes: 200 << 30, AvailBytes: 117 << 30, UsagePct: 41.5, ReadIOPS: 12 * v, WriteIOPS: 90 * v, IOUtilPct: 4 * v}},
		Networks: []metrics.NodeNetwork{{Interface: "eth0", Up: true, SpeedBps: 1e10, MTU: 1500}}}
}

const usbEvery = 10 // 每这么多台有一台另外接着读不到的盘

// hostHealth 每台三块盘，都好好的，每小时读一次，写得越来越多
func hostHealth(i int, now time.Time) *metrics.HostHealth {
	at := now.Truncate(time.Hour)
	hours := at.Unix()/3600 - 480000 + int64(i)
	written := func(perHour float64) *float64 { return new(perHour * float64(hours)) }
	ssd := func(device, model, kind string, size int64, used float64) metrics.DiskHealth {
		return metrics.DiskHealth{Device: device, Model: model, Kind: kind, SizeBytes: size, ReadAt: &at, State: metrics.HardwareOK, EnduranceUsed: &used, WrittenBytes: written(4e9), ReadBytes: written(1e9), Celsius: new(41.0),
			PowerOnHours: &hours, SpareLeft: new(1.0), SpareLimit: new(0.1), Uncorrectable: new(int64)}
	}
	out := &metrics.HostHealth{Reader: metrics.DiskReaderOK, Disks: []metrics.DiskHealth{
		ssd("nvme0n1", "Example NVMe 256G", "nvme", 256e9, 0.12), ssd("sda", "Example SSD 1T", "ssd", 1e12, 0.03),
		{Device: "sdb", Model: "Example HDD 8T", Kind: "hdd", SizeBytes: 8e12, ReadAt: &at, State: metrics.HardwareOK, Celsius: new(36.0), PowerOnHours: &hours, Reallocated: new(int64), Pending: new(int64), Uncorrectable: new(int64)}}}
	if i%usbEvery == 0 {
		out.Disks = append(out.Disks, metrics.DiskHealth{Device: "sdc", Model: "Example USB 2T", Kind: "hdd", SizeBytes: 2e12, Unread: "usb"})
	}
	return out
}

// wave 每个服务自己的起伏（±20%），不会被判成异常
func wave(i int, at time.Time) float64 {
	return 1 + 0.2*math.Sin(float64(at.Unix())/900+float64(i))
}

// Installed 用安装包刚装好时的遥测：各台机器的指标都到了，services 个服务在报链路（0 = 应用什么都没接）
func Installed(w *world.World, services int, now time.Time) *cluster.OTelSnapshot {
	out := Build(w, services, now)
	out.NodeAgentsInstalled = true
	out.Freshness = &cluster.SignalFreshness{MetricsAt: now, EarliestAt: now.Add(-24 * time.Hour)}
	if services > 0 {
		out.Freshness.TracesAt = now
	}
	if !w.Flavor.HostPath { // 机器目录做的卷，K8s 不报用量
		_, claims := w.Volumes()
		for _, c := range claims {
			out.VolumesNow = append(out.VolumesNow, metrics.VolumeUsageNow{Namespace: c.Namespace, PVC: c.Name, UsedBytes: 4 << 30, CapacityBytes: 20 << 30})
		}
	}
	return out
}
