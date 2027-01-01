package infra

import (
	"context"
	"errors"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
)

// podSeriesDefaultWindow 不给 from / to 时看最近 1 小时
const podSeriesDefaultWindow = time.Hour

// PodSeriesHandler Pod 的资源曲线（kubelet 统计）：一个 Pod，或一个工作负载的所有 Pod
type PodSeriesHandler struct {
	svc podmetrics.PodMetrics // nil = 没有接上（返回 404）
}

// NewPodSeriesHandler 创建 Pod 曲线 Handler
func NewPodSeriesHandler(svc podmetrics.PodMetrics) *PodSeriesHandler {
	return &PodSeriesHandler{svc: svc}
}

func (h *PodSeriesHandler) params(w http.ResponseWriter, r *http.Request) (clusterID string, win podmetrics.Window, ok bool) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "Pod 曲线没有接上")
		return "", win, false
	}
	if clusterID, ok = handler.RequireClusterID(w, r); !ok {
		return "", win, false
	}
	from, to, err := handler.ParseTimeWindow(r, podSeriesDefaultWindow, time.Now())
	if err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
		return "", win, false
	}
	return clusterID, podmetrics.Window{From: from, To: to}, true
}

// Pod GET /api/v2/observe/metrics/pods/{namespace}/{name}/series?cluster_id&metric&from&to
func (h *PodSeriesHandler) Pod(w http.ResponseWriter, r *http.Request) {
	clusterID, win, ok := h.params(w, r)
	if !ok {
		return
	}
	out, err := h.svc.PodSeries(r.Context(), clusterID, r.PathValue("namespace"), r.PathValue("name"), r.URL.Query().Get("metric"), win)
	if err != nil {
		writePodSeriesError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Workload GET /api/v2/observe/metrics/workloads/{namespace}/{kind}/{name}/series?cluster_id&metric&from&to
func (h *PodSeriesHandler) Workload(w http.ResponseWriter, r *http.Request) {
	clusterID, win, ok := h.params(w, r)
	if !ok {
		return
	}
	out, err := h.svc.WorkloadSeries(r.Context(), clusterID, r.PathValue("namespace"), r.PathValue("kind"), r.PathValue("name"), r.URL.Query().Get("metric"), win)
	if err != nil {
		writePodSeriesError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// writePodSeriesError 按错误类别给状态码（⛔ 不比较文案；Agent 的原始错误不往外传）
func writePodSeriesError(w http.ResponseWriter, err error) {
	var agentErr *agentquery.AgentError
	switch {
	case errors.Is(err, podmetrics.ErrInvalidParams), errors.Is(err, agentquery.ErrInvalidQuery):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, podmetrics.ErrWorkloadNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.Is(err, model.ErrClusterOffline):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.As(err, &agentErr) && agentErr.Code == command.CodeTimeout:
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "查询超时")
	case errors.As(err, &agentErr):
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "暂时查不到 Pod 的资源曲线")
	default:
		handler.WriteError(w, http.StatusInternalServerError, "读取 Pod 的资源曲线失败")
	}
}
