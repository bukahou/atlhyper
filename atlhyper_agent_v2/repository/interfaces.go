// Package repository 定义数据访问接口
//
// 所有 Repository 接口统一在此文件定义，实现按职责分布在子包中:
//   - k8s/   K8s 资源仓库 (通过 K8s API Server 采集)
//   - ch/    ClickHouse 仓库 (查询 OTel 时序数据)
//
// 上层 (Service) 只依赖本包接口，不感知具体实现。
package repository

import (
	"AtlHyper/model_v3/command"
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/log"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

// ErrTraceNotFound 没有这条链路（编号不对，或已过保留期）；与查询失败分开
var ErrTraceNotFound = errors.New("trace not found")

// =============================================================================
// K8s 资源仓库 — 实现: repository/k8s/
// =============================================================================

// PodRepository Pod 数据访问接口
type PodRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Pod, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Pod, error)
	GetLogs(ctx context.Context, namespace, name string, opts model.LogOptions) (string, error)
}

// NodeRepository Node 数据访问接口
type NodeRepository interface {
	List(ctx context.Context, opts model.ListOptions) ([]cluster.Node, error)
	Get(ctx context.Context, name string) (*cluster.Node, error)
}

// DeploymentRepository Deployment 数据访问接口
type DeploymentRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Deployment, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Deployment, error)
}

// StatefulSetRepository StatefulSet 数据访问接口
type StatefulSetRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.StatefulSet, error)
	Get(ctx context.Context, namespace, name string) (*cluster.StatefulSet, error)
}

// DaemonSetRepository DaemonSet 数据访问接口
type DaemonSetRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.DaemonSet, error)
	Get(ctx context.Context, namespace, name string) (*cluster.DaemonSet, error)
}

// ReplicaSetRepository ReplicaSet 数据访问接口
type ReplicaSetRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.ReplicaSet, error)
}

// ServiceRepository Service 数据访问接口
type ServiceRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Service, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Service, error)
}

// IngressRepository Ingress 数据访问接口
type IngressRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Ingress, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Ingress, error)
}

// ConfigMapRepository ConfigMap 数据访问接口
type ConfigMapRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.ConfigMap, error)
	Get(ctx context.Context, namespace, name string) (*cluster.ConfigMap, error)
}

// SecretRepository Secret 数据访问接口
type SecretRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Secret, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Secret, error)
}

// NamespaceRepository Namespace 数据访问接口
type NamespaceRepository interface {
	List(ctx context.Context, opts model.ListOptions) ([]cluster.Namespace, error)
	Get(ctx context.Context, name string) (*cluster.Namespace, error)
}

// EventRepository Event 数据访问接口
type EventRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Event, error)
}

// JobRepository Job 数据访问接口
type JobRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.Job, error)
	Get(ctx context.Context, namespace, name string) (*cluster.Job, error)
}

// CronJobRepository CronJob 数据访问接口
type CronJobRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.CronJob, error)
	Get(ctx context.Context, namespace, name string) (*cluster.CronJob, error)
}

// PersistentVolumeRepository PV 数据访问接口
type PersistentVolumeRepository interface {
	List(ctx context.Context, opts model.ListOptions) ([]cluster.PersistentVolume, error)
}

// PersistentVolumeClaimRepository PVC 数据访问接口
type PersistentVolumeClaimRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.PersistentVolumeClaim, error)
}

// ResourceQuotaRepository ResourceQuota 数据访问接口
type ResourceQuotaRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.ResourceQuota, error)
}

// LimitRangeRepository LimitRange 数据访问接口
type LimitRangeRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.LimitRange, error)
}

// NetworkPolicyRepository NetworkPolicy 数据访问接口
type NetworkPolicyRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.NetworkPolicy, error)
}

// ServiceAccountRepository ServiceAccount 数据访问接口
type ServiceAccountRepository interface {
	List(ctx context.Context, namespace string, opts model.ListOptions) ([]cluster.ServiceAccount, error)
}

// GenericRepository 通用操作接口 (写操作 + 动态查询)
type GenericRepository interface {
	DeletePod(ctx context.Context, namespace, name string, opts model.DeleteOptions, guard command.WriteGuard) error
	// 以下四项对三种工作负载（kind 为 Deployment / StatefulSet / DaemonSet）
	ScaleWorkload(ctx context.Context, kind, namespace, name string, replicas int32, guard command.WriteGuard) error
	RestartWorkload(ctx context.Context, kind, namespace, name string, guard command.WriteGuard) error
	UpdateWorkloadImage(ctx context.Context, kind, namespace, name, container, image string, guard command.WriteGuard) error
	SetWorkloadResources(ctx context.Context, kind, namespace, name, container string, requests, limits map[string]string, guard command.WriteGuard) error
	CordonNode(ctx context.Context, name string, guard command.WriteGuard) error
	UncordonNode(ctx context.Context, name string, guard command.WriteGuard) error
	GetConfigMapData(ctx context.Context, namespace, name string) (map[string]string, error)
	SecretContentRepository
	Execute(ctx context.Context, req *model.DynamicRequest) (*model.DynamicResponse, error)
}

// =============================================================================
// ClickHouse 仓库 — 实现: repository/ch/
// =============================================================================

// OTelSummaryRepository OTel 概览仓库（定期聚合，随快照上报）
type OTelSummaryRepository interface {
	// APM 概览
	GetAPMSummary(ctx context.Context) (totalServices, healthyServices int, totalRPS, avgSuccessRate, avgP99Ms float64, err error)
	// SLO 概览
	GetSLOSummary(ctx context.Context) (ingressServices int, ingressAvgRPS float64, err error)
	// 基础设施指标概览
	GetMetricsSummary(ctx context.Context) (monitoredNodes int, avgCPUPct, avgMemPct, maxCPUPct, maxMemPct float64, err error)
}

// TraceQueryRepository Trace 查询仓库（按需查询）
//
// startTime/endTime: 绝对时间（RFC3339），优先于 since 相对时间。
// 空字符串表示不使用绝对时间，回退到 since 相对时间。
type TraceQueryRepository interface {
	// ListTraces statusCode 是具体的码（如 503）或一类（如 5xx，见 command.TraceStatusClasses）
	ListTraces(ctx context.Context, service string, scope apm.ServiceScope, operation string, minDurationMs float64, limit int, since time.Duration, sort string, startTime, endTime string, statusCode, method string) ([]apm.TraceSummary, error)
	// ListProblemTraces 只要有问题的链路（见 command.TraceProblemParams），慢的在前
	ListProblemTraces(ctx context.Context, p command.QueryTracesParams, limit int, since time.Duration) ([]apm.TraceSummary, error)
	GetTraceDetail(ctx context.Context, traceID string) (*apm.TraceDetail, error)
	ListServices(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.APMService, error)
	// ListServicesByMinute 同一条汇总，另带每一分钟自己的数（APMService.Minutes）
	ListServicesByMinute(ctx context.Context, since time.Duration) ([]apm.APMService, error)
	GetTopology(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.Topology, error)
	// GetTopologyByMinute 同几条查询，另带调数据库、集群外面的地址每一分钟自己的数（Topology.CallMinutes）
	GetTopologyByMinute(ctx context.Context, since time.Duration) (*apm.Topology, error)
	ListOperations(ctx context.Context, since time.Duration, startTime, endTime string) ([]apm.OperationStats, error)
	GetHTTPStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.HTTPStats, error)
	GetDBStats(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string) ([]apm.DBOperationStats, error)
	// GetServiceTimeSeries 一个服务按时间桶的统计（namespace 为空时不分命名空间）
	// stepSeconds 为 0 时按范围自动定格宽
	GetServiceTimeSeries(ctx context.Context, service string, scope apm.ServiceScope, since time.Duration, startTime, endTime string, stepSeconds int64) (*apm.ServiceTimeSeries, error)
	// GetEdgeSeries 调用关系按格的调用次数与 P95（namespace 非空时只看这个命名空间里的调用方）；起止为 RFC 3339
	GetEdgeSeries(ctx context.Context, namespace, startTime, endTime string, stepSeconds int64) (*apm.EdgeSeries, error)
	// ListServicesTimeSeries 各服务按时间桶的统计（服务列表的迷你曲线，约 30 个点）
	ListServicesTimeSeries(ctx context.Context, since time.Duration, startTime, endTime string) (*apm.ServicesTimeSeries, error)
	// GetTraceCorrelations 相关性分析：慢/错的入口 span 相比全量，
	// 哪些属性值显著超标（mode = latency / failure）
	// scope 与 service 一起用：只看这个命名空间 / 环境里的（零值 = 不分）
	GetTraceCorrelations(ctx context.Context, service string, scope apm.ServiceScope, operation, mode string, since time.Duration, startTime, endTime string) (*apm.CorrelationResult, error)
	// GetRequestBreakdown 一个服务（或它的一个接口）收到的请求从哪来：按接口、来源、状态码、Pod 数个数，加上一段是哪个服务
	GetRequestBreakdown(ctx context.Context, q RequestBreakdownQuery) (*apm.RequestBreakdown, error)
	// GetErrorGroups 错误合并：出错的 span 按「服务 + 错误类型 + 操作」分组计数（S4）
	GetErrorGroups(ctx context.Context, q ErrorGroupsQuery) (*apm.ErrorGroupsResult, error)
}

// RequestBreakdownQuery 请求从哪来的查询条件；Operation 为空 = 全部接口
type RequestBreakdownQuery struct {
	Service            string
	Scope              apm.ServiceScope
	Operation          string
	Since              time.Duration
	StartTime, EndTime string // 给了就优先于 Since（RFC 3339）
}

// ErrorGroupsQuery 错误合并的查询条件（时间是绝对的起止，[From, To)）
type ErrorGroupsQuery struct {
	From, To time.Time
	// Service / Operation 不为空时只看这个服务 / 操作；Group 为 true 时再按 ErrorType、Peer 与 Class 精确到一种错误（都可以是空串）
	Service, Operation, ErrorType, Peer, Class string
	// Namespace 不为空时只看这个命名空间里的服务；Env 不为 nil 时只看这个环境（指向空串 = 没报环境的）
	Namespace    string
	Env          *string
	Group        bool
	Series       bool // 要每个分组的分桶次数
	BaselineDays int  // 再查过去几天同一时段的次数（0 = 不查）
	Samples      int  // 每个分组带几条样例（至少 1）
	Limit        int  // 最多几种（按次数从多到少）
	NoRequests   bool // 不查各服务的入口请求数（主控自己有）
	StepSeconds  int  // 分桶宽度；0 = 按时间范围自动定（约 60 个桶）
	// EventTypesOnly 错误类型只认 span 事件、不认同一段日志记录里的（第 4 版的分法）：按拆之前那一种（异常类型为空）查次数时用
	EventTypesOnly bool
}

// LogQueryOptions 日志查询选项
type LogQueryOptions struct {
	Query     string // Body 全文搜索
	Service   string // ServiceName 过滤
	Namespace string // 服务所在命名空间过滤（与概要里按命名空间的计数同一取法）
	// Env 只要这个环境的（与链路同一个取法）；nil = 全部环境，指向空串 = 只要没报环境的
	Env       *string
	Level     string        // SeverityText 过滤
	Scope     string        // ScopeName 过滤
	TraceId   string        // TraceId 精确匹配（跨信号关联）
	SpanId    string        // SpanId 精确匹配（跨信号关联）
	Limit     int           // 每页条数
	Offset    int           // 分页偏移
	Since     time.Duration // 时间范围（相对）
	StartTime string        // 绝对开始时间（RFC3339，brush 选区）
	EndTime   string        // 绝对结束时间（RFC3339，brush 选区）
	// ExcludeNamespaces 不查这些命名空间（与 Namespace 同一取法）；空 = 不排除
	ExcludeNamespaces []string
	// AppOnly 只要应用日志，不要容器日志（没有服务名的那些）；结果里另给没算进来的容器日志有几条
	AppOnly bool
}

// LogQueryRepository Log 查询仓库（按需查询）
type LogQueryRepository interface {
	QueryLogs(ctx context.Context, opts LogQueryOptions) (*log.QueryResult, error)
	QueryHistogram(ctx context.Context, opts LogQueryOptions) (*log.HistogramResult, error)
	GetSummary(ctx context.Context) (*log.Summary, error)
}

// GenAIQueryOptions 调用大模型的链路查询条件
type GenAIQueryOptions struct {
	Service   string        // 只看这个服务（空 = 全部）
	Since     time.Duration // 时间范围（相对）
	StartTime string        // 绝对开始时间（RFC3339，与 EndTime 成对，优先于 Since）
	EndTime   string
	Limit     int    // 最多几次调用（0 = 默认上限）
	TZ        string // DailyUsage 按这个时区切天（IANA 名；空 = UTC）
	// ListCalls 只要一种用途：Namespace 服务所在的命名空间；Agent 智能体名，或 Entry 没有智能体名时这个服务最早那一段的名字（二选一；空 = 不筛）
	Namespace string
	Agent     string
	Entry     string
	// Env 只要这个环境的调用（与链路同一个取法）；nil = 全部环境，指向空串 = 只要没报环境的
	Env *string
}

// GenAIQueryRepository 调用大模型的链路（按 OpenTelemetry 大模型约定的 span）
type GenAIQueryRepository interface {
	// ListCalls 时间范围里的每次调用（新的在前）
	ListCalls(ctx context.Context, opts GenAIQueryOptions) (*apm.GenAICallList, error)
	// DailyUsage 每天每个用途的用量
	DailyUsage(ctx context.Context, opts GenAIQueryOptions) ([]apm.GenAIDailyUsage, error)
	// GetCall 一次调用（某条链路里某个服务）的每一段；withContent 时带上提示词和回答
	GetCall(ctx context.Context, traceID, service string, withContent bool) (*apm.GenAICallSpans, error)
}

// RuntimeQueryRepository 服务自己上报的运行时指标（协程、内存、回收停顿、连接池）
type RuntimeQueryRepository interface {
	// GetRuntime namespace 为空时不按命名空间筛；start / end 成对时优先于 since
	// env 为 nil = 全部环境，指向空串 = 只要没报环境的
	GetRuntime(ctx context.Context, service, namespace string, env *string, since time.Duration, start, end string) (*apm.RuntimeData, error)
	RuntimeNowRepository
}

// ServiceWorkloadRepository 链路里的服务名与采集器给它标的 Deployment（Master 的服务名对应规则用）
type ServiceWorkloadRepository interface {
	// ListServiceWorkloads since 之内服务端的段里，每个服务最近一次标的 Deployment 与最近一次见到的时刻；没标的不列
	ListServiceWorkloads(ctx context.Context, since time.Duration) ([]apm.ServiceWorkload, error)
}

// RuntimeNowRepository 各服务运行时的最新值（协程、堆、连接池），每轮随快照上报
type RuntimeNowRepository interface {
	LatestRuntimeByService(ctx context.Context) ([]apm.ServiceRuntimeNow, error)
}

// FreshnessQueryRepository 信号新鲜度查询仓库
//
// 供页面区分「没有流量」和「采集挂了」—— 两者都表现为空白，
// 但一个不用管，一个要救火。
type FreshnessQueryRepository interface {
	GetSignalFreshness(ctx context.Context) (*cluster.SignalFreshness, error)
}

// MetricsQueryRepository Metrics 查询仓库（按需查询）
type MetricsQueryRepository interface {
	MachineMetricsRepository
	// ListAllNodeMetrics 集群里的各台节点；不在 K8s 里的机器不在其中
	ListAllNodeMetrics(ctx context.Context) ([]metrics.NodeMetrics, error)
	GetNodeMetrics(ctx context.Context, nodeName string) (*metrics.NodeMetrics, error)
	GetNodeMetricsSeries(ctx context.Context, nodeName string, metric string, since time.Duration) ([]metrics.Point, error)
	GetMetricsSummary(ctx context.Context) (*metrics.Summary, error)
	// GetNodeMetricsHistory 获取节点历史时序（按指标分组: cpu/memory/disk/temp）
	// 返回格式与 NodeMetricsHistoryResponse.Data 一致
	GetNodeMetricsHistory(ctx context.Context, nodeName string, since time.Duration) (map[string][]metrics.Point, error)
	// GetNodeDiskFullestHistory 每格最满的已挂载分区的用量（告警条件「磁盘」回放，与实时读数同一批分区）
	GetNodeDiskFullestHistory(ctx context.Context, nodeName string, since time.Duration) ([]metrics.Point, error)
}

// CapacityQueryRepository 容量（S6）的两份原料：每天的最大用量、各容器的实际用量
type CapacityQueryRepository interface {
	VolumeNowRepository
	// CapacityDaily 节点内存、节点各分区与 PVC 每天的最大用量（回看 since）
	CapacityDaily(ctx context.Context, since time.Duration) (*metrics.CapacityDaily, error)
	// CapacityUsage 各容器在窗口 since 内 CPU 与内存的 P95 和最大值，与最近一天被限流的情况
	CapacityUsage(ctx context.Context, since time.Duration) ([]metrics.ContainerUsage, error)
	// VolumeSeries 一个命名空间里各 PVC（pvc 不为空时只看它）最近 since、每格 step 的用量（告警条件回放）
	VolumeSeries(ctx context.Context, namespace, pvc string, since, step time.Duration) ([]metrics.VolumeSeries, error)
}

// VolumeNowRepository 各 PVC 现在的用量（每轮随快照上报，告警条件判存储卷用量）
type VolumeNowRepository interface {
	LatestVolumeUsage(ctx context.Context) ([]metrics.VolumeUsageNow, error)
}

// PodSeriesQueryRepository Pod 的资源曲线（kubelet 统计里 Pod 一级的 CPU 与内存）；metric 为统一名（metrics.PodMetric*）。
// CPU 的带上同一段时间里各容器被限流的情况
type PodSeriesQueryRepository interface {
	// PodSeries 一个 Pod
	PodSeries(ctx context.Context, namespace, pod, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error)
	// WorkloadSeries 一个工作负载名下的所有 Pod（按控制器的起名规则认，含时间范围里被替换掉的）：每格的平均与最高
	WorkloadSeries(ctx context.Context, namespace string, owners []metrics.PodOwner, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error)
}

// =============================================================================
// Dashboard 信号域子接口 — 按 Metrics/APM/SLO/Logs 拆分
// =============================================================================

// MachineMetricsRepository 不在 K8s 里的机器现在的指标
type MachineMetricsRepository interface {
	// ListMachineMetrics NodeName 是它登记的名字；一台都没有时是空的
	ListMachineMetrics(ctx context.Context) ([]metrics.NodeMetrics, error)
}

// MetricsDashboardRepository Metrics Dashboard 数据采集
type MetricsDashboardRepository interface {
	GetMetricsSummary(ctx context.Context) (*metrics.Summary, error)
	ListAllNodeMetrics(ctx context.Context) ([]metrics.NodeMetrics, error)
}

// APMDashboardRepository APM Dashboard 数据采集
type APMDashboardRepository interface {
	ListAPMServices(ctx context.Context) ([]apm.APMService, error)
	GetAPMTopology(ctx context.Context) (*apm.Topology, error)
	ListAPMOperations(ctx context.Context) ([]apm.OperationStats, error)
	ListRecentTraces(ctx context.Context, limit int) ([]apm.TraceSummary, error)
}

// SLODashboardRepository SLO Dashboard 数据采集
type SLODashboardRepository interface {
	// ListIngressSLO 有请求的后端，与这段时间有样本、请求数没增加的后端（同一次查询）
	ListIngressSLO(ctx context.Context, since time.Duration) ([]slo.IngressSLO, *slo.SLOWindowCoverage, error)
	ListIngressSLOPrevious(ctx context.Context, since time.Duration) ([]slo.IngressSLO, error)
	GetIngressSLOHistory(ctx context.Context, since, bucket time.Duration) ([]slo.SLOHistoryPoint, error)
	// 注: 服务网格 SLO 已移除 —— SLO 只做 ingress 外部视角,
	// 服务间调用质量由 APM 承担。
}

// LogsDashboardRepository Logs Dashboard 数据采集
type LogsDashboardRepository interface {
	GetLogsSummary(ctx context.Context) (*log.Summary, error)
}

// OTelDashboardRepository Dashboard 数据采集（组合接口，兼容现有代码）
//
// 组合委托 MetricsQueryRepository、TraceQueryRepository、SLOQueryRepository，
// 不写新 SQL，仅复用已有查询方法。
type OTelDashboardRepository interface {
	MetricsDashboardRepository
	APMDashboardRepository
	SLODashboardRepository
	LogsDashboardRepository
	FreshnessQueryRepository
}

// ArgoAppRepository Argo CD 应用的同步策略（方案改的对象归 Argo 管时，Master 按它决定执行还是只给 git 里该改什么）
type ArgoAppRepository interface {
	List(ctx context.Context) ([]cluster.ArgoApp, error)
}

// HPARepository 集群里的 HPA（Master 判扩缩容是谁调的、调副本数时按它提醒）
type HPARepository interface {
	List(ctx context.Context) ([]cluster.HorizontalPodAutoscaler, error)
}

// SLOQueryRepository SLO 查询仓库（按需查询）
type SLOQueryRepository interface {
	// ListIngressSLO 有请求的后端，与这段时间有样本、请求数没增加的后端（同一次查询）
	ListIngressSLO(ctx context.Context, since time.Duration) ([]slo.IngressSLO, *slo.SLOWindowCoverage, error)
	ListIngressSLOPrevious(ctx context.Context, since time.Duration) ([]slo.IngressSLO, error)
	GetIngressSLOHistory(ctx context.Context, since, bucket time.Duration) ([]slo.SLOHistoryPoint, error)
	IngressSeriesQueryRepository
}

// IngressSeriesQueryRepository 各入口在一段绝对时间里按格的请求数与错误率（故障链入口行的历史）
type IngressSeriesQueryRepository interface {
	IngressSeries(ctx context.Context, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error)
}

// ConformanceRepository 接入体检的自查：[from, to) 里每个服务报了哪些属性名、指标名（只带名字，不带值）。
// service 为空时查全部服务，否则只查这个服务名（各命名空间、各环境的同名服务）。
// 链路里没有的服务不列；日志或指标查失败时整次返回错误（按「没有」判会误报成缺）
type ConformanceRepository interface {
	CheckConformance(ctx context.Context, from, to time.Time, service string) ([]apm.ServiceConformance, error)
}
