// API 路由统一注册：这里是入口与权限、方法的别名，各领域的路由在 routes_<领域>.go
//
// 权限策略：
//   - 每条路由按（方法，路径）声明所需权限，权限表见 middleware/permission.go
//   - 同一路径的读与写分别声明：写方法不继承读方法的权限；没声明的方法由 ServeMux 直接 405
//   - 访客（未登录）与 0 级成员同权，只能看到集群状态与形状
//   - 1 级看内容级数据；2 级做写操作、看可能带凭据的内容；3 级改系统配置；写一律审计
//   - 不需要任何主体的路由（健康检查、登录、第三方回跳）用 open 注册
package gateway

import (
	"net/http"

	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/self/config"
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
	pProgramsRead         = middleware.PermProgramsRead
	pAIConversationDelete = middleware.PermAIConversationDelete

	pSecretRead     = middleware.PermSecretRead
	pSecretContent  = middleware.PermSecretContentRead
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
	pMailManage      = middleware.PermMailManage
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

	// 几个领域共用的两个
	nodeMetricsH := observeHandler.NewNodeMetricsHandler(r.service, r.service, r.service, r.service)
	observeH := observeHandler.NewObserveHandler(r.service, r.service)
	if r.agentQueries != nil {
		observeH.ShareQueries(r.agentQueries)
	}
	observeH.SetOwnAITools(r.ownAITools)

	r.open(mGet, healthPath, r.healthCheck)
	r.registerSignInRoutes()
	r.registerOverviewRoutes(observeH)
	r.registerResourceRoutes()
	r.registerMachineRoutes(nodeMetricsH)
	r.registerEnvironmentRoutes()
	r.registerInfraRoutes()
	r.registerObserveRoutes(nodeMetricsH, observeH)
	r.registerServiceRoutes(observeH)
	r.registerSLORoutes()
	r.registerIncidentRoutes()
	r.registerCodeRoutes()
	r.registerNotifyRoutes()
	r.registerAIRoutes()
	r.registerSettingsRoutes()
}
