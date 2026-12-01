// atlhyper_master_v2/gateway/handler/slo/slo_domains.go
// SLO 入口：列表 / 单个入口 / 历史。只管参数与响应，组装在查询层（service/query/sloview）
package slo

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	slomodel "AtlHyper/model_v3/slo"
)

// sloWindowParam 读 time_range：没给用默认窗口，不是预先算好的窗口返回错误（⛔ 不悄悄换成实时数据）
func sloWindowParam(r *http.Request) (string, error) {
	window := r.URL.Query().Get("time_range")
	if window == "" {
		return slomodel.DefaultWindow, nil
	}
	if err := slomodel.CheckWindow(window); err != nil {
		return "", err
	}
	return window, nil
}

// clusterOf 请求里的 cluster_id；没给时取第一个集群
func (h *SLOHandler) clusterOf(r *http.Request) string {
	if id := r.URL.Query().Get("cluster_id"); id != "" {
		return id
	}
	return h.defaultClusterID(r.Context())
}

// DomainsV2 GET /api/v2/slo/domains/v2
func (h *SLOHandler) DomainsV2(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	timeRange, err := sloWindowParam(r)
	if err != nil {
		handler.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := h.querySvc.GetSLODomains(r.Context(), h.clusterOf(r), timeRange)
	if err != nil {
		sloLog.Error("组装 SLO 入口列表失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 SLO 入口失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}

// DomainDetail GET /api/v2/slo/domains/detail
func (h *SLOHandler) DomainDetail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		handler.WriteError(w, http.StatusBadRequest, "host required")
		return
	}
	timeRange, err := sloWindowParam(r)
	if err != nil {
		handler.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	domain, err := h.querySvc.GetSLODomainDetail(r.Context(), h.clusterOf(r), host, timeRange)
	if err != nil {
		sloLog.Error("组装 SLO 入口失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 SLO 入口失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, domain)
}

// DomainHistory GET /api/v2/slo/domains/history
func (h *SLOHandler) DomainHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	host := r.URL.Query().Get("host")
	if host == "" {
		handler.WriteError(w, http.StatusBadRequest, "host required")
		return
	}
	timeRange, err := sloWindowParam(r)
	if err != nil {
		handler.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, err := h.querySvc.GetSLODomainHistory(r.Context(), h.clusterOf(r), host, timeRange)
	if err != nil {
		sloLog.Error("组装 SLO 入口历史失败", "err", err)
		handler.WriteError(w, http.StatusInternalServerError, "读取 SLO 入口历史失败")
		return
	}
	handler.WriteJSON(w, http.StatusOK, resp)
}
