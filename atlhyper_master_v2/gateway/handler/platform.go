package handler

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master/shared/model"
)

// PlatformHealth 集群底层正不正常（platformhealth.Service 满足）
type PlatformHealth interface {
	PlatformHealth(ctx context.Context, clusterID string) model.PlatformHealth
}

// PlatformHandler 基础设施页「集群底层」那一块
type PlatformHandler struct {
	svc PlatformHealth // nil = 没有接上（返回 404）
}

// NewPlatformHandler 创建集群底层 Handler
func NewPlatformHandler(svc PlatformHealth) *PlatformHandler { return &PlatformHandler{svc: svc} }

// Health GET /api/v2/observe/platform
func (h *PlatformHandler) Health(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "集群底层的检查没有接上")
		return
	}
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"message": "获取成功", "data": h.svc.PlatformHealth(r.Context(), clusterID)})
}
