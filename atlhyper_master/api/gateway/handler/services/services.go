package services

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
)

// serviceListReader 只用这几个方法（service.Query 满足）
type serviceListReader interface {
	TracedServiceNamed(ctx context.Context, clusterID, namespace, name string, env *string) (tracedNamespace, tracedName string, tracedEnv *string, err error)
	ListServiceRows(ctx context.Context, clusterID string, win *model.APMWindow, scope apm.ServiceScope) (*model.ServiceListView, error)
	GetServiceDetail(ctx context.Context, clusterID, namespace, name string, win *model.APMWindow, env *string) (*model.ServiceDetailView, error)
	GetServiceMap(ctx context.Context, clusterID string, win *model.APMWindow) (*model.ServiceMapView, error)
	GetServiceDirectory(ctx context.Context, clusterID string) (*model.ServiceDirectoryView, error)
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
	FetchAPMWindow(r *http.Request, clusterID string, want handler.APMRequest) (*model.APMWindow, error)
}

// apmWindow 这次请求的时间窗统计；失败时已写好响应并返回 false
func (h *ServicesHandler) apmWindow(w http.ResponseWriter, r *http.Request, clusterID string, want handler.APMRequest) (*model.APMWindow, bool) {
	if h.window == nil {
		return nil, true
	}
	win, err := h.window.FetchAPMWindow(r, clusterID, want)
	if err != nil {
		var we *handler.WindowError
		if errors.As(err, &we) {
			handler.WriteJSON(w, we.Status, map[string]string{"error": we.Message, "code": we.Code})
		} else {
			handler.WriteInternalError(w, "按时间窗查链路统计失败", err)
		}
		return nil, false
	}
	return win, true
}

// List 服务列表（数与迷你曲线按顶栏的时间窗，默认最近 15 分钟；按影响排序）；集群还没有快照时 404 not_found，没有链路数据时 200 + 空列表
func (h *ServicesHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	group, ok := handler.EnvGroupParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, handler.EnvGroupInvalid)
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, handler.APMRequest{Series: true})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.list")
	out, err := h.svc.ListServiceRows(ctx, clusterID, win, apm.ServiceScope{Env: env, EnvGroup: group})
	done(handler.StepFailure(err, model.ErrSnapshotNotReady))
	if err != nil {
		handler.WriteServicesError(w, err, "读取服务列表失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Directory GET /api/v2/observe/services/directory：见过的服务的身份与环境清单；集群还没有快照时 404 not_found
func (h *ServicesHandler) Directory(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	out, err := h.svc.GetServiceDirectory(r.Context(), clusterID)
	if err != nil {
		handler.WriteInternalError(w, "读服务清单失败", err)
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Detail GET /api/v2/observe/services/{namespace}/{name}：一个服务的详情（name 是链路里的服务名或 K8s Service 名）；两边都没有时 404 not_found
func (h *ServicesHandler) Detail(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := handler.ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	env, ok := handler.EnvParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "env 太长")
		return
	}
	// 曲线只查这一个服务的：按链路里的名字查（请求里给的可以是 K8s Service 名）
	tracedNs, tracedName, tracedEnv, err := h.svc.TracedServiceNamed(r.Context(), clusterID, ns, name, env)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取服务详情失败")
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, handler.APMRequest{Parts: apmwindow.Parts{Topology: true, Operations: true}, Series: true, Service: tracedName, Namespace: tracedNs, Env: tracedEnv})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.detail")
	out, err := h.svc.GetServiceDetail(ctx, clusterID, ns, name, win, env)
	done(handler.StepFailure(err, model.ErrSnapshotNotReady))
	if err != nil {
		handler.WriteServicesError(w, err, "读取服务详情失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "链路数据里没有这个服务")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Map GET /api/v2/observe/services/map：依赖图；集群还没有快照时 404 not_found，没有拓扑数据时 200 + 空图
func (h *ServicesHandler) Map(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, handler.APMRequest{Parts: apmwindow.Parts{Topology: true}})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.map")
	out, err := h.svc.GetServiceMap(ctx, clusterID, win)
	done(handler.StepFailure(err, model.ErrSnapshotNotReady))
	if err != nil {
		handler.WriteServicesError(w, err, "读取依赖图失败")
		return
	}
	if out == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "这个集群还没有数据")
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}
