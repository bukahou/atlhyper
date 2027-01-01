// 集群相关 API Handler
// 通过 Query 层访问数据，禁止直接访问 DataHub
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
)

// ClusterHandler 集群 Handler
type ClusterHandler struct {
	svc service.Query
}

// NewClusterHandler 创建 ClusterHandler
func NewClusterHandler(svc service.Query) *ClusterHandler {
	return &ClusterHandler{svc: svc}
}

// List 列出所有集群
func (h *ClusterHandler) List(w http.ResponseWriter, r *http.Request) {
	clusters, err := h.svc.ListClusters(r.Context())
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "failed to list clusters")
		return
	}

	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"clusters": clusters,
		"total":    len(clusters),
	})
}
