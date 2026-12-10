package handler

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master_v2/model"
)

// serviceListReader 只用这两个方法（service.Query 满足）
type serviceListReader interface {
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceListView, error)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow) (*model.ServiceDetailView, error)
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
}

// ServicesHandler GET /api/v2/observe/services（与 K8s Service 列表 /api/v2/services 不同：这里是链路数据里的服务）
type ServicesHandler struct {
	svc    serviceListReader
	window APMWindowFetcher // 可选：nil 时一律用快照
}

// NewServicesHandler 创建服务列表 Handler；window 为 nil 时不跟顶栏的时间（一律用快照）
func NewServicesHandler(svc serviceListReader, window APMWindowFetcher) *ServicesHandler {
	return &ServicesHandler{svc: svc, window: window}
}

// APMWindowFetcher 按顶栏的时间窗从 Agent 现查链路统计；默认窗口（最近 15 分钟）的统计沿用快照，只查要的曲线；
// 什么都不用查时返回 (nil, nil)。失败返回 *WindowError（已归好类）
type APMWindowFetcher interface {
	FetchAPMWindow(r *http.Request, clusterID string, want APMRequest) (*model.APMWindow, error)
}

// APMRequest 这一页要哪些：Detail 另查接口统计；Series 查同一个时间窗的分桶曲线（Service 非空时只查这个服务的）
type APMRequest struct {
	Detail             bool
	Series             bool
	Service, Namespace string
}

// WindowError 按时间窗查询失败：状态码、原因代码与一句说明（不含 Agent 原文）
type WindowError struct {
	Status  int
	Code    string
	Message string
}

func (e *WindowError) Error() string { return e.Message }

// apmWindow 这次请求的时间窗统计；失败时已写好响应并返回 false
func (h *ServicesHandler) apmWindow(w http.ResponseWriter, r *http.Request, clusterID string, want APMRequest) (*model.APMWindow, bool) {
	if h.window == nil {
		return nil, true
	}
	win, err := h.window.FetchAPMWindow(r, clusterID, want)
	if err != nil {
		var we *WindowError
		if errors.As(err, &we) {
			WriteJSON(w, we.Status, map[string]string{"error": we.Message, "code": we.Code})
		} else {
			WriteInternalError(w, "按时间窗查链路统计失败", err)
		}
		return nil, false
	}
	return win, true
}

// List 服务列表（数与迷你曲线按顶栏的时间窗，默认最近 15 分钟；按影响排序）；集群还没有快照时 404 not_found，没有链路数据时 200 + 空列表
func (h *ServicesHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{Series: true})
	if !ok {
		return
	}
	out, err := h.svc.ListServiceRows(r.Context(), clusterID, win)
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
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{Detail: true, Series: true, Service: name, Namespace: ns})
	if !ok {
		return
	}
	out, err := h.svc.GetServiceDetail(r.Context(), clusterID, ns, name, win)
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
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{})
	if !ok {
		return
	}
	out, err := h.svc.GetServiceMap(r.Context(), clusterID, win)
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
