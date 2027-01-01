package aiops

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/shared/model"
)

const maxPostmortemBody = 64 << 10

// PostmortemHandler 复盘（A4）：读、改正文与后续事项、（重新）起草、确认、标不需要
type PostmortemHandler struct {
	svc postmortem.Postmortems // nil = 没有接上（一律 404）
}

// NewPostmortemHandler 创建复盘 Handler
func NewPostmortemHandler(svc postmortem.Postmortems) *PostmortemHandler {
	return &PostmortemHandler{svc: svc}
}

// Get GET /api/v2/aiops/incidents/{id}/postmortem
func (h *PostmortemHandler) Get(w http.ResponseWriter, r *http.Request) {
	h.do(w, r, func(id string) (*model.Postmortem, error) { return h.svc.Get(r.Context(), id) })
}

// Update PUT /api/v2/aiops/incidents/{id}/postmortem
func (h *PostmortemHandler) Update(w http.ResponseWriter, r *http.Request) {
	h.do(w, r, func(id string) (*model.Postmortem, error) {
		var upd model.PostmortemUpdate
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPostmortemBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&upd); err != nil {
			return nil, errBadBody
		}
		return h.svc.Update(r.Context(), id, upd)
	})
}

// PostmortemDraftRequest 起草的请求体（可以不带）
type PostmortemDraftRequest struct {
	// ReplaceEdited 现在的稿有人写过或改过时，确认用新稿换掉整篇正文；不带时有人改过的不起草（409 postmortem_edited）
	ReplaceEdited bool `json:"replaceEdited"`
}

// Draft POST /api/v2/aiops/incidents/{id}/postmortem/draft：后台起草，立即返回（drafting = true）
func (h *PostmortemHandler) Draft(w http.ResponseWriter, r *http.Request) {
	h.do(w, r, func(id string) (*model.Postmortem, error) {
		var in PostmortemDraftRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPostmortemBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&in); err != nil && !errors.Is(err, io.EOF) { // 不带请求体 = 都用默认
			return nil, errBadBody
		}
		return h.svc.Draft(r.Context(), id, handler.RequesterOf(r), in.ReplaceEdited)
	})
}

// Confirm POST /api/v2/aiops/incidents/{id}/postmortem/confirm（确认人取自登录主体）
func (h *PostmortemHandler) Confirm(w http.ResponseWriter, r *http.Request) {
	h.do(w, r, func(id string) (*model.Postmortem, error) { return h.svc.Confirm(r.Context(), id, handler.ActorOf(r)) })
}

// Skip POST /api/v2/aiops/incidents/{id}/postmortem/skip
func (h *PostmortemHandler) Skip(w http.ResponseWriter, r *http.Request) {
	h.do(w, r, func(id string) (*model.Postmortem, error) { return h.svc.Skip(r.Context(), id, handler.ActorOf(r)) })
}

var errBadBody = errors.New("请求体不合格")

func (h *PostmortemHandler) do(w http.ResponseWriter, r *http.Request, fn func(id string) (*model.Postmortem, error)) {
	if h.svc == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, "复盘没有接上")
		return
	}
	id := r.PathValue("id")
	if id == "" || len(id) > 64 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return
	}
	p, err := fn(id)
	switch {
	case errors.Is(err, errBadBody):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrPostmortemInvalid):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case errors.Is(err, model.ErrPostmortemNotFound), errors.Is(err, model.ErrPostmortemNoDrafting):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.Is(err, model.ErrPostmortemState):
		handler.WriteViewError(w, http.StatusConflict, handler.CodePostmortemState, err.Error())
	case errors.Is(err, model.ErrPostmortemEdited):
		handler.WriteViewError(w, http.StatusConflict, handler.CodePostmortemEdited, err.Error())
	case errors.Is(err, model.ErrPostmortemDrafting):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeDrafting, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "处理复盘失败")
	default:
		handler.WriteJSON(w, http.StatusOK, p)
	}
}
