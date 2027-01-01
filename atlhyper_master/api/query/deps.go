// deps.go QueryService 要的全部依赖。

package query

import (
	"time"

	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	"AtlHyper/atlhyper_master/api/query/incidents/chain"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	resourcesquery "AtlHyper/atlhyper_master/api/query/resources"
	servicesquery "AtlHyper/atlhyper_master/api/query/services"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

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

// QueryServiceDeps QueryService 全部依赖
// 严格限定：每个字段都被某个功能域小服务用到，禁止新增未使用的依赖
type QueryServiceDeps struct {
	Machines     infraquery.MachineDeps          // 不在 K8s 里的机器
	Store        datahub.Store                   // 必需
	Bus          mq.Producer                     // 必需
	EventRepo    database.ClusterEventRepository // 必需（Alert Trends）
	SLORepo      database.SLORepository          // 必需（Phase 2 新增）
	AIOpsEngine  aiops.Engine                    // 可选，nil = AIOps 查询返回空
	AIOpsAI      *investigation.Enricher         // 可选，nil = AI 增强禁用
	LogGaps      infraquery.LogGapReader         // 可选，nil = 日志新鲜度不判断流
	Clocks       infraquery.ClockReader          // 可选，nil = 不看集群的时钟差多少
	Telemetry    infraquery.TelemetryGapReader   // 可选，nil = 存储还没就绪时说不出最后一条数据在什么时候
	AdminRepos   AdminRepos                      // 必需（管理查询）
	GitHubRepos  settingsquery.GitHubRepos       // 必需（GitHub 集成）
	UserRepo     database.UserRepository         // 必需（用户管理）
	IdentityRepo database.UserIdentityRepository // 必需（外部身份）
	// LocalAccounts 成员页写「设没设密码、锁着没有」用
	LocalAccounts settingsquery.LocalAccountReader

	ClusterRepo       settingsquery.ClusterRegistryReader // 必需（集群管理页）
	ClusterAuthStatus settingsquery.ClusterAuthStatus     // 可选，nil = 认证状态一律显示为未认证
	ClusterProtocol   settingsquery.ClusterProtocolStatus // 可选，nil = 协议版本一律显示为不知道

	NotifyRepos settingsquery.NotifyRepos // 必需（通知设置页）

	ServiceAccountRepo settingsquery.ServiceAccountReader // 必需（服务账号管理页）
	APITokenRepo       settingsquery.APITokenReader       // 必需（服务账号管理页、访问令牌校验）

	About settingsquery.AboutDeps // 关于页：表结构版本、启动时间

	ChangeEventRepo database.ChangeEventRepository  // 必需（变更时间线）
	WatchStart      incidentsquery.WatchStartReader // 可选：从什么时候开始看各个集群

	IncidentOwnerRepo  database.IncidentOwnerRepository  // 可选（事件列表与详情的处理人），nil = 不补
	AlertConditionRepo database.AlertConditionRepository // 可选（条件开立的事件补条件名），nil = 不补
	// ConditionTargets 条件盯的对象（alertcond.Service 满足）；nil = 事件详情不带 conditionTarget
	ConditionTargets incidentsquery.ConditionTargetDescriber
	PostmortemRepo   database.IncidentPostmortemRepository // 可选（事件列表与详情的复盘状态），nil = 不补
	DeliveryRepo     database.NotifyDeliveryRepository     // 可选（没人认领时通知发出去多久了），nil = 不补
	PodSeries        chain.PodSeriesReader                 // 可选（故障链 Pod 一环的内存曲线），nil = Pod 一环没有曲线
	ProbeSeries      chain.ProbeSeriesReader               // 可选（故障链「外部」一行的探测曲线），nil = 外部一行没有曲线
	ServiceColors    servicesquery.ServiceColorReader      // 可选（页面上每个服务是第几种颜色），nil = 都是灰的
	EntryPaths       entrypath.IncidentPaths               // 可选（入口事件路径上组件的变更算有关），nil = 按原来的规则
	History          chain.HistoryReader                   // 可选（快照盖不住时间轴时的历史曲线），nil = 这些行只写「只有最近 1 小时」
	ProbeStatus      resourcesquery.ProbeStatusReader      // 可选（Ingress 抽屉的证书），nil = 证书都是「探测里没有」
	ProbeList        ProbeListReader                       // 可选（SLO 页各个网址从外面打不打得开），nil = 没有探测那一段
	RuntimeSeries    chain.RuntimeSeriesReader             // 可选（故障链「运行时」一行的曲线），nil = 运行时一行没有曲线
	ErrorGroups      resourcesquery.ErrorSearchSource      // 可选（⌘K 搜错误），nil = 不搜错误
	ErrorGroupNames  incidentsquery.ErrorGroupNamer        // 可选（调查步骤里按指纹查错误时写名字），nil = 写指纹的前 8 位
	ActionPlanRepo   database.ActionPlanRepository         // 可选（变更时间线里的方案执行 / 已改回），nil = 不列
	LongHistory      LongHistoryReader                     // 可选（更长的历史：主控存着的按小时、按天），nil = 问到就报没有接上
	Evidence         incidentsquery.EvidenceSources        // 可选（故障链证据：探测、接口与语句统计、日志、剖析、容量），没接的那类环只有快照里的几节
	AIToolView       toolbase.ViewPolicy                   // 调查步骤读回的规则（内容档的保留期），与 AI 对话同一份
	Now              func() time.Time                      // 可选：「刚发布几分钟」按它算，nil = time.Now
}
