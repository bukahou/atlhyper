package aiops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// maxNewUsualItems 一起里最多几项（四种，留些余量）
const maxNewUsualItems = 16

// NewUsuals 把一起「持续变差」的事件认作新的平时、撤回（aiops.Engine 满足）
type NewUsuals interface {
	AcceptNewUsual(ctx context.Context, incidentID, by string, seen []aiops.NewUsualKey) error
	UndoNewUsual(ctx context.Context, incidentID, by string) error
}

// IncidentNewUsualHandler 「就当新的平时」
type IncidentNewUsualHandler struct {
	usuals NewUsuals // nil = 没接上（404）
}

// NewIncidentNewUsualHandler 创建 Handler
func NewIncidentNewUsualHandler(usuals NewUsuals) *IncidentNewUsualHandler {
	return &IncidentNewUsualHandler{usuals: usuals}
}

// seenNewUsual 提交的人看到的一项：哪一项、那时是多少（只为留在审计里，认下的是这一刻的数）
type seenNewUsual struct {
	aiops.NewUsualKey
	Now *float64 `json:"now"`
}

// Accept POST /api/v2/aiops/incidents/{id}/new-usual {"items": [{"entityKey": "…", "metric": "sustained_latency", "now": 480}]}
func (h *IncidentNewUsualHandler) Accept(w http.ResponseWriter, r *http.Request) {
	id, by, ok := h.prepare(w, r)
	if !ok {
		return
	}
	var body struct {
		Items []seenNewUsual `json:"items"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || len(body.Items) == 0 || len(body.Items) > maxNewUsualItems {
		handler.WriteFieldError(w, "items", "要带上看到的那几项 items")
		return
	}
	seen := make([]aiops.NewUsualKey, len(body.Items))
	for i, item := range body.Items {
		if item.EntityKey == "" || item.Metric == "" || item.Now == nil {
			handler.WriteFieldError(w, "items", "每一项都要写 entityKey、metric 与 now")
			return
		}
		seen[i] = item.NewUsualKey
	}
	h.reply(w, h.usuals.AcceptNewUsual(r.Context(), id, by, seen))
}

// Undo DELETE /api/v2/aiops/incidents/{id}/new-usual
func (h *IncidentNewUsualHandler) Undo(w http.ResponseWriter, r *http.Request) {
	id, by, ok := h.prepare(w, r)
	if !ok {
		return
	}
	h.reply(w, h.usuals.UndoNewUsual(r.Context(), id, by))
}

func (h *IncidentNewUsualHandler) prepare(w http.ResponseWriter, r *http.Request) (id, by string, ok bool) {
	id = r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return "", "", false
	}
	if h.usuals == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, model.ErrIncidentNotFound.Error())
		return "", "", false
	}
	by = middleware.GetPrincipal(r.Context()).OutsideName // 事件关掉的通知里写着是谁认的
	if by == "" {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要以用户身份操作")
		return "", "", false
	}
	return id, by, true
}

func (h *IncidentNewUsualHandler) reply(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, model.ErrIncidentNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.Is(err, aiops.ErrNewUsualNotLive), errors.Is(err, aiops.ErrNewUsualNotYet), errors.Is(err, aiops.ErrNewUsualNothing), errors.Is(err, aiops.ErrNewUsualOthers),
		errors.Is(err, aiops.ErrNewUsualChanged), errors.Is(err, aiops.ErrNewUsualNotInForce), errors.Is(err, aiops.ErrNewUsualBuiltOn):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeNewUsualChanged, err.Error())
	default:
		handler.WriteInternalError(w, "没有存下来", err)
	}
}
