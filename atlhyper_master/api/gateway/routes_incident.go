package gateway

import (
	"AtlHyper/atlhyper_master/api/gateway/handler"
	aiopsHandler "AtlHyper/atlhyper_master/api/gateway/handler/aiops"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
)

// registerIncidentRoutes 事件：列表、详情、故障链与调查，方案，复盘，深度分析
func (r *Router) registerIncidentRoutes() {
	aiopsIncidentH := aiopsHandler.NewAIOpsIncidentHandler(r.service)
	aiopsAIH := aiopsHandler.NewAIOpsAIHandler(r.service)
	if r.analyzeTrigger != nil {
		aiopsAIH.SetAnalyzeTrigger(r.analyzeTrigger)
	}
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents", aiopsIncidentH.List)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/stats", aiopsIncidentH.Stats)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/overview", aiopsIncidentH.Overview)
	r.agentRoute(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}/chain", aiopsIncidentH.Chain)
	r.agentRoute(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}/evidence", aiopsIncidentH.Evidence)
	r.agentRoute(mGet, pProgramsRead, "/api/v2/aiops/incidents/{id}/programs", aiopsIncidentH.Programs)
	r.route(mGet, middleware.Permission(model.InvestigationPermission), "/api/v2/aiops/incidents/{id}/investigation", aiopsIncidentH.Investigation)
	// 方案（A1）：看要能看到操作人（PermOperatorsRead）；批准、只要方案要 cluster.operate 并审计
	plansH := aiopsHandler.NewPlansHandler(r.planner)
	r.route(mGet, handler.PermOperatorsRead, "/api/v2/plans", plansH.List)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans", "create", "action_plan", plansH.Create)
	r.route(mGet, handler.PermOperatorsRead, "/api/v2/plans/{id}", plansH.Get)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/approve", "execute", "action_plan", plansH.Approve)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/keep", "update", "action_plan", plansH.Keep)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/withdraw", "update", "action_plan", plansH.Withdraw)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/plans/{id}/verify", "update", "action_plan", plansH.Verify)
	r.registerIncidentHandling()
	// 复盘（A4）：读写要 incident.manage；起草要用大模型，要 ai.analyze（同为运维档）
	pmH := aiopsHandler.NewPostmortemHandler(r.postmortems)
	r.route(mGet, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem", pmH.Get)
	r.routeAudited(mPut, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem", "update", "incident_postmortem", pmH.Update)
	r.routeAudited(mPost, pAIAnalyze, "/api/v2/aiops/incidents/{id}/postmortem/draft", "create", "incident_postmortem", pmH.Draft)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem/confirm", "update", "incident_postmortem", pmH.Confirm)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/postmortem/skip", "update", "incident_postmortem", pmH.Skip)
	r.route(mGet, pAIOpsRead, "/api/v2/aiops/incidents/{id}", aiopsIncidentH.Detail)
	// AIOps AI 增强（有 LLM 调用成本）
	r.routeAudited(mPost, pAIAnalyze, "/api/v2/aiops/ai/analyze", "execute", "ai_analysis", aiopsAIH.AnalyzeHandler)
}

// registerIncidentHandling 人处理一起事件的几个接口：处理人，与「就当新的平时」
func (r *Router) registerIncidentHandling() {
	// 事件的处理人（A3）：认领、转交、放手要 incident.manage 并审计
	ownerH := aiopsHandler.NewIncidentOwnerHandler(r.incidentFlow)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/claim", "update", "incident_owner", ownerH.Claim)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/handoff", "update", "incident_owner", ownerH.Handoff)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/release", "update", "incident_owner", ownerH.Release)
	r.route(mGet, pIncidentManage, "/api/v2/users/assignable", ownerH.Assignable)

	// 「就当新的平时」与撤回：与处理事件同一个权限，都记审计
	newUsualH := aiopsHandler.NewIncidentNewUsualHandler(r.newUsuals)
	r.routeAudited(mPost, pIncidentManage, "/api/v2/aiops/incidents/{id}/new-usual", "create", "incident_new_usual", newUsualH.Accept)
	r.routeAudited(mDelete, pIncidentManage, "/api/v2/aiops/incidents/{id}/new-usual", "delete", "incident_new_usual", newUsualH.Undo)
}
