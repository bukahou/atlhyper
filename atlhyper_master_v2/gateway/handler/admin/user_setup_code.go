// user_setup_code.go 给设定码与解锁：帮进不来的人进来。

package admin

import (
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
)

// SetupCodeView 刚发出来的设定码。⛔ 只在这一个响应里出现
type SetupCodeView struct {
	Username string `json:"username"`
	Code     string `json:"code"`
	// Link 直接打开就填好登录名与码的地址；没配 MASTER_PUBLIC_URL 时只有路径，页面补上自己的地址
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
	// EndedSessions 按「怀疑被盗」重置时，他的登录退出了几条
	EndedSessions int `json:"endedSessions"`
	// SessionsKept 按「怀疑被盗」重置时，他以前的登录没退出成、可能还能用：再退出一次他的登录（/user/end-logins）
	SessionsKept bool `json:"sessionsKept"`
	// ProgramsKept 按「怀疑被盗」重置时，他连着的外部程序可能没断干净：再重置一次（会给一个新的码）
	ProgramsKept bool `json:"programsKept"`
}

func setupCodeView(c *localaccounts.SetupCode) *SetupCodeView {
	if c == nil {
		return nil
	}
	return &SetupCodeView{Username: c.Username, Code: c.Code, Link: c.Link, ExpiresAt: c.ExpiresAt.UTC().Format(time.RFC3339), EndedSessions: c.EndedSessions, SessionsKept: c.SessionsKept, ProgramsKept: c.ProgramsKept}
}

// noStore 带着设定码的响应不许任何一层缓存
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// SetupCodeRequest 给一个本地账号发设定码
type SetupCodeRequest struct {
	UserID int64 `json:"userId"`
	// RevokeNow 必填：true = 怀疑被盗，旧密码当场作废、退出他的全部登录；false = 忘了密码，码用掉之前旧密码照样能登
	RevokeNow *bool `json:"revokeNow"`
}

// IssueSetupCode 给一个本地账号发设定码（没设过密码的、忘了的、怀疑被盗的），以前发的作废
// POST /api/v2/user/setup-code
func (h *UserHandler) IssueSetupCode(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var req SetupCodeRequest
	if !decode(w, r, &req) {
		return
	}
	if req.RevokeNow == nil {
		handler.WriteFieldError(w, "revokeNow", "revokeNow 必填")
		return
	}
	if !h.auditTarget(w, r, req.UserID) {
		return
	}
	code, err := h.opsSvc.IssueSetupCode(r.Context(), operatorOf(r), req.UserID, *req.RevokeNow)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "设定码已发", "data": setupCodeView(code)})
}

// UserIDRequest 只带是哪个用户的请求
type UserIDRequest struct {
	UserID int64 `json:"userId"`
}

// Unlock 解开连续输错的锁定
// POST /api/v2/user/unlock
func (h *UserHandler) Unlock(w http.ResponseWriter, r *http.Request) {
	var req UserIDRequest
	if !decode(w, r, &req) || !h.auditTarget(w, r, req.UserID) {
		return
	}
	if err := h.opsSvc.UnlockUser(r.Context(), operatorOf(r), req.UserID); err != nil {
		writeFailure(w, r, err)
		return
	}
	writeDone(w, "已解锁")
}
