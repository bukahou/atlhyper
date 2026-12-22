// atlhyper_master_v2/gateway/handler/network_policy.go
// NetworkPolicy 查询 Handler
package k8s

import (
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/cluster"
)

// NetworkPolicyHandler NetworkPolicy Handler
type NetworkPolicyHandler struct {
	svc service.Query
}

// NewNetworkPolicyHandler 创建 NetworkPolicyHandler
func NewNetworkPolicyHandler(svc service.Query) *NetworkPolicyHandler {
	return &NetworkPolicyHandler{svc: svc}
}

// List 获取 NetworkPolicy 列表
// GET /api/v2/network-policies?cluster_id=xxx&namespace=xxx
func (h *NetworkPolicyHandler) List(w http.ResponseWriter, r *http.Request) {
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

	namespace := r.URL.Query().Get("namespace")

	policies, err := h.svc.GetNetworkPolicies(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 NetworkPolicy 失败")
		return
	}

	items := convert.NetworkPolicyItems(policies)
	writeList(w, snap, cluster.StaleKindNetworkPolicies, items, len(items))
}
