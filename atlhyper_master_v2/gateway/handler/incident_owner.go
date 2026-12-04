package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/incidentflow"
	"AtlHyper/atlhyper_master_v2/model"
)

// 转交留言的上限
const maxHandoffNote = 500

// IncidentOwnerHandler 事件的认领、转交、放手（A3）
type IncidentOwnerHandler struct {
	flow incidentflow.Owners // nil = 处理流程没有接上（写操作 404）
}

// NewIncidentOwnerHandler 创建处理人 Handler
func NewIncidentOwnerHandler(flow incidentflow.Owners) *IncidentOwnerHandler {
	return &IncidentOwnerHandler{flow: flow}
}

// AssigneeList 能接手事件的人
type AssigneeList struct {
	Users []incidentflow.Assignee `json:"users"`
}

// Claim POST /api/v2/aiops/incidents/{id}/claim
func (h *IncidentOwnerHandler) Claim(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	owner, err := h.flow.Claim(r.Context(), id, user)
	h.reply(w, mineFor(owner, user), err)
}

// Handoff POST /api/v2/aiops/incidents/{id}/handoff {"toUserId": 3, "note": "…"}
func (h *IncidentOwnerHandler) Handoff(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	var body struct {
		ToUserID *int64 `json:"toUserId"`
		Note     string `json:"note"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.ToUserID == nil || len([]rune(body.Note)) > maxHandoffNote {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要给 toUserId，留言不超过 500 字")
		return
	}
	owner, err := h.flow.Handoff(r.Context(), id, user, *body.ToUserID, body.Note)
	h.reply(w, mineFor(owner, user), err)
}

// Release POST /api/v2/aiops/incidents/{id}/release
func (h *IncidentOwnerHandler) Release(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	err := h.flow.Release(r.Context(), id, user)
	h.reply(w, nil, err)
}

// Assignable GET /api/v2/users/assignable：能接手事件的人（只给 id 与显示名；不含请求的人自己）
func (h *IncidentOwnerHandler) Assignable(w http.ResponseWriter, r *http.Request) {
	out := AssigneeList{Users: []incidentflow.Assignee{}}
	if h.flow != nil {
		self, _ := middleware.GetUserID(r.Context())
		users, err := h.flow.Assignable(r.Context(), self)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "读取用户失败")
			return
		}
		out.Users = users
	}
	WriteJSON(w, http.StatusOK, out)
}

func (h *IncidentOwnerHandler) prepare(w http.ResponseWriter, r *http.Request) (string, int64, bool) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "事件编号不对")
		return "", 0, false
	}
	if h.flow == nil {
		WriteViewError(w, http.StatusNotFound, CodeNotFound, model.ErrIncidentNotFound.Error())
		return "", 0, false
	}
	user, ok := middleware.GetUserID(r.Context())
	if !ok {
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, "要以用户身份操作")
		return "", 0, false
	}
	return id, user, true
}

// mineFor 处理人是不是这次操作的人（认领后是自己，转交后是别人）
func mineFor(owner *aiops.IncidentOwner, user int64) *aiops.IncidentOwner {
	if owner == nil {
		return nil
	}
	o := *owner
	o.Mine = o.UserID == user
	return &o
}

// OwnerReply 认领 / 转交 / 放手后的处理人（放手后为 null）
type OwnerReply struct {
	Owner any `json:"owner"`
}

func (h *IncidentOwnerHandler) reply(w http.ResponseWriter, owner any, err error) {
	switch {
	case errors.Is(err, model.ErrIncidentNotFound):
		WriteViewError(w, http.StatusNotFound, CodeNotFound, err.Error())
	case errors.Is(err, incidentflow.ErrNotActive), errors.Is(err, incidentflow.ErrNoOwner):
		WriteViewError(w, http.StatusConflict, CodePlanState, err.Error())
	case errors.Is(err, incidentflow.ErrTargetNotAllowed):
		WriteViewError(w, http.StatusBadRequest, CodeInvalidParams, err.Error())
	case err != nil:
		WriteError(w, http.StatusInternalServerError, "处理失败")
	default:
		WriteJSON(w, http.StatusOK, OwnerReply{Owner: owner})
	}
}
