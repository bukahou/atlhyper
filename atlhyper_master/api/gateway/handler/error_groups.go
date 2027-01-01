package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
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
	from, to, err = ParseTimeWindow(r, errorsDefaultWindow, now.UTC().Truncate(errorsAlignTo))
	if err == nil && to.Sub(from) > errorsMaxWindow {
		err = errors.New("时间范围最多 7 天")
	}
	return from, to, err
}

func callerCan(r *http.Request, perm middleware.Permission) bool {
	return middleware.Allowed(middleware.GetPrincipal(r.Context()).Level, perm)
}

// LogKindOf 这次请求的人读得到哪一类日志的正文（model.LogKindFor）
func LogKindOf(r *http.Request) string {
	return model.LogKindFor(callerCan(r, middleware.PermPodLogsRead))
}

// List GET /api/v2/errors?cluster_id&since|from&to&service&namespace&state&class&env
func (h *ErrorGroupsHandler) List(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "错误合并没有接上")
		return
	}
	q := r.URL.Query()
	clusterID := q.Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	state := q.Get("state")
	if state != "" && !validErrorState(state) {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "不认识的 state")
		return
	}
	class := q.Get("class")
	if class != "" && class != model.ErrorClassServer && class != model.ErrorClassClient {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "class 只能是 server 或 client")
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
	ns, ok := namespaceParam(r)
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "namespace 太长")
		return
	}
	from, to, err := h.errorsWindow(r)
	if err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}
	list, err := h.svc.List(r.Context(), errorgroups.ListQuery{
		ClusterID: clusterID, From: from, To: to, Service: q.Get("service"), Namespace: ns, State: state, Class: class, Env: env, EnvGroup: group,
		CanReadContent: callerCan(r, middleware.PermTracesRead), FreshFirst: true,
	})
	if err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, list)
}

// Detail GET /api/v2/errors/{fingerprint}?cluster_id&since|from&to
func (h *ErrorGroupsHandler) Detail(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "错误合并没有接上")
		return
	}
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	from, to, err := h.errorsWindow(r)
	if err != nil {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
		return
	}
	d, err := h.svc.Detail(r.Context(), errorgroups.DetailQuery{
		ClusterID: clusterID, Fingerprint: r.PathValue("fingerprint"), From: from, To: to,
		CanReadContent: callerCan(r, middleware.PermTracesRead), CanReadLogs: callerCan(r, middleware.PermLogsRead),
		WithIncident: true, CanReadInvestigation: CanReadInvestigation(r),
	})
	if err != nil {
		writeErrorGroupsError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, d)
}

// MarkKnown POST /api/v2/errors/{fingerprint}/known?cluster_id（标的人取自登录主体）
func (h *ErrorGroupsHandler) MarkKnown(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "错误合并没有接上")
		return
	}
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return
	}
	if err := h.svc.MarkKnown(r.Context(), clusterID, r.PathValue("fingerprint"), actorOf(r)); err != nil {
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
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "没有这一种错误")
	case errors.Is(err, errorgroups.ErrInvalidQuery):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "查询条件不合格")
	case errors.Is(err, model.ErrClusterOffline):
		WriteViewError(w, http.StatusServiceUnavailable, CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded):
		WriteViewError(w, http.StatusGatewayTimeout, CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.Is(err, errorgroups.ErrAgentQuery), errors.Is(err, model.ErrEnqueueFailed):
		WriteViewError(w, http.StatusBadGateway, CodeUpstreamUnavailable, "Station 查询失败")
	default:
		WriteError(w, http.StatusInternalServerError, "读取错误合并失败")
	}
}
