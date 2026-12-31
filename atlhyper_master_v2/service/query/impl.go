// atlhyper_master_v2/service/query/impl.go
// Query 层的对外唯一入口与内部组合。
//
// 对外：NewQueryService(deps) 返回 *QueryService，满足 service.Query（Facade，调用方只认它）。
// 对内：按功能域拆成小服务（见下面 QueryService 嵌入的那几个），各自只持有用到的依赖；*QueryService 嵌入它们，方法经嵌入提升。
// 新增功能域 = 新增一个小服务 + 在这里嵌入一行，调用方不用改。
//
// 各功能域的实现文件:
//
//	K8sQuery              k8s.go
//	OTelQuery             otel.go、metrics_hardware.go、node_detail.go、node_levels.go、infra_summary.go、overview_signals.go、observe_freshness.go
//	SLOQuery              slo.go
//	AIOpsQuery            aiops.go、aiops_*.go
//	OverviewQuery         overview.go、overview_pods.go
//	AdminQuery            admin.go
//	GitHubQuery           github.go
//	UserQuery             user.go
//	ClusterRegistryQuery  cluster_registry.go
//	NotifyQuery           notify.go、maintenance_window.go
//	ServiceAccountQuery   service_account_token.go
//	AboutQuery            about.go
//	ChangeQuery           changes.go
//	ServicesQuery         services.go
//	SearchQuery           search.go
//	ConformanceQuery      conformance.go
//	MachineQuery          machines.go
//	HomeQuery             home.go
//	MiddlewareQuery       middleware.go
package query

import (
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/entrypath"
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
)

// QueryService Query 层的对外入口：各功能域小服务的组合
type QueryService struct {
	*K8sQuery
	*ResourceDetailQuery
	*OTelQuery
	*SLOQuery
	*AIOpsQuery
	*OverviewQuery
	*AdminQuery
	*GitHubQuery
	*UserQuery
	*ClusterRegistryQuery
	*NotifyQuery
	*ServiceAccountQuery
	*AboutQuery
	*ChangeQuery
	*ServicesQuery
	*SearchQuery
	*ConformanceQuery
	*MachineQuery
	*HomeQuery
	*MiddlewareQuery
}

// ==================== 功能域小服务 ====================

// K8sQuery K8s 资源快照查询（满足 service.QueryK8s）
type K8sQuery struct {
	store datahub.Store
}

// NewK8sQuery 创建 K8sQuery
func NewK8sQuery(store datahub.Store) *K8sQuery {
	return &K8sQuery{store: store}
}

// baselineReader 读引擎里一个实体的基线（aiops.Engine 的一部分）
type baselineReader interface {
	GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline
}

// NewOTelQuery 创建 OTelQuery；baselines 可为 nil（节点详情不给学习进度）
func NewOTelQuery(store datahub.Store, baselines baselineReader) *OTelQuery {
	return &OTelQuery{store: store, baselines: baselines}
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

// AIOpsQuery AIOps 风险、依赖图、基线、事件与 AI 报告查询（满足 service.QueryAIOps）；事件详情按快照补成员状态
type AIOpsQuery struct {
	startedAt    time.Time                             // Master 这次启动的时刻（变更记录从这时起才连续）
	owners       database.IncidentOwnerRepository      // 可选：事件的处理人（处理流程模块写）
	conditions   database.AlertConditionRepository     // 可选：告警条件（条件开立的事件补名字）
	targets      ConditionTargetDescriber              // 可选：条件盯的对象（事件详情、AI 的事件工具）
	postmortems  database.IncidentPostmortemRepository // 可选：复盘状态
	deliveries   database.NotifyDeliveryLister         // 可选：没人认领的事件，通知发出去多久了
	podSeries    chain.PodSeriesReader                 // 可选：故障链 Pod 一环的内存曲线
	probeSeries  chain.ProbeSeriesReader               // 可选：故障链「外部」一行的探测曲线
	history      chain.HistoryReader                   // 可选：快照盖不住时间轴时，服务、入口、依赖行的历史曲线
	runtime      chain.RuntimeSeriesReader             // 可选：故障链「运行时」一行的曲线
	watch        watchStartReader                      // 可选：从什么时候开始看这个集群（再往前没在看，不能说成没有事件）
	changes      changeLister                          // 可选：故障链底部「这段时间的变更和作业」
	entryPaths   entrypath.IncidentPaths               // 可选：入口事件的路径（路径上组件的变更算有关）
	evidence     EvidenceSources                       // 可选：故障链证据在快照之外的几样数
	plans        incidentPlanLister                    // 可选：没人认领就恢复的事件，看有没有达标的方案（按方案恢复）
	planTitles   planGetter                            // 可选：审计「对象」一栏的方案标题
	hardware     hardwareReader                        // 节点一环的硬件检查（同一个 QueryService 的 OTelQuery）
	store        datahub.Store
	aiopsEngine  aiops.Engine
	aiopsAI      incidentAnalyzer // nil = AI 增强没启用
	aiReportRepo database.AIReportRepository
	toolView     toolbase.ViewPolicy // 调查步骤读回的规则（与对话消息同一份；零值 = 不过期，权限与占位照裁）
	errorNames   ErrorGroupNamer     // 可选：调查步骤按指纹查错误时写这种错误的名字；nil = 写指纹的前 8 位
}

// ErrorGroupNamer 错误指纹 → 这种错误在步骤里写的名字（errorgroups.Service 满足）；库里没有时 ok = false
type ErrorGroupNamer interface {
	ErrorGroupName(ctx context.Context, clusterID, fingerprint string) (string, bool)
}

// incidentPlanLister 挂在事件上的方案（database.ActionPlanRepository 满足）
type incidentPlanLister interface {
	List(ctx context.Context, q database.ActionPlanQuery) ([]*database.ActionPlan, error)
	Steps(ctx context.Context, planID string) ([]database.ActionPlanStep, error)
}

// planGetter 按编号取一个方案（database.ActionPlanRepository 满足）
type planGetter interface {
	Get(ctx context.Context, id string) (*database.ActionPlan, error) // 没有时 (nil, nil)
}

// incidentAnalyzer 事件的 AI 摘要与深度分析状态（实现：aiops/enricher.Enricher）
type incidentAnalyzer interface {
	Summarize(ctx context.Context, incidentID string) (*enricher.SummarizeResponse, error)
	// AnalysisStatus 正在查的那一次与它的各步（内存）
	AnalysisStatus(incidentID string) (enricher.AnalysisJob, bool)
	// LatestAnalysisFailure 最近一次没查完的深度分析（事件时间线里记下的；没有为 nil）
	LatestAnalysisFailure(ctx context.Context, incidentID string) (*aiops.InvestigationFailedDetail, error)
	// LatestBudgetSkip 最近一次因深度分析的额度用完没有自动调查（事件时间线里记下的；没有为 nil）
	LatestBudgetSkip(ctx context.Context, incidentID string) (*aiops.InvestigationSkip, error)
}

// NewAIOpsQuery 创建 AIOpsQuery
func NewAIOpsQuery(store datahub.Store, aiopsEngine aiops.Engine, aiopsAI *enricher.Enricher, aiReportRepo database.AIReportRepository) *AIOpsQuery {
	q := &AIOpsQuery{store: store, aiopsEngine: aiopsEngine, aiReportRepo: aiReportRepo}
	if aiopsAI != nil { // 不把 nil 指针装进接口（装进去就不等于 nil 了）
		q.aiopsAI = aiopsAI
	}
	return q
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

// AdminQuery 审计、指令历史、事件历史与 AI 提供商 / 模型 / 预算查询（满足 service.QueryAdmin）
type AdminQuery struct {
	eventRepo      database.ClusterEventRepository
	auditRepo      database.AuditRepository
	aiKeyRepo      database.AIKeyRepository
	aiProviderRepo database.AIProviderRepository
	aiModelRepo    database.AIProviderModelRepository
	aiBudgetRepo   database.AIRoleBudgetRepository
}

// NewAdminQuery 创建 AdminQuery
func NewAdminQuery(eventRepo database.ClusterEventRepository, auditRepo database.AuditRepository, aiKeyRepo database.AIKeyRepository, aiProviderRepo database.AIProviderRepository, aiModelRepo database.AIProviderModelRepository, aiBudgetRepo database.AIRoleBudgetRepository) *AdminQuery {
	return &AdminQuery{eventRepo: eventRepo, auditRepo: auditRepo, aiKeyRepo: aiKeyRepo, aiProviderRepo: aiProviderRepo, aiModelRepo: aiModelRepo, aiBudgetRepo: aiBudgetRepo}
}

// GitHubQuery GitHub 集成查询：App 安装信息与仓库配置（满足 service.QueryGitHub）
type GitHubQuery struct {
	githubInstallRepo database.GitHubInstallationRepository
	repoConfigRepo    database.RepoConfigRepository
}

// NewGitHubQuery 创建 GitHubQuery
func NewGitHubQuery(repos GitHubRepos) *GitHubQuery {
	return &GitHubQuery{githubInstallRepo: repos.GitHubInstall, repoConfigRepo: repos.RepoConfig}
}

// ClusterRegistryQuery 集群管理页：注册表 + 在线状态 + 认证状态（满足 service.QueryClusterRegistry）
type ClusterRegistryQuery struct {
	store             datahub.Store
	clusterRepo       ClusterRegistryReader
	clusterAuthStatus ClusterAuthStatus
	clusterProtocol   ClusterProtocolStatus
}

// NewClusterRegistryQuery 创建 ClusterRegistryQuery
func NewClusterRegistryQuery(store datahub.Store, clusterRepo ClusterRegistryReader, clusterAuthStatus ClusterAuthStatus, clusterProtocol ClusterProtocolStatus) *ClusterRegistryQuery {
	return &ClusterRegistryQuery{store: store, clusterRepo: clusterRepo, clusterAuthStatus: clusterAuthStatus, clusterProtocol: clusterProtocol}
}

// NotifyQuery 通知设置页查询：策略、发件设置、告警、送达记录、接收人、路由规则、静默、维护时段（满足 service.QueryNotify）
type NotifyQuery struct {
	notify NotifyRepos
	now    func() time.Time
}

// NewNotifyQuery 创建 NotifyQuery
func NewNotifyQuery(notify NotifyRepos, now func() time.Time) *NotifyQuery {
	return &NotifyQuery{notify: notify, now: now}
}

// ServiceAccountQuery 服务账号管理页：账号 + 令牌元数据 + 后端判定的状态；访问令牌校验的按哈希取令牌（满足 service.QueryServiceAccounts）
type ServiceAccountQuery struct {
	accounts ServiceAccountReader
	tokens   APITokenReader
	clock    func() time.Time // 不叫 now：嵌入 QueryService 后会与 NotifyQuery.now 撞名
}

// NewServiceAccountQuery 创建 ServiceAccountQuery；now 为 nil 时用 time.Now
func NewServiceAccountQuery(accounts ServiceAccountReader, tokens APITokenReader, now func() time.Time) *ServiceAccountQuery {
	if now == nil {
		now = time.Now
	}
	return &ServiceAccountQuery{accounts: accounts, tokens: tokens, clock: now}
}

// ==================== 依赖与构造 ====================

// AdminRepos 管理查询所需的 Repository 集合
// 对应 QueryAdmin 接口的所有方法所需依赖
type AdminRepos struct {
	Audit      database.AuditRepository
	Command    database.CommandHistoryRepository
	AIKey      database.AIKeyRepository
	AIProvider database.AIProviderRepository
	AIModel    database.AIProviderModelRepository
	AIBudget   database.AIRoleBudgetRepository
	AIReport   database.AIReportRepository
}

// GitHubRepos GitHub 集成所需的 Repository 集合
// 对应 QueryGitHub 接口的所有方法所需依赖
type GitHubRepos struct {
	GitHubInstall database.GitHubInstallationRepository
	RepoConfig    database.RepoConfigRepository
}

// QueryServiceDeps QueryService 全部依赖
// 严格限定：每个字段都被某个功能域小服务用到，禁止新增未使用的依赖
type QueryServiceDeps struct {
	Machines     MachineDeps                     // 不在 K8s 里的机器
	Store        datahub.Store                   // 必需
	Bus          mq.Producer                     // 必需
	EventRepo    database.ClusterEventRepository // 必需（Alert Trends）
	SLORepo      database.SLORepository          // 必需（Phase 2 新增）
	AIOpsEngine  aiops.Engine                    // 可选，nil = AIOps 查询返回空
	AIOpsAI      *enricher.Enricher              // 可选，nil = AI 增强禁用
	LogGaps      LogGapReader                    // 可选，nil = 日志新鲜度不判断流
	Clocks       ClockReader                     // 可选，nil = 不看集群的时钟差多少
	Telemetry    TelemetryGapReader              // 可选，nil = 存储还没就绪时说不出最后一条数据在什么时候
	AdminRepos   AdminRepos                      // 必需（管理查询）
	GitHubRepos  GitHubRepos                     // 必需（GitHub 集成）
	UserRepo     database.UserRepository         // 必需（用户管理）
	IdentityRepo database.UserIdentityRepository // 必需（外部身份）
	// LocalAccounts 成员页写「设没设密码、锁着没有」用
	LocalAccounts LocalAccountReader

	ClusterRepo       ClusterRegistryReader // 必需（集群管理页）
	ClusterAuthStatus ClusterAuthStatus     // 可选，nil = 认证状态一律显示为未认证
	ClusterProtocol   ClusterProtocolStatus // 可选，nil = 协议版本一律显示为不知道

	NotifyRepos NotifyRepos // 必需（通知设置页）

	ServiceAccountRepo ServiceAccountReader // 必需（服务账号管理页）
	APITokenRepo       APITokenReader       // 必需（服务账号管理页、访问令牌校验）

	About AboutDeps // 关于页：表结构版本、启动时间

	ChangeEventRepo database.ChangeEventRepository // 必需（变更时间线）
	WatchStart      watchStartReader               // 可选：从什么时候开始看各个集群

	IncidentOwnerRepo  database.IncidentOwnerRepository  // 可选（事件列表与详情的处理人），nil = 不补
	AlertConditionRepo database.AlertConditionRepository // 可选（条件开立的事件补条件名），nil = 不补
	// ConditionTargets 条件盯的对象（alertcond.Service 满足）；nil = 事件详情不带 conditionTarget
	ConditionTargets ConditionTargetDescriber
	PostmortemRepo   database.IncidentPostmortemRepository // 可选（事件列表与详情的复盘状态），nil = 不补
	DeliveryRepo     database.NotifyDeliveryRepository     // 可选（没人认领时通知发出去多久了），nil = 不补
	PodSeries        chain.PodSeriesReader                 // 可选（故障链 Pod 一环的内存曲线），nil = Pod 一环没有曲线
	ProbeSeries      chain.ProbeSeriesReader               // 可选（故障链「外部」一行的探测曲线），nil = 外部一行没有曲线
	ServiceColors    ServiceColorReader                    // 可选（页面上每个服务是第几种颜色），nil = 都是灰的
	EntryPaths       entrypath.IncidentPaths               // 可选（入口事件路径上组件的变更算有关），nil = 按原来的规则
	History          chain.HistoryReader                   // 可选（快照盖不住时间轴时的历史曲线），nil = 这些行只写「只有最近 1 小时」
	ProbeStatus      ProbeStatusReader                     // 可选（Ingress 抽屉的证书），nil = 证书都是「探测里没有」
	ProbeList        ProbeListReader                       // 可选（SLO 页各个网址从外面打不打得开），nil = 没有探测那一段
	RuntimeSeries    chain.RuntimeSeriesReader             // 可选（故障链「运行时」一行的曲线），nil = 运行时一行没有曲线
	ErrorGroups      ErrorSearchSource                     // 可选（⌘K 搜错误），nil = 不搜错误
	ErrorGroupNames  ErrorGroupNamer                       // 可选（调查步骤里按指纹查错误时写名字），nil = 写指纹的前 8 位
	ActionPlanRepo   database.ActionPlanRepository         // 可选（变更时间线里的方案执行 / 已改回），nil = 不列
	Evidence         EvidenceSources                       // 可选（故障链证据：探测、接口与语句统计、日志、剖析、容量），没接的那类环只有快照里的几节
	AIToolView       toolbase.ViewPolicy                   // 调查步骤读回的规则（内容档的保留期），与 AI 对话同一份
	Now              func() time.Time                      // 可选：「刚发布几分钟」按它算，nil = time.Now
}

// NewQueryService 创建 QueryService：按依赖构造各功能域小服务并组合
func NewQueryService(deps QueryServiceDeps) *QueryService {
	q := &QueryService{
		K8sQuery:      NewK8sQuery(deps.Store),
		OTelQuery:     NewOTelQuery(deps.Store, deps.AIOpsEngine),
		SLOQuery:      NewSLOQuery(deps.SLORepo),
		AIOpsQuery:    NewAIOpsQuery(deps.Store, deps.AIOpsEngine, deps.AIOpsAI, deps.AdminRepos.AIReport),
		OverviewQuery: NewOverviewQuery(deps.Store, deps.Bus, deps.EventRepo, deps.AdminRepos.Command),
		AdminQuery: NewAdminQuery(deps.EventRepo, deps.AdminRepos.Audit,
			deps.AdminRepos.AIKey, deps.AdminRepos.AIProvider, deps.AdminRepos.AIModel, deps.AdminRepos.AIBudget),
		GitHubQuery:          NewGitHubQuery(deps.GitHubRepos),
		UserQuery:            NewUserQuery(deps.UserRepo, deps.IdentityRepo, deps.LocalAccounts),
		ClusterRegistryQuery: NewClusterRegistryQuery(deps.Store, deps.ClusterRepo, deps.ClusterAuthStatus, deps.ClusterProtocol),
		NotifyQuery:          NewNotifyQuery(deps.NotifyRepos, nil),
		ServiceAccountQuery:  NewServiceAccountQuery(deps.ServiceAccountRepo, deps.APITokenRepo, nil),
	}
	q.MachineQuery = NewMachineQuery(deps.Store, deps.Machines)
	q.MiddlewareQuery = NewMiddlewareQuery(deps.Store, deps.AIOpsEngine)
	q.AboutQuery = NewAboutQuery(deps.Store, q.OTelQuery, deps.AdminRepos.AIProvider, deps.About)
	q.ChangeQuery = NewChangeQuery(deps.ChangeEventRepo, deps.AdminRepos.Command, deps.UserRepo)
	q.ChangeQuery.plans = deps.ActionPlanRepo
	if deps.Now != nil {
		q.ChangeQuery.clock = deps.Now
	}
	q.ChangeQuery.watch, q.AIOpsQuery.watch = deps.WatchStart, deps.WatchStart
	if deps.AdminRepos.Audit != nil {
		q.ChangeQuery.audit = deps.AdminRepos.Audit
	}
	q.AIOpsQuery.plans = deps.ActionPlanRepo
	q.AIOpsQuery.planTitles = deps.ActionPlanRepo
	q.ResourceDetailQuery = NewResourceDetailQuery(deps.Store, q.ChangeQuery)
	q.ResourceDetailQuery.probes, q.SLOQuery.probes = deps.ProbeStatus, deps.ProbeList
	q.ResourceDetailQuery.sloDomains = q.SLOQuery
	q.ServicesQuery = NewServicesQuery(deps.Store, deps.AIOpsEngine)
	q.ServicesQuery.sloTargets = q.SLOQuery
	q.ServicesQuery.releases = q.ChangeQuery
	q.ServicesQuery.colors = deps.ServiceColors
	q.HomeQuery = &HomeQuery{graph: q.ServicesQuery, nodes: q.OTelQuery, outside: q.MachineQuery}
	q.SearchQuery = NewSearchQuery(deps.Store, deps.AIOpsEngine)
	q.ConformanceQuery = NewConformanceQuery(deps.Store)
	if deps.ErrorGroups != nil {
		q.SearchQuery.SetErrorSource(deps.ErrorGroups)
	}
	q.AIOpsQuery.owners = deps.IncidentOwnerRepo
	q.AIOpsQuery.conditions = deps.AlertConditionRepo
	q.AIOpsQuery.targets = deps.ConditionTargets
	q.AIOpsQuery.postmortems = deps.PostmortemRepo
	q.AIOpsQuery.deliveries = deps.DeliveryRepo
	q.AIOpsQuery.podSeries = deps.PodSeries
	q.AIOpsQuery.probeSeries = deps.ProbeSeries
	q.AIOpsQuery.entryPaths = deps.EntryPaths
	q.AIOpsQuery.history = deps.History
	q.AIOpsQuery.runtime = deps.RuntimeSeries
	q.AIOpsQuery.changes = q.ChangeQuery
	q.AIOpsQuery.evidence = deps.Evidence
	q.AIOpsQuery.hardware = q.OTelQuery
	q.AIOpsQuery.startedAt = deps.About.StartedAt
	q.AIOpsQuery.toolView = deps.AIToolView
	q.AIOpsQuery.errorNames = deps.ErrorGroupNames
	q.OTelQuery.logGaps, q.OTelQuery.clocks, q.OTelQuery.telemetry, q.OTelQuery.disks = deps.LogGaps, deps.Clocks, deps.Telemetry, deps.Machines.Disks
	q.OTelQuery.health = deps.Machines.Health
	return q
}
