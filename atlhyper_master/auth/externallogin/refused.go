package externallogin

import (
	"encoding/base64"
	"encoding/json"
	"net/http"

	"AtlHyper/atlhyper_master/store/database"
)

// 没让进来的人要知道自己用的是哪个账号（手里常有几个）。名字与邮箱⛔ 不放进地址与日志：放在一个只有页面脚本读不到的
// Cookie 里，页面来取一次就清掉，没来取的几分钟后过期。里面只有他自己的名字与邮箱，凭它什么也做不了

// RefusedAccountPath 页面来取的地址
const RefusedAccountPath = Mount + "/refused-account"

const (
	refusedCookie        = "atlhyper_refused_account"
	refusedCookieSeconds = 5 * 60
)

// refusedAccount 没让进来的是哪个账号
type refusedAccount struct {
	Name     string `json:"name"`     // 上游给的名字，可能是空的
	Email    string `json:"email"`    // 上游给的邮箱，可能是空的
	Provider string `json:"provider"` // 按钮上的名字，如 Google
}

func (m *ExternalLogin) tellWhichAccount(w http.ResponseWriter, user *database.User) {
	raw, err := json.Marshal(refusedAccount{Name: user.DisplayName, Email: user.Email, Provider: m.displayNameOf(user.Upstream)})
	if err != nil {
		return // 三个字符串，走不到
	}
	setRefusedCookie(w, base64.RawURLEncoding.EncodeToString(raw), refusedCookieSeconds)
}

func setRefusedCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: refusedCookie, Value: value, Path: RefusedAccountPath, MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
}

type refusedAccountResponse struct {
	Message string          `json:"message"`
	Data    *refusedAccount `json:"data"` // 没有（取过了、过期了）为 null
}

// RefusedAccount 刚才没让进来的是哪个账号；只给一次
// GET /api/v2/auth/refused-account
func (m *ExternalLogin) RefusedAccount(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	resp := refusedAccountResponse{Message: "获取成功"}
	if c, err := r.Cookie(refusedCookie); err == nil {
		setRefusedCookie(w, "", -1)
		var who refusedAccount
		if raw, err := base64.RawURLEncoding.DecodeString(c.Value); err == nil && json.Unmarshal(raw, &who) == nil {
			resp.Data = &who
		}
	}
	writeJSON(w, http.StatusOK, resp)
}
