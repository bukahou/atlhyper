package gateway

import (
	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	settingsHandler "AtlHyper/atlhyper_master/api/gateway/handler/settings"
	"AtlHyper/atlhyper_master/store/database"
)

// registerSettingsRoutes 设置：审计、关于页、服务账号、集群注册表与入口路径、GitHub（写一律审计）
func (r *Router) registerSettingsRoutes() {
	auditH := adminHandler.NewAuditHandler(r.service, r.auditRetention)
	clusterRegistryH := adminHandler.NewClusterRegistryHandler(r.service, r.service)
	serviceAccountAdminH := adminHandler.NewServiceAccountHandler(r.service, r.service)
	r.route(mGet, pAuditRead, "/api/v2/audit/logs", auditH.List)
	// 关于页：组件的确切版本对攻击者有用，和审计同一档（2 级）
	r.route(mGet, pAuditRead, "/api/v2/about", settingsHandler.NewAboutHandler(r.service).Get)
	// 服务账号与访问令牌（与用户管理同一权限）。路径参数 {id}、{tokenId} 由 handler 用 PathValue 取出；
	// 签发令牌的响应体带明文，审计只记请求体与状态码，不记响应体
	r.route(mGet, pUserManage, "/api/v2/admin/service-accounts", serviceAccountAdminH.List)
	r.routeAudited(mPost, pUserManage, "/api/v2/admin/service-accounts", "create", "service_account", serviceAccountAdminH.Create)
	r.routeAudited(mPut, pUserManage, "/api/v2/admin/service-accounts/{id}", "update", "service_account", serviceAccountAdminH.Update)
	r.routeAudited(mDelete, pUserManage, "/api/v2/admin/service-accounts/{id}", "delete", "service_account", serviceAccountAdminH.Delete)
	r.routeAudited(mPost, pUserManage, "/api/v2/admin/service-accounts/{id}/tokens", "create", "api_token", serviceAccountAdminH.IssueToken)
	r.routeAudited(mDelete, pUserManage, "/api/v2/admin/service-accounts/{id}/tokens/{tokenId}", "revoke", "api_token", serviceAccountAdminH.RevokeToken)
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
