package gateway

import (
	"AtlHyper/atlhyper_master/api/gateway/handler"
	observeHandler "AtlHyper/atlhyper_master/api/gateway/handler/observe"
)

// registerObserveRoutes 可观测：节点的指标、数据新不新、链路、日志、服务的运行时、AI 应用。聚合的 0 级；链路与日志的内容 1 级
func (r *Router) registerObserveRoutes(nodeMetricsH *observeHandler.NodeMetricsHandler, observeH *observeHandler.ObserveHandler) {
	r.agentRoute(mGet, pMetricsRead, "/api/v2/node-metrics/{name}/history", nodeMetricsH.History)
	r.agentRoute(mGet, pProgramsRead, "/api/v2/node-metrics/{name}/programs", nodeMetricsH.NodePrograms)
	r.route(mGet, pMetricsRead, "/api/v2/observe/freshness", observeH.Freshness)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/summary", observeH.MetricsSummary)
	r.route(mGet, pMetricsRead, "/api/v2/observe/metrics/nodes/{name}", observeH.MetricsNodeDetail)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/traces/services/{name}/series", observeH.APMServiceSeries)
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/traces/operations", handler.WithFromTo(observeH.TracesOperations))
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/traces/operations/latency", handler.WithFromTo(observeH.OperationLatency))
	// AI 应用（S5）：汇总是聚合（0 级）；单次调用的步骤与 token 是链路内容（1 级）；提示词和回答要 genai.content.read 并记审计
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/genai/uses", observeH.GenAIUses)
	// 服务的运行时（S2）：服务自己上报的运行时指标，聚合值（0 级）
	r.agentRoute(mGet, pAPMSummaryRead, "/api/v2/observe/runtime/{namespace}/{service}", observeH.ServiceRuntime)
	r.agentRoute(mGet, pLogsStatsRead, "/api/v2/observe/logs/histogram", handler.WithFromTo(observeH.LogsHistogram))
	r.agentRoute(mPost, pLogsRead, "/api/v2/observe/logs/query", observeH.LogsQuery) // 查询条件放请求体
	r.agentRoute(mGet, pTracesRead, "/api/v2/genai/calls", observeH.GenAICalls)
	r.agentRoute(mGet, pTracesRead, "/api/v2/genai/calls/{traceId}/{spanId}", observeH.GenAICall)
	r.routeAudited(mGet, pGenAIContent, "/api/v2/genai/calls/{traceId}/{spanId}/content", "read", "genai_content", observeH.GenAIContent)
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces", handler.WithFromTo(observeH.TracesList))
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces/{id}", observeH.TracesDetail)
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces/operations/requests", handler.WithFromTo(observeH.OperationRequests)) // 返回链路编号
	r.agentRoute(mGet, pTracesRead, "/api/v2/observe/traces/correlations", handler.WithFromTo(observeH.TracesCorrelations))       // 返回属性值
}
