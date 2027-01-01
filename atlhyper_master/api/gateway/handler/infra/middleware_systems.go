package infra

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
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
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ListMiddleware(r.Context(), clusterID)
	if err != nil {
		handler.WriteServicesError(w, err, "读中间件的状态失败")
		return
	}
	if !handler.CanReadTraceContent(r) {
		out.HideAddresses()
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
