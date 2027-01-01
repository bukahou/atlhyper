package settings

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/shared/model"
)

const maxConditionBody = 8 << 10

// ConditionsHandler 告警条件（A5）：列表（带「现在」一列）、新建、修改、删除
type ConditionsHandler struct {
	svc alertcond.Conditions // nil = 没有接上（列表为空，写操作 404）
}

// NewConditionsHandler 创建告警条件 Handler
func NewConditionsHandler(svc alertcond.Conditions) *ConditionsHandler {
	return &ConditionsHandler{svc: svc}
}

// List GET /api/v2/notify/conditions?cluster_id=
func (h *ConditionsHandler) List(w http.ResponseWriter, r *http.Request) {
	clusterID, ok := handler.RequireClusterID(w, r)
	if !ok {
		return
	}
	if h.svc == nil {
		handler.WriteJSON(w, http.StatusOK, model.ConditionList{Conditions: []*model.AlertCondition{}, Options: model.ConditionOptionsNow(), Services: []model.ConditionServiceOption{}})
		return
	}
	list, err := h.svc.List(r.Context(), clusterID)
	if err != nil {
		handler.WriteError(w, http.StatusInternalServerError, "读取告警条件失败")
		return
	}
	content := handler.CanReadTraceContent(r)
	for _, c := range list.Conditions {
		c.TargetError = c.TargetError.ForReader(content)
	}
	handler.WriteJSON(w, http.StatusOK, list)
}

// Create POST /api/v2/notify/conditions（建立人取自登录主体）
func (h *ConditionsHandler) Create(w http.ResponseWriter, r *http.Request) {
	in, ok := h.decode(w, r)
	if !ok {
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	c, err := h.svc.Create(r.Context(), in, handler.ActorOf(r))
	if c != nil {
		c.TargetError = c.TargetError.ForReader(handler.CanReadTraceContent(r))
	}
	if err == nil && c != nil {
		// 新条件的编号在响应里、不在路径上：交给审计当对象（与修改、删除同一种写法）
		middleware.RecordAuditTarget(r.Context(), "", c.ID)
	}
	h.reply(w, http.StatusCreated, c, err)
}

// Update PUT /api/v2/notify/conditions/{id}
func (h *ConditionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	in, ok := h.decode(w, r)
	if !ok {
		return
	}
	middleware.RecordAuditCluster(r.Context(), in.ClusterID)
	c, err := h.svc.Update(r.Context(), r.PathValue("id"), in)
	if c != nil {
		c.TargetError = c.TargetError.ForReader(handler.CanReadTraceContent(r))
	}
	h.reply(w, http.StatusOK, c, err)
}

// Preview POST /api/v2/notify/conditions/preview（请求体 = 条件，不保存）：照它回放过去 7 天会触发几次
func (h *ConditionsHandler) Preview(w http.ResponseWriter, r *http.Request) {
	in, ok := h.decode(w, r)
	if !ok {
		return
	}
	p, err := h.svc.Preview(r.Context(), in)
	switch {
	case errors.Is(err, model.ErrConditionInvalid):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, context.DeadlineExceeded):
		handler.WriteViewError(w, http.StatusGatewayTimeout, handler.CodeUpstreamTimeout, "查历史超时")
	case err != nil:
		handler.WriteViewError(w, http.StatusBadGateway, handler.CodeUpstreamUnavailable, "查历史失败")
	default:
		handler.WriteJSON(w, http.StatusOK, p)
	}
}

// Delete DELETE /api/v2/notify/conditions/{id}
func (h *ConditionsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "告警条件没有接上")
		return
	}
	if clusterID, ok := h.svc.ClusterOf(r.Context(), r.PathValue("id")); ok {
		middleware.RecordAuditCluster(r.Context(), clusterID)
	}
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		h.reply(w, 0, nil, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *ConditionsHandler) decode(w http.ResponseWriter, r *http.Request) (model.ConditionInput, bool) {
	var in model.ConditionInput
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "告警条件没有接上")
		return in, false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxConditionBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "请求体不合格")
		return in, false
	}
	return in, true
}

func (h *ConditionsHandler) reply(w http.ResponseWriter, status int, c *model.AlertCondition, err error) {
	switch {
	case errors.Is(err, model.ErrConditionInvalid), errors.Is(err, model.ErrConditionTooMany):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrConditionNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "没有这条告警条件")
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "保存告警条件失败")
	default:
		handler.WriteJSON(w, status, c)
	}
}
