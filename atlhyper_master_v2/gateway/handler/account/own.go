package account

import (
	"net/http"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// 登录着的人改自己的账号。能改哪几样见 /auth/me 的 account

// ChangePasswordRequest 改自己的密码：code 与 currentPassword 恰好给一样
type ChangePasswordRequest struct {
	Code            string `json:"code,omitempty"`
	CurrentPassword string `json:"currentPassword,omitempty"`
	NewPassword     string `json:"newPassword"`
}

// PasswordChangedResponse 密码已经改好，他的登录全部作废了，发起的这一条也是；两项的意思同 PasswordSetResponse，登录之后才处理得了
type PasswordChangedResponse struct {
	Message      string `json:"message"`
	SessionsKept bool   `json:"sessionsKept"`
	ProgramsKept bool   `json:"programsKept"`
}

// ChangePassword 改自己的密码：所有的登录都退出，这台也要用新密码重新登录
// POST /api/v2/auth/account/password
func (h *Handler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	var req ChangePasswordRequest
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	changed, err := h.accounts.ChangePassword(r.Context(), p.UserID, localaccounts.PasswordProof{Code: req.Code, Current: req.CurrentPassword}, req.NewPassword, h.client(r))
	if err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, h.accounts.Rules())
		return
	}
	handler.ClearSession(w)
	storeDevice(w, changed.Device)
	handler.WriteJSON(w, http.StatusOK, PasswordChangedResponse{Message: "密码已改好", SessionsKept: changed.SessionsKept, ProgramsKept: changed.ProgramsKept})
}

// passwordOwner 本人（审计的对象也是他）。用外部账号登录的没有密码，已写出 409 并返回 false
func passwordOwner(w http.ResponseWriter, r *http.Request) (middleware.Principal, bool) {
	p := middleware.GetPrincipal(r.Context())
	middleware.RecordAuditTarget(r.Context(), "", p.Name)
	if p.Kind != database.UserKindLocal {
		WriteFailure(r.Context(), w, &model.MemberProtected{Reason: model.ProtectedSocial}, SignedIn, Rules{})
		return p, false
	}
	return p, true
}

// SendOwnPasswordCode 往自己账号上的那个邮箱寄一个改密码的验证码（⛔ 不收地址）
// POST /api/v2/auth/account/password/code
func (h *Handler) SendOwnPasswordCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Language string `json:"language"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	language, ok := mailLanguage(w, req.Language)
	if !ok {
		return
	}
	if err := h.accounts.MailOwnPasswordCode(r.Context(), p.UserID, language, h.client(r)); err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	h.writeCodeSent(w)
}

// Rename 改自己的名字
// POST /api/v2/auth/account/name
func (h *Handler) Rename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	if err := h.accounts.Rename(r.Context(), p.UserID, req.Name); err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "名字已改好"})
}

func ownLogin(p middleware.Principal) localaccounts.Login {
	return localaccounts.Login{UserID: p.UserID, SessionID: p.SessionID, AuthenticatedAt: p.AuthenticatedAt}
}

// StartOwnEmail 没有邮箱的账号补一个，第一步：往这个邮箱寄验证码
// POST /api/v2/auth/account/email/start
func (h *Handler) StartOwnEmail(w http.ResponseWriter, r *http.Request) {
	var req MailCodeRequest
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	language, ok := mailLanguage(w, req.Language)
	if !ok {
		return
	}
	if err := h.accounts.MailOwnEmailCode(r.Context(), ownLogin(p), req.Email, language, h.client(r)); err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	h.writeCodeSent(w)
}

// FinishOwnEmail 没有邮箱的账号补一个，第二步：交验证码
// POST /api/v2/auth/account/email/finish
func (h *Handler) FinishOwnEmail(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !decode(w, r, &req) {
		return
	}
	p, ok := passwordOwner(w, r)
	if !ok {
		return
	}
	was, err := h.accounts.AddOwnEmail(r.Context(), ownLogin(p), req.Email, req.Code)
	if err != nil {
		WriteFailure(r.Context(), w, err, SignedIn, Rules{})
		return
	}
	now, _ := membership.ParseEmail(req.Email)
	middleware.RecordAuditDetail(r.Context(), database.EmailChange{From: was, To: now})
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "邮箱已补上"})
}
