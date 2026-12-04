// atlhyper_master_v2/gateway/handler/ingress.go
// Ingress 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
)

// IngressHandler Ingress Handler
type IngressHandler struct {
	svc service.Query
}

// NewIngressHandler 创建 IngressHandler
func NewIngressHandler(svc service.Query) *IngressHandler {
	return &IngressHandler{svc: svc}
}

// List 获取 Ingress 列表
// GET /api/v2/ingresses?cluster_id=xxx&namespace=xxx
func (h *IngressHandler) List(w http.ResponseWriter, r *http.Request) {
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

	ingresses, err := h.svc.GetIngresses(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Ingress 失败")
		return
	}

	// 判每行指向的 Service（同一命名空间）在不在、有没有就绪的 Pod
	services, err := h.svc.GetServices(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteInternalError(w, "查询 Service 失败", err)
		return
	}
	items := convert.IngressItems(ingresses, services)
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    items,
		"total":   len(items),
	})
}
