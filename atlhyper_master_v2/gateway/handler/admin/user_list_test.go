package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	if got := byName["ops"]; got["lastActiveAdmin"] != true || got["passwordSet"] != true || got["lastLoginAt"] != nil || got["lockedUntil"] != nil {
		t.Errorf("唯一启用中的管理员，设过密码、没登录过、没锁：%v", got)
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

// 哪个管理员动不得、要不要提醒「只剩用外部账号登录的」：只数进得来的管理员
func TestUserList_UsableAdmins(t *testing.T) {
	r := newMemberRig(t)
	check := func(when string, wantOnlyExternal bool, wantPinned ...string) {
		t.Helper()
		var resp struct {
			Data               []UserDTO `json:"data"`
			OnlyExternalAdmins bool      `json:"onlyExternalAdmins"`
		}
		rec := httptest.NewRecorder()
		r.List(rec, r.request(http.MethodGet, ""))
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		var pinned []string
		for _, u := range resp.Data {
			if u.LastActiveAdmin {
				pinned = append(pinned, u.Name)
			}
		}
		if !slices.Equal(pinned, wantPinned) || resp.OnlyExternalAdmins != wantOnlyExternal {
			t.Errorf("%s：动不得的 %v，只剩外部账号 %v；应为 %v %v", when, pinned, resp.OnlyExternalAdmins, wantPinned, wantOnlyExternal)
		}
	}
	check("一个管理员", false, "ops")
	boss := r.local(t, "boss", middleware.RoleAdmin)
	check("新管理员还没设密码：他自己动得，ops 动不得", false, "ops")
	localaccountstest.MarkPasswordSet(t, r.db, boss)
	check("他设好了", false)
	ctx := context.Background()
	for _, step := range []error{r.db.User.ChangeRole(ctx, r.dana, middleware.RoleAdmin), r.db.User.ChangeRole(ctx, boss, 0), r.db.User.ChangeRole(ctx, r.ops, 0)} {
		if step != nil {
			t.Fatal(step)
		}
	}
	check("只剩用外部账号登录的", true, "Dana (google)")
}
