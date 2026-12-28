package atlhyper_master_v2

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// 还没批准的、没有通过的人什么都拿不到，哪怕手里已经有登录、有连着的程序，等级那一列也写着管理员（平常走不到这一步：
// 直接改库造出来，看每一处自己守不守得住）
func TestApplicant_GetsNothing(t *testing.T) {
	for name, status := range map[string]int{"等批准": database.UserStatusWaiting, "没有通过": database.UserStatusRejected} {
		t.Run(name, func(t *testing.T) {
			r := newProgramRig(t)
			tab, id := r.social(conformance.TestUser{Key: "sub-mallory", Email: "mallory@example.com", Name: "Mallory"})
			program := r.connect(tab, programaccesstest.Web)
			if tab.me() != "Mallory (google)" {
				t.Fatal("改之前是登录着的（对照）")
			}
			if _, err := r.db.Conn.Exec(`UPDATE users SET status = ?, role = 3 WHERE id = ?`, status, id); err != nil {
				t.Fatal(err)
			}

			var me struct{ Data handler.AuthMeResponse }
			tab.send(http.MethodGet, "/api/v2/auth/me", "").into(&me)
			if me.Data.User != nil || me.Data.Level != 0 {
				t.Errorf("auth/me：%+v", me.Data)
			}
			for what, a := range map[string]answer{
				"会话：管理员的接口":  tab.send(http.MethodGet, "/api/v2/user/list", ""),
				"会话：自己的账号":   tab.send(http.MethodGet, "/api/v2/auth/account/programs", ""),
				"外部程序：允许新的":  tab.post("/api/v2/auth/connect/request", account.ConnectRequest{Request: "any"}),
				"外部程序：点允许":   tab.press("allow", &account.ConnectPrompt{Ticket: "any", Account: account.ConnectAccount{ID: id}}),
				"给自己建一个管理员":  tab.post("/api/v2/user/register", admin.RegisterRequest{Username: "second"}),
				"自己批准自己":     tab.post("/api/v2/user/applicants/approve", map[string]any{"userId": id, "seen": "waiting", "role": 3}),
				"把自己的邮箱加进名单": tab.post("/api/v2/user/preapproved/add", map[string]any{"email": "mallory@example.com", "role": 3}),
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

			// 管理员对成员做的那几件，哪一件都碰不到他：⛔ 尤其是停用再启用，那样就绕过了批准与选等级
			for _, c := range []struct {
				what, endpoint string
				body           map[string]any
			}{
				{"启用", "update-status", map[string]any{"status": 1}}, {"停用", "update-status", map[string]any{"status": 0}},
				{"改等级", "update-role", map[string]any{"role": 1}}, {"发设定码", "setup-code", map[string]any{"revokeNow": false}},
				{"退出登录", "end-logins", map[string]any{}}, {"解锁", "unlock", map[string]any{}}, {"删除", "delete", map[string]any{}},
			} {
				c.body["userId"] = id
				var refused account.ProtectedFailure
				r.ops.post("/api/v2/user/"+c.endpoint, c.body).want(c.what, 409, "member_protected").into(&refused)
				if refused.Reason != "applicant" {
					t.Errorf("%s：%+v", c.what, refused)
				}
			}
			for what, a := range map[string]answer{
				"服务账号：签令牌": r.ops.post(fmt.Sprintf("/api/v2/admin/service-accounts/%d/tokens", id), map[string]any{"name": "ci"}),
				"服务账号：改":   r.ops.send(http.MethodPut, fmt.Sprintf("/api/v2/admin/service-accounts/%d", id), `{"displayName":"x","role":1,"enabled":true}`),
			} {
				if a.status != http.StatusNotFound {
					t.Errorf("%s：%d %s", what, a.status, a.raw)
				}
			}
			if got := r.count(`SELECT status FROM users WHERE id = ?`, id); got != status {
				t.Errorf("状态被改成了 %d", got)
			}
			if members := r.ops.members(); len(members) != 1 {
				t.Errorf("成员列表里有他：%v", members)
			}
			if admins, err := r.service.UsableAdmins(t.Context()); err != nil || len(admins) != 1 {
				t.Errorf("他算进了「进得来的管理员」：%v %v", admins, err)
			}
			if ops := r.ops.members()["ops"]; !ops.LastActiveAdmin {
				t.Error("ops 仍是最后一个进得来的管理员")
			}
		})
	}
}
