package handler

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/service"
)

// MiddlewareSystemsHandler 集群里的数据库与缓存自己的状态
type MiddlewareSystemsHandler struct {
	svc service.QueryMiddleware
}

// NewMiddlewareSystemsHandler 创建 MiddlewareSystemsHandler
func NewMiddlewareSystemsHandler(svc service.QueryMiddleware) *MiddlewareSystemsHandler {
	return &MiddlewareSystemsHandler{svc: svc}
}

// List GET /api/v2/observe/middleware?cluster_id=
func (h *MiddlewareSystemsHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.ListMiddleware(r.Context(), clusterID)
	if err != nil {
		writeServicesError(w, err, "读中间件的状态失败")
		return
	}
	if !CanReadTraceContent(r) {
		out.HideAddresses()
	}
	writeJSON(w, http.StatusOK, out)
}
