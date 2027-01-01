package gateway

import (
	aiopsHandler "AtlHyper/atlhyper_master/api/gateway/handler/aiops"
)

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
