package atlhyper_master_v2

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// 停用的人哪条路都进不来，哪怕手里已经有登录、有连着的程序，等级写着管理员（直接改库停用，不经管理员那条会顺手收回的路：
// 看每一处自己守不守得住）
func TestDisabled_GetsNothing(t *testing.T) {
	r := newProgramRig(t)
	mallory := conformance.TestUser{Key: "sub-mallory", Email: "mallory@example.com", Name: "Mallory"}
	external, externalID := r.social(mallory)
	local, localID := r.local("trudy")
	listed := membershiptest.Listed(t, r.db, "new@example.com", 3)
	var code issued
	r.ops.post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: listed}).want("发设定码", 200, "").into(&code)
	for name, c := range map[string]struct {
		tab *webTab
		id  int64
		me  string
	}{"外部账号": {external, externalID, "Mallory (google)"}, "口令": {local, localID, "trudy"}} {
		t.Run(name, func(t *testing.T) {
			tab, program := c.tab, r.connect(c.tab, programaccesstest.Web)
			if tab.me() != c.me {
				t.Fatal("停用之前是登录着的（对照）")
			}
			if _, err := r.db.Conn.Exec(`UPDATE users SET status = 0, role = 3 WHERE id IN (?, ?)`, c.id, listed); err != nil {
				t.Fatal(err)
			}
			var me struct{ Data handler.AuthMeResponse }
			tab.send(http.MethodGet, "/api/v2/auth/me", "").into(&me)
			if me.Data.User != nil || me.Data.Level != 0 {
				t.Errorf("auth/me：%+v", me.Data)
			}
			for what, a := range map[string]answer{
				"会话：管理员的接口": tab.send(http.MethodGet, "/api/v2/user/list", ""),
				"会话：自己的账号":  tab.send(http.MethodGet, "/api/v2/auth/account/programs", ""),
				"外部程序：允许新的": tab.post("/api/v2/auth/connect/request", account.ConnectRequest{Request: "any"}),
				"外部程序：点允许":  tab.press("allow", &account.ConnectPrompt{Ticket: "any", Account: account.ConnectAccount{ID: c.id}}),
				"把自己加进名单":   tab.post("/api/v2/user/add", admin.AddMembersRequest{Emails: []string{"second@example.com"}, Role: 3}),
				"把自己启用":     tab.post("/api/v2/user/update-status", map[string]any{"userId": c.id, "status": 1}),
			} {
				if a.status != http.StatusUnauthorized {
					t.Errorf("%s：%d %s", what, a.status, a.raw)
				}
			}
			if status, _ := program.status(); status != http.StatusForbidden {
				t.Errorf("外部程序：已经连着的再调一次：%d", status)
			}
			if status, reason := program.renew(programaccesstest.Web); status != http.StatusBadRequest || reason != "invalid_grant" {
				t.Errorf("外部程序：续期：%d %s", status, reason)
			}
			if a := tab.post("/api/v2/auth/session/refresh", nil); a.status != http.StatusUnauthorized {
				t.Errorf("续期：%d %s", a.status, a.raw)
			}
			for what, a := range map[string]answer{
				"服务账号：签令牌": r.ops.post(fmt.Sprintf("/api/v2/admin/service-accounts/%d/tokens", c.id), map[string]any{"name": "ci"}),
				"服务账号：改":   r.ops.send(http.MethodPut, fmt.Sprintf("/api/v2/admin/service-accounts/%d", c.id), `{"displayName":"x","role":1,"enabled":true}`),
			} {
				if a.status != http.StatusNotFound {
					t.Errorf("%s：%d %s", what, a.status, a.raw)
				}
			}
			if admins, err := r.service.UsableAdmins(t.Context()); err != nil || len(admins) != 1 {
				t.Errorf("他算进了「进得来的管理员」：%v %v", admins, err)
			}
		})
	}
	r.wantRefused("停用了的外部账号", r.newBrowser().signIn(mallory, "/slo"), "banned")
	r.wantRefused("停用着、还没注册的", r.newBrowser().signIn(conformance.TestUser{Key: "sub-new", Email: "new@example.com", Name: "New"}, "/slo"), "banned")
	r.tab().login("trudy", alicePassword).want("停用了的口令", 403, "account_disabled")
	r.tab().setPassword(&code.Data, alicePassword).want("停用之前拿到的设定码", 403, "account_disabled")
	if n := r.count(`SELECT COUNT(*) FROM users WHERE id = ? AND registered_at IS NULL AND status = 0`, listed); n != 1 {
		t.Error("停用着的那一行被人占走了")
	}
}

// 还没注册的人不算进得来的管理员，等级写着几都一样；名单里有他也动不了什么：ops 仍是最后一个
func TestUnregisteredAdmin_DoesNotCount(t *testing.T) {
	r := newProgramRig(t)
	membershiptest.Listed(t, r.db, "second@example.com", 3)
	if admins, err := r.service.UsableAdmins(t.Context()); err != nil || len(admins) != 1 {
		t.Errorf("%v %v", admins, err)
	}
	if ops := r.ops.members()["ops"]; !ops.LastActiveAdmin {
		t.Error("ops 仍是最后一个进得来的管理员")
	}
}
