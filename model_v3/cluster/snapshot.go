package cluster

import (
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/log"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

// ClusterSnapshot Agent 采集的完整集群状态
//
// NodeMetrics 和 SLO 不再随快照上报，改由 Master 从 ClickHouse 查询。
type ClusterSnapshot struct {
	ClusterID string    `json:"clusterId"`
	FetchedAt time.Time `json:"fetchedAt"`

	// AgentRunID 采集这份快照的 Agent 进程（每次启动新取一个）；SnapshotSeq 同一进程里按采集先后从 1 递增。
	// 主控据此认出同一进程重复送到的、比已收下的更早采集的快照。旧版 Agent 不带（两者都为零值）
	AgentRunID  string `json:"agentRunId,omitempty"`
	SnapshotSeq uint64 `json:"snapshotSeq,omitempty"`

	// StaleKinds 本轮没采到、用了旧数据或留空的资源类别（全部采到时为空）
	StaleKinds []StaleKind `json:"staleKinds,omitempty"`

	// 工作负载
	Pods         []Pod         `json:"pods"`
	Deployments  []Deployment  `json:"deployments"`
	StatefulSets []StatefulSet `json:"statefulSets"`
	DaemonSets   []DaemonSet   `json:"daemonSets"`
	ReplicaSets  []ReplicaSet  `json:"replicaSets,omitempty"`
	Jobs         []Job         `json:"jobs,omitempty"`
	CronJobs     []CronJob     `json:"cronJobs,omitempty"`

	// 网络
	Services  []Service `json:"services"`
	Ingresses []Ingress `json:"ingresses"`
	// Routes 对外域名 → 后端服务（HTTPRoute 与 Ingress 合并）；旧版 Agent 不带
	Routes []HostRoute `json:"routes,omitempty"`
	// HTTPRoutes 集群里的 HTTPRoute 对象（资源页列出）；没装 Gateway API 或旧版 Agent 为空
	HTTPRoutes []HTTPRoute `json:"httpRoutes,omitempty"`
	// Gateways 集群里的 Gateway 对象（资源页列出）；没装 Gateway API、Agent 没有读权限或旧版 Agent 为空
	Gateways []Gateway `json:"gateways,omitempty"`
	// GatewaysNotCollected Agent 没有读 Gateway 的权限：这一类没采到（与「集群里没有 Gateway」分开）
	GatewaysNotCollected bool `json:"gatewaysNotCollected,omitempty"`
	// ArgoApps Argo CD 应用的同步策略（方案改的对象归 Argo 管时用）；Agent 读不到应用或集群没装 Argo 时为空
	ArgoApps []ArgoApp `json:"argoApps,omitempty"`
	// HPAs 集群里的 HPA（变更记录判扩缩容是谁调的、方案与资源页按它提醒）。不加 omitempty：
	// 新版 Agent 没有 HPA 时是空数组，旧版 Agent 不带这一项（解出来是 nil），两者要分得开，见 HPAsCollected
	HPAs []HorizontalPodAutoscaler `json:"hpas"`
	// ProbeExport Agent 的外部探测结果发不发得出去（ProbeExportOTLP / ProbeExportNone）；旧版 Agent 不带为空串
	ProbeExport string `json:"probeExport,omitempty"`

	// 配置
	Namespaces []Namespace `json:"namespaces"`
	ConfigMaps []ConfigMap `json:"configMaps"`
	Secrets    []Secret    `json:"secrets,omitempty"`

	// 策略与配额
	ResourceQuotas  []ResourceQuota  `json:"resourceQuotas,omitempty"`
	LimitRanges     []LimitRange     `json:"limitRanges,omitempty"`
	NetworkPolicies []NetworkPolicy  `json:"networkPolicies,omitempty"`
	ServiceAccounts []ServiceAccount `json:"serviceAccounts,omitempty"`

	// 存储
	PersistentVolumes      []PersistentVolume      `json:"pvs,omitempty"`
	PersistentVolumeClaims []PersistentVolumeClaim `json:"pvcs,omitempty"`

	// 集群
	Nodes  []Node  `json:"nodes"`
	Events []Event `json:"events"`

	// OTel 可观测性快照（Agent 从 ClickHouse 定期聚合，随快照上报）
	OTel *OTelSnapshot `json:"otel,omitempty"`

	// 摘要
	Summary ClusterSummary `json:"summary"`
}

// ProbeExport 的取值
const (
	// ProbeExportOTLP 结果以 OTLP 指标发给采集器
	ProbeExportOTLP = "otlp"
	// ProbeExportNone 没配 OTLP 出口：探测照跑，结果不发出（页面上没有数据）
	ProbeExportNone = "none"
)

// ClusterSummary 集群摘要统计
type ClusterSummary struct {
	TotalNodes         int `json:"totalNodes"`
	ReadyNodes         int `json:"readyNodes"`
	TotalPods          int `json:"totalPods"`
	RunningPods        int `json:"runningPods"`
	PendingPods        int `json:"pendingPods"`
	FailedPods         int `json:"failedPods"`
	TotalDeployments   int `json:"totalDeployments"`
	HealthyDeployments int `json:"healthyDeployments"`
	TotalStatefulSets  int `json:"totalStatefulSets"`
	TotalDaemonSets    int `json:"totalDaemonSets"`
	TotalServices      int `json:"totalServices"`
	TotalIngresses     int `json:"totalIngresses"`
	TotalNamespaces    int `json:"totalNamespaces"`
	TotalEvents        int `json:"totalEvents"`
	WarningEvents      int `json:"warningEvents"`
}

func (s *ClusterSnapshot) GenerateSummary() ClusterSummary {
	sum := ClusterSummary{
		TotalNodes: len(s.Nodes), TotalPods: len(s.Pods),
		TotalDeployments: len(s.Deployments), TotalStatefulSets: len(s.StatefulSets),
		TotalDaemonSets: len(s.DaemonSets), TotalServices: len(s.Services),
		TotalIngresses: len(s.Ingresses), TotalNamespaces: len(s.Namespaces),
		TotalEvents: len(s.Events),
	}
	for _, n := range s.Nodes {
		if n.IsReady() {
			sum.ReadyNodes++
		}
	}
	for _, p := range s.Pods {
		switch p.Status.Phase {
		case "Running":
			sum.RunningPods++
		case "Pending":
			sum.PendingPods++
		case "Failed":
			sum.FailedPods++
		}
	}
	for _, d := range s.Deployments {
		if d.IsHealthy() {
			sum.HealthyDeployments++
		}
	}
	for _, e := range s.Events {
		if e.IsWarning() {
			sum.WarningEvents++
		}
	}
	return sum
}

func (s *ClusterSnapshot) GetNodeReadyPercent() float64 {
	if s.Summary.TotalNodes == 0 {
		return 0
	}
	return float64(s.Summary.ReadyNodes) / float64(s.Summary.TotalNodes) * 100
}

func (s *ClusterSnapshot) GetPodRunningPercent() float64 {
	if s.Summary.TotalPods == 0 {
		return 0
	}
	return float64(s.Summary.RunningPods) / float64(s.Summary.TotalPods) * 100
}

// OTelEntry 带时间戳的 OTel 快照（时间线中的一条记录）
type OTelEntry struct {
	Snapshot  *OTelSnapshot `json:"snapshot"`
	Timestamp time.Time     `json:"timestamp"`
}

// OTelSnapshot OTel 可观测性快照（Agent 从 ClickHouse 定期聚合）
//
// 包含两类数据：
//   - 标量摘要（15 个字段）：用于概览卡片展示
//   - Dashboard 列表（8 个字段）：用于 Dashboard 页面直读，避免 Command 机制的延迟
//
// 随快照一起上报给 Master，Master 内存直读即可返回前端。
// 详细数据（Trace Detail、Log Query 等）仍通过 Command 机制按需查询。
type OTelSnapshot struct {
	// ===== 标量摘要 =====

	// APM 服务概览
	TotalServices   int     `json:"totalServices"`
	HealthyServices int     `json:"healthyServices"`
	TotalRPS        float64 `json:"totalRps"`
	AvgSuccessRate  float64 `json:"avgSuccessRate"`
	AvgP99Ms        float64 `json:"avgP99Ms"`

	// SLO 概览
	IngressServices int     `json:"ingressServices"`
	IngressAvgRPS   float64 `json:"ingressAvgRps"`

	// 基础设施指标概览
	MonitoredNodes int     `json:"monitoredNodes"`
	AvgCPUPct      float64 `json:"avgCpuPct"`
	AvgMemPct      float64 `json:"avgMemPct"`
	MaxCPUPct      float64 `json:"maxCpuPct"`
	MaxMemPct      float64 `json:"maxMemPct"`

	// ===== Dashboard 列表数据 =====

	// Metrics Dashboard
	MetricsSummary *metrics.Summary      `json:"metricsSummary,omitempty"`
	MetricsNodes   []metrics.NodeMetrics `json:"metricsNodes,omitempty"`
	// VolumesNow 各 PVC 现在的用量（kubelet 统计，最近几分钟），告警条件按它判存储卷用量；旧版 Agent 不带
	VolumesNow []metrics.VolumeUsageNow `json:"volumesNow,omitempty"`

	// APM Dashboard
	APMServices []apm.APMService `json:"apmServices,omitempty"`
	// ServiceWorkloads 链路里见过的服务名 → 采集器标的 Deployment（服务名对应规则的第一步用，不依赖最近 15 分钟）：
	// Agent 带最近 7 天的，Master 收到时补上自己记下的（Deployment 还在的）；旧版 Agent 不带
	ServiceWorkloads []apm.ServiceWorkload `json:"serviceWorkloads,omitempty"`
	// KnownServiceEnvs 主控记下的、最近 7 天见过的服务（命名空间，服务名，环境）与当时的 K8s 命名空间（每个落点只留最近一次的环境）；
	// Agent 不带。服务闲下来、不在最近 15 分钟的服务清单里时，按它认服务实体带哪个环境（实体键不随有没有请求来回变）
	KnownServiceEnvs []apm.KnownServiceEnv `json:"knownServiceEnvs,omitempty"`
	// RuntimeNow 各服务运行时的最新值（协程、堆、连接池；最近几分钟各 Pod 合计），基线按它判运行时异常；旧版 Agent 不带
	RuntimeNow  []apm.ServiceRuntimeNow `json:"runtimeNow,omitempty"`
	APMTopology *apm.Topology           `json:"apmTopology,omitempty"`

	// SLO Dashboard
	SLOSummary *slo.SLOSummary  `json:"sloSummary,omitempty"`
	SLOIngress []slo.IngressSLO `json:"sloIngress,omitempty"`

	// ===== 扩展数据（内存时间线 + Dashboard 首屏） =====

	// APM 操作级聚合统计（GROUP BY ServiceName, SpanName，15 分钟窗口）
	APMOperations []apm.OperationStats `json:"apmOperations,omitempty"`
	// 最近 Traces（无过滤，Dashboard 首屏用）
	RecentTraces []apm.TraceSummary `json:"recentTraces,omitempty"`
	// 日志统计摘要（5 分钟窗口）
	LogsSummary *log.Summary `json:"logsSummary,omitempty"`

	// ===== 多窗口 SLO 数据（1d/7d/30d 预聚合） =====

	// SLOWindows 按时间窗口预聚合的 Ingress SLO 数据
	// key: "1d", "7d", "30d"
	SLOWindows map[string]*slo.SLOWindowData `json:"sloWindows,omitempty"`

	// ===== 预聚合时序（Agent Concentrator 生成，1min 粒度 × 60 点 = 1h） =====

	// 节点指标时序（每个节点最近 1h）
	NodeMetricsSeries []NodeMetricsTimeSeries `json:"nodeMetricsSeries,omitempty"`
	// SLO 服务时序（每个服务最近 1h）
	SLOTimeSeries []SLOServiceTimeSeries `json:"sloTimeSeries,omitempty"`
	// SLOSiteSeries 全站时序（最近 1h）：请求量相加、错误率按请求量加权、P95 由各入口的延迟桶相加后取分位；旧版 Agent 不带
	SLOSiteSeries []SLOSitePoint `json:"sloSiteSeries,omitempty"`
	// APM 服务时序（每个服务最近 1h）
	APMTimeSeries []APMServiceTimeSeries `json:"apmTimeSeries,omitempty"`
	// APM 调用关系时序（每条 调用方 → 下游服务 / 数据库 最近 1h；故障链的「依赖」行）
	APMEdgeSeries []APMEdgeTimeSeries `json:"apmEdgeSeries,omitempty"`

	// Freshness 各信号最近一条数据的时间。
	// 用来在页面上区分「没有流量」和「采集挂了」—— 两者在页面上都是空白，
	// 但一个不用管，一个要救火。nil 表示上报方（旧版 Agent）不采集。
	Freshness *SignalFreshness `json:"freshness,omitempty"`

	// Conformance 接入体检：Agent 每 10 分钟自查一次的结果（apm.ConformanceReport：变了或满 10 分钟带完整的，其余只带时刻与摘要）。
	// 主控收到后补成它手里最近一次的完整结果再进 DataHub；旧版 Agent 不带（nil = 这个集群的 Agent 还不支持体检）
	Conformance *apm.ConformanceReport `json:"conformance,omitempty"`

	// StaleSignals 这一轮查询失败的几路（Kind 取 OTelSignal*）：从上一份沿用的（Unavailable 为假，数据还在）或没有可沿用的（Unavailable 为真）；
	// 命中缓存的轮次带着缓存那一份的标记。全部查到时为空；旧版 Agent 不带
	StaleSignals []StaleKind `json:"staleSignals,omitempty"`
}

// OTel 各路在 OTelSnapshot.StaleSignals 里的名字
const (
	OTelSignalAPMServices = "apm_services" // 服务列表（APMServices）
	OTelSignalLogs        = "logs"         // 日志概要（LogsSummary）
	OTelSignalRuntime     = "runtime"      // 各服务运行时（RuntimeNow）
	OTelSignalNodeMetrics = "node_metrics" // 节点指标（MetricsNodes）
	OTelSignalIngressSLO  = "ingress_slo"  // 入口 SLO（SLOIngress）
	OTelSignalTopology    = "apm_topology" // 服务拓扑（APMTopology）
)

// SignalFreshness 各信号最近一条数据的时间戳。
//
// 之所以三个信号都要：metrics 是 Collector 主动拉取的，只要节点活着就一定有数据；
// traces / logs 由请求触发，安静一段时间很正常。两者的非对称正好能区分
// 「没人访问」和「采集链路断了」—— 单看某一个信号是分不出来的。
type SignalFreshness struct {
	MetricsAt time.Time `json:"metricsAt"`
	TracesAt  time.Time `json:"tracesAt"`
	LogsAt    time.Time `json:"logsAt"`
	// EarliestAt 三个信号都还留着的最早时间（各表最早一条里取最晚的；更早的已过保留期）；查不到为零值
	EarliestAt time.Time `json:"earliestAt"`
}

// NodeMetricsTimeSeries 单节点预聚合时序
type NodeMetricsTimeSeries struct {
	NodeName string             `json:"nodeName"`
	Points   []NodeMetricsPoint `json:"points"`
}

// NodeMetricsPoint 节点指标时序数据点（1 分钟粒度，25 字段）
type NodeMetricsPoint struct {
	Timestamp time.Time `json:"timestamp"`

	// CPU（7 字段）
	CPUPct    float64 `json:"cpuPct"`
	UserPct   float64 `json:"userPct"`
	SystemPct float64 `json:"systemPct"`
	IOWaitPct float64 `json:"iowaitPct"`
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`

	// Memory（2 字段）
	MemPct       float64 `json:"memPct"`
	SwapUsagePct float64 `json:"swapUsagePct"`

	// Disk — 主磁盘（4 字段）
	DiskPct       float64 `json:"diskPct"`
	DiskReadBps   float64 `json:"diskReadBps"`
	DiskWriteBps  float64 `json:"diskWriteBps"`
	DiskIOUtilPct float64 `json:"diskIOUtilPct"`

	// Network — 主网卡（4 字段）
	NetRxBps    float64 `json:"netRxBps"`
	NetTxBps    float64 `json:"netTxBps"`
	NetRxPktSec float64 `json:"netRxPktSec"`
	NetTxPktSec float64 `json:"netTxPktSec"`

	// Temperature（1 字段）
	CPUTempC float64 `json:"cpuTempC"`

	// PSI（3 字段）
	CPUSomePct float64 `json:"cpuSomePct"`
	MemSomePct float64 `json:"memSomePct"`
	IOSomePct  float64 `json:"ioSomePct"`

	// TCP（2 字段）
	TCPEstab    int64 `json:"tcpEstab"`
	SocketsUsed int64 `json:"socketsUsed"`
}

// SLOServiceTimeSeries 单服务预聚合时序
type SLOServiceTimeSeries struct {
	ServiceName string         `json:"serviceName"`
	Points      []SLOTimePoint `json:"points"`
}

// SLOTimePoint SLO 时序数据点（1 分钟粒度，7 字段）
// SLOSitePoint 全站一分钟的点；P95Ms 为 nil = 各入口的桶边界不一样，相加不了
type SLOSitePoint struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"`
	ErrorRate float64   `json:"errorRate"` // 百分数
	P95Ms     *float64  `json:"p95Ms"`
}

type SLOTimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"`
	P50Ms       float64   `json:"p50Ms"`
	// P95Ms 旧版 Agent 不上报，为 0
	P95Ms     float64 `json:"p95Ms,omitempty"`
	P99Ms     float64 `json:"p99Ms"`
	ErrorRate float64 `json:"errorRate"`
}

// APMServiceTimeSeries 单服务 APM 预聚合时序
type APMServiceTimeSeries struct {
	ServiceName string `json:"serviceName"`
	Namespace   string `json:"namespace"`
	// Environment 哪个环境的曲线（空串 = 未标环境；旧版 Agent 不分环境）
	Environment string `json:"environment,omitempty"`
	// StepSeconds 每点覆盖多长；0 = Agent 汇聚的每分钟一点（最近 1 小时的滚动采样）
	StepSeconds int64          `json:"stepSeconds,omitempty"`
	Points      []APMTimePoint `json:"points"`
}

// APMEdgeTimeSeries 一条调用关系最近 1h 的每分钟点（与服务拓扑同一个 15 分钟滚动窗口，每分钟采一次）
type APMEdgeTimeSeries struct {
	Source string         `json:"source"` // 调用方：命名空间/服务名
	Target string         `json:"target"` // 下游：服务为 命名空间/服务名，数据库为 系统:库名
	Points []APMEdgePoint `json:"points"`
}

// APMEdgePoint 调用关系时序的一点
type APMEdgePoint struct {
	Timestamp time.Time `json:"timestamp"`
	RPS       float64   `json:"rps"`
	AvgMs     float64   `json:"avgMs"`
	P95Ms     float64   `json:"p95Ms"`
	ErrorRate float64   `json:"errorRate"` // 0–1
}

// APMTimePoint APM 时序数据点（1 分钟粒度）
type APMTimePoint struct {
	Timestamp   time.Time `json:"timestamp"`
	RPS         float64   `json:"rps"`
	SuccessRate float64   `json:"successRate"`
	AvgMs       float64   `json:"avgMs"`
	P50Ms       float64   `json:"p50Ms"`
	P95Ms       float64   `json:"p95Ms"`
	P99Ms       float64   `json:"p99Ms"`
	ErrorCount  int64     `json:"errorCount"`
}

// StaleKind 一类资源本轮没采到：沿用了上一轮的数据，或连续失败太久已留空
type StaleKind struct {
	Kind          string    `json:"kind"`                  // 采集器的类别名，如 deployments
	LastSuccessAt time.Time `json:"lastSuccessAt"`         // 最后一次采到的时刻（从没采到过为零值）
	Unavailable   bool      `json:"unavailable,omitempty"` // true = 已不再沿用，本轮留空
}
