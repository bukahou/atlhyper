// atlhyper_master_v2/gateway/handler/configmap.go
// ConfigMap 查询 Handler
package k8s

import (
	"AtlHyper/model_v3/cluster"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/service"
)

// ConfigMapHandler ConfigMap Handler
type ConfigMapHandler struct {
	svc service.Query
}

// NewConfigMapHandler 创建 ConfigMapHandler
func NewConfigMapHandler(svc service.Query) *ConfigMapHandler {
	return &ConfigMapHandler{svc: svc}
}

// List 获取 ConfigMap 列表
// GET /api/v2/configmaps?cluster_id=xxx&namespace=xxx
func (h *ConfigMapHandler) List(w http.ResponseWriter, r *http.Request) {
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

	configmaps, err := h.svc.GetConfigMaps(r.Context(), clusterID, namespace)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "查询 ConfigMap 失败")
		return
	}

	// 复制一份再去掉字段管理者（只给 Master 判变更来源用，不对外）与每个键的大小（详情里给）；不改快照里的
	out := make([]cluster.ConfigMap, len(configmaps)) // 空列表给 []，不给 null
	for i, c := range configmaps {
		c.FieldManagers, c.KeySizes, c.BinaryKeys = nil, nil, nil
		out[i] = c
	}
	configmaps = out
	handler.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"message": "获取成功",
		"data":    configmaps,
		"total":   len(configmaps),
	})
}
