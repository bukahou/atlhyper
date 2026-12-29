package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/probes"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// 请求体只有几个短字段
const maxProbeConfigBody = 4 << 10

// ProbesHandler SLO 页「从外面看」与探测配置（S1）
type ProbesHandler struct {
	svc probes.Probes // nil = 没有接上（返回 404）
}

// NewProbesHandler 创建外部探测 Handler
func NewProbesHandler(svc probes.Probes) *ProbesHandler {
	return &ProbesHandler{svc: svc}
}

func (h *ProbesHandler) ready(w http.ResponseWriter) bool {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "外部探测没有接上")
		return false
	}
	return true
}

func clusterParam(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.URL.Query().Get("cluster_id")
	if id == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return "", false
	}
	return id, true
}

// List GET /api/v2/probes?cluster_id
func (h *ProbesHandler) List(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w) {
		return
	}
	clusterID, ok := clusterParam(w, r)
	if !ok {
		return
	}
	out, err := h.svc.List(r.Context(), clusterID)
	if err != nil {
		writeProbeError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, out)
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
	WriteJSON(w, http.StatusOK, out)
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
	if out != nil && !CanSeeOperators(r) {
		cp := *out
		cp.Items = make([]model.ProbeTargetView, len(out.Items))
		for i, it := range out.Items {
			it.UpdatedBy = ""
			cp.Items[i] = it
		}
		out = &cp
	}
	WriteJSON(w, http.StatusOK, out)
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
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "请求体不合格")
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	out, err := h.svc.SetConfig(r.Context(), r.PathValue("host"), in, actorOf(r))
	if err != nil {
		writeProbeError(w, err)
		return
	}
	WriteJSON(w, http.StatusOK, out)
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
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "clusterId 与 reachable 都要给")
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	if err := h.svc.ConfirmOutside(r.Context(), in.ClusterID, r.PathValue("host"), *in.Reachable, actorOf(r)); err != nil {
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
		WriteFieldProblem(w, problem.Field, problem.Problem, problem.Params, "探测配置不合格")
	case errors.Is(err, probes.ErrInvalidParams):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrProbeHostUnknown):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, model.ErrClusterOffline):
		WriteViewError(w, http.StatusServiceUnavailable, CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded):
		WriteViewError(w, http.StatusGatewayTimeout, CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.As(err, &agentErr):
		switch agentErr.Code {
		case command.CodeTimeout:
			WriteViewError(w, http.StatusGatewayTimeout, CodeUpstreamTimeout, "查询超时")
		default:
			WriteViewError(w, http.StatusBadGateway, CodeUpstreamUnavailable, "暂时查不到探测结果")
		}
	default:
		WriteError(w, http.StatusInternalServerError, "读取外部探测失败")
	}
}
