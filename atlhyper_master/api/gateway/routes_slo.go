package gateway

import (
	sloHandler "AtlHyper/atlhyper_master/api/gateway/handler/slo"
	"AtlHyper/atlhyper_master/store/database"
)

// registerSLORoutes SLO：各域名的达标情况、目标，与从外面打开的探测
func (r *Router) registerSLORoutes() {
	sloH := sloHandler.NewSLOHandler(r.service, r.service)
	r.agentRoute(mGet, pSLORead, "/api/v2/slo/domains/v2", sloH.DomainsV2) // 按真实域名，带着从外面打开的结果
	r.route(mGet, pSLORead, "/api/v2/slo/domains/history", sloH.DomainHistory)
	r.route(mGet, pSLORead, "/api/v2/slo/domains/errors", sloH.DomainErrors)
	r.route(mGet, pSLORead, "/api/v2/slo/domains/latency", sloH.LatencyDistribution)
	probesH := sloHandler.NewProbesHandler(r.probes)
	r.route(mGet, pSLORead, "/api/v2/probes/config", probesH.Config)
	r.agentRoute(mGet, pSLORead, "/api/v2/probes/{host}/series", probesH.Series)
	r.routeAudited(mPut, pSLOManage, "/api/v2/probes/config/{host}", "update", database.AuditResourceProbeTarget, probesH.SetConfig)
	r.routeAudited(mPut, pSLOManage, "/api/v2/probes/outside/{host}", "update", database.AuditResourceProbeTarget, probesH.ConfirmOutside)
	r.routeAudited(mPut, pSLOManage, "/api/v2/slo/targets", "update", database.AuditResourceSLOTarget, sloH.UpdateTarget)
}
