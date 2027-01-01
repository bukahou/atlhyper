package gateway

import (
	infraHandler "AtlHyper/atlhyper_master/api/gateway/handler/infra"
	"AtlHyper/atlhyper_master/store/database"
)

// registerEnvironmentRoutes 环境体检。看的权限与集群的形状同一档（没登录也看得到缺什么）：里面有的命名空间、工作负载、域名、机器名，
// 这一档在资源页、SLO 页本来就看得到；K8s 只写到次版本
func (r *Router) registerEnvironmentRoutes() {
	h := infraHandler.NewEnvironmentHandler(r.environment)
	r.agentRoute(mGet, pClusterRead, "/api/v2/environment", h.Check)
	r.route(mGet, pClusterRead, "/api/v2/environment/brief", h.Brief)
	r.agentRoute(mGet, pClustersManage, "/api/v2/environment/clusters", h.Clusters)
	// 「先不管」只记在本人的账号上：要登录、不看等级
	r.routeOwnAction(mPut, "/api/v2/environment/dismissed", "update", database.AuditResourceEnvironmentNotice, h.Dismiss)
}
