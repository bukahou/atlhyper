package handler

import (
	"context"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// CapacityHandler 基础设施 · 容量（S6）
type CapacityHandler struct {
	svc capacity.Capacity // nil = 没有接上（返回 404）
}

// NewCapacityHandler 创建容量 Handler
func NewCapacityHandler(svc capacity.Capacity) *CapacityHandler {
	return &CapacityHandler{svc: svc}
}

// capacityWorkloadKinds 路径里的工作负载类型（小写）→ K8s 的写法
var capacityWorkloadKinds = map[string]string{"deployment": "Deployment", "statefulset": "StatefulSet", "daemonset": "DaemonSet"}

func (h *CapacityHandler) ready(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.svc == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, "容量没有接上")
		return "", false
	}
	clusterID := r.URL.Query().Get("cluster_id")
	if clusterID == "" {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "缺少 cluster_id")
		return "", false
	}
	return clusterID, true
}

// Forecasts GET /api/v2/capacity/forecasts?cluster_id=
func (h *CapacityHandler) Forecasts(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.ready(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Forecasts(r.Context(), clusterID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "读容量预测失败")
		return
	}
	WriteJSON(w, http.StatusOK, out)
}

// ForecastDetail GET /api/v2/capacity/forecasts/{key}?cluster_id=
func (h *CapacityHandler) ForecastDetail(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.ready(w, r)
	if !ok {
		return
	}
	out, err := h.svc.ForecastDetail(r.Context(), clusterID, r.PathValue("key"))
	switch {
	case errors.Is(err, model.ErrCapacityNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "读容量预测失败")
	default:
		WriteJSON(w, http.StatusOK, out)
	}
}

// RefreshForecast POST /api/v2/capacity/forecasts/{key}/refresh?cluster_id=：手动重算这一项（capacity.refresh，不记审计）
func (h *CapacityHandler) RefreshForecast(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.ready(w, r)
	if !ok {
		return
	}
	out, err := h.svc.RefreshForecast(r.Context(), clusterID, r.PathValue("key"))
	var agentErr *agentquery.AgentError
	switch {
	case err == nil:
		WriteJSON(w, http.StatusOK, out)
	case errors.Is(err, model.ErrCapacityNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, model.ErrClusterOffline):
		WriteViewError(w, http.StatusServiceUnavailable, CodeClusterOffline, "集群不在线")
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &agentErr) && agentErr.Code == command.CodeTimeout:
		WriteViewError(w, http.StatusGatewayTimeout, CodeUpstreamTimeout, "等待 Station 结果超时")
	case errors.As(err, &agentErr):
		WriteViewError(w, http.StatusBadGateway, CodeUpstreamUnavailable, "暂时取不到每天的最大用量")
	default:
		WriteError(w, http.StatusInternalServerError, "重算容量预测失败")
	}
}

// Rightsizing GET /api/v2/capacity/rightsizing?cluster_id=
func (h *CapacityHandler) Rightsizing(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.ready(w, r)
	if !ok {
		return
	}
	out, err := h.svc.Rightsizing(r.Context(), clusterID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "读申请与实际失败")
		return
	}
	// 这张表 0 级可看；表里附带的方案与 /plans 同一条权限
	if out != nil {
		cp := *out
		cp.Plans = make([]model.ActionPlan, 0, len(out.Plans))
		if CanSeeOperators(r) {
			for i := range out.Plans {
				cp.Plans = append(cp.Plans, *redactPlan(r, &out.Plans[i]))
			}
		} else {
			cp.Items = make([]model.RightsizingItem, len(out.Items))
			for i, it := range out.Items {
				it.PlanOpen, it.OpenPlanID = false, ""
				cp.Items[i] = it
			}
		}
		out = &cp
	}
	WriteJSON(w, http.StatusOK, out)
}

// ProposePlan POST /api/v2/capacity/rightsizing/{namespace}/{kind}/{name}/plan?cluster_id=（建的人取自登录主体）
func (h *CapacityHandler) ProposePlan(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := h.ready(w, r)
	if !ok {
		return
	}
	kind, known := capacityWorkloadKinds[r.PathValue("kind")]
	if !known {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "kind 只能是 deployment / statefulset / daemonset")
		return
	}
	wl := model.CapacityWorkload{Kind: kind, Namespace: r.PathValue("namespace"), Name: r.PathValue("name")}
	plan, err := h.svc.ProposePlan(r.Context(), clusterID, wl, recordedActor(r))
	switch {
	case errors.Is(err, model.ErrCapacityNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, model.ErrCapacityNotPlanable):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrCapacityStale):
		WriteViewError(w, http.StatusConflict, CodeSuggestionStale, err.Error())
	case errors.Is(err, model.ErrCapacityNoSnapshot):
		WriteViewError(w, http.StatusConflict, CodeNoSnapshot, model.ErrCapacityNoSnapshot.Error())
	case errors.Is(err, model.ErrCapacityTargetMissing):
		WriteViewError(w, http.StatusConflict, CodeTargetMissing, err.Error())
	case errors.Is(err, model.ErrCapacityLowerUnproven):
		WriteViewError(w, http.StatusConflict, CodeLowerUnproven, err.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "生成方案失败")
	default:
		WriteJSON(w, http.StatusCreated, plan)
	}
}
