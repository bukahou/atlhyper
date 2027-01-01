package handler

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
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
	FetchAPMWindow(r *http.Request, clusterID string, want APMRequest) (*model.APMWindow, error)
}

// APMRequest 这一页要哪些：服务统计之外的 Parts；Series 查同一个时间窗的分桶曲线（Service 非空时只查这个服务的，
// Env 非 nil 时只查这个环境的）
type APMRequest struct {
	Parts              apmwindow.Parts
	Series             bool
	Service, Namespace string
	Env                *string
}

// maxEnvParamLen env 参数的长度上限（与 Agent 指令的上限一致）
const maxEnvParamLen = 128

// envParam 查询参数 env：不带 = nil（全部环境）；带了（含空值 env=，表示未标环境）= 指向它。超长时 ok 为假
func envParam(r *http.Request) (env *string, ok bool) {
	return optionalParam(r, "env", maxEnvParamLen)
}

// EnvGroupInvalid env_group 写得不对时给看的人的一句
const EnvGroupInvalid = "env_group 要写成 production、dev 这样的一组"

// EnvGroupParam 查询参数 env_group：只看这一组环境的（apm.EnvGroupOf）；不带 = 空串（全部）。不认识的写法时 ok 为假
func EnvGroupParam(r *http.Request) (group string, ok bool) {
	group = r.URL.Query().Get("env_group")
	return group, group == "" || apm.ValidEnvGroup(group)
}

// namespaceParam 可选的 namespace 参数（与 env 同一种写法：没有 = 不分命名空间，namespace= 是没有命名空间的）
func namespaceParam(r *http.Request) (namespace *string, ok bool) {
	return optionalParam(r, "namespace", maxNamespaceParamLen)
}

// maxNamespaceParamLen K8s 命名空间名的上限（服务命名空间按同一个上限）
const maxNamespaceParamLen = 253

// optionalParam 可选参数：没有为 nil；有（含空串）时给它的值；超过 limit 个字节 ok = false
func optionalParam(r *http.Request, name string, limit int) (v *string, ok bool) {
	q := r.URL.Query()
	if !q.Has(name) {
		return nil, true
	}
	s := q.Get(name)
	return &s, len(s) <= limit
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
	env, ok := envParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
		return
	}
	group, ok := EnvGroupParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, EnvGroupInvalid)
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{Series: true})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.list")
	out, err := h.svc.ListServiceRows(ctx, clusterID, win, apm.ServiceScope{Env: env, EnvGroup: group})
	done(err)
	if err != nil {
		writeServicesError(w, err, "读取服务列表失败")
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// Directory GET /api/v2/observe/services/directory：见过的服务的身份与环境清单；集群还没有快照时 404 not_found
func (h *ServicesHandler) Directory(w http.ResponseWriter, r *http.Request) {
	clusterID := ClusterIDFromQuery(r)
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	out, err := h.svc.GetServiceDirectory(r.Context(), clusterID)
	if err != nil {
		WriteInternalError(w, "读服务清单失败", err)
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// writeServicesError 存储还没就绪、这几份没查到时 404 no_snapshot（不是「没有服务」，也不是「没有这个服务」），其余 500
func writeServicesError(w http.ResponseWriter, err error, msg string) {
	if errors.Is(err, model.ErrSnapshotNotReady) {
		WriteViewError(w, http.StatusNotFound, CodeNoSnapshot, "数据尚未就绪")
		return
	}
	writeError(w, http.StatusInternalServerError, msg)
}

// Detail GET /api/v2/observe/services/{namespace}/{name}：一个服务的详情（name 是链路里的服务名或 K8s Service 名）；两边都没有时 404 not_found
func (h *ServicesHandler) Detail(w http.ResponseWriter, r *http.Request) {
	clusterID, ns, name := ClusterIDFromQuery(r), r.PathValue("namespace"), r.PathValue("name")
	if clusterID == "" || ns == "" || name == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要带 cluster_id、命名空间与服务名")
		return
	}
	env, ok := envParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "env 太长")
		return
	}
	// 曲线只查这一个服务的：按链路里的名字查（请求里给的可以是 K8s Service 名）
	tracedNs, tracedName, tracedEnv, err := h.svc.TracedServiceNamed(r.Context(), clusterID, ns, name, env)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "读取服务详情失败")
		return
	}
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{Parts: apmwindow.Parts{Topology: true, Operations: true}, Series: true, Service: tracedName, Namespace: tracedNs, Env: tracedEnv})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.detail")
	out, err := h.svc.GetServiceDetail(ctx, clusterID, ns, name, win, env)
	done(err)
	if err != nil {
		writeServicesError(w, err, "读取服务详情失败")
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
	win, ok := h.apmWindow(w, r, clusterID, APMRequest{Parts: apmwindow.Parts{Topology: true}})
	if !ok {
		return
	}
	ctx, done := telemetry.Step(r.Context(), "assemble services.map")
	out, err := h.svc.GetServiceMap(ctx, clusterID, win)
	done(err)
	if err != nil {
		writeServicesError(w, err, "读取依赖图失败")
		return
	}
	if out == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "这个集群还没有数据")
		return
	}
	writeJSON(w, http.StatusOK, out)
}
