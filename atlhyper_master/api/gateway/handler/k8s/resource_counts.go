package k8s

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/model"
)

// resourceCountsReader 只用这一个方法（service.Query 满足）
type resourceCountsReader interface {
	GetResourceCounts(ctx context.Context, clusterID string) (*model.ResourceCounts, error)
}

// ResourceCountsHandler GET /api/v2/resources/counts
type ResourceCountsHandler struct {
	svc resourceCountsReader
}

// NewResourceCountsHandler 创建资源个数 Handler
func NewResourceCountsHandler(svc resourceCountsReader) *ResourceCountsHandler {
	return &ResourceCountsHandler{svc: svc}
}

// Get 基础设施页签与 K8s 资源左侧每类的个数；集群还没有快照时 404 not_found
func (h *ResourceCountsHandler) Get(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	out, err := h.svc.GetResourceCounts(r.Context(), clusterID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取资源个数失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNoSnapshot, "这个集群还没有上报数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
