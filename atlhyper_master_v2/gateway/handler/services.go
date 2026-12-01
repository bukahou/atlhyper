package handler

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/model"
)

// serviceListReader 只用这一个方法（service.Query 满足）
type serviceListReader interface {
	ListServiceRows(ctx context.Context, clusterID string) (*model.ServiceListView, error)
}

// ServicesHandler GET /api/v2/observe/services（与 K8s Service 列表 /api/v2/services 不同：这里是链路数据里的服务）
type ServicesHandler struct {
	svc serviceListReader
}

// NewServicesHandler 创建服务列表 Handler
func NewServicesHandler(svc serviceListReader) *ServicesHandler {
	return &ServicesHandler{svc: svc}
}

// List 服务列表（最近 15 分钟的数 + 最近 1 小时的曲线，按影响排序）；还没有链路数据时 404 not_found
func (h *ServicesHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.ListServiceRows(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务列表失败")
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有链路数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
