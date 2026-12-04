// atlhyper_master_v2/gateway/handler/slo_latency.go
// 入口延迟分布 API Handler — OTelSnapshot 直读模式
package slo

import (
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	slomodel "AtlHyper/model_v3/slo"
)

// LatencyDistribution GET /api/v2/slo/domains/latency
// 返回指定域名的延迟分布（优先从 SLOWindows 获取，回退到 SLOIngress）
func (h *SLOHandler) LatencyDistribution(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	clusterID, ok := requireCluster(w, r)
	if !ok {
		return
	}

	domain := r.URL.Query().Get("domain")
	if domain == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "domain required")
		return
	}

	timeRange, _, err := sloWindowParam(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}

	ctx := r.Context()

	// 获取 OTelSnapshot
	otel, err := h.querySvc.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读取观测快照失败", err)
		return
	}

	// 获取域名下所有 service_key
	mappings, err := h.querySvc.GetSLORouteMappingsByDomain(ctx, clusterID, domain)
	if err != nil {
		handler.WriteInternalError(w, "读取路由映射失败", err)
		return
	}

	// 域名 → serviceKey。路由映射表为空时按 DisplayName 从快照反查 ——
	// 直接拿域名当 serviceKey 会查不到任何数据（见 sloview.ServiceKeysForDomain 的注释）
	var windowed []slomodel.IngressSLO
	if otel != nil && otel.SLOWindows != nil {
		if w, ok := otel.SLOWindows[timeRange]; ok && w != nil {
			windowed = w.Current
		}
	}
	var recent []slomodel.IngressSLO
	if otel != nil {
		recent = otel.SLOIngress
	}
	serviceKeys := sloview.ServiceKeysForDomain(domain, sloview.IngressForLookup(windowed, recent), mappings)

	// 优先从 SLOWindows[timeRange] 获取 IngressSLO（含 LatencyBuckets + Methods）
	var ingressList []slomodel.IngressSLO
	if otel != nil && otel.SLOWindows != nil {
		if w, ok := otel.SLOWindows[timeRange]; ok {
			ingressList = w.Current
		}
	}
	// 回退到 5min SLOIngress
	if len(ingressList) == 0 && otel != nil {
		ingressList = otel.SLOIngress
	}

	resp := sloview.LatencyDistribution(domain, ingressList, serviceKeys, func(ref string) string { return h.querySvc.ServicePageRef(ctx, clusterID, ref) })
	handler.WriteJSON(w, http.StatusOK, resp)
}
