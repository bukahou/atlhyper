// atlhyper_master_v2/gateway/handler/deployment.go
// Deployment 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
)

// DeploymentHandler Deployment Handler
type DeploymentHandler struct {
	svc service.Query
}

// NewDeploymentHandler 创建 DeploymentHandler
func NewDeploymentHandler(svc service.Query) *DeploymentHandler {
	return &DeploymentHandler{svc: svc}
}

// List 获取 Deployment 列表
// GET /api/v2/deployments?cluster_id=xxx&namespace=xxx
func (h *DeploymentHandler) List(w http.ResponseWriter, r *http.Request) {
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

	deployments, err := h.svc.GetDeployments(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Deployment 失败")
		return
	}

	latest := latestRollouts(r.Context(), h.svc, clusterID)
	items := convert.DeploymentItemsAt(deployments, latest)
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    items,
		"total":   len(items),
	})
}
