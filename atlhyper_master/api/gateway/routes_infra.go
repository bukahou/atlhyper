package gateway

import (
	infraHandler "AtlHyper/atlhyper_master/api/gateway/handler/infra"
	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
)

// registerInfraRoutes 基础设施：容量、集群底层、Pod 的资源曲线、数据库与缓存。外面的机器见 routes_machines.go，节点的指标见 routes_observe.go
func (r *Router) registerInfraRoutes() {
	capacityH := infraHandler.NewCapacityHandler(r.capacity)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/forecasts", capacityH.Forecasts)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/forecasts/{key}", capacityH.ForecastDetail)
	r.route(mGet, pMetricsRead, "/api/v2/capacity/rightsizing", capacityH.Rightsizing)
	r.agentRoute(mPost, pCapacityRefresh, "/api/v2/capacity/forecasts/{key}/refresh", capacityH.RefreshForecast)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan", "create", "action_plan", capacityH.ProposePlan)
	r.route(mGet, pMetricsRead, "/api/v2/observe/platform", infraHandler.NewPlatformHandler(r.platform).Health)
	podSeriesH := infraHandler.NewPodSeriesHandler(r.podMetrics)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/observe/metrics/pods/{namespace}/{name}/series", podSeriesH.Pod)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series", podSeriesH.Workload)
	r.route(mGet, pMetricsRead, "/api/v2/observe/middleware", infraHandler.NewMiddlewareSystemsHandler(r.service).List)
	r.agentRoute(mGet, pMetricsRead, "/api/v2/observe/middleware/history", observeHandler.NewMiddlewareHistoryHandler(r.service, r.service).Get)
}
