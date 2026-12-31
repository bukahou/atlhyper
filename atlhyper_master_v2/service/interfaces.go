// atlhyper_master_v2/service/interfaces.go
// Service 接口定义
// Query: 只读查询 (datahub.Store + mq.Producer 读取)
// Ops:   写入操作 (mq.Producer 写入)
package service

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// ================================================================
// 子接口（按功能域划分）
// ================================================================

// QueryK8s K8s 资源快照查询
type QueryK8s interface {
	GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error)
	// GetResourceCounts 基础设施页签与 K8s 资源左侧每类的个数；还没有快照时返回 (nil, nil)
	GetResourceCounts(ctx context.Context, clusterID string) (*model.ResourceCounts, error)
	// GetOpsPreview 写操作弹窗里的事实与提醒；类型与动作不在允许名单里返回 model.ErrPreviewNotAllowed，
	// 找不到对象返回 model.ErrPreviewTargetNotFound，还没有快照时返回 (nil, nil)
	GetOpsPreview(ctx context.Context, clusterID string, req model.OpsPreviewRequest) (*model.OpsPreview, error)
	GetPods(ctx context.Context, clusterID string, opts model.PodQueryOpts) ([]cluster.Pod, error)
	// GetNodePods 节点详情的 Pod 表（没结束的与已结束的分两组，按 sortKey 排）；还没有快照时返回 (nil, nil)
	GetNodePods(ctx context.Context, clusterID, nodeName, sortKey string) (*model.NodePods, error)
	GetDeployments(ctx context.Context, clusterID string, namespace string) ([]cluster.Deployment, error)
	GetServices(ctx context.Context, clusterID string, namespace string) ([]cluster.Service, error)
	GetIngresses(ctx context.Context, clusterID string, namespace string) ([]cluster.Ingress, error)
	GetConfigMaps(ctx context.Context, clusterID string, namespace string) ([]cluster.ConfigMap, error)
	GetSecrets(ctx context.Context, clusterID string, namespace string) ([]cluster.Secret, error)
	GetNamespaces(ctx context.Context, clusterID string) ([]cluster.Namespace, error)
	GetDaemonSets(ctx context.Context, clusterID string, namespace string) ([]cluster.DaemonSet, error)
	GetStatefulSets(ctx context.Context, clusterID string, namespace string) ([]cluster.StatefulSet, error)
	GetJobs(ctx context.Context, clusterID string, namespace string) ([]cluster.Job, error)
	GetCronJobs(ctx context.Context, clusterID string, namespace string) ([]cluster.CronJob, error)
	GetPersistentVolumes(ctx context.Context, clusterID string) ([]cluster.PersistentVolume, error)
	GetPersistentVolumeClaims(ctx context.Context, clusterID string, namespace string) ([]cluster.PersistentVolumeClaim, error)
	GetNetworkPolicies(ctx context.Context, clusterID string, namespace string) ([]cluster.NetworkPolicy, error)
	// GetHPAs 快照里的 HPA（namespace 为空 = 全部）
	GetHPAs(ctx context.Context, clusterID string, namespace string) ([]cluster.HorizontalPodAutoscaler, error)
	// GetHTTPRoutes 快照里的 HTTPRoute（namespace 为空 = 全部）
	GetHTTPRoutes(ctx context.Context, clusterID string, namespace string) ([]cluster.HTTPRoute, error)
	// GetGateways 快照里的 Gateway（namespace 为空 = 全部）；notCollected = Agent 没有读权限、这一类没采到
	GetGateways(ctx context.Context, clusterID string, namespace string) ([]cluster.Gateway, error)
	GetResourceQuotas(ctx context.Context, clusterID string, namespace string) ([]cluster.ResourceQuota, error)
	GetLimitRanges(ctx context.Context, clusterID string, namespace string) ([]cluster.LimitRange, error)
	GetServiceAccounts(ctx context.Context, clusterID string, namespace string) ([]cluster.ServiceAccount, error)
}

// QueryOTel OTel 快照/时间线查询
type QueryOTel interface {
	GetOTelSnapshot(ctx context.Context, clusterID string) (*cluster.OTelSnapshot, error)
	GetOTelTimeline(ctx context.Context, clusterID string, since time.Time) ([]cluster.OTelEntry, error)
	// GetHardwareHealth 硬件健康矩阵（阈值判定已在 Master 完成，前端只渲染）
	GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
	// ListNodeMetricsViews 节点指标 + 派生值 + 各读数等级；集群还没有快照、存储还没就绪时返回 model.ErrSnapshotNotReady
	ListNodeMetricsViews(ctx context.Context, clusterID string) ([]model.NodeMetricsView, error)
	// GetNodeDetail 单个节点 + 硬件与系统；没有快照时 model.ErrSnapshotNotReady，没有这个节点时 (nil, nil)
	GetNodeDetail(ctx context.Context, clusterID, nodeName string) (*model.NodeDetailView, error)
	// GetInfraSummary 基础设施页顶上四个数与「按命名空间」；集群还没上报时返回 model.ErrSnapshotNotReady，只是没有节点读数时那几项为空
	GetInfraSummary(ctx context.Context, clusterID string) (*model.InfraSummary, error)
	// GetSignalFreshness 各信号的数据新鲜度，用于区分「没有流量」和「采集挂了」
	GetSignalFreshness(ctx context.Context, clusterID string) (*model.FreshnessResponse, error)
	// GetOverviewSignals 总览简报用的全站数据（每分钟的全站请求量 / 错误率 / P95 等）；没有快照时 model.ErrSnapshotNotReady
	GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error)
}

// QuerySLO SLO 路由映射查询（SLO 目标只在查询层内部读：入口列表、服务详情与服务地图的目标线）
type QuerySLO interface {
	// SLO 路由映射查询（返回 model 类型，非 database 类型）
	GetSLORouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*model.SLORouteMapping, error)
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
	GetSLOAllDomains(ctx context.Context, clusterID string) ([]string, error)
}

// QueryAIOps AIOps 查询与 AI 增强
type QueryAIOps interface {
	GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error)
	// AuditTargetNames 审计「对象」一栏只记了编号的告警条件、事件与方案 → 条件名（withConditionNames 为假时不给）、事件主体与方案标题；查不到的不在结果里
	AuditTargetNames(ctx context.Context, targets []database.AuditTarget, withConditionNames bool) map[database.AuditTarget]model.AuditTargetName
	GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
	// GetAIOpsIncidentCounts 事件列表各筛选的个数（全部 / 进行中 / 已恢复 / 没人认领 / 等复盘）
	GetAIOpsIncidentCounts(ctx context.Context, clusterID string, grouped bool) (*aiops.IncidentCounts, error)
	QueryIncidentList // 列表另要的几样，见 incident_list.go
	QueryNearLimit    // 贴着上限的容器，见 near_limit.go
	GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
	// GetIncidentConditionTarget 条件开的事件：条件盯的对象（内容完整，给谁看由调用方按 traces.read 裁）；不是条件开的为 nil
	GetIncidentConditionTarget(ctx context.Context, inc *aiops.Incident) *model.ConditionTargetView
	// GetIncidentChain 一起事件的故障链（没有这起事件返回 model.ErrIncidentNotFound）
	GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error)
	// GetIncidentInvestigation 事件最近一次调查（正在查 / 结论 / 失败 / 还没查过）；各步的结果摘要按 allow（看的人现在的权限）与保留期裁剪；allow 为 nil 时一律裁
	GetIncidentInvestigation(ctx context.Context, incidentID string, allow func(permission string) bool) (*model.IncidentInvestigation, error)
	// GetLaneEvidence 故障链一环的证据（没有这起事件 model.ErrIncidentNotFound；链里没有这一环 model.ErrLaneNotFound）
	// access 调用人的权限：有 ai.analyze 时「为什么说是它」优先用调查结论；日志正文、剖析按权限给或锁住
	GetLaneEvidence(ctx context.Context, incidentID, entityKey string, now time.Time, access model.EvidenceAccess) (*model.LaneEvidence, error)
	GetAIOpsIncidentStats(ctx context.Context, clusterID string, since time.Time) (*aiops.IncidentStats, error)
	// GetIncidentsOverview 新界面事件页的汇总（四个数、最近 7 天每天几起、反复出现的主体）；loc 只用来切天。AIOps 没开时 (nil, nil)
	GetIncidentsOverview(ctx context.Context, clusterID string, loc *time.Location, now time.Time) (*model.IncidentsOverview, error)
	// GetIncidentsOverviewExcluding 同上（同一个算法），主体在 exclude 命名空间里的事件先去掉再数（给 AI 的）
	GetIncidentsOverviewExcluding(ctx context.Context, clusterID string, loc *time.Location, now time.Time, exclude []string) (*model.IncidentsOverview, error)
	SummarizeIncident(ctx context.Context, incidentID string) (*enricher.SummarizeResponse, error)
}

// QueryOverview 集群概览、Agent 状态、事件、单资源查询
type QueryOverview interface {
	ListClusters(ctx context.Context) ([]agent.ClusterInfo, error)
	GetAgentStatus(ctx context.Context, clusterID string) (*agent.AgentStatus, error)
	GetCommandStatus(ctx context.Context, commandID string) (*command.Status, error)
	GetOverview(ctx context.Context, clusterID string) (*cluster.ClusterOverview, error)
	GetEvents(ctx context.Context, clusterID string, opts model.EventQueryOpts) (events []cluster.Event, total int, err error)
	GetEventsByResource(ctx context.Context, clusterID, kind, namespace, name string) ([]cluster.Event, error)
}

// QueryAdmin 管理查询（审计日志、命令历史、事件历史、设置、AI Provider）
type QueryAdmin interface {
	// Audit
	ListAuditLogs(ctx context.Context, opts database.AuditQueryOpts) ([]*database.AuditLog, error)
	CountAuditLogs(ctx context.Context, opts database.AuditQueryOpts) (int64, error)
	// Event History
	ListEventHistory(ctx context.Context, clusterID string, opts database.EventQueryOpts) ([]*database.ClusterEvent, error)
	CountEventHistory(ctx context.Context, clusterID string) (int64, error)
	QueryAIKeys // 模型密钥（ai_keys.go）
	ListAIProviders(ctx context.Context) ([]*database.AIProvider, error)
	GetAIProviderByID(ctx context.Context, id int64) (*database.AIProvider, error)
	ListAIModels(ctx context.Context) ([]*database.AIProviderModel, error)
	// AI Role Budget
	ListAIRoleBudgets(ctx context.Context) ([]*database.AIRoleBudget, error)
}

// QueryGitHub GitHub 集成的读取能力。
//
// 独立成域（而非塞进 QueryAdmin）与 QueryOTel/QuerySLO 的划分一致：
// 按功能域拆分，让 handler 能只依赖自己用得到的那一域。
type QueryGitHub interface {
	// GetGitHubInstallation 取 GitHub App 安装信息（全局单例）
	GetGitHubInstallation(ctx context.Context) (*database.GitHubInstallation, error)
	// ListRepoConfigs 已配置的仓库列表
	ListRepoConfigs(ctx context.Context) ([]*database.RepoConfig, error)
}

// QueryClusterRegistry 集群管理页的读取能力
type QueryClusterRegistry interface {
	// ListClusterRegistry 全部行（已登记的 + 正在上报但未登记的），按集群 ID 排序
	ListClusterRegistry(ctx context.Context) ([]model.ClusterRegistryItem, error)
	// GetClusterRegistryItem 单个集群的那一行；既没登记也没上报过时返回 (nil, nil)
	GetClusterRegistryItem(ctx context.Context, clusterID string) (*model.ClusterRegistryItem, error)
}

// OpsClusterRegistry 集群注册表的写入能力。
//
// 输入不合规 → model.ErrInvalidClusterInput；集群 ID 已登记 → database.ErrClusterExists；
// 集群未登记 → database.ErrClusterNotFound
type OpsClusterRegistry interface {
	RegisterCluster(ctx context.Context, req *model.RegisterClusterRequest) error
	UpdateClusterProfile(ctx context.Context, clusterID string, req *model.UpdateClusterProfileRequest) error
	// IssueClusterToken 签发（或轮换）集群令牌；明文只在返回值里出现这一次
	IssueClusterToken(ctx context.Context, clusterID string) (*model.ClusterTokenIssued, error)
	// UnregisterCluster 删除登记，令牌随之失效；不删除该集群的历史数据
	UnregisterCluster(ctx context.Context, clusterID string) error
}

// QueryServiceAccounts 服务账号管理页与访问令牌校验的读取能力（AtlHyper 的服务账号，不是 K8s 的 ServiceAccount）
type QueryServiceAccounts interface {
	// ListServiceAccounts 全部服务账号（按账号名排序），各带令牌元数据；令牌状态与「能否签发」按当前时间判定
	ListServiceAccounts(ctx context.Context) ([]model.ServiceAccountView, error)
	// GetServiceAccount 单个服务账号；不存在（或该 id 不是服务账号）时返回 (nil, nil)
	GetServiceAccount(ctx context.Context, id int64) (*model.ServiceAccountView, error)
	// GetAPITokenByHash 按哈希取令牌（访问令牌校验用）；不存在返回 (nil, nil)
	GetAPITokenByHash(ctx context.Context, tokenHash string) (*database.APIToken, error)
}

// OpsServiceAccounts 服务账号与访问令牌的写入能力。
//
// 输入不合规 → model.ErrInvalidServiceAccountInput；账号名被占 → database.ErrUsernameTaken；
// 账号不存在 → database.ErrServiceAccountNotFound；令牌不存在 → database.ErrAPITokenNotFound；
// 未吊销的令牌已达上限 → database.ErrAPITokenLimitReached
type OpsServiceAccounts interface {
	CreateServiceAccount(ctx context.Context, req *model.CreateServiceAccountRequest) (int64, error)
	UpdateServiceAccount(ctx context.Context, id int64, req *model.UpdateServiceAccountRequest) error
	DeleteServiceAccount(ctx context.Context, id int64) error
	// IssueAPIToken 签发令牌；明文只在返回值里出现这一次。issuedBy 是签发人的用户名
	IssueAPIToken(ctx context.Context, by model.Operator, accountID int64, req *model.IssueAPITokenRequest, issuedBy string) (*model.APITokenIssued, error)
	// RevokeAPIToken 吊销（行保留，立即失效）
	RevokeAPIToken(ctx context.Context, accountID, tokenID int64) error
	// TouchAPIToken 记下令牌的最近使用时间（访问令牌校验用）
	TouchAPIToken(ctx context.Context, id int64, usedAt time.Time) error
}

// QueryNotify 通知设置页的读取能力。时间一律 RFC 3339（UTC），列表恒为非 nil；凭据不在任何返回值里
type QueryNotify interface {
	GetNotifyPolicy(ctx context.Context) (*model.NotifyPolicy, error)
	GetNotifySMTP(ctx context.Context) (*model.NotifySMTP, error)
	GetNotifyOutline(ctx context.Context) (*model.NotifyOutline, error) // 现在什么事会通知、发到哪里（照分发时用的规则算）
	ListNotifyDeliveries(ctx context.Context, opts model.NotifyDeliveryQuery) ([]model.NotifyDelivery, int, error)
	// GetNotifyDeliveryMessage 一条送达记录发出去的消息；没有这条记录时返回 (nil, nil)
	GetNotifyDeliveryMessage(ctx context.Context, id int64) (*model.NotifyDeliveryMessage, error)
	ListNotifyReceivers(ctx context.Context) ([]model.NotifyReceiver, error)
	// GetNotifyReceiver / GetNotifyRule / GetNotifySilence 不存在时返回 (nil, nil)
	GetNotifyReceiver(ctx context.Context, id int64) (*model.NotifyReceiver, error)
	ListNotifyRules(ctx context.Context) ([]model.NotifyRule, error) // 按 position 从小到大
	GetNotifyRule(ctx context.Context, id int64) (*model.NotifyRule, error)
	// ListNotifySilences state 为 pending / active / expired，空 = 全部
	ListNotifySilences(ctx context.Context, state string) ([]model.NotifySilence, error)
	GetNotifySilence(ctx context.Context, id int64) (*model.NotifySilence, error)
	// MatchNotifyRule 试匹配：这样一条告警会命中哪条规则、发给谁
	MatchNotifyRule(ctx context.Context, req *model.NotifyRuleMatchRequest) (*model.NotifyRuleMatchResult, error)
	// ListMaintenanceWindows 维护时段，带现在的状态与这一次或下一次的起止；正在进行的在前，其次还没到的、停用的、已经结束的
	ListMaintenanceWindows(ctx context.Context) ([]model.MaintenanceWindow, error)
	// GetMaintenanceWindow 不存在时返回 (nil, nil)
	GetMaintenanceWindow(ctx context.Context, id int64) (*model.MaintenanceWindow, error)
}

// OpsNotify 通知设置的写入能力。
//
// 输入不合规 → model.ErrInvalidNotifyInput；不存在 → database.ErrNotify*NotFound；
// 接收人重名 → database.ErrNotifyReceiverNameTaken；删除仍被引用的接收人 → *model.NotifyReceiverInUseError
type OpsNotify interface {
	UpdateNotifyPolicy(ctx context.Context, req *model.UpdateNotifyPolicyRequest) error
	// UpdateNotifySMTP 登录的验证码也从这里寄：by 要刚确认过是本人（*model.ReauthRequired）；由部署配置给的改不了（database.ErrNotifySMTPDeployed）
	UpdateNotifySMTP(ctx context.Context, by model.Operator, req *model.UpdateNotifySMTPRequest) error
	CreateNotifyReceiver(ctx context.Context, req *model.NotifyReceiverRequest) (int64, error)
	// UpdateNotifyReceiver 凭据留空 = 保持原值
	UpdateNotifyReceiver(ctx context.Context, id int64, req *model.NotifyReceiverRequest) error
	DeleteNotifyReceiver(ctx context.Context, id int64) error
	CreateNotifyRule(ctx context.Context, req *model.NotifyRuleRequest) (int64, error)
	UpdateNotifyRule(ctx context.Context, id int64, req *model.NotifyRuleRequest) error
	DeleteNotifyRule(ctx context.Context, id int64) error
	// ReorderNotifyRules ids 必须恰好是全部规则的一个排列，否则 database.ErrNotifyRuleOrderMismatch
	ReorderNotifyRules(ctx context.Context, ids []int64) error
	CreateNotifySilence(ctx context.Context, req *model.CreateNotifySilenceRequest, createdBy string) (int64, error)
	// ExpireNotifySilence 提前结束（还没开始的也可以）
	ExpireNotifySilence(ctx context.Context, id int64) error
	// CreateMaintenanceWindow 维护时段：输入不合规 → model.ErrInvalidMaintenanceWindow；到上限 → database.ErrMaintenanceWindowLimitReached
	CreateMaintenanceWindow(ctx context.Context, req *model.MaintenanceWindowRequest, createdBy string) (int64, error)
	// UpdateMaintenanceWindow 整体替换；与删除一样只影响之后新出的问题。不存在 → database.ErrMaintenanceWindowNotFound
	UpdateMaintenanceWindow(ctx context.Context, id int64, req *model.MaintenanceWindowRequest) error
	DeleteMaintenanceWindow(ctx context.Context, id int64) error
}

// OpsAdmin 管理写入操作（设置、AI Provider）
type OpsAdmin interface {
	OpsAIKeys // 模型密钥（ai_keys.go）
	CreateAIProvider(ctx context.Context, p *database.AIProvider) error
	UpdateAIProvider(ctx context.Context, p *database.AIProvider) error
	DeleteAIProvider(ctx context.Context, id int64) error
	UpdateAIProviderRoles(ctx context.Context, id int64, roles []string) error
	UpdateAIRoleBudget(ctx context.Context, budget *database.AIRoleBudget) error
}

// OpsGitHub GitHub 集成的写入能力。
type OpsGitHub interface {
	// UpsertGitHubInstallation 写入/更新 GitHub App 安装信息
	UpsertGitHubInstallation(ctx context.Context, inst *database.GitHubInstallation) error
	// DeleteGitHubInstallation 解除 GitHub App 安装
	DeleteGitHubInstallation(ctx context.Context) error
}

// ================================================================
// 组合接口（向后兼容，现有代码无需修改）
// ================================================================

// QueryAbout 设置 · 关于：各组件的版本与状态
type QueryAbout interface {
	// GetAbout 某一部分取不到时它显示为 unknown，不让整页失败
	GetAbout(ctx context.Context) (*model.AboutResponse, error)
}

// QueryServices 新界面的服务列表
type QueryServices interface {
	// ListServiceRows 服务列表（按影响排序，带曲线、Pod 与状态）；还没有快照时返回 (nil, nil)，没有链路数据时是空列表
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error)
	// TracedServiceNamed 按名字（链路里的服务名或 K8s Service 名）查服务时查的是链路里的哪一个；没给环境而落点认得出时补上环境，对不上时原样
	TracedServiceNamed(ctx context.Context, clusterID, namespace, name string, env *string) (tracedNamespace, tracedName string, tracedEnv *string, err error)
	// GetServiceDetail 一个服务的详情，名字给链路里的服务名或 K8s Service 名都行；还没有链路数据或链路里没有这个服务时返回 (nil, nil)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
	// GetServiceMap 依赖图（入口 / 网关与前端 / 业务 / 数据 四层）；还没有快照时返回 (nil, nil)，没有拓扑数据时是空图
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
	// GetServiceDirectory 这个集群里见过的服务的身份（应用、短名字、颜色、哪组环境）与环境清单；还没有快照时返回 (nil, nil)
	GetServiceDirectory(ctx context.Context, clusterID string) (*model.ServiceDirectoryView, error)
	// IncidentEnvGroups 每起事件属于哪一组环境（事件编号 → 组）；不分环境的不在里面
	IncidentEnvGroups(ctx context.Context, clusterID string, list []*aiops.Incident) (map[string]string, error)
	// ServicePageRef 服务页认的名字（namespace/name）：K8s Service 与链路里的服务按对应规则是同一个时给链路名，否则原样
	ServicePageRef(ctx context.Context, clusterID, ref string) string
	// ServiceUsualRanges 一个服务每项有基线的指标平时的范围（与服务详情的 ranges 同一份）；没有快照或没有基线时为空数组
	// env 为 nil = 不知道哪个环境（这一轮只有一个环境时就是它）
	ServiceUsualRanges(ctx context.Context, clusterID, namespace, name string, env *string) ([]model.ServiceMetricRange, error)
}

// QueryConformance 接入体检（Agent 自查的结果随快照来，判定在 conformance 包）
type QueryConformance interface {
	// GetServiceConformance 一个服务的体检；canSeeNames = 调用者能看链路属性（traces.read），没有时「收到了但不认识的名字」裁掉。
	// 还没有快照时返回 (nil, nil)
	GetServiceConformance(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error)
	// ListConformance 全部服务的一览（缺项多的在前）；还没有快照时返回 (nil, nil)
	ListConformance(ctx context.Context, clusterID string, env *string) (*model.ConformanceListView, error)
}

// QueryChanges 变更时间线
type QueryChanges interface {
	// ListChanges 快照比对发现的变更 + AtlHyper 下发的写指令，合并后按时间倒序
	ListChanges(ctx context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error)
	// ListChangeRows 同上，同一次发布的几个组件合成一行；offset 与 limit 按行数
	ListChangeRows(ctx context.Context, q model.ChangeListQuery) (*model.ChangeRowsResponse, error)
	// LatestChangeAt 每个对象最近一次某种变更的时间（实体键 → 时间；工作负载列表的「上次更新」用）
	LatestChangeAt(ctx context.Context, clusterID, kind string) (map[string]time.Time, error)
}

// QuerySearch ⌘K 搜索（C7）
type QuerySearch interface {
	// Search 在集群快照与最近的事件里找对象（model.ErrSearchQuery：搜索词为空或太长）。
	// canReadContent = 调用者有 traces.read：调用别人出的错按被调的路径也能搜到、结果里写出路径（model.ErrorCallView）
	Search(ctx context.Context, clusterID, text string, limit int, canReadContent bool) (*model.SearchResult, error)
}

// QueryResourceDetail 资源抽屉：单个对象的详情。对象不在快照里（或还没有快照）时返回 (nil, nil)
type QueryResourceDetail interface {
	GetDeploymentDetail(ctx context.Context, clusterID, namespace, name string) (*model.DeploymentDetail, error)
	GetStatefulSetDetail(ctx context.Context, clusterID, namespace, name string) (*model.StatefulSetDetail, error)
	GetDaemonSetDetail(ctx context.Context, clusterID, namespace, name string) (*model.DaemonSetDetail, error)
	GetJobDetail(ctx context.Context, clusterID, namespace, name string) (*model.JobDetail, error)
	GetCronJobDetail(ctx context.Context, clusterID, namespace, name string) (*model.CronJobDetail, error)
	GetPodDetail(ctx context.Context, clusterID, namespace, name string) (*model.PodDetail, error)
	GetK8sServiceDetail(ctx context.Context, clusterID, namespace, name string) (*model.K8sServiceDetail, error)
	GetIngressDetail(ctx context.Context, clusterID, namespace, name string) (*model.IngressDetail, error)
	GetNetworkPolicyDetail(ctx context.Context, clusterID, namespace, name string) (*model.NetworkPolicyDetail, error)
	GetPVDetail(ctx context.Context, clusterID, namespace, name string) (*model.PVDetail, error) // 集群级：namespace 不用
	GetPVCDetail(ctx context.Context, clusterID, namespace, name string) (*model.PVCDetail, error)
	GetConfigMapDetail(ctx context.Context, clusterID, namespace, name string) (*model.ConfigMapDetail, error)
	GetSecretDetail(ctx context.Context, clusterID, namespace, name string) (*model.SecretDetail, error)
	GetServiceAccountDetail(ctx context.Context, clusterID, namespace, name string) (*model.ServiceAccountDetail, error)
	GetResourceQuotaDetail(ctx context.Context, clusterID, namespace, name string) (*model.ResourceQuotaDetail, error)
	GetLimitRangeDetail(ctx context.Context, clusterID, namespace, name string) (*model.LimitRangeDetail, error)
	GetNamespaceDetail(ctx context.Context, clusterID, namespace, name string) (*model.NamespaceDetail, error) // 集群级：namespace 不用
}

// Query 只读查询接口
type Query interface {
	QueryK8s
	QueryResourceDetail
	QuerySearch
	QueryOTel
	QuerySLO
	QueryAIOps
	QueryOverview
	QueryAdmin
	QueryGitHub
	QueryUser
	QueryClusterRegistry
	QueryNotify
	QueryServiceAccounts
	QueryAbout
	QueryChanges
	QueryServices
	QuerySLOView
	QueryConformance
	QueryMachines
	QueryHome
	QueryMiddleware
}

// QueryMiddleware 集群里的数据库与缓存自己的状态
type QueryMiddleware interface {
	// ListMiddleware 认得出的有哪几套、各自现在怎样，有事的在前；没有时说得出是哪一种没有。
	// 还没有收到过这个集群的快照时 model.ErrSnapshotNotReady
	ListMiddleware(ctx context.Context, clusterID string) (*model.MiddlewareList, error)
}

// QueryHome 总览上的两张表
type QueryHome interface {
	// GetHomeApps 各应用（按应用与环境各一行）；还没有快照时返回 (nil, nil)，没查到时 model.ErrSnapshotNotReady
	GetHomeApps(ctx context.Context, clusterID string) (*model.HomeApps, error)
	ListMachineRows(ctx context.Context, clusterID string) (*model.MachineRows, error) // 节点页那张表：节点与外面的机器一起，有事的在前
	// GetHomeMachines K8s 节点与不在 K8s 里的机器
	GetHomeMachines(ctx context.Context, clusterID string) (*model.HomeMachines, error)
}

// QueryMachines 不在 K8s 里的机器
type QueryMachines interface {
	// ListMachines 一个集群下面的，按名字排
	ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	// GetMachine 一台的详情；没有这台时为 nil
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

// QuerySLOView SLO 入口页的组装（门面上组合 OTel 与 SLO 两个小服务）
type QuerySLOView interface {
	// GetSLODomains 入口列表；timeRange 须是预先算好的窗口（网关校验）
	GetSLODomains(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	// GetSLOPage SLO 页：入口列表加上从外面打开各个网址的结果（只有探测、没有请求的也各占一行）
	GetSLOPage(ctx context.Context, clusterID, timeRange, envGroup string) (*model.SLODomainsResponseV2, error)
	GetSLODomainHistory(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error)
	// GetSLODomainErrors 入口在查看窗口里的 5xx（与 4xx）按时间的分布（入口详情与 AI 的 query_slo 共用）
	GetSLODomainErrors(ctx context.Context, clusterID, host, timeRange string) (*model.SLODomainErrorsResponse, error)
	// GetSLOSummary 各入口按自己的目标窗口达标与否的汇总（与 GetSLODomains 的 summary 同一份，不随查看窗口变）：总览、AI 工具取它
	GetSLOSummary(ctx context.Context, clusterID string) (*model.SLOSummary, error)
}

// OpsSLO SLO 写入操作
type OpsSLO interface {
	UpsertSLOTarget(ctx context.Context, req *model.UpdateSLOTargetRequest) error
}

// Ops 写入操作接口
type Ops interface {
	OpsGitHub
	OpsUser
	CreateCommand(ctx context.Context, req *model.CreateCommandRequest) (*model.CreateCommandResponse, error)
	// ExecuteCommandSync 同步执行指令（创建 + 等待 Agent 结果）
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
	OpsAdmin
	OpsSLO
	OpsClusterRegistry
	OpsNotify
	OpsServiceAccounts
}

// Service 组合接口 (master.go 持有)
type Service interface {
	Query
	Ops
}
