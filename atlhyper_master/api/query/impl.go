// Query 层的对外唯一入口与内部组合。
//
// 对外：NewQueryService(deps) 返回 *QueryService，满足 service.Query（Facade，调用方只认它）。
// 对内：按功能域拆成小服务（见下面 QueryService 嵌入的那几个），各自只持有用到的依赖；*QueryService 嵌入它们，方法经嵌入提升。
// 小服务按页面分在子目录里：services 服务页、incidents 事件页、infra 基础设施页、resources K8s 资源、settings 设置页；
// 变更、总览、更长的历史、SLO 的留在这里。子目录不引用这里，测试用的替身在 querytest。
// 新增功能域 = 新增一个小服务 + 在这里嵌入一行，调用方不用改。
package query

import (
	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	resourcesquery "AtlHyper/atlhyper_master/api/query/resources"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/store/database"
)

// QueryService Query 层的对外入口：各功能域小服务的组合
type QueryService struct {
	*resourcesquery.K8sQuery
	*resourcesquery.ResourceDetailQuery
	*infraquery.OTelQuery
	*SLOQuery
	*incidentsquery.AIOpsQuery
	*OverviewQuery
	*settingsquery.AdminQuery
	*settingsquery.GitHubQuery
	*settingsquery.UserQuery
	*settingsquery.ClusterRegistryQuery
	*settingsquery.NotifyQuery
	*settingsquery.ServiceAccountQuery
	*settingsquery.AboutQuery
	*ChangeQuery
	*servicesquery.ServicesQuery
	*resourcesquery.SearchQuery
	*servicesquery.ConformanceQuery
	*infraquery.MachineQuery
	*infraquery.HomeQuery
	*infraquery.MiddlewareQuery
	*HistoryQuery
}

// SLOQuery SLO 服务网格与路由映射查询（满足 service.QuerySLO）
type SLOQuery struct {
	sloRepo database.SLORepository
	probes  ProbeListReader // 从外面打不打得开（SLO 页）；nil = 没接
}

// NewSLOQuery 创建 SLOQuery
func NewSLOQuery(sloRepo database.SLORepository) *SLOQuery {
	return &SLOQuery{sloRepo: sloRepo}
}

// OverviewQuery 集群概览、Agent 状态、指令状态与 K8s 事件查询（满足 service.QueryOverview）
type OverviewQuery struct {
	store       datahub.Store
	bus         mq.Producer
	eventRepo   database.ClusterEventRepository
	commandRepo database.CommandHistoryRepository // 指令已不在内存队列里时查历史；可为 nil
}

// NewOverviewQuery 创建 OverviewQuery
func NewOverviewQuery(store datahub.Store, bus mq.Producer, eventRepo database.ClusterEventRepository, commandRepo database.CommandHistoryRepository) *OverviewQuery {
	return &OverviewQuery{store: store, bus: bus, eventRepo: eventRepo, commandRepo: commandRepo}
}

// ==================== 构造（依赖见 deps.go） ====================

// NewQueryService 创建 QueryService：按依赖构造各功能域小服务并组合
func NewQueryService(deps QueryServiceDeps) *QueryService {
	q := &QueryService{
		K8sQuery:      resourcesquery.NewK8sQuery(deps.Store),
		OTelQuery:     infraquery.NewOTelQuery(deps.Store, deps.AIOpsEngine),
		SLOQuery:      NewSLOQuery(deps.SLORepo),
		AIOpsQuery:    incidentsquery.NewAIOpsQuery(deps.Store, deps.AIOpsEngine, deps.AIOpsAI, deps.AdminRepos.AIReport),
		OverviewQuery: NewOverviewQuery(deps.Store, deps.Bus, deps.EventRepo, deps.AdminRepos.Command),
		AdminQuery: settingsquery.NewAdminQuery(deps.EventRepo, deps.AdminRepos.Audit,
			deps.AdminRepos.AIKey, deps.AdminRepos.AIProvider, deps.AdminRepos.AIModel, deps.AdminRepos.AIBudget),
		GitHubQuery:          settingsquery.NewGitHubQuery(deps.GitHubRepos),
		UserQuery:            settingsquery.NewUserQuery(deps.UserRepo, deps.IdentityRepo, deps.LocalAccounts),
		ClusterRegistryQuery: settingsquery.NewClusterRegistryQuery(deps.Store, deps.ClusterRepo, deps.ClusterAuthStatus, deps.ClusterProtocol),
		NotifyQuery:          settingsquery.NewNotifyQuery(deps.NotifyRepos, nil),
		ServiceAccountQuery:  settingsquery.NewServiceAccountQuery(deps.ServiceAccountRepo, deps.APITokenRepo, nil),
	}
	q.MachineQuery = infraquery.NewMachineQuery(deps.Store, deps.Machines)
	q.MiddlewareQuery = infraquery.NewMiddlewareQuery(deps.Store, deps.AIOpsEngine)
	q.HistoryQuery = NewHistoryQuery(deps.LongHistory)
	q.AboutQuery = settingsquery.NewAboutQuery(deps.Store, q.OTelQuery, deps.AdminRepos.AIProvider, deps.About)
	q.ChangeQuery = NewChangeQuery(deps.ChangeEventRepo, deps.AdminRepos.Command, deps.UserRepo)
	q.ChangeQuery.plans = deps.ActionPlanRepo
	if deps.Now != nil {
		q.ChangeQuery.clock = deps.Now
	}
	q.ChangeQuery.watch, q.AIOpsQuery.Watch = deps.WatchStart, deps.WatchStart
	if deps.AdminRepos.Audit != nil {
		q.ChangeQuery.audit = deps.AdminRepos.Audit
	}
	q.AIOpsQuery.Plans = deps.ActionPlanRepo
	q.AIOpsQuery.PlanTitles = deps.ActionPlanRepo
	q.ResourceDetailQuery = resourcesquery.NewResourceDetailQuery(deps.Store, q.ChangeQuery)
	q.ResourceDetailQuery.Probes, q.SLOQuery.probes = deps.ProbeStatus, deps.ProbeList
	q.ResourceDetailQuery.SLODomains = q.SLOQuery
	q.ServicesQuery = servicesquery.NewServicesQuery(deps.Store, deps.AIOpsEngine)
	q.ServicesQuery.SLOTargets = q.SLOQuery
	q.ServicesQuery.Releases = q.ChangeQuery
	q.ServicesQuery.Colors, q.ServicesQuery.Stored = deps.ServiceColors, deps.LongHistory
	q.HomeQuery = &infraquery.HomeQuery{Graph: q.ServicesQuery, Nodes: q.OTelQuery, Outside: q.MachineQuery}
	q.SearchQuery = resourcesquery.NewSearchQuery(deps.Store, deps.AIOpsEngine)
	q.ConformanceQuery = servicesquery.NewConformanceQuery(deps.Store)
	if deps.ErrorGroups != nil {
		q.SearchQuery.SetErrorSource(deps.ErrorGroups)
	}
	q.AIOpsQuery.Owners = deps.IncidentOwnerRepo
	q.AIOpsQuery.Conditions = deps.AlertConditionRepo
	q.AIOpsQuery.Targets = deps.ConditionTargets
	q.AIOpsQuery.Postmortems = deps.PostmortemRepo
	q.AIOpsQuery.Deliveries = deps.DeliveryRepo
	q.AIOpsQuery.PodSeries = deps.PodSeries
	q.AIOpsQuery.ProbeSeries = deps.ProbeSeries
	q.AIOpsQuery.EntryPaths = deps.EntryPaths
	q.AIOpsQuery.History = deps.History
	q.AIOpsQuery.Runtime = deps.RuntimeSeries
	q.AIOpsQuery.Changes = q.ChangeQuery
	q.AIOpsQuery.Evidence = deps.Evidence
	q.AIOpsQuery.Hardware = q.OTelQuery
	q.AIOpsQuery.StartedAt = deps.About.StartedAt
	q.AIOpsQuery.ToolView = deps.AIToolView
	q.AIOpsQuery.ErrorNames, q.OTelQuery.Health = deps.ErrorGroupNames, deps.Machines.Health
	q.OTelQuery.LogGaps, q.OTelQuery.Clocks, q.OTelQuery.Telemetry, q.OTelQuery.Disks = deps.LogGaps, deps.Clocks, deps.Telemetry, deps.Machines.Disks
	return q
}
