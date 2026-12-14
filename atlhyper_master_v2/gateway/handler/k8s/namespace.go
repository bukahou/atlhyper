// atlhyper_master_v2/gateway/handler/namespace.go
// Namespace 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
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
	snap, ok := requireSnapshot(w, r, h.svc, clusterID)
	if !ok {
		return
	}

	namespaces, err := h.svc.GetNamespaces(r.Context(), clusterID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Namespace 失败")
		return
	}

	items := convert.NamespaceItems(namespaces)
	writeList(w, snap, cluster.StaleKindNamespaces, items, len(items))
}
