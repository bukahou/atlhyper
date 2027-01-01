// otel_lists.go 概览列表有哪几路、各从哪查、各占快照里的哪几个字段。

package snapshot

import (
	"context"
	"sync"
	"time"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	logmodel "AtlHyper/model/log"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
	"AtlHyper/model/slo"
)

// recentTraceLimit 「最近的请求」取多少条（点进链路用；聚合统计由接口统计那一路给）
const recentTraceLimit = 500

// otelList 概览列表里的一路
type otelList struct {
	// name 没查到时记成哪一路，各路不重名
	name string
	// logName 日志里的叫法
	logName string
	// marked 没查到时标进 StaleSignals（主控按它判这一路这一轮是不是真查到）；只有本进程自己数的那一路不用标，它没有查不到
	marked bool
	// wired 这一路接上了没有，没接上的不查；没写 = 有概览仓库就有
	wired func(s *snapshotService) bool
	// query 查到的写进 got（这一路自己的一份，之后由 take 抄走）
	query func(ctx context.Context, s *snapshotService, got *cluster.OTelSnapshot) error
	// take 这一路占的几个字段从 from 抄到 to：查到了、沿用上一份、命中缓存都走它
	take func(to, from *cluster.OTelSnapshot)
}

// otelLists 概览列表的各路，加一路只在这里加一行。标进 StaleSignals 的先后就是这里的先后
var otelLists = []otelList{
	{
		name: cluster.OTelSignalAPMServices, logName: "APMServices", marked: true,
		query: func(ctx context.Context, s *snapshotService, got *cluster.OTelSnapshot) (err error) {
			got.APMServices, err = s.dashboardRepo.ListAPMServices(ctx)
			return err
		},
		take: func(to, from *cluster.OTelSnapshot) {
			to.APMServices, to.APMServicesAt = from.APMServices, from.APMServicesAt
		},
	},
	oneField(otelList{name: cluster.OTelSignalLogs, logName: "LogsSummary", marked: true},
		func(o *cluster.OTelSnapshot) **logmodel.Summary { return &o.LogsSummary },
		func(ctx context.Context, s *snapshotService) (*logmodel.Summary, error) {
			return s.dashboardRepo.GetLogsSummary(ctx)
		}),
	// 各服务运行时最新值（基线判运行时异常）
	oneField(otelList{name: cluster.OTelSignalRuntime, logName: "RuntimeNow", marked: true, wired: func(s *snapshotService) bool { return s.runtimeNow != nil }},
		func(o *cluster.OTelSnapshot) *[]apm.ServiceRuntimeNow { return &o.RuntimeNow },
		func(ctx context.Context, s *snapshotService) ([]apm.ServiceRuntimeNow, error) {
			return s.runtimeNow.LatestRuntimeByService(ctx)
		}),
	{
		name: cluster.OTelSignalNodeMetrics, logName: "MetricsNodes", marked: true,
		query: func(ctx context.Context, s *snapshotService, got *cluster.OTelSnapshot) (err error) {
			got.MetricsNodes, err = s.dashboardRepo.ListAllNodeMetrics(ctx)
			got.MetricsSummary = metrics.SummarizeNodes(got.MetricsNodes) // 同一份数据派生，不再二次扫描
			return err
		},
		take: func(to, from *cluster.OTelSnapshot) {
			to.MetricsNodes, to.MetricsSummary = from.MetricsNodes, from.MetricsSummary
		},
	},
	oneField(otelList{name: cluster.OTelSignalIngressSLO, logName: "SLOIngress", marked: true},
		func(o *cluster.OTelSnapshot) *[]slo.IngressSLO { return &o.SLOIngress },
		func(ctx context.Context, s *snapshotService) ([]slo.IngressSLO, error) {
			list, coverage, err := s.dashboardRepo.ListIngressSLO(ctx, slo.IngressRecentWindow)
			if err != nil {
				return nil, err
			}
			s.applyRouteHostnames(ctx, list)
			return ingressOrUnknown(list, coverage), nil
		}),
	oneField(otelList{name: cluster.OTelSignalTopology, logName: "APMTopology", marked: true},
		func(o *cluster.OTelSnapshot) **apm.Topology { return &o.APMTopology },
		func(ctx context.Context, s *snapshotService) (*apm.Topology, error) {
			return s.dashboardRepo.GetAPMTopology(ctx)
		}),
	oneField(otelList{name: cluster.OTelSignalAPMOperations, logName: "APMOperations", marked: true},
		func(o *cluster.OTelSnapshot) *[]apm.OperationStats { return &o.APMOperations },
		func(ctx context.Context, s *snapshotService) ([]apm.OperationStats, error) {
			return s.dashboardRepo.ListAPMOperations(ctx)
		}),
	oneField(otelList{name: cluster.OTelSignalRecentTraces, logName: "RecentTraces", marked: true},
		func(o *cluster.OTelSnapshot) *[]apm.TraceSummary { return &o.RecentTraces },
		func(ctx context.Context, s *snapshotService) ([]apm.TraceSummary, error) {
			return s.dashboardRepo.ListRecentTraces(ctx, recentTraceLimit)
		}),
	// 各 PVC 现在的用量（告警条件判存储卷用量）
	oneField(otelList{name: cluster.OTelSignalVolumes, logName: "VolumesNow", marked: true, wired: func(s *snapshotService) bool { return s.volumesNow != nil }},
		func(o *cluster.OTelSnapshot) *[]metrics.VolumeUsageNow { return &o.VolumesNow },
		func(ctx context.Context, s *snapshotService) ([]metrics.VolumeUsageNow, error) {
			return s.volumesNow.LatestVolumeUsage(ctx)
		}),
	// 不在 K8s 里的机器：指标、脚本、容器各查各的，一路没查到不影响别的
	oneField(otelList{name: cluster.OTelSignalMachines, logName: "machines", marked: true, wired: func(s *snapshotService) bool { return s.machines.Metrics != nil }},
		func(o *cluster.OTelSnapshot) *[]metrics.NodeMetrics { return &o.Machines },
		func(ctx context.Context, s *snapshotService) ([]metrics.NodeMetrics, error) {
			return s.machines.Metrics.ListMachineMetrics(ctx)
		}),
	oneField(otelList{name: cluster.OTelSignalMachineScripts, logName: "machine_scripts", marked: true, wired: func(s *snapshotService) bool { return s.machines.Scripts != nil }},
		func(o *cluster.OTelSnapshot) *[]machine.Script { return &o.MachineScripts },
		func(ctx context.Context, s *snapshotService) ([]machine.Script, error) {
			return s.machines.Scripts.ListMachineScripts(ctx)
		}),
	oneField(otelList{name: cluster.OTelSignalMachineContainers, logName: "machine_containers", marked: true, wired: func(s *snapshotService) bool { return s.machines.Containers != nil }},
		func(o *cluster.OTelSnapshot) *[]machine.Containers { return &o.MachineContainers },
		func(ctx context.Context, s *snapshotService) ([]machine.Containers, error) {
			return s.machines.Containers.ListMachineContainers(ctx)
		}),
	// 那些机器没收下的数：本进程自己数的，没有查不到
	{
		name: "machine_drops", logName: "machine_drops", wired: func(s *snapshotService) bool { return s.machines.Drops != nil },
		query: func(_ context.Context, s *snapshotService, got *cluster.OTelSnapshot) error {
			got.MachineLogDrops, got.MachineAppDrops = s.machines.Drops.MachineLogDrops(), s.machines.Drops.MachineAppDrops()
			return nil
		},
		take: func(to, from *cluster.OTelSnapshot) {
			to.MachineLogDrops, to.MachineAppDrops = from.MachineLogDrops, from.MachineAppDrops
		},
	},
	// 采集器收与写的情况
	oneField(otelList{name: cluster.OTelSignalIntake, logName: "Intake", marked: true, wired: func(s *snapshotService) bool { return s.intake != nil }},
		func(o *cluster.OTelSnapshot) **cluster.TelemetryIntake { return &o.Intake },
		func(ctx context.Context, s *snapshotService) (*cluster.TelemetryIntake, error) {
			return s.intake.RecentTelemetryIntake(ctx)
		}),
	// 各节点的丢包
	oneField(otelList{name: cluster.OTelSignalPacketDrops, logName: "PacketDrops", marked: true, wired: func(s *snapshotService) bool { return s.packetDrops != nil }},
		func(o *cluster.OTelSnapshot) **metrics.PacketDrops { return &o.PacketDrops },
		func(ctx context.Context, s *snapshotService) (*metrics.PacketDrops, error) {
			return s.packetDrops.RecentPacketDrops(ctx)
		}),
}

// oneField 只占一个字段的一路：field 给出它在某份快照里的地址，list 去查
func oneField[T any](row otelList, field func(*cluster.OTelSnapshot) *T, list func(context.Context, *snapshotService) (T, error)) otelList {
	row.query = func(ctx context.Context, s *snapshotService, got *cluster.OTelSnapshot) (err error) {
		*field(got), err = list(ctx, s)
		return err
	}
	row.take = func(to, from *cluster.OTelSnapshot) { *field(to) = *field(from) }
	return row
}

// queryLists 接上了的各路并行查一遍，查到的抄进 snapshot；返回这一轮没查到的几路
func (s *snapshotService) queryLists(ctx context.Context, snapshot *cluster.OTelSnapshot, now time.Time) map[string]bool {
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		failed = map[string]bool{}
	)
	for _, list := range otelLists {
		if list.wired != nil && !list.wired(s) {
			continue
		}
		wg.Go(func() {
			// 服务列表带着这一轮的时刻，别的几路不抄它
			got := &cluster.OTelSnapshot{APMServicesAt: now.UTC()}
			err := list.query(ctx, s, got)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				log.Warn("Dashboard "+list.logName+" 查询失败", "err", err)
				failed[list.name] = true
				return
			}
			list.take(snapshot, got)
		})
	}
	wg.Wait()
	return failed
}
