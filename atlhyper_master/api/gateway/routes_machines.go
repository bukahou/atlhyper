package gateway

import (
	infraHandler "AtlHyper/atlhyper_master/api/gateway/handler/infra"
	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
	"AtlHyper/atlhyper_master/store/database"
)

// registerMachineRoutes 不在 K8s 里的机器。看的权限与节点的指标同一档；登记、改、换令牌、吊销要管理员。
// 机器自己来送数据、要配置的那几处不在这里，见 machine_door.go
func (r *Router) registerMachineRoutes(nodeMetricsH *observeHandler.NodeMetricsHandler) {
	h := infraHandler.NewMachinesHandler(r.service, r.machines)
	r.route(mGet, pMetricsRead, "/api/v2/machines", h.List)
	r.route(mGet, pMetricsRead, "/api/v2/machines/{id}", h.Get)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/machines/{id}/history", nodeMetricsH.MachineHistory)
	r.agentRoute(mGet, pProgramsRead, "/api/v2/machines/{id}/programs", nodeMetricsH.MachinePrograms)
	r.agentRouteAudited(mPost, pPodLogsRead, "/api/v2/machines/{id}/logs/query", "read", database.AuditResourceMachineLogs, nodeMetricsH.MachineLogs) // 与 Pod 日志同一级；查询条件放请求体
	r.routeAudited(mPost, pClustersManage, "/api/v2/machines", "create", database.AuditResourceMachine, h.Add)
	r.routeAudited(mPut, pClustersManage, "/api/v2/machines/{id}", "update", database.AuditResourceMachine, h.Update)
	r.routeAudited(mPut, pClustersManage, "/api/v2/machines/{id}/items/quiet", "update", database.AuditResourceMachine, h.SetItemQuiet)
	r.routeAudited(mPost, pClustersManage, "/api/v2/machines/{id}/token", "create", database.AuditResourceMachineToken, h.RotateToken)
	r.routeAudited(mPost, pClustersManage, "/api/v2/machines/{id}/program/update", "update", database.AuditResourceMachineProgram, h.UpdateProgram)
	r.routeAudited(mPost, pClustersManage, "/api/v2/machines/programs/update", "update", database.AuditResourceMachineProgram, h.UpdateAllPrograms)
	r.routeAudited(mPut, pClustersManage, "/api/v2/machines/programs/auto-update", "update", database.AuditResourceMachineAutoUpdate, h.SetAutoUpdate)
	r.routeAudited(mDelete, pClustersManage, "/api/v2/machines/{id}", "delete", database.AuditResourceMachine, h.Remove)
}
