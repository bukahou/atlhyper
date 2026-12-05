// atlhyper_master_v2/gateway/handler/secret.go
// Secret 查询 Handler
package k8s

import (
	"AtlHyper/model_v3/cluster"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/service"
)

// SecretHandler Secret Handler
type SecretHandler struct {
	svc service.Query
}

// NewSecretHandler 创建 SecretHandler
func NewSecretHandler(svc service.Query) *SecretHandler {
	return &SecretHandler{svc: svc}
}

// List 获取 Secret 列表
// GET /api/v2/secrets?cluster_id=xxx&namespace=xxx
func (h *SecretHandler) List(w http.ResponseWriter, r *http.Request) {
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

	secrets, err := h.svc.GetSecrets(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 Secret 失败")
		return
	}

	// 复制一份再去掉字段管理者（只给 Master 判变更来源用，不对外）；不改快照里的
	out := make([]cluster.Secret, len(secrets)) // 空列表给 []，不给 null
	for i, s := range secrets {
		s.FieldManagers = nil
		out[i] = s
	}
	secrets = out
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    secrets,
		"total":   len(secrets),
	})
}
