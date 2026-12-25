// atlhyper_master_v2/gateway/routes.go
// API 路由统一注册
// 所有 API 在此集中管理，便于查看和维护
//
// 权限策略：
//   - 每条路由按（方法，路径）声明所需权限，权限表见 middleware/permission.go
//   - 同一路径的读与写分别声明：写方法不继承读方法的权限；没声明的方法由 ServeMux 直接 405
//   - 访客（未登录）与新注册成员同为 0 级，只能看到集群状态与形状
//   - 不需要任何主体的路由（健康检查、登录、第三方回跳）用 open 注册
package gateway

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/probes"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	adminHandler "AtlHyper/atlhyper_master_v2/gateway/handler/admin"
	aiopsHandler "AtlHyper/atlhyper_master_v2/gateway/handler/aiops"
	k8sHandler "AtlHyper/atlhyper_master_v2/gateway/handler/k8s"
	observeHandler "AtlHyper/atlhyper_master_v2/gateway/handler/observe"
	settingsHandler "AtlHyper/atlhyper_master_v2/gateway/handler/settings"
	sloHandler "AtlHyper/atlhyper_master_v2/gateway/handler/slo"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/releasecompare"
	"AtlHyper/model_v3/cluster"
)

// 权限常量别名，让路由表读起来像一张表
type perm = middleware.Permission

const (
	pClusterRead    = middleware.PermClusterRead
	pEventsRead     = middleware.PermEventsRead
	pMetricsRead    = middleware.PermMetricsRead
	pSLORead        = middleware.PermSLORead
	pAPMSummaryRead = middleware.PermAPMSummaryRead
	pLogsStatsRead  = middleware.PermLogsStatsRead
	pAIOpsRead      = middleware.PermAIOpsRead

	pLogsRead             = middleware.PermLogsRead
	pTracesRead           = middleware.PermTracesRead
	pCodeRead             = middleware.PermCodeRead
	pCapacityRefresh      = middleware.PermCapacityRefresh
	pCommandsRead         = middleware.PermCommandsRead
	pGitHubStatusRead     = middleware.PermGitHubStatusRead
	pAIChat               = middleware.PermAIChat
	pProfilesRead         = middleware.PermProfilesRead
	pAIConversationDelete = middleware.PermAIConversationDelete

	pSecretRead     = middleware.PermSecretRead
	pPodLogsRead    = middleware.PermPodLogsRead
	pClusterOperate = middleware.PermClusterOperate
	pAuditRead      = middleware.PermAuditRead
	pNotifyManage   = middleware.PermNotifyManage
	pSLOManage      = middleware.PermSLOManage
	pAIAnalyze      = middleware.PermAIAnalyze
	pIncidentManage = middleware.PermIncidentManage
	pGenAIContent   = middleware.PermGenAIContentRead
	pAISettingsRead = middleware.PermAISettingsRead

	pUserManage      = middleware.PermUserManage
	pAISettingsWrite = middleware.PermAISettingsWrite
	pGitHubManage    = middleware.PermGitHubManage
	pClustersManage  = middleware.PermClustersManage
)

// 方法别名，同上
const (
	mGet    = http.MethodGet // ServeMux 的 GET 模式同时匹配 HEAD
	mPost   = http.MethodPost
	mPut    = http.MethodPut
	mDelete = http.MethodDelete
)

// registerRoutes 注册所有路由
func (r *Router) registerRoutes() {
	r.agentLimit = middleware.RateLimitByCaller(agentQueryRatePerMinute, config.GlobalConfig.Server.ClientIPHeader)

	// 创建 Handlers — 顶层 (package handler)
	clusterH := handler.NewClusterHandler(r.service)
	eventH := handler.NewEventHandler(r.service)
	opsH := handler.NewOpsHandler(r.service, r.service)

	// 创建 Handlers — K8s 资源 (package k8s)
	podH := k8sHandler.NewPodHandler(r.service)
	deploymentH := k8sHandler.NewDeploymentHandler(r.service)
	daemonsetH := k8sHandler.NewDaemonSetHandler(r.service)
	statefulsetH := k8sHandler.NewStatefulSetHandler(r.service)
	serviceH := k8sHandler.NewServiceHandler(r.service)
	ingressH := k8sHandler.NewIngressHandler(r.service)
	configmapH := k8sHandler.NewConfigMapHandler(r.service)
	secretH := k8sHandler.NewSecretHandler(r.service)
	namespaceH := k8sHandler.NewNamespaceHandler(r.service)
	jobH := k8sHandler.NewJobHandler(r.service)
	cronjobH := k8sHandler.NewCronJobHandler(r.service)
	pvH := k8sHandler.NewPVHandler(r.service)
	pvcH := k8sHandler.NewPVCHandler(r.service)
	networkPolicyH := k8sHandler.NewNetworkPolicyHandler(r.service)
	hpaH := k8sHandler.NewHPAHandler(r.service)
	httpRouteH := k8sHandler.NewHTTPRouteHandler(r.service)
	gatewayH := k8sHandler.NewGatewayHandler(r.service)
	resourceQuotaH := k8sHandler.NewResourceQuotaHandler(r.service)
	limitRangeH := k8sHandler.NewLimitRangeHandler(r.service)
	serviceAccountH := k8sHandler.NewServiceAccountHandler(r.service)

	// 创建 Handlers — 可观测性 (package observe)
	nodeMetricsH := observeHandler.NewNodeMetricsHandler(r.service, r.service, r.service)
	observeH := observeHandler.NewObserveHandler(r.service, r.service)
	if r.agentQueries != nil {
		observeH.ShareQueries(r.agentQueries)
	}
	observeH.SetOwnAITools(r.ownAITools)

	// 创建 Handlers — SLO (package slo)
	sloH := sloHandler.NewSLOHandler(r.service, r.service)

	// 创建 Handlers — AIOps (package aiops)
	aiopsIncidentH := aiopsHandler.NewAIOpsIncidentHandler(r.service)
	aiopsAIH := aiopsHandler.NewAIOpsAIHandler(r.service)
	if r.analyzeTrigger != nil {
		aiopsAIH.SetAnalyzeTrigger(r.analyzeTrigger)
	}

	// 创建 Handlers — 管理 (package admin)
	userH := adminHandler.NewUserHandler(r.service, r.service, r.sessions)
	sessionH := handler.NewSessionHandler(r.sessions)
	commandH := adminHandler.NewCommandHandler(r.service)
	notifyH := adminHandler.NewNotifyHandler(r.service, r.service)
	if r.notifyTester != nil {
		notifyH.SetTester(r.notifyTester)
	}
	aiProviderH := adminHandler.NewAIProviderHandler(r.service)
	auditH := adminHandler.NewAuditHandler(r.service, r.auditRetention)
	clusterRegistryH := adminHandler.NewClusterRegistryHandler(r.service, r.service)
	serviceAccountAdminH := adminHandler.NewServiceAccountHandler(r.service, r.service)

	authMeH := handler.NewAuthMeHandler(r.service)

	// ================================================================
	// 无需主体
	// ================================================================
	r.open(mGet, "/health", r.healthCheck)
	r.open(mGet, "/api/v2/auth/me", authMeH.Get)
	r.open(mGet, "/api/v2/auth/permissions", handler.GetPermissionTable)
	r.openAudited(mPost, "/api/v2/user/login", "login", "user", loginLimited(userH.Login)) // 记录成功 / 失败的登录尝试
	// 登录的续期与退出：凭 Cookie 里的刷新令牌（路径只限这两个）。续期只在认出刷新令牌被重复使用时记审计，
	// 退出只在确实作废了一条会话时记（不带会话的请求不写审计）；
	// 不按登录的次数限（刷新令牌是 256 位随机数，没有可猜的；每次打开页面都要续一次），照全站的上限
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/refresh", "revoke", "session", sessionH.Refresh)
	r.openAuditedOnDemand(mPost, "/api/v2/auth/session/logout", "logout", "user", sessionH.Logout)

	// 外部身份登录（OIDC）：providers 恒注册（未启用时返回空列表，登录框据此隐藏按钮）。
	// 按模块条件注册的组（这里、AI 对话、GitHub）在 FullRouteTable 与测试路由器里都要打开，否则规格与权限守卫看不到
	r.open(mGet, "/api/v2/auth/providers", r.oidc.Providers)
	if r.oidc != nil {
		r.open(mGet, "/api/v2/auth/oidc/start", loginLimited(r.oidc.Start))
		r.openAudited(mGet, "/api/v2/auth/oidc/callback", "login", "user", loginLimited(r.oidc.Callback))
	}

	// ================================================================
	// 0 级：集群状态与形状（访客 = 成员）
	// ================================================================
	for pattern, h := range map[string]http.HandlerFunc{
		"/api/v2/clusters": clusterH.List,
		// 资源列表
		"/api/v2/pods":             podH.List,
		"/api/v2/pods/on-node":     podH.OnNode, // 节点详情的 Pod 表
		"/api/v2/deployments":      deploymentH.List,
		"/api/v2/daemonsets":       daemonsetH.List,
		"/api/v2/statefulsets":     statefulsetH.List,
		"/api/v2/services":         serviceH.List,
		"/api/v2/ingresses":        ingressH.List,
		"/api/v2/jobs":             jobH.List,
		"/api/v2/cronjobs":         cronjobH.List,
		"/api/v2/pvs":              pvH.List,
		"/api/v2/pvcs":             pvcH.List,
		"/api/v2/network-policies": networkPolicyH.List,
		"/api/v2/hpas":             hpaH.List,
		"/api/v2/httproutes":       httpRouteH.List,
		"/api/v2/gateways":         gatewayH.List,
		"/api/v2/resource-quotas":  resourceQuotaH.List,
		"/api/v2/limit-ranges":     limitRangeH.List,
		"/api/v2/service-accounts": serviceAccountH.List,
		"/api/v2/configmaps":       configmapH.List, // 仅列表（名字与键数），详情见 2 级
		"/api/v2/namespaces":       namespaceH.List,
		// 资源抽屉：单个对象的详情（各类一个接口）
		"/api/v2/deployments/detail":      k8sHandler.DetailHandler(r.service, true, cluster.StaleKindDeployments, r.service.GetDeploymentDetail),
		"/api/v2/statefulsets/detail":     k8sHandler.DetailHandler(r.service, true, cluster.StaleKindStatefulSets, r.service.GetStatefulSetDetail),
		"/api/v2/daemonsets/detail":       k8sHandler.DetailHandler(r.service, true, cluster.StaleKindDaemonSets, r.service.GetDaemonSetDetail),
		"/api/v2/jobs/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindJobs, r.service.GetJobDetail),
		"/api/v2/cronjobs/detail":         k8sHandler.DetailHandler(r.service, true, cluster.StaleKindCronJobs, r.service.GetCronJobDetail),
		"/api/v2/pods/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindPods, r.service.GetPodDetail),
		"/api/v2/services/detail":         k8sHandler.DetailHandler(r.service, true, cluster.StaleKindServices, r.service.GetK8sServiceDetail),
		"/api/v2/ingresses/detail":        k8sHandler.DetailHandler(r.service, true, cluster.StaleKindIngresses, r.service.GetIngressDetail),
		"/api/v2/network-policies/detail": k8sHandler.DetailHandler(r.service, true, cluster.StaleKindNetworkPolicies, r.service.GetNetworkPolicyDetail),
		"/api/v2/pvs/detail":              k8sHandler.DetailHandler(r.service, false, cluster.StaleKindPersistentVolumes, r.service.GetPVDetail),
		"/api/v2/pvcs/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindPersistentVolumeClaims, r.service.GetPVCDetail),
		"/api/v2/configmaps/detail":       k8sHandler.DetailHandler(r.service, true, cluster.StaleKindConfigMaps, r.service.GetConfigMapDetail), // 键与谁在用；内容另走 2 级
		"/api/v2/service-accounts/detail": k8sHandler.DetailHandler(r.service, true, cluster.StaleKindServiceAccounts, r.service.GetServiceAccountDetail),
		"/api/v2/resource-quotas/detail":  k8sHandler.DetailHandler(r.service, true, cluster.StaleKindResourceQuotas, r.service.GetResourceQuotaDetail),
		"/api/v2/limit-ranges/detail":     k8sHandler.DetailHandler(r.service, true, cluster.StaleKindLimitRanges, r.service.GetLimitRangeDetail),
		"/api/v2/namespaces/detail":       k8sHandler.DetailHandler(r.service, false, cluster.StaleKindNamespaces, r.service.GetNamespaceDetail),
	} {
		// 统一套 env 字面值裁剪：无 workload.env.read 时剥掉任意层级 envs[].value
		r.route(mGet, pClusterRead, pattern, middleware.RedactEnvValues(middleware.PermWorkloadEnvRead, h))
	}

	r.route(mGet, pEventsRead, "/api/v2/events", eventH.List)
	r.route(mGet, pEventsRead, "/api/v2/events/by-resource", eventH.ListByResource)

	capacityH := handler.NewCapacityHandler(r.capacity)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/forecasts", capacityH.Forecasts)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/forecasts/{key}", capacityH.ForecastDetail)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/rightsizing", capacityH.Rightsizing)
	r.agentRoute(mPost, pCapacityRefresh, "/api/v2/capacity/forecasts/{key}/refresh", capacityH.RefreshForecast)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan", "create", "action_plan", capacityH.ProposePlan)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/node-metrics/{name}/history", nodeMetricsH.History)
	r.route(mGet, pMetricsRead, "/api/v2/observe/freshness", observeH.Freshness)
	r.route(mGet, pMetricsRead, "/api/v2/observe/platform", handler.NewPlatformHandler(r.platform).Health)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/summary", observeH.MetricsSummary)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/nodes", observeH.MetricsNodes)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/nodes/{name}", observeH.MetricsNodeDetail)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/hardware", observeH.MetricsHardware)
	podSeriesH := handler.NewPodSeriesHandler(r.podMetrics)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/observe/metrics/pods/{namespace}/{name}/series", podSeriesH.Pod)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series", podSeriesH.Workload)

	r.route(mGet, pSLORead, "/api/v2/slo/domains/v2", sloH.DomainsV2) // V2: 按真实域名
	r.route(mGet, pSLORead, "/api/v2/slo/domains/history", sloH.DomainHistory)
	r.route(mGet, pSLORead, "/api/v2/slo/domains/errors", sloH.DomainErrors)
	r.route(mGet, pSLORead, "/api/v2/slo/domains/latency", sloH.LatencyDistribution)

	probesH := handler.NewProbesHandler(r.probes)
	r.agentRoute(mGet, pSLORead, "/api/v2/probes", probesH.List)
	r.route(mGet, pSLORead, "/api/v2/probes/config", probesH.Config)
	r.agentRoute(mGet, pSLORead, "/api/v2/probes/{host}/series", probesH.Series)
	r.routeAudited(mPut, pSLOManage, "/api/v2/probes/config/{host}", "update", database.AuditResourceProbeTarget, probesH.SetConfig)

	servicesH := handler.NewServicesHandler(r.service, observeH) // 顶栏选了别的时间窗时按窗口现查（与链路页同一套）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services", handler.WithFromTo(servicesH.List))
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/map", handler.WithFromTo(servicesH.Map))
	// 配置页签给环境变量：字面值按 workload.env.read 裁剪（与资源抽屉同一个中间件）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}", middleware.RedactEnvValues(middleware.PermWorkloadEnvRead, handler.WithFromTo(servicesH.Detail)))
	// 服务详情图上的发布标记与前后对比（按时间窗现查服务统计，与上面同一条查询通道与缓存）
	releasesH := handler.NewServiceReleasesHandler(releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: r.service, Changes: r.service, APM: observeH.APMQuerier()}))
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}/releases", handler.WithFromTo(releasesH.List))
	// 接入体检：报了 / 缺了是约定名（0 级）；「收到了但不认识的名字」与链路属性同级（traces.read），在 handler 里裁剪
	conformanceH := handler.NewConformanceHandler(r.service, r.conformanceRecheck)
	r.route(mGet, pAPMSummaryRead, "/api/v2/observe/services/{namespace}/{name}/conformance", conformanceH.Service)
	r.agentRoute(mPost, pTracesRead, "/api/v2/observe/services/{namespace}/{name}/conformance/recheck", conformanceH.Recheck)
	r.route(mGet, pAPMSummaryRead, "/api/v2/observe/conformance", conformanceH.List)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/traces/services/{name}/series", observeH.APMServiceSeries)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/traces/overview", handler.WithFromTo(observeH.TracesOverview))
	// AI 应用（S5）：汇总是聚合（0 级）；单次调用的步骤与 token 是链路内容（1 级）；提示词和回答要 genai.content.read 并记审计
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/genai/uses", observeH.GenAIUses)
	// 服务的运行时（S2）：服务自己上报的运行时指标，聚合值（0 级）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/runtime/{namespace}/{service}", observeH.ServiceRuntime)

	r.route(mGet, pLogsStatsRead, "/api/v2/observe/logs/summary", observeH.LogsSummary)
	r.agentRoute(mGet, pLogsStatsRead, "/api/v2/observe/logs/histogram", handler.WithFromTo(observeH.LogsHistogram))

	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents", aiopsIncidentH.List)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/stats", aiopsIncidentH.Stats)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/overview", aiopsIncidentH.Overview)
	r.agentRoute(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}/chain", aiopsIncidentH.Chain)
	r.agentRoute(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}/evidence", aiopsIncidentH.Evidence)
	r.route(mGet, middleware.Permission(model.InvestigationPermission), "/api/v2/aiops/incidents/{id}/investigation", aiopsIncidentH.Investigation)

	// 方案（A1）：看要能看到操作人（PermOperatorsRead）；批准、只要方案要 cluster.operate 并审计
	plansH := handler.NewPlansHandler(r.planner)
	r.route(mGet, handler.PermOperatorsRead, "/api/v2/plans", plansH.List)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans", "create", "action_plan", plansH.Create)
	r.route(mGet, handler.PermOperatorsRead, "/api/v2/plans/{id}", plansH.Get)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/approve", "execute", "action_plan", plansH.Approve)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/keep", "update", "action_plan", plansH.Keep)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/withdraw", "update", "action_plan", plansH.Withdraw)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/verify", "update", "action_plan", plansH.Verify)

	// 事件的处理人（A3）：认领、转交、放手要 incident.manage 并审计
	ownerH := handler.NewIncidentOwnerHandler(r.incidentFlow)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/claim", "update", "incident_owner", ownerH.Claim)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/handoff", "update", "incident_owner", ownerH.Handoff)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/release", "update", "incident_owner", ownerH.Release)
	r.route(mGet, pIncidentManage, "/api/v2/users/assignable", ownerH.Assignable)

	// 「就当新的平时」与撤回：与处理事件同一个权限，都记审计
	newUsualH := handler.NewIncidentNewUsualHandler(r.newUsuals)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/new-usual", "create", "incident_new_usual", newUsualH.Accept)
	r.routeAudited(mDelete, pIncidentManage, "/api/v2/aiops/incidents/{id}/new-usual", "delete", "incident_new_usual", newUsualH.Undo)

	// 复盘（A4）：读写要 incident.manage；起草要用大模型，要 ai.analyze（同为运维档）
	pmH := handler.NewPostmortemHandler(r.postmortems)
	r.route(mGet, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem", pmH.Get)
	r.routeAudited(mPut, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem", "update", "incident_postmortem", pmH.Update)
	r.routeAudited(mPost, pAIAnalyze, "/api/v2/aiops/incidents/{id}/postmortem/draft", "create", "incident_postmortem", pmH.Draft)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem/confirm", "update", "incident_postmortem", pmH.Confirm)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem/skip", "update", "incident_postmortem", pmH.Skip)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}", aiopsIncidentH.Detail)

	// ================================================================
	// 1 级：内容级数据
	// ================================================================
	r.agentRoute(mPost, pLogsRead, "/api/v2/observe/logs/query", observeH.LogsQuery) // 查询条件放请求体

	r.agentRoute(mGet, pTracesRead, "/api/v2/genai/calls", observeH.GenAICalls)
	r.agentRoute(mGet, pTracesRead, "/api/v2/genai/calls/{traceId}/{spanId}", observeH.GenAICall)
	r.routeAudited(mGet, pGenAIContent, "/api/v2/genai/calls/{traceId}/{spanId}/content", "read", "genai_content", observeH.GenAIContent)
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces", handler.WithFromTo(observeH.TracesList))
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces/{id}", observeH.TracesDetail)
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces/correlations", handler.WithFromTo(observeH.TracesCorrelations)) // 返回属性值

	r.route(mGet, pCommandsRead, "/api/v2/commands/{id}", commandH.GetStatus)

	// AI 对话（SSE 流式响应的 WriteTimeout 在 handler 内处理；删除会话另有自己的权限）
	if r.aiService != nil {
		aiH := aiopsHandler.NewAIHandler(r.aiService, r.conversationRetention)
		r.route(mGet, pAIChat, "/api/v2/ai/conversations", aiH.Conversations)
		r.route(mPost, pAIChat, "/api/v2/ai/conversations", aiH.Conversations)
		r.route(mGet, pAIChat, "/api/v2/ai/conversations/{id}/messages", aiH.ConversationMessages)
		r.routeAudited(mDelete, pAIConversationDelete, "/api/v2/ai/conversations/{id}", "delete", "ai_conversation", aiH.DeleteConversation)
		r.route(mPost, pAIChat, "/api/v2/ai/chat", aiH.Chat)
	}

	// ================================================================
	// 2 级：凭据与写操作（写与敏感读一律审计，含权限不足的失败尝试）
	// ================================================================
	r.route(mGet, pSecretRead, "/api/v2/secrets", secretH.List)
	r.route(mGet, pSecretRead, "/api/v2/secrets/detail", k8sHandler.DetailHandler(r.service, true, cluster.StaleKindSecrets, r.service.GetSecretDetail)) // 同 Secret 清单：2 级
	r.routeAudited(mPost, pSecretRead, "/api/v2/ops/configmaps/data", "read", "configmap", opsH.ConfigMapData)
	r.routeAudited(mPost, pSecretRead, "/api/v2/ops/secrets/data", "read", "secret", opsH.SecretData)

	r.routeAudited(mPost, pPodLogsRead, "/api/v2/ops/pods/logs", "read", "pod", opsH.PodLogs)

	r.route(mGet, pClusterOperate, "/api/v2/ops/preview", handler.NewOpsPreviewHandler(r.service).Get) // 只读：弹窗里的事实与提醒
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/pods/restart", "execute", "pod", opsH.PodRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/scale", "execute", "deployment", opsH.DeploymentScale)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/restart", "execute", "deployment", opsH.DeploymentRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/statefulsets/restart", "execute", "statefulset", opsH.StatefulSetRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/daemonsets/restart", "execute", "daemonset", opsH.DaemonSetRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/image", "execute", "deployment", opsH.DeploymentImage)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/nodes/cordon", "execute", "node", opsH.NodeCordon)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/nodes/uncordon", "execute", "node", opsH.NodeUncordon)

	r.route(mGet, pAuditRead, "/api/v2/audit/logs", auditH.List)
	// 关于页：组件的确切版本对攻击者有用，和审计同一档（2 级）
	r.route(mGet, pAuditRead, "/api/v2/about", handler.NewAboutHandler(r.service).Get)
	r.route(mGet, pClusterRead, "/api/v2/changes", handler.NewChangesHandler(r.service).List)
	r.route(mGet, pClusterRead, "/api/v2/resources/counts", handler.NewResourceCountsHandler(r.service).Get)

	// 每页顶上那句结论：每个 scope 一条路由，权限与那一页的主体数据相同
	insightH := handler.NewInsightHandler(insight.NewInsightService(insight.Sources{Infra: r.service, Resource: r.service, Services: r.service, Incidents: r.service, SLO: r.service, Trace: observeH, Capacity: r.capacity, Errors: r.errorGroups, Probes: probeListSource(r.probes)}), observeH)
	r.route(mGet, pClusterRead, "/api/v2/overview/brief", handler.NewOverviewBriefHandler(insight.NewBriefer(r.service)).Brief)
	r.route(mGet, pClusterRead, "/api/v2/search", handler.NewSearchHandler(r.service).Search)
	for _, ir := range []struct {
		scope string
		perm  perm
	}{
		{insight.ScopeInfra, pMetricsRead},
		{insight.ScopeNode, pMetricsRead},
		{insight.ScopeResource, pClusterRead},
		{insight.ScopeServices, pAPMSummaryRead},
		{insight.ScopeService, pAPMSummaryRead},
		{insight.ScopeMap, pAPMSummaryRead},
		{insight.ScopeLogs, pLogsStatsRead},
		{insight.ScopeTraces, pAPMSummaryRead},
		{insight.ScopeSLO, pSLORead},
		{insight.ScopeSLODomain, pSLORead},
		{insight.ScopeIncidents, pAIOpsRead},
		{insight.ScopeTrace, pTracesRead},
		{insight.ScopeCapacity, pMetricsRead},
		{insight.ScopeErrors, pAPMSummaryRead},
	} {
		r.route(mGet, ir.perm, "/api/v2/insights/"+ir.scope, insightH.ForScope(ir.scope))
	}

	// 通知设置：策略、当前告警、送达记录、接收人、路由规则、静默（读写同一权限；非 GET 一律审计）
	r.route(mGet, pNotifyManage, "/api/v2/notify/policy", notifyH.GetPolicy)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/policy", "update", "notify_policy", notifyH.UpdatePolicy)
	conditionsH := handler.NewConditionsHandler(r.conditions)
	r.route(mGet, pNotifyManage, "/api/v2/notify/conditions", conditionsH.List)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/conditions", "create", database.AuditResourceAlertCondition, conditionsH.Create)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/conditions/preview", "preview", database.AuditResourceAlertCondition, conditionsH.Preview)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/conditions/{id}", "update", database.AuditResourceAlertCondition, conditionsH.Update)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/conditions/{id}", "delete", database.AuditResourceAlertCondition, conditionsH.Delete)
	profilesH := handler.NewProfilesHandler(r.profiles)
	r.route(mGet, pAPMSummaryRead, "/api/v2/profiles/targets", profilesH.Targets)
	r.route(mGet, pProfilesRead, "/api/v2/profiles", profilesH.List)
	r.route(mGet, pProfilesRead, "/api/v2/profiles/{id}", profilesH.Get)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/profiles", "create", "profile", profilesH.Capture)
	detectorsH := handler.NewDetectorsHandler(r.detectors)
	r.route(mGet, pNotifyManage, "/api/v2/notify/detectors", detectorsH.List)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/detectors/{key}", "update", database.AuditResourceDetector, detectorsH.Update)
	errorGroupsH := handler.NewErrorGroupsHandler(r.errorGroups)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/errors", errorGroupsH.List)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/errors/{fingerprint}", errorGroupsH.Detail)
	codeChangesH := handler.NewCodeChangesHandler(r.codeChanges)
	r.route(mGet, pCodeRead, "/api/v2/code/changes", codeChangesH.Changes)
	codeSourcesH := handler.NewCodeSourcesHandler(r.codeSources)
	r.route(mGet, pCodeRead, "/api/v2/code/sources", codeSourcesH.List)
	r.route(mGet, pCodeRead, "/api/v2/code/sources/{namespace}/{name}", codeSourcesH.Detail)
	r.routeAudited(mPut, pGitHubManage, "/api/v2/code/registrations", "update", database.AuditResourceCodeRegistration, codeSourcesH.Register)
	r.routeAudited(mDelete, pGitHubManage, "/api/v2/code/registrations/{namespace}/{name}", "delete", database.AuditResourceCodeRegistration, codeSourcesH.Unregister)
	codeLocateH := handler.NewCodeLocateHandler(r.codeLocate)
	r.agentRoute(mGet, pCodeRead, "/api/v2/errors/{fingerprint}/code", codeLocateH.ErrorCode)
	r.routeAuditedOnDemand(mGet, pCodeRead, "/api/v2/code/snippet", "read", database.AuditResourceCodeSnippet, codeLocateH.Snippet)
	r.routeAuditedOnDemand(mGet, pCodeRead, "/api/v2/code/commits/{sha}", "read", database.AuditResourceCodeCommit, codeLocateH.Commit)
	r.route(mGet, pCodeRead, "/api/v2/code/history", codeLocateH.History)
	codeFixesH := handler.NewCodeFixesHandler(r.service, r.codeLocate)
	r.routeAuditedOnDemand(mGet, middleware.Permission(model.InvestigationPermission), "/api/v2/aiops/incidents/{id}/code-fixes", "read", database.AuditResourceCodeSnippet, codeFixesH.List)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/errors/{fingerprint}/known", "update", "error_group", errorGroupsH.MarkKnown)
	r.route(mGet, pNotifyManage, "/api/v2/notify/deliveries", notifyH.ListDeliveries)
	r.route(mGet, pNotifyManage, "/api/v2/notify/deliveries/{id}/message", notifyH.GetDeliveryMessage)
	r.route(mGet, pNotifyManage, "/api/v2/notify/smtp", notifyH.GetSMTP)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/smtp", "update", "notify_smtp", notifyH.UpdateSMTP)
	r.route(mGet, pNotifyManage, "/api/v2/notify/receivers", notifyH.ListReceivers)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/receivers", "create", "notify_receiver", notifyH.CreateReceiver)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/receivers/{id}", "update", "notify_receiver", notifyH.UpdateReceiver)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/receivers/{id}", "delete", "notify_receiver", notifyH.DeleteReceiver)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/receivers/{id}/test", "execute", "notify_test", notifyH.TestReceiver)
	r.route(mGet, pNotifyManage, "/api/v2/notify/rules", notifyH.ListRules)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/rules", "create", "notify_rule", notifyH.CreateRule)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/rules/order", "update", "notify_rule_order", notifyH.ReorderRules)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/rules/match", "read", "notify_rule_match", notifyH.MatchRule)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/notify/rules/{id}", "update", "notify_rule", notifyH.UpdateRule)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/notify/rules/{id}", "delete", "notify_rule", notifyH.DeleteRule)
	r.route(mGet, pNotifyManage, "/api/v2/notify/silences", notifyH.ListSilences)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/silences", "create", "notify_silence", notifyH.CreateSilence)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/notify/silences/{id}/expire", "update", "notify_silence", notifyH.ExpireSilence)
	// 维护时段：里面新出的问题按计划内的中断记
	maintenanceH := adminHandler.NewMaintenanceWindowHandler(r.service, r.service)
	r.route(mGet, pNotifyManage, "/api/v2/maintenance-windows", maintenanceH.List)
	r.routeAudited(mPost, pNotifyManage, "/api/v2/maintenance-windows", "create", "maintenance_window", maintenanceH.Create)
	r.routeAudited(mPut, pNotifyManage, "/api/v2/maintenance-windows/{id}", "update", "maintenance_window", maintenanceH.Update)
	r.routeAudited(mDelete, pNotifyManage, "/api/v2/maintenance-windows/{id}", "delete", "maintenance_window", maintenanceH.Delete)

	r.routeAudited(mPut, pSLOManage, "/api/v2/slo/targets", "update", database.AuditResourceSLOTarget, sloH.UpdateTarget)

	// AIOps AI 增强（有 LLM 调用成本）
	r.routeAudited(mPost, pAIAnalyze, "/api/v2/aiops/ai/analyze", "execute", "ai_analysis", aiopsAIH.AnalyzeHandler)

	r.route(mGet, pAISettingsRead, "/api/v2/ai/providers", aiProviderH.ProvidersHandler)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/budgets", aiProviderH.BudgetsHandler)
	autonomyH := handler.NewAutonomyHandler(r.autonomy)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/autonomy", autonomyH.Get)
	writingH := handler.NewWritingLanguageHandler(r.writing)
	r.route(mGet, pAISettingsRead, "/api/v2/ai/writing-language", writingH.Get)

	// ================================================================
	// 3 级：系统配置（写一律审计）
	// ================================================================
	r.route(mGet, pUserManage, "/api/v2/user/list", userH.List)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/register", "create", "user", userH.Register)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-role", "update", "user", userH.UpdateRole)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/update-status", "update", "user", userH.UpdateStatus)
	r.routeAudited(mPost, pUserManage, "/api/v2/user/delete", "delete", "user", userH.Delete)

	// 服务账号与访问令牌（与用户管理同一权限）。路径参数 {id}、{tokenId} 由 handler 用 PathValue 取出；
	// 签发令牌的响应体带明文，审计只记请求体与状态码，不记响应体
	r.route(mGet, pUserManage, "/api/v2/admin/service-accounts", serviceAccountAdminH.List)
	r.routeAudited(mPost, pUserManage, "/api/v2/admin/service-accounts", "create", "service_account", serviceAccountAdminH.Create)
	r.routeAudited(mPut, pUserManage, "/api/v2/admin/service-accounts/{id}", "update", "service_account", serviceAccountAdminH.Update)
	r.routeAudited(mDelete, pUserManage, "/api/v2/admin/service-accounts/{id}", "delete", "service_account", serviceAccountAdminH.Delete)
	r.routeAudited(mPost, pUserManage, "/api/v2/admin/service-accounts/{id}/tokens", "create", "api_token", serviceAccountAdminH.IssueToken)
	r.routeAudited(mDelete, pUserManage, "/api/v2/admin/service-accounts/{id}/tokens/{tokenId}", "revoke", "api_token", serviceAccountAdminH.RevokeToken)

	r.routeAudited(mPost, pAISettingsWrite, "/api/v2/ai/providers", "create", "ai_provider", aiProviderH.ProvidersHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/autonomy", "update", database.AuditResourceAIAutonomy, autonomyH.Put)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/writing-language", "update", database.AuditResourceAIWritingLanguage, writingH.Put)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/providers/{id}", "update", "ai_provider", aiProviderH.ProviderHandler)
	r.routeAudited(mDelete, pAISettingsWrite, "/api/v2/ai/providers/{id}", "delete", "ai_provider", aiProviderH.ProviderHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/providers/{id}/roles", "update", "ai_provider", aiProviderH.ProviderRolesHandler)
	r.routeAudited(mPut, pAISettingsWrite, "/api/v2/ai/budgets/{role}", "update", "ai_budget", aiProviderH.BudgetHandler)

	// 集群注册表与 Agent 令牌。路径参数 {clusterId} 由 handler 用 PathValue 取出；
	// 签发令牌的响应体带明文，审计只记请求体与状态码，不记响应体
	r.route(mGet, pClustersManage, "/api/v2/admin/clusters", clusterRegistryH.List)
	r.routeAudited(mPost, pClustersManage, "/api/v2/admin/clusters", "create", "cluster", clusterRegistryH.Register)
	r.routeAudited(mPut, pClustersManage, "/api/v2/admin/clusters/{clusterId}", "update", "cluster", clusterRegistryH.UpdateProfile)
	r.routeAudited(mDelete, pClustersManage, "/api/v2/admin/clusters/{clusterId}", "delete", "cluster", clusterRegistryH.Unregister)
	r.routeAudited(mPost, pClustersManage, "/api/v2/admin/clusters/{clusterId}/token", "create", "cluster_token", clusterRegistryH.IssueToken)
	// 入口路径（集群设置里的一节）：看与改都与集群注册表同一权限；声明、删除记审计
	entryPathH := adminHandler.NewEntryPathHandler(r.entryPaths)
	r.route(mGet, pClustersManage, "/api/v2/admin/clusters/{clusterId}/entry-path", entryPathH.View)
	r.routeAudited(mPost, pClustersManage, "/api/v2/admin/clusters/{clusterId}/entry-path/components", "create", database.AuditResourceEntryComponent, entryPathH.Declare)
	r.routeAudited(mDelete, pClustersManage, "/api/v2/admin/clusters/{clusterId}/entry-path/components/{id}", "delete", database.AuditResourceEntryComponent, entryPathH.Remove)

	// GitHub 集成
	if r.ghClient != nil {
		// 走 service 层，不直连 database
		githubH := settingsHandler.NewGitHubHandler(r.ghClient, r.service, r.service)

		// GitHub App 安装回调：GitHub 回跳到前端页面，由已登录的 Admin 提交 installation_id；
		// handler 另校验安装属于 App 所有者账号（登录状态下被诱导打开别人的回调链接也接不进来）
		r.routeAudited(mPost, pGitHubManage, "/api/github/callback", "create", "github", githubH.Callback)

		r.route(mGet, pGitHubStatusRead, "/api/github/connection", githubH.Connection)

		r.routeAudited(mPost, pGitHubManage, "/api/github/connect", "create", "github", githubH.Connect)
		r.routeAudited(mDelete, pGitHubManage, "/api/github/disconnect", "delete", "github", githubH.Disconnect)
		r.route(mGet, pGitHubManage, "/api/github/repos", githubH.Repos)
	} else {
		r.route(mGet, pGitHubStatusRead, "/api/github/connection", settingsHandler.GitHubNotConfigured)
	}
}

// probeListSource 没接探测时为 nil（SLO 结论不说证书），不把空的 probes.Probes 包成非空接口
func probeListSource(p probes.Probes) insight.ProbeListSource {
	if p == nil {
		return nil
	}
	return p
}
