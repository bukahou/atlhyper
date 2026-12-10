// atlhyper_master_v2/gateway/handler/limit_range.go
// LimitRange 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
)

// LimitRangeHandler LimitRange Handler
type LimitRangeHandler struct {
	svc service.Query
}

// NewLimitRangeHandler 创建 LimitRangeHandler
func NewLimitRangeHandler(svc service.Query) *LimitRangeHandler {
	return &LimitRangeHandler{svc: svc}
}

// List 获取 LimitRange 列表
// GET /api/v2/limit-ranges?cluster_id=xxx&namespace=xxx
func (h *LimitRangeHandler) List(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}

	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id is required")
		return
	}
	if !requireSnapshot(w, r, h.svc, clusterID) {
		return
	}

	namespace := r.URL.Query().Get("namespace")

	ranges, err := h.svc.GetLimitRanges(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 LimitRange 失败")
		return
	}

	items := convert.LimitRangeItems(ranges)
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    items,
		"total":   len(items),
	})
}
