// applicants.go 第一次用外部账号登录、要管理员批准的人，与预先批准的邮箱。能不能做由 service 判（operations/applicants.go）

package admin

import (
	"context"
	"net/http"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/model"
)

// ApplicantQuery / ApplicantOps 本 handler 所需的最小 service 能力
type ApplicantQuery interface {
	GetUserByID(ctx context.Context, id int64) (*database.User, error)
	GetAdmissions(ctx context.Context) (*model.Admissions, error)
}

type ApplicantOps interface {
	ApproveApplicant(ctx context.Context, by model.Operator, userID int64, seen model.ApplicantState, role int) error
	RejectApplicant(ctx context.Context, userID int64) error
	DeleteApplicant(ctx context.Context, userID int64) error
	PreapproveEmail(ctx context.Context, by model.Operator, email string, role int) (*model.PreapprovalAdded, error)
	RemovePreapproval(ctx context.Context, email string) error
}

// ApplicantHandler 等批准的人与预先批准的名单
type ApplicantHandler struct {
	querySvc ApplicantQuery
	opsSvc   ApplicantOps
}

// NewApplicantHandler 创建 ApplicantHandler
func NewApplicantHandler(querySvc ApplicantQuery, opsSvc ApplicantOps) *ApplicantHandler {
	return &ApplicantHandler{querySvc: querySvc, opsSvc: opsSvc}
}

type admissionsResponse struct {
	Message string            `json:"message"`
	Data    *model.Admissions `json:"data"`
}

// List 谁在等批准、谁没有通过、预先批准了哪些邮箱
// GET /api/v2/user/applicants
func (h *ApplicantHandler) List(w http.ResponseWriter, r *http.Request) {
	admissions, err := h.querySvc.GetAdmissions(r.Context())
	if err != nil {
		handler.WriteInternalError(w, "读等批准的人失败", err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, admissionsResponse{Message: "获取成功", Data: admissions})
}

// ApproveApplicantRequest 批准一个人
type ApproveApplicantRequest struct {
	UserID int64 `json:"userId"`
	// Seen 动手的人看到他在哪一步：这期间别人处理过了就不再改
	Seen model.ApplicantState `json:"seen"`
	// Role 必填：给几级
	Role *int `json:"role"`
}

// Approve 批准：给他一个等级，他下一次登录就进来。没通过的也能改成批准
// POST /api/v2/user/applicants/approve
func (h *ApplicantHandler) Approve(w http.ResponseWriter, r *http.Request) {
	var req ApproveApplicantRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Seen != model.ApplicantWaiting && req.Seen != model.ApplicantRejected {
		handler.WriteFieldError(w, "seen", "seen 必填，取 waiting 或 rejected")
		return
	}
	if req.Role == nil {
		handler.WriteFieldError(w, "role", "role 必填，取 1–3")
		return
	}
	h.do(w, r, req.UserID, "已批准", func(ctx context.Context) error {
		return h.opsSvc.ApproveApplicant(ctx, operatorOf(r), req.UserID, req.Seen, *req.Role)
	})
}

// Reject 拒绝一个在等批准的
// POST /api/v2/user/applicants/reject
func (h *ApplicantHandler) Reject(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if decode(w, r, &req) {
		h.do(w, r, req.UserID, "已拒绝", func(ctx context.Context) error { return h.opsSvc.RejectApplicant(ctx, req.UserID) })
	}
}

// Delete 删掉一个没通过的：他再来是一次新的申请
// POST /api/v2/user/applicants/delete
func (h *ApplicantHandler) Delete(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if decode(w, r, &req) {
		h.do(w, r, req.UserID, "已删除", func(ctx context.Context) error { return h.opsSvc.DeleteApplicant(ctx, req.UserID) })
	}
}

// do 对一个还没进来的人做一步，审计记着是谁。已经没有这个人（过期清掉了、别人删了）与状态变了一样：刷新再看
func (h *ApplicantHandler) do(w http.ResponseWriter, r *http.Request, userID int64, done string, act func(ctx context.Context) error) {
	if userID <= 0 {
		handler.WriteFieldError(w, "userId", "用户 ID 不能为空")
		return
	}
	user, err := h.querySvc.GetUserByID(r.Context(), userID)
	if err != nil {
		handler.WriteInternalError(w, "查询用户失败", err)
		return
	}
	if user != nil && user.IsPerson() {
		middleware.RecordAuditTarget(r.Context(), "", user.Label())
	}
	if err := act(r.Context()); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, done)
}

// PreapproveRequest 预先批准一个邮箱
type PreapproveRequest struct {
	Email string `json:"email"`
	// Role 必填：第一次来就是这一级
	Role *int `json:"role"`
}

type preapprovalAddedResponse struct {
	Message string                  `json:"message"`
	Data    *model.PreapprovalAdded `json:"data"`
}

// Preapprove 把一个邮箱加进预先批准的名单
// POST /api/v2/user/preapproved/add
func (h *ApplicantHandler) Preapprove(w http.ResponseWriter, r *http.Request) {
	var req PreapproveRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Role == nil {
		handler.WriteFieldError(w, "role", "role 必填，取 1–3")
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", database.NormalizeEmail(req.Email))
	added, err := h.opsSvc.PreapproveEmail(r.Context(), operatorOf(r), req.Email, *req.Role)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, preapprovalAddedResponse{Message: "已加进名单", Data: added})
}

// EmailRequest 名单里的一个邮箱
type EmailRequest struct {
	Email string `json:"email"`
}

// RemovePreapproved 从预先批准的名单里去掉一个邮箱
// POST /api/v2/user/preapproved/remove
func (h *ApplicantHandler) RemovePreapproved(w http.ResponseWriter, r *http.Request) {
	var req EmailRequest
	if !decode(w, r, &req) {
		return
	}
	middleware.RecordAuditTarget(r.Context(), "", database.NormalizeEmail(req.Email))
	if err := h.opsSvc.RemovePreapproval(r.Context(), req.Email); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "已从名单里去掉")
}
