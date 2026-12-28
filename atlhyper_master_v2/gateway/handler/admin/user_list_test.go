package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
)

// 列表：最近登录时间（UTC，没登录过不返回）、「最后一个启用中的管理员」、设没设过密码、锁到什么时候；不含服务账号
func TestUserList(t *testing.T) {
	r := newMemberRig(t)
	ctx := context.Background()
	if _, err := r.db.Conn.Exec(`UPDATE users SET last_login_at = '2026-11-30T00:12:00Z' WHERE id = ?`, r.dana); err != nil {
		t.Fatal(err)
	}
	r.local(t, "off-admin", middleware.RoleAdmin)
	if _, err := r.db.Conn.Exec(`UPDATE users SET status = 0 WHERE username = 'off-admin'`); err != nil {
		t.Fatal(err)
	}
	localaccountstest.SetPassword(t, r.accounts, r.viewer, "placeholder-pass-1")
	for range r.accounts.Rules().LockThreshold {
		_, _ = r.accounts.SignIn(ctx, "VIEWER", "wrong", localaccounts.Client{})
	}

	rec := httptest.NewRecorder()
	r.List(rec, r.request(http.MethodGet, ""))
	contract.AssertResponse(t, http.MethodGet, "/api/v2/user/list", http.StatusOK, rec.Body.Bytes())
	var resp struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	byName := map[string]map[string]any{}
	for _, u := range resp.Data {
		byName[u["name"].(string)] = u
	}
	if len(byName) != 4 || byName["chatbot"] != nil {
		t.Fatalf("应当只有四个人：%v", byName)
	}
	if got := byName["Dana (google)"]; got["lastLoginAt"] != "2026-11-30T00:12:00Z" || got["passwordSet"] != false || got["upstream"] != "google" {
		t.Errorf("经外部账号登录的：%v", got)
	}
	if got := byName["ops"]; got["lastActiveAdmin"] != true || got["passwordSet"] != false || got["lastLoginAt"] != nil || got["lockedUntil"] != nil {
		t.Errorf("唯一启用中的管理员，没设过密码、没登录过、没锁：%v", got)
	}
	if byName["off-admin"]["lastActiveAdmin"] != false {
		t.Error("停用的管理员不标记")
	}
	until, _ := byName["viewer"]["lockedUntil"].(string)
	at, err := time.Parse(time.RFC3339, until)
	if byName["viewer"]["passwordSet"] != true || err != nil || !at.After(time.Now()) || at.After(time.Now().Add(r.accounts.Rules().MaxLockout)) {
		t.Errorf("设过密码、换着大小写连错到锁住的：%v", byName["viewer"])
	}
}
