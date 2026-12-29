package atlhyper_master_v2

import (
	"net/http"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// 退出登录，两种账号都有：本人退出别处的、这台留着；管理员退出一个成员的全部。连着的外部程序一起断开，账号不动、还能再登录
func TestEndLogins(t *testing.T) {
	r := newProgramRig(t)
	bobby := conformance.TestUser{Key: "sub-bobby", Name: "Bobby", Email: "bobby@example.com"}
	aliceHere, aliceID := r.local("alice")
	bobbyHere, bobbyID := r.social(bobby)
	for _, c := range []struct {
		name  string
		here  *webTab
		id    int64
		again func() *webTab
	}{
		{"alice", aliceHere, aliceID, func() *webTab {
			tab := r.tab()
			tab.login("alice", alicePassword).want("登录", 200, "")
			return tab
		}},
		{"Bobby (google)", bobbyHere, bobbyID, func() *webTab { return r.socialSignIn(bobby, "/") }},
	} {
		there, program := c.again(), r.connect(c.here, programaccesstest.Web)

		var ended account.EndedLoginsResponse
		a := c.here.post("/api/v2/auth/account/end-other-logins", struct{}{}).want("退出别处", 200, "").into(&ended)
		if ended.Data.EndedSessions != 1 || ended.Data.ProgramsKept || c.here.me() != c.name || there.me() != "" {
			t.Errorf("%s 退出别处：%s；这台是 %q，那台是 %q", c.name, a.raw, c.here.me(), there.me())
		}
		if a := there.post("/api/v2/auth/session/refresh", nil); a.status != http.StatusUnauthorized {
			t.Errorf("%s：那台还续得了期 %d", c.name, a.status)
		}
		program.wantCut(c.name+" 退出别处之后", programaccesstest.Web)

		there, program = c.again(), r.connect(c.here, programaccesstest.Web)
		r.ops.post("/api/v2/user/end-logins", map[string]any{"userId": c.id}).want("管理员退出全部", 200, "").into(&ended)
		if ended.Data.EndedSessions != 2 || c.here.me() != "" || there.me() != "" {
			t.Errorf("%s 被退出全部：%+v；还登录着的 %q %q", c.name, ended, c.here.me(), there.me())
		}
		program.wantCut(c.name+" 被退出全部之后", programaccesstest.Web)
		if back := c.again(); back.me() != c.name {
			t.Errorf("%s 应当还能再登录，得到 %q", c.name, back.me())
		}
	}
	audited := map[string]int{}
	for _, entry := range r.audits(1) {
		if entry.Action == "revoke" && entry.Resource == "session" && entry.Success && entry.Target != nil {
			audited[entry.Username+"→"+entry.Target.Name]++
		}
	}
	if audited["alice→alice"] != 1 || audited["ops→alice"] != 1 || audited["ops→Bobby (google)"] != 1 || len(audited) != 4 {
		t.Errorf("审计 %v", audited)
	}
}

// 换口令时以前的登录退出不成（写不进库）：三处都照实说，别说成都退出了；再退一次就好
func TestEndLogins_WhenThePasswordChangeCouldNot(t *testing.T) {
	r := newProgramRig(t)
	here, id := r.local("alice")
	there := r.tab()
	there.login("alice", alicePassword).want("登录", 200, "")
	exec := func(statement string) {
		t.Helper()
		if _, err := r.db.Conn.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TRIGGER stuck BEFORE UPDATE ON auth_sessions WHEN NEW.revoke_reason = 'credentials' BEGIN SELECT RAISE(ABORT, 'stuck'); END`)

	var changed account.PasswordChangedResponse
	const next = "a brand new password"
	here.post("/api/v2/auth/account/password", account.ChangePasswordRequest{CurrentPassword: alicePassword, NewPassword: next}).want("改密码", 200, "").into(&changed)
	if !changed.SessionsKept || here.refresh != "" || there.me() != "alice" {
		t.Errorf("改密码：%+v；这个浏览器的 Cookie 照样清掉，得到 %q；那台是 %q", changed, here.refresh, there.me())
	}
	here.login("alice", next).want("用新密码登录", 200, "")
	here.post("/api/v2/auth/account/end-other-logins", struct{}{}).want("再退一次", 200, "")
	if there.me() != "" || here.me() != "alice" {
		t.Errorf("再退一次之后，那台是 %q，这台是 %q", there.me(), here.me())
	}

	yes := true
	var reset struct{ Data *admin.SetupCodeView }
	r.ops.post("/api/v2/user/setup-code", admin.SetupCodeRequest{UserID: id, RevokeNow: &yes}).want("怀疑被盗", 200, "").into(&reset)
	if !reset.Data.SessionsKept || reset.Data.EndedSessions != 0 || here.me() != "alice" {
		t.Errorf("怀疑被盗：%+v；还登录着的 %q", reset.Data, here.me())
	}
	var set account.PasswordSetResponse
	r.tab().setPassword(reset.Data, alicePassword).want("凭码设密码", 200, "").into(&set)
	if !set.SessionsKept || set.Data == nil {
		t.Errorf("凭码设密码：%+v", set)
	}
	r.ops.post("/api/v2/user/end-logins", map[string]any{"userId": id}).want("管理员再退一次", 200, "")
	if here.me() != "" {
		t.Error("管理员再退一次之后还登录着")
	}
}
