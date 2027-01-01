package aiops

import (
	"encoding/json"
	"errors"
	"net/http"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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

// Claim POST /api/v2/aiops/incidents/{id}/claim {"ownerVersion": 2}
func (h *IncidentOwnerHandler) Claim(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	seen, ok := seenVersion(w, r)
	if !ok {
		return
	}
	owner, err := h.flow.Claim(r.Context(), id, user, seen)
	h.reply(w, mineFor(r, owner, user), err)
}

// Handoff POST /api/v2/aiops/incidents/{id}/handoff {"toUserId": 3, "note": "…", "ownerVersion": 2}
func (h *IncidentOwnerHandler) Handoff(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	var body struct {
		ToUserID     *int64 `json:"toUserId"`
		Note         string `json:"note"`
		OwnerVersion *int64 `json:"ownerVersion"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.ToUserID == nil || len([]rune(body.Note)) > maxHandoffNote {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要给 toUserId，留言不超过 500 字")
		return
	}
	if body.OwnerVersion == nil || *body.OwnerVersion < 0 {
		handler.WriteFieldError(w, "ownerVersion", "要带上看到的处理人版本 ownerVersion（不小于 0）")
		return
	}
	owner, err := h.flow.Handoff(r.Context(), id, user, *body.ToUserID, body.Note, *body.OwnerVersion)
	h.reply(w, mineFor(r, owner, user), err)
}

// Release POST /api/v2/aiops/incidents/{id}/release {"ownerVersion": 2}
func (h *IncidentOwnerHandler) Release(w http.ResponseWriter, r *http.Request) {
	id, user, ok := h.prepare(w, r)
	if !ok {
		return
	}
	seen, ok := seenVersion(w, r)
	if !ok {
		return
	}
	err := h.flow.Release(r.Context(), id, user, seen)
	h.reply(w, nil, err)
}

// seenVersion 认领、放手的请求体 {"ownerVersion": n}：提交的人看到的处理人版本。
// 缺了不按 0 去改（改版前的页面不带它）：回 400，页面刷新后带上再提交
func seenVersion(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var body struct {
		OwnerVersion *int64 `json:"ownerVersion"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.OwnerVersion == nil || *body.OwnerVersion < 0 {
		handler.WriteFieldError(w, "ownerVersion", "要带上看到的处理人版本 ownerVersion（不小于 0）")
		return 0, false
	}
	return *body.OwnerVersion, true
}

// Assignable GET /api/v2/users/assignable：能接手事件的人（只给 id 与显示名；不含请求的人自己）
func (h *IncidentOwnerHandler) Assignable(w http.ResponseWriter, r *http.Request) {
	out := AssigneeList{Users: []incidentflow.Assignee{}}
	if h.flow != nil {
		self, _ := middleware.GetUserID(r.Context())
		users, err := h.flow.Assignable(r.Context(), self)
		if err != nil {
			handler.WriteError(w, http.StatusInternalServerError, "读取用户失败")
			return
		}
		out.Users = users
	}
	handler.WriteJSON(w, http.StatusOK, out)
}

func (h *IncidentOwnerHandler) prepare(w http.ResponseWriter, r *http.Request) (string, int64, bool) {
	id := r.PathValue("id")
	if id == "" || len(id) > 128 {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "事件编号不对")
		return "", 0, false
	}
	if h.flow == nil {
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, model.ErrIncidentNotFound.Error())
		return "", 0, false
	}
	user, ok := middleware.GetUserID(r.Context())
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "要以用户身份操作")
		return "", 0, false
	}
	return id, user, true
}

// mineFor 处理人是不是这次操作的人（认领后是自己，转交后是别人）
func mineFor(r *http.Request, owner *aiops.IncidentOwner, user int64) *aiops.IncidentOwner {
	o := owner.WithName(middleware.NamesForPages(r.Context()))
	if o != nil {
		o.Mine = o.UserID == user
	}
	return o
}

// OwnerReply 认领 / 转交 / 放手后的处理人（放手后为 null）
type OwnerReply struct {
	Owner any `json:"owner"`
}

func (h *IncidentOwnerHandler) reply(w http.ResponseWriter, owner any, err error) {
	switch {
	case errors.Is(err, model.ErrIncidentNotFound):
		handler.WriteViewError(w, http.StatusNotFound, handler.CodeNotFound, err.Error())
	case errors.Is(err, incidentflow.ErrNotActive), errors.Is(err, incidentflow.ErrNoOwner):
		handler.WriteViewError(w, http.StatusConflict, handler.CodePlanState, err.Error())
	case errors.Is(err, incidentflow.ErrOwnerChanged):
		handler.WriteViewError(w, http.StatusConflict, handler.CodeOwnerChanged, err.Error())
	case errors.Is(err, incidentflow.ErrTargetNotAllowed):
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, err.Error())
	case err != nil:
		handler.WriteError(w, http.StatusInternalServerError, "处理失败")
	default:
		handler.WriteJSON(w, http.StatusOK, OwnerReply{Owner: owner})
	}
}
