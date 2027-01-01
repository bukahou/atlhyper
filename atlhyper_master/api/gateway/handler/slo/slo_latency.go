// atlhyper_master_v2/gateway/handler/slo_latency.go
// 入口延迟分布 API Handler：只管参数与响应，取数在查询层（sloview.Latency）
package slo

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
)

// LatencyDistribution GET /api/v2/slo/domains/latency：一个域名在查看窗口里的延迟与状态码分布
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
	resp, err := h.querySvc.GetSLODomainLatency(r.Context(), clusterID, domain, timeRange)
	if err != nil {
		handler.WriteInternalError(w, "读取入口的延迟分布失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
