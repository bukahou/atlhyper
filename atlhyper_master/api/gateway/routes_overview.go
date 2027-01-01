package gateway

import (
	changesHandler "AtlHyper/atlhyper_master/api/gateway/handler/changes"
	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
	overviewHandler "AtlHyper/atlhyper_master/api/gateway/handler/overview"
	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/shared/phrases"
)

// registerOverviewRoutes 总览：简报、应用与机器两张表，变更记录，与每页顶上那句结论
func (r *Router) registerOverviewRoutes(observeH *observeHandler.ObserveHandler) {
	r.route(mGet, pClusterRead, "/api/v2/changes", changesHandler.NewChangesHandler(r.service).List)
	// 每页顶上那句结论：每个 scope 一条路由，权限与那一页的主体数据相同
	insightH := overviewHandler.NewInsightHandler(insight.NewInsightService(insight.Sources{Infra: r.service, Platform: r.platform, Resource: r.service, Services: r.service, Incidents: r.service, SLO: r.service, Trace: observeH, Capacity: r.capacity, Errors: r.errorGroups}), observeH)
	r.route(mGet, pClusterRead, "/api/v2/overview/brief", overviewHandler.NewOverviewBriefHandler(insight.NewBriefer(r.service)).Brief)
	homeH := overviewHandler.NewOverviewHomeHandler(r.service)
	r.route(mGet, pAPMSummaryRead, "/api/v2/overview/apps", homeH.Apps)
	r.route(mGet, pMetricsRead, "/api/v2/overview/machines", homeH.Machines)
	r.route(mGet, pMetricsRead, "/api/v2/observe/machines", homeH.MachineRows)
	for _, ir := range []struct {
		scope string
		perm  perm
	}{
		{phrases.ScopeInfra, pMetricsRead},
		{phrases.ScopeNode, pMetricsRead},
		{phrases.ScopeResource, pClusterRead},
		{phrases.ScopeServices, pAPMSummaryRead},
		{phrases.ScopeService, pAPMSummaryRead},
		{phrases.ScopeMap, pAPMSummaryRead},
		{phrases.ScopeSLO, pSLORead},
		{phrases.ScopeIncidents, pAIOpsRead},
		{phrases.ScopeTrace, pTracesRead},
		{phrases.ScopeCapacity, pMetricsRead},
		{phrases.ScopeErrors, pAPMSummaryRead},
	} {
		r.route(mGet, ir.perm, "/api/v2/insights/"+ir.scope, insightH.ForScope(ir.scope))
	}
}
