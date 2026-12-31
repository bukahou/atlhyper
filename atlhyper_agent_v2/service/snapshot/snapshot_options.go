// snapshot_options.go 快照里可选的几项：装配时给了哪个才带哪个。

package snapshot

import (
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// SnapshotOption 快照服务的可选依赖
type SnapshotOption func(*snapshotService)

// WithRuntimeNow 每轮带上各服务运行时的最新值（基线判运行时异常用）
func WithRuntimeNow(repo repository.RuntimeNowRepository) SnapshotOption {
	return func(s *snapshotService) { s.runtimeNow = repo }
}

// WithArgoApps 每轮带上 Argo CD 应用的同步策略（方案改的对象归 Argo 管时用）
func WithArgoApps(repo repository.ArgoAppRepository) SnapshotOption {
	return func(s *snapshotService) { s.argoApps = repo }
}

// WithHPAs 每轮带上集群里的 HPA（Master 判扩缩容是谁调的、调副本数时提醒）
func WithHPAs(repo repository.HPARepository) SnapshotOption {
	return func(s *snapshotService) { s.hpas = repo }
}

// WithServiceWorkloads 每轮带上最近 7 天链路服务名 → Deployment 的对应（Master 的服务名对应规则用）
func WithServiceWorkloads(repo repository.ServiceWorkloadRepository) SnapshotOption {
	return func(s *snapshotService) { s.serviceWorkloads = newServiceWorkloadMemory(repo) }
}

// WithProbeExport 每轮带上外部探测的结果发不发得出去（没配 OTLP 出口时页面说缺什么）
func WithProbeExport(exporting bool) SnapshotOption {
	return func(s *snapshotService) {
		s.probeExport = cluster.ProbeExportNone
		if exporting {
			s.probeExport = cluster.ProbeExportOTLP
		}
	}
}

// WithTelemetry 每轮带上接没接遥测的存储（没接时页面说没有装，不说没取到）
func WithTelemetry(installed bool) SnapshotOption {
	return func(s *snapshotService) {
		s.telemetry = cluster.TelemetryNone
		if installed {
			s.telemetry = cluster.TelemetryClickHouse
		}
	}
}

// WithMiddleware 每轮带上认得出的数据库与缓存、各自现在怎样
func WithMiddleware(watcher service.MiddlewareWatcher) SnapshotOption {
	return func(s *snapshotService) { s.middleware = watcher }
}

// WithVolumesNow 每轮带上各 PVC 现在的用量（告警条件判存储卷用量）
func WithVolumesNow(repo repository.VolumeNowRepository) SnapshotOption {
	return func(s *snapshotService) { s.volumesNow = repo }
}

// MachineSources 不在 K8s 里的机器的几路；没有的留空，那一路不带
type MachineSources struct {
	Metrics    repository.MachineMetricsRepository
	Scripts    repository.MachineScriptRepository
	Containers repository.MachineContainerRepository
	Drops      MachineDrops
}

// MachineDrops 最近一小时里各台机器有多少超过上限、没有收：日志，与它上面的应用送来的
type MachineDrops interface {
	MachineLogDrops() []machine.LogDrop
	MachineAppDrops() []machine.AppDrop
}

// WithMachines 每轮带上不在 K8s 里的机器现在的指标、上面的脚本与容器
func WithMachines(src MachineSources) SnapshotOption {
	return func(s *snapshotService) { s.machines = src }
}

// WithPacketDrops 每轮带上各节点的网络层丢了多少包、为什么（只给事件与调查作证据）
func WithPacketDrops(repo repository.PacketDropRepository) SnapshotOption {
	return func(s *snapshotService) { s.packetDrops = repo }
}

// WithNodeAgents 各台节点上装没装往这里送节点指标的 Agent
func WithNodeAgents(installed bool) SnapshotOption {
	return func(s *snapshotService) { s.nodeAgents = installed }
}

// WithStore 存监控数据的库从启动起就绪过没有（query.StoreGate）：没就绪过时各路标成没查到，不一条条去查
func WithStore(store storeReadiness) SnapshotOption {
	return func(s *snapshotService) { s.store = store }
}

// WithTelemetryIntake 每轮带上采集器收与写的情况（页面上说有没有丢过数据）
func WithTelemetryIntake(repo repository.TelemetryIntakeRepository) SnapshotOption {
	return func(s *snapshotService) { s.intake = repo }
}

// WithPlatformChecks 每轮带上集群底层检查最近一轮的结果，并按刚采好的快照更新要查的东西
func WithPlatformChecks(svc service.PlatformCheckService) SnapshotOption {
	return func(s *snapshotService) { s.platform = svc }
}

// WithAgentNamespace Agent 自己所在的 K8s 命名空间（不在集群里跑时为空）
func WithAgentNamespace(namespace string) SnapshotOption {
	return func(s *snapshotService) { s.version.namespace = namespace }
}
