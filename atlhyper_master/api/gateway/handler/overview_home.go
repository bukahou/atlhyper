package handler

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/service"
)

// OverviewHomeHandler 总览上的「应用」「机器」两张表
type OverviewHomeHandler struct {
	svc service.QueryHome
}

// NewOverviewHomeHandler 创建 OverviewHomeHandler
func NewOverviewHomeHandler(svc service.QueryHome) *OverviewHomeHandler {
	return &OverviewHomeHandler{svc: svc}
}

// Apps GET /api/v2/overview/apps?cluster_id=
func (h *OverviewHomeHandler) Apps(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.GetHomeApps(r.Context(), clusterID)
	switch {
	case err != nil:
		writeServicesError(w, err, "读各应用现在怎样失败")
	case out == nil:
		WriteViewError(w, http.StatusNotFound, CodeNoSnapshot, "这个集群还没有数据")
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// MachineRows GET /api/v2/observe/machines?cluster_id=
func (h *OverviewHomeHandler) MachineRows(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.ListMachineRows(r.Context(), clusterID)
	if err != nil {
		writeServicesError(w, err, "读各机器现在怎样失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Machines GET /api/v2/overview/machines?cluster_id=
func (h *OverviewHomeHandler) Machines(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.GetHomeMachines(r.Context(), clusterID)
	if err != nil {
		writeServicesError(w, err, "读各机器现在怎样失败")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
