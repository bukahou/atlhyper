// atlhyper_master_v2/gateway/handler/namespace.go
// Namespace 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
)

// NamespaceHandler Namespace Handler
type NamespaceHandler struct {
	svc service.Query
}

// NewNamespaceHandler 创建 NamespaceHandler
func NewNamespaceHandler(svc service.Query) *NamespaceHandler {
	return &NamespaceHandler{svc: svc}
}

// List 获取 Namespace 列表
// GET /api/v2/namespaces?cluster_id=xxx
func (h *NamespaceHandler) List(w http.ResponseWriter, r *http.Request) {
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

	namespaces, err := h.svc.GetNamespaces(r.Context(), clusterID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Namespace 失败")
		return
	}

	items := convert.NamespaceItems(namespaces)
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    items,
		"total":   len(items),
	})
}
