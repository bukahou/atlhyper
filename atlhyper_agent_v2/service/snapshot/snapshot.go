// Package snapshot 集群快照采集服务
//
// 本包实现 service.SnapshotService 接口，负责:
//   - 并发采集集群中的所有资源 (20 种类型)
//   - 生成集群统计摘要 (ClusterSummary)
//   - 组装完整的 ClusterSnapshot 对象
//
// 采集策略:
//   - 使用 goroutine 并发采集各类资源，提高效率
//   - 使用 sync.Mutex 保护共享的 snapshot 对象
//   - 只记录第一个错误，即使部分资源采集失败也返回已采集的数据
//
// 文件分布:
//   - snapshot.go         — 结构体定义、一轮采集的主流程
//   - snapshot_options.go — 可选的几项
//   - snapshot_kinds.go   — K8s 采集（每类资源的并发、记账、沿用在 kind_collector.go）
//   - snapshot_counts.go  — Namespace、Node 的汇总数
//   - otel_collector.go   — OTel 快照缓存与聚合
//   - slo_collector.go    — SLO 多窗口数据采集
package snapshot

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

var log = logger.Module("Snapshot")

// snapshotService 快照采集服务实现
//
// 依赖 20 个 K8s Repository + 可选的 OTel 概览仓库。
// 所有 Repository 在创建时注入，支持测试时 mock。
type snapshotService struct {
	clusterID string

	podRepo            repository.PodRepository
	nodeRepo           repository.NodeRepository
	deploymentRepo     repository.DeploymentRepository
	statefulSetRepo    repository.StatefulSetRepository
	daemonSetRepo      repository.DaemonSetRepository
	replicaSetRepo     repository.ReplicaSetRepository
	serviceRepo        repository.ServiceRepository
	ingressRepo        repository.IngressRepository
	configMapRepo      repository.ConfigMapRepository
	secretRepo         repository.SecretRepository
	namespaceRepo      repository.NamespaceRepository
	eventRepo          repository.EventRepository
	jobRepo            repository.JobRepository
	cronJobRepo        repository.CronJobRepository
	pvRepo             repository.PersistentVolumeRepository
	pvcRepo            repository.PersistentVolumeClaimRepository
	resourceQuotaRepo  repository.ResourceQuotaRepository
	limitRangeRepo     repository.LimitRangeRepository
	networkPolicyRepo  repository.NetworkPolicyRepository
	serviceAccountRepo repository.ServiceAccountRepository
	// 路由映射: serviceKey → 对外域名（供 SLO displayName 使用）
	routeRepo repository.RouteRepository

	// 上一轮产出的快照：某类资源本轮采集失败时沿用其中的同类数据。
	// 只在 Collect 所在的单个 goroutine 里读写。
	lastSnapshot *cluster.ClusterSnapshot

	// 各类资源连续失败的轮数与最后一次采到的时刻：沿用旧数据有上限，并在快照里标出来
	kindFailStreak  map[string]int
	kindLastSuccess map[string]time.Time

	// OTel 仓库 (可选，从 ClickHouse 聚合)
	otelSummaryRepo repository.OTelSummaryRepository
	dashboardRepo   repository.OTelDashboardRepository
	runtimeNow      repository.RuntimeNowRepository      // 可选：各服务运行时最新值（没配 ClickHouse 时为 nil）
	argoApps        repository.ArgoAppRepository         // 可选：Argo CD 应用的同步策略
	hpas            repository.HPARepository             // 可选：集群里的 HPA
	volumesNow      repository.VolumeNowRepository       // 可选：各 PVC 现在的用量（没配 ClickHouse 时为 nil）
	packetDrops     repository.PacketDropRepository      // 可选：各节点的丢包（没配 ClickHouse 时为 nil）
	intake          repository.TelemetryIntakeRepository // 可选：采集器收与写的情况（没配 ClickHouse 时为 nil）
	nodeAgents      bool                                 // 各台节点上装了 Agent
	nodeAgentsSince time.Time                            // 从什么时候起等它们送指标来：节点指标头一次查得了的时刻；没有装、还没查成过为零值
	store           storeReadiness                       // 可选：存储从启动起就绪过没有；nil = 当它就绪
	// serviceWorkloads 可选：记下的链路服务名 → Deployment（没配 ClickHouse 时为 nil）
	serviceWorkloads *serviceWorkloadMemory

	// OTel 缓存（分离 TTL：Summary 慢变化 5min / Dashboard 列表快变化 30s）
	otelCache              *cluster.OTelSnapshot
	otelCacheTime          time.Time
	otelDashboardCache     *dashboardCacheData
	otelDashboardCacheTime time.Time

	// SLO 多窗口缓存（TTL 按窗口大小递增）
	sloWindowCaches map[string]*sloWindowCache

	// otelLatest 最近一次刷新好的 OTel 概览：RefreshOTel 写，Collect 读
	otelLatest atomic.Pointer[cluster.OTelSnapshot]

	// version 给每份快照编进程标识与序号（主控据此认出重复与迟到的）
	version snapshotVersioner
	// apmReadings 服务统计哪些是新读数（进时序用）
	apmReadings apmReadingMemory
	// conformance 接入体检的自查（可选；nil 时快照不带体检结果 = 旧版行为）
	conformance *ConformanceChecker
	environment *EnvironmentWatcher

	// otelSignals 列表各路最后一次查到的时刻（标沿用时带上）
	otelSignals otelSignalMemory

	// Concentrator 预聚合时序（可选）
	conc   concentrator.TimeSeriesAggregator
	curves curveBackfill
	// probeCounter 外部探测收到回应的次数（可选；有它时 SLO 扣掉自己的探测）
	probeCounter repository.ProbeCounter
	// probeExport 外部探测的结果发不发得出去（cluster.ProbeExport*）；没给时为空串
	probeExport string
	// telemetry 接没接遥测的存储（cluster.Telemetry*）；没给时为空串
	telemetry string
	// platform 集群底层的检查（可选）
	platform service.PlatformCheckService
}

// sloWindowCache SLO 窗口数据缓存
type sloWindowCache struct {
	data      *slo.SLOWindowData
	fetchedAt time.Time
}

// dashboardCacheData Dashboard 列表数据缓存
type dashboardCacheData struct {
	snapshot *cluster.OTelSnapshot // 仅 Dashboard 列表字段
}

// NewSnapshotService 创建快照服务
func NewSnapshotService(
	clusterID string,
	podRepo repository.PodRepository,
	nodeRepo repository.NodeRepository,
	deploymentRepo repository.DeploymentRepository,
	statefulSetRepo repository.StatefulSetRepository,
	daemonSetRepo repository.DaemonSetRepository,
	replicaSetRepo repository.ReplicaSetRepository,
	serviceRepo repository.ServiceRepository,
	ingressRepo repository.IngressRepository,
	configMapRepo repository.ConfigMapRepository,
	secretRepo repository.SecretRepository,
	namespaceRepo repository.NamespaceRepository,
	eventRepo repository.EventRepository,
	jobRepo repository.JobRepository,
	cronJobRepo repository.CronJobRepository,
	pvRepo repository.PersistentVolumeRepository,
	pvcRepo repository.PersistentVolumeClaimRepository,
	resourceQuotaRepo repository.ResourceQuotaRepository,
	limitRangeRepo repository.LimitRangeRepository,
	networkPolicyRepo repository.NetworkPolicyRepository,
	serviceAccountRepo repository.ServiceAccountRepository,
	routeRepo repository.RouteRepository,
	otelSummaryRepo repository.OTelSummaryRepository,
	dashboardRepo repository.OTelDashboardRepository,
	conc concentrator.TimeSeriesAggregator,
	probeCounter repository.ProbeCounter,
	opts ...SnapshotOption,
) service.SnapshotService {
	s := &snapshotService{
		clusterID:          clusterID,
		podRepo:            podRepo,
		nodeRepo:           nodeRepo,
		deploymentRepo:     deploymentRepo,
		statefulSetRepo:    statefulSetRepo,
		daemonSetRepo:      daemonSetRepo,
		replicaSetRepo:     replicaSetRepo,
		serviceRepo:        serviceRepo,
		ingressRepo:        ingressRepo,
		configMapRepo:      configMapRepo,
		secretRepo:         secretRepo,
		namespaceRepo:      namespaceRepo,
		eventRepo:          eventRepo,
		jobRepo:            jobRepo,
		cronJobRepo:        cronJobRepo,
		pvRepo:             pvRepo,
		pvcRepo:            pvcRepo,
		resourceQuotaRepo:  resourceQuotaRepo,
		limitRangeRepo:     limitRangeRepo,
		networkPolicyRepo:  networkPolicyRepo,
		serviceAccountRepo: serviceAccountRepo,
		routeRepo:          routeRepo,
		otelSummaryRepo:    otelSummaryRepo,
		dashboardRepo:      dashboardRepo,
		conc:               conc,
		probeCounter:       probeCounter,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Collect 采集集群快照
//
// 并发采集 20 种 K8s 资源，组装为完整的 ClusterSnapshot。
// 采集完成后生成统计摘要，用于仪表盘快速展示。
//
// 部分失败的处理（某一类资源 List 超时、无权限等）:
//   - 有上一轮快照：失败的那类沿用上一轮的数据，快照照常产出
//   - 没有上一轮（启动后第一轮）：Pod / Node 失败则返回错误，不产出快照；
//     其他资源留空照常产出
//
// 整份快照因一类资源失败而作废，会让全部资源一起停止更新，代价远大于某一类数据旧一轮。
func (s *snapshotService) Collect(ctx context.Context) (*cluster.ClusterSnapshot, error) {
	snapshot := &cluster.ClusterSnapshot{
		ClusterID:   s.clusterID,
		FetchedAt:   time.Now(),
		ProbeExport: s.probeExport,
		Telemetry:   s.telemetry,
	}

	collectors := s.kindCollectors(ctx, snapshot)
	failed := runCollectors(collectors)

	if s.kindFailStreak == nil {
		s.kindFailStreak = make(map[string]int)
		s.kindLastSuccess = make(map[string]time.Time)
	}
	for _, collector := range collectors {
		if _, isFailed := failed[collector.kind]; !isFailed {
			s.kindFailStreak[collector.kind] = 0
			s.kindLastSuccess[collector.kind] = snapshot.FetchedAt
		}
	}

	if len(failed) > 0 {
		var reused, empty []string
		for _, collector := range collectors {
			err, isFailed := failed[collector.kind]
			if !isFailed {
				continue
			}
			if s.lastSnapshot == nil && collector.essential {
				return nil, fmt.Errorf("collect %s: %w", collector.kind, err)
			}
			s.kindFailStreak[collector.kind]++
			stale := cluster.StaleKind{Kind: collector.kind, LastSuccessAt: s.kindLastSuccess[collector.kind]}
			if s.lastSnapshot != nil && s.kindFailStreak[collector.kind] <= maxReuseRounds {
				collector.reuse(s.lastSnapshot)
				reused = append(reused, collector.kind)
			} else {
				stale.Unavailable = true
				empty = append(empty, collector.kind)
			}
			snapshot.StaleKinds = append(snapshot.StaleKinds, stale)
		}
		sort.Slice(snapshot.StaleKinds, func(i, j int) bool { return snapshot.StaleKinds[i].Kind < snapshot.StaleKinds[j].Kind })
		for kind, err := range failed {
			log.Warn("资源采集失败", "kind", kind, "err", err)
		}
		log.Warn("本轮快照含未更新的资源",
			"沿用上一轮", strings.Join(sortedKinds(reused), ","),
			"留空", strings.Join(sortedKinds(empty), ","))
	}
	s.lastSnapshot = snapshot

	// 补全 Node 的 Pod 使用量统计（需要 Nodes + Pods 都就绪）
	enrichNodePodCount(snapshot)

	// OTel 概览：附上最近一次刷新好的结果（刷新在独立循环里，ClickHouse 慢不拖住 K8s 快照）
	s.attachOTel(snapshot)

	// 统计每个 Namespace 的资源数量
	s.calculateNamespaceResources(snapshot)

	if s.environment != nil { // 同下，在自己的循环里看
		snapshot.Environment = s.environment.Latest()
	}
	if s.platform != nil { // 检查在自己的循环里做，这里只取最近一轮的结果
		s.platform.UpdateTargets(snapshot)
		snapshot.Platform = s.platform.Latest()
	}

	// 生成摘要
	snapshot.Summary = snapshot.GenerateSummary()
	s.version.stamp(snapshot)

	return snapshot, nil
}

// attachOTel 附上最近一次刷新好的 OTel 概览；有接入体检时附在它的副本上（那一份被几份快照共用，不改它）
func (s *snapshotService) attachOTel(snapshot *cluster.ClusterSnapshot) {
	latest := s.otelLatest.Load()
	if latest == nil {
		return
	}
	snapshot.OTel = latest
	if s.conformance != nil {
		withConformance := *latest
		withConformance.Conformance = s.conformance.attach()
		snapshot.OTel = &withConformance
	}
}
