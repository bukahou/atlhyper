package code

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

// 错误页的时间范围：默认最近 1 小时，最多 7 天（ClickHouse 只留 7 天）；since 的终点对齐到 30 秒，
// 同一段时间里的重复请求落到同一个查询上（缓存与合并才有用）
const (
	errorsDefaultWindow = time.Hour
	errorsMaxWindow     = 7 * 24 * time.Hour
	errorsAlignTo       = 30 * time.Second
)

// ErrorGroupsHandler 错误合并（S4）的三个接口
type ErrorGroupsHandler struct {
	svc errorgroups.ErrorGroups // nil = 没有接上（404）
	now func() time.Time
}

// NewErrorGroupsHandler 创建错误合并 Handler
func NewErrorGroupsHandler(svc errorgroups.ErrorGroups) *ErrorGroupsHandler {
	return &ErrorGroupsHandler{svc: svc, now: time.Now}
}

// errorsWindow since（时长，如 1h、7d）或 from / to（RFC 3339）；都不给时最近 1 小时
func (h *ErrorGroupsHandler) errorsWindow(r *http.Request) (from, to time.Time, err error) {
	return errorsWindowAt(r, h.now())
}

// errorsWindowAt 错误页的时间段（since 或 from / to，最多 7 天；对齐到 errorsAlignTo，同一段时间命中同一份缓存）
func errorsWindowAt(r *http.Request, now time.Time) (from, to time.Time, err error) {
	if s := r.URL.Query().Get("since"); s != "" {
		d, perr := command.ParseSince(s)
		if perr != nil {
			return time.Time{}, time.Time{}, errors.New("since 要是正的时长（如 1h、7d）")
		}
		if d > errorsMaxWindow {
			return time.Time{}, time.Time{}, errors.New("时间范围最多 7 天")
		}
		to = now.UTC().Truncate(errorsAlignTo)
		return to.Add(-d), to, nil
	}
	from, to, err = handler.ParseTimeWindow(r, errorsDefaultWindow, now.UTC().Truncate(errorsAlignTo))
	if err == nil && to.Sub(from) > errorsMaxWindow {
		err = errors.New("时间范围最多 7 天")
	}
	return from, to, err
}

// List GET /api/v2/errors?cluster_id&since|from&to&service&namespace&state&class&env
func (h *ErrorGroupsHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "错误合并没有接上")
		return
	}
	q := r.URL.Query()
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	state := q.Get("state")
	if state != "" && !validErrorState(state) {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "不认识的 state")
		return
	}
	class := q.Get("class")
	if class != "" && class != model.ErrorClassServer && class != model.ErrorClassClient {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "class 只能是 server 或 client")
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
	ns, ok := handler.NamespaceParam(r)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "namespace 太长")
		return
	}
	from, to, err := h.errorsWindow(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	list, err := h.svc.List(r.Context(), errorgroups.ListQuery{
		ClusterID: clusterID, From: from, To: to, Service: q.Get("service"), Namespace: ns, State: state, Class: class, Env: env, EnvGroup: group,
		CanReadContent: handler.CallerCan(r, middleware.PermTracesRead), FreshFirst: true,
	})
	if err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, list)
}

// Detail GET /api/v2/errors/{fingerprint}?cluster_id&since|from&to
func (h *ErrorGroupsHandler) Detail(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "错误合并没有接上")
		return
	}
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	from, to, err := h.errorsWindow(r)
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return
	}
	d, err := h.svc.Detail(r.Context(), errorgroups.DetailQuery{
		ClusterID: clusterID, Fingerprint: r.PathValue("fingerprint"), From: from, To: to,
		CanReadContent: handler.CallerCan(r, middleware.PermTracesRead), CanReadLogs: handler.CallerCan(r, middleware.PermLogsRead),
		WithIncident: true, CanReadInvestigation: handler.CanReadInvestigation(r),
	})
	if err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, d)
}

// MarkKnown POST /api/v2/errors/{fingerprint}/known?cluster_id（标的人取自登录主体）
func (h *ErrorGroupsHandler) MarkKnown(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "错误合并没有接上")
		return
	}
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	if err := h.svc.MarkKnown(r.Context(), clusterID, r.PathValue("fingerprint"), handler.ActorOf(r)); err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func validErrorState(s string) bool {
	for _, v := range model.ErrorStates {
		if v == s {
			return true
		}
	}
	return false
}

// writeErrorGroupsError 错误 → 状态码与原因代码（原始错误只进日志，⛔ 不往外传）
func writeErrorGroupsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, model.ErrErrorGroupNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这一种错误")
	case errors.Is(err, errorgroups.ErrInvalidQuery):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "查询条件不合格")
	case errors.Is(err, model.ErrClusterOffline):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.Is(err, errorgroups.ErrAgentQuery), errors.Is(err, model.ErrEnqueueFailed):
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "Station 查询失败")
	default:
		handler.WriteError(w, http.StatusInternalServerError, "读取错误合并失败")
	}
}
