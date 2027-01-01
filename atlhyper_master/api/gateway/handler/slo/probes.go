package slo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/command"
	"AtlHyper/model/probe"
)

// 请求体只有几个短字段
const maxProbeConfigBody = 4 << 10

// ProbesHandler 一个网址从外面打开的曲线与探测配置（各网址现在的状态在 SLO 页那张表里，见 sloview.Page）
type ProbesHandler struct {
	svc probes.Probes // nil = 没有接上（返回 404）
}

// NewProbesHandler 创建外部探测 Handler
func NewProbesHandler(svc probes.Probes) *ProbesHandler {
	return &ProbesHandler{svc: svc}
}

func (h *ProbesHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "外部探测没有接上")
		return false
	}
	return true
}

func clusterParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, ok := handler.RequireClusterID(w, r)
	if !ok {
		return "", false
	}
	return id, true
}

// Series GET /api/v2/probes/{host}/series?cluster_id&window
func (h *ProbesHandler) Series(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, ok := clusterParam(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Series(r.Context(), clusterID, r.PathValue("host"), r.URL.Query().Get("window"))
	if err != nil {
		writeProbeError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// Config GET /api/v2/probes/config?cluster_id
func (h *ProbesHandler) Config(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, ok := clusterParam(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Config(r.Context(), clusterID)
	if err != nil {
		writeProbeError(w, err)
		return
	}
	if out != nil && !handler.CanSeeOperators(r) {
		cp := *out
		cp.Items = make([]model.ProbeTargetView, len(out.Items))
		for i, it := range out.Items {
			it.UpdatedBy = ""
			cp.Items[i] = it
		}
		out = &cp
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// SetConfig PUT /api/v2/probes/config/{host}（改的人取自登录主体）
func (h *ProbesHandler) SetConfig(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var in model.ProbeConfigInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProbeConfigBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格")
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	out, err := h.svc.SetConfig(r.Context(), r.PathValue("host"), in, handler.ActorOf(r))
	if err != nil {
		writeProbeError(w, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

// ConfirmOutside PUT /api/v2/probes/outside/{host}：从外面打开试过、打得开（reachable 为假是撤回）；确认的人取自登录主体
func (h *ProbesHandler) ConfirmOutside(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	var in model.ProbeOutsideInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxProbeConfigBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.Reachable == nil || in.ClusterID == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "clusterId 与 reachable 都要给")
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	if err := h.svc.ConfirmOutside(r.Context(), in.ClusterID, r.PathValue("host"), *in.Reachable, handler.ActorOf(r)); err != nil {
		writeProbeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// writeProbeError 错误 → 状态码与原因代码（Agent 的原始错误只进日志，不往外传）
func writeProbeError(w http.ResponseWriter, err error) {
	var agentErr *probes.AgentQueryError
	var problem *probe.TargetProblem
	switch {
	case errors.As(err, &problem):
		handler.WriteFieldProblem(w, problem.Field, problem.Problem, problem.Params, "探测配置不合格")
	case errors.Is(err, probes.ErrInvalidParams):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrProbeHostUnknown):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.Is(err, model.ErrClusterOffline):
		handler.WriteViewError(w, http.StatusServiceUnavailable, handler.CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.As(err, &agentErr):
		switch agentErr.Code {
		case command.CodeTimeout:
			handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "查询超时")
		default:
			handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "暂时查不到探测结果")
		}
	default:
		handler.WriteError(w, http.StatusInternalServerError, "读取外部探测失败")
	}
}
