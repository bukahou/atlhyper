package account

import (
	"math"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/shared/wording"
)

// 还没登录的人凭寄到邮箱的验证码设密码。⛔ 回答里不能看出这个邮箱在不在名单里：第一步只有「不像邮箱」「没配发信」「来得太勤」三种别的回答

// MailCodeRequest 往一个邮箱寄验证码
type MailCodeRequest struct {
	Email string `json:"email"`
	// Language 信用哪种语言写（zh、ja、en）：页面现在的语言
	Language string `json:"language"`
}

// CodeSent 第一步的回答：⛔ 寄没寄都是这一份
type CodeSent struct {
	Message string       `json:"message"`
	Data    CodeSentView `json:"data"`
}

// CodeSentView 隔几秒才能再寄、验证码管几分钟
type CodeSentView struct {
	ResendAfterSeconds int `json:"resendAfterSeconds"`
	CodeMinutes        int `json:"codeMinutes"`
}

func (h *Handler) writeCodeSent(w http.ResponseWriter) {
	rules := h.accounts.Rules()
	handler.WriteJSON(w, http.StatusAccepted, CodeSent{Message: "如果这个邮箱能收，验证码已经寄出",
		Data: CodeSentView{ResendAfterSeconds: seconds(rules.CodeResend), CodeMinutes: minutes(rules.CodeTTL)}})
}

// mailLanguage 不是那三种时已写出 400 并返回 false
func mailLanguage(w http.ResponseWriter, code string) (wording.Language, bool) {
	language, ok := wording.Parse(code)
	if !ok {
		handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "language 取 zh、ja、en")
	}
	return language, ok
}

// StartPassword 设密码的第一步：往这个邮箱寄验证码
// POST /api/v2/auth/password/start
func (h *Handler) StartPassword(w http.ResponseWriter, r *http.Request) {
	var req MailCodeRequest
	if !decode(w, r, &req) {
		return
	}
	language, ok := mailLanguage(w, req.Language)
	if !ok {
		return
	}
	if err := h.accounts.MailPasswordCode(r.Context(), req.Email, language, h.client(r)); err != nil {
		WriteFailure(r.Context(), w, err, SigningIn, Rules{})
		return
	}
	h.writeCodeSent(w)
}

// FinishPasswordRequest 设密码的第二步
type FinishPasswordRequest struct {
	Email       string `json:"email"`
	Code        string `json:"code"`
	NewPassword string `json:"newPassword"`
}

// FinishPassword 设密码的第二步：交验证码与新密码，设好就登录进来
// POST /api/v2/auth/password/finish
func (h *Handler) FinishPassword(w http.ResponseWriter, r *http.Request) {
	var req FinishPasswordRequest
	if !decode(w, r, &req) {
		return
	}
	set, err := h.accounts.SetPasswordByCode(r.Context(), req.Email, req.Code, req.NewPassword, h.client(r))
	who, whoErr := h.accounts.FindListed(r.Context(), req.Email)
	auditPerson(r.Context(), who, whoErr) // 不在名单里的不记填了什么
	if err != nil {
		WriteFailure(r.Context(), w, err, SigningIn, h.accounts.Rules())
		return
	}
	h.writePasswordSet(w, set)
}

func seconds(d time.Duration) int { return int(math.Ceil(d.Seconds())) }
