package handler

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/model"
)

// serviceListReader 只用这两个方法（service.Query 满足）
type serviceListReader interface {
	ListServiceRows(ctx context.Context, clusterID string) (*model.ServiceListView, error)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string) (*model.ServiceDetailView, error)
	GetServiceMap(ctx context.Context, clusterID string) (*model.ServiceMapView, error)
}

// ServicesHandler GET /api/v2/observe/services（与 K8s Service 列表 /api/v2/services 不同：这里是链路数据里的服务）
type ServicesHandler struct {
	svc serviceListReader
}

// NewServicesHandler 创建服务列表 Handler
func NewServicesHandler(svc serviceListReader) *ServicesHandler {
	return &ServicesHandler{svc: svc}
}

// List 服务列表（最近 15 分钟的数 + 最近 1 小时的曲线，按影响排序）；集群还没有快照时 404 not_found，没有链路数据时 200 + 空列表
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
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Detail GET /api/v2/observe/services/{namespace}/{name}：一个服务的详情；链路里没有这个服务时 404 not_found
func (h *ServicesHandler) Detail(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	out, err := h.svc.GetServiceDetail(r.Context(), clusterID, ns, name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务详情失败")
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "链路数据里没有这个服务")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Map GET /api/v2/observe/services/map：依赖图；集群还没有快照时 404 not_found，没有拓扑数据时 200 + 空图
func (h *ServicesHandler) Map(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.GetServiceMap(r.Context(), clusterID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取依赖图失败")
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
