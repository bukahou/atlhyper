// user_setup_code.go 给注册链接（一次性的设定码）与解锁：帮进不来的人进来。

package admin

import (
	"net/http"
	"time"

	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
)

// SetupCodeView 刚发出来的设定码。⛔ 只在这一个响应里出现
type SetupCodeView struct {
	// Username 设密码时填的登录名：邮箱，或（有名单之前建的）账号名
	Username string `json:"username"`
	Code     string `json:"code"`
	// Link 直接打开就填好登录名与码的地址；没配 MASTER_PUBLIC_URL 时只有路径，页面补上自己的地址
	Link      string `json:"link"`
	ExpiresAt string `json:"expiresAt"`
}

func setupCodeView(c *localaccounts.SetupCode) SetupCodeView {
	return SetupCodeView{Username: c.Username, Code: c.Code, Link: c.Link, ExpiresAt: c.ExpiresAt.UTC().Format(time.RFC3339)}
}

// noStore 带着设定码的响应不许任何一层缓存
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// IssueSetupCode 没有配发信时，给一个还没注册的人一条注册链接，由管理员交给他，以前发的作废
// POST /api/v2/user/setup-code
func (h *UserHandler) IssueSetupCode(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	var req UserIDRequest
	if !decode(w, r, &req) || !h.auditTarget(w, r, req.UserID) {
		return
	}
	code, err := h.opsSvc.IssueSetupCode(r.Context(), operatorOf(r), req.UserID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	handler.WriteJSON(w, http.StatusOK, map[string]any{"message": "注册链接已生成", "data": setupCodeView(code)})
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
