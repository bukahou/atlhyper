// Package tools AI 可调用的全部工具：每个工具在这里定义一次（参数结构体 → schema、权限、处理函数），
// 由主控启动时（ai_tools_wiring.go）装配进 ai 服务的注册表。处理函数失败时返回错误（对话里显示为失败，模型也知道失败了），
// ⛔ 不把失败写成一段文字当作正常结果返回。
package tools

import (
	"AtlHyper/atlhyper_master/services/entrypath"
	"context"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/agent"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
	slomodel "AtlHyper/model/slo"
)

// CommandRunner 经 Agent 执行只读指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// AIOpsReader AIOps 引擎的只读查询
type AIOpsReader interface {
	GetClusterRisk(clusterID string) *aiops.ClusterRisk
	GetEntityRisks(clusterID, sortBy string, limit int) []*aiops.EntityRisk
	GetEntityRisk(clusterID, entityKey string) *aiops.EntityRiskDetail
	GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
}

// SnapshotReader 集群快照（入口 SLO 从这里读）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ClusterLister 正在上报的集群（service.Query 满足）
type ClusterLister interface {
	ListClusters(ctx context.Context) ([]agent.ClusterInfo, error)
}

// OverviewReader 集群概览；集群没有数据时返回 (nil, nil)（service.Query 满足）
type OverviewReader interface {
	GetOverview(ctx context.Context, clusterID string) (*model.ClusterOverview, error)
}

// Deps 工具用到的依赖。可选的依赖为 nil 时对应工具不注册（清单里也就没有它）
type Deps struct {
	Clusters ClusterLister
	Overview OverviewReader

	Commands CommandRunner
	// ToolTimeout 经 Agent 执行的工具等结果的上限（来自配置 MASTER_AI_TOOL_TIMEOUT，加载时已校验 > 0）
	ToolTimeout time.Duration
	AIOps       AIOpsReader
	// SummarizeIncident 事件 AI 总结（AIOps 增强器）
	SummarizeIncident func(ctx context.Context, incidentID string) (any, error)
	Snapshots         SnapshotReader
	Events            EventLogReader
	Changes           ChangesReader
	// Chains 事件的故障链（回答里放图用）；为 nil 时不注册 show_figure
	Chains ChainReader
	// Pods Pod 的资源曲线（回答里画 Pod 内存用）；为 nil 时画不了这一种
	Pods PodSeriesReader
	// ConfigMaps ConfigMap 的现状（与页面 ConfigMap 详情同一个查询；describe ConfigMap 用）
	ConfigMaps ConfigMapDetailReader
	// SLORoutes 域名对应哪些后端（与 SLO 页同一份路由映射）；为 nil 时按快照里的显示名认
	SLORoutes SLORouteReader
	// EntryPaths 入口从外面进来经过的组件（与故障链、调查同一个出处）；为 nil 时 query_routing 不带这一块
	EntryPaths entrypath.IncidentPaths

	// 以下是页面已有结论的同一个出处（页面接口调的就是这些函数）。对应的工具一律注册，为 nil 时调用报没接上
	SLOView  SLOViewReader     // SLO 页：目标、目标窗口的可用性与 P95、错误预算、达标与否
	Errors   ErrorGroupReader  // 错误页：错误分组的列表与详情
	Capacity CapacityReader    // 容量页：什么多久会满
	Nodes    NodeMetricsReader // 基础设施页：节点的 CPU、内存、磁盘、温度
	Machines MachineReader     // 基础设施页：不在 K8s 里的机器
	History  LongHistoryReader // 7 天以前的：节点、机器、服务存着的按小时、按天的统计
	// Middleware 集群里的数据库与缓存（最近一小时的曲线经 Commands 问）
	Middleware MiddlewareReader
	Platform   PlatformReader // 基础设施页「集群底层」：节点之间、磁盘写入、etcd、集群 DNS
	// Environment 环境体检页：哪样数据到没到、为什么、怎么开
	Environment EnvironmentReader
	Releases    ReleaseReader // 服务详情页「发布前后」，另给接口级的对比；为 nil 时调用报没接上
	// ServiceHours 各服务（与各接口，满足 aiops.OperationHourReader 时）按整点小时的统计：比前几天同一时刻用；为 nil 时不比
	ServiceHours aiops.ServiceHourReader
	Services     ServiceDetailReader // 服务详情页：P95、时间花在哪个下游、最慢的接口、对应的工作负载
	Incidents    IncidentReader      // 事件页：列表（阶段、处理人、按方案恢复）、详情、调查结论
	// IncidentsOverview 事件页顶部的汇总（最近 7 天几起、每天几起、平均恢复时间）：与页面同一个算法；为 nil 时调用报没接上
	IncidentsOverview IncidentsOverviewReader
	Plans             PlanReader  // 事件里的方案：谁批准、改了什么、结果；为 nil 时事件详情不带方案
	Probes            ProbeReader // 探测页：外部探测的最近几次、按格的次数与失败数

	GitHub      codehost.CodeHost // nil = 不注册 GitHub 工具
	GitHubScope *GitHubRepoScope
	// CodeSources 服务的代码来源（设置 · 代码来源与服务详情同一份）；nil = 不注册 code_source
	CodeSources CodeSourceReader
	// CodeLocator 定位到代码（按服务读代码、定位一种错误）；nil 时这几种用法调用时说没接上
	CodeLocator CodeLocator
}

// ConfigMapDetailReader 页面 ConfigMap 详情（service.Query 满足；GET /api/v2/configmaps/detail 调的同一个函数）。没有时返回 (nil, nil)
type ConfigMapDetailReader interface {
	GetConfigMapDetail(ctx context.Context, clusterID, namespace, name string) (*model.ConfigMapDetail, error)
}

// SLORouteReader 一个域名的路由映射（service.Query 满足）
type SLORouteReader interface {
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
}

// CodeSourceReader 一个集群的服务的代码来源（codelocate.Locator 满足）
type CodeSourceReader interface {
	// ServiceSources 一个服务的那几行（env 为 nil = 各环境都列）；没见过、没这个环境的错误与读代码同一套
	ServiceSources(ctx context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceCodeSource, error)
}

// SLOViewReader SLO 页的入口列表（service.Query 满足；页面 GET /api/v2/slo/domains/v2 调的同一个函数）
type SLOViewReader interface {
	GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	// GetSLODomainErrors 入口的 5xx 按时间的分布（入口详情 GET /api/v2/slo/domains/errors 调的同一个函数）
	GetSLODomainErrors(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainErrorsResponse, error)
	// GetSLODomainLatency 入口的延迟与状态码分布（GET /api/v2/slo/domains/latency 调的同一个函数）
	GetSLODomainLatency(ctx context.Context, clusterID, host, timeRange string) (*model.LatencyDistributionResponse, error)
	// SLODomainDistribution 快照里那份入口统计按这个域名合起来（与 SLO 页入口详情同一个合并函数）；背后是哪些服务先按 mappings 认，再从 windowed、recent 反查
	SLODomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse
}

// ErrorGroupReader 错误页的两个读接口（errorgroups.ErrorGroups 满足）
type ErrorGroupReader interface {
	List(ctx context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error)
	Detail(ctx context.Context, q errorgroups.DetailQuery) (*model.ErrorGroupDetail, error)
}

// CapacityReader 容量页的预测列表（带一直贴着内存上限的容器）与全集群被限流的排名（capacity.Capacity 满足）
type CapacityReader interface {
	Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error)
	Throttled(ctx context.Context, clusterID string) (*model.ThrottledRanking, error)
}

// NodeMetricsReader 基础设施页的节点表与顶上的汇总（service.Query 满足）
type NodeMetricsReader interface {
	ListNodeMetricsViews(ctx context.Context, clusterID string) ([]model.NodeMetricsView, error)
	GetInfraSummary(ctx context.Context, clusterID string) (*model.InfraSummary, error)
}

// ServiceDetailReader 服务详情页（service.Query 满足）；win 为 nil = 快照覆盖的默认窗口
type ServiceDetailReader interface {
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
}

// IncidentReader 事件页的读接口（service.Query 满足：列表与详情带查询层补的条件名、处理人、复盘状态）
type IncidentReader interface {
	GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
	GetIncidentConditionTarget(ctx context.Context, inc *aiops.Incident) *model.ConditionTargetView
}

// PlanReader 一起事件上的方案（actions.Planner 满足）
type PlanReader interface {
	ListPlans(ctx context.Context, clusterID, incidentID string, finished int) (*model.PlanListing, error)
}
