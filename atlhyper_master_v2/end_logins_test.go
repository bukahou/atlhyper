package atlhyper_master_v2

import (
	"net/http"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/conformance"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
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

// 换口令、让他重新注册时以前的登录退出不成（写不进库）：都照实说，别说成都退出了；再做一次就好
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

	exec(`DROP TRIGGER stuck`)
	exec(`CREATE TRIGGER stuck BEFORE UPDATE ON auth_sessions WHEN NEW.revoke_reason = 'sign_in_reset' BEGIN SELECT RAISE(ABORT, 'stuck'); END`)
	reset := admin.ChangeEmailRequest{UserID: id, Email: "alice@example.com"}
	r.ops.post("/api/v2/user/change-email", reset).want("让他重新注册", 503, "sessions_kept")
	if here.me() != "alice" || r.count(`SELECT COUNT(*) FROM idp_local_passwords WHERE user_id = CAST(? AS TEXT)`, id) != 1 {
		t.Errorf("没退出成就停在那里，密码还在：%q", here.me())
	}
	exec(`DROP TRIGGER stuck`)
	r.ops.post("/api/v2/user/change-email", reset).want("再做一次", 200, "")
	if here.me() != "" || r.count(`SELECT COUNT(*) FROM idp_local_passwords WHERE user_id = CAST(? AS TEXT)`, id) != 0 {
		t.Error("再做一次之后还登录着，或密码还在")
	}
}

// 审计：改邮箱写明从哪个改到哪个，让他重新注册是另一种；本人确认以前填的那个，也写明原来是什么
func TestChangeMemberEmail_Audited(t *testing.T) {
	r := newMailRig(t)
	alice := r.noted("alice", "n/a")
	id, ops := r.registered("bob@example.com"), r.admin()
	ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: " Bob@New.example"}).want("改邮箱", 200, "")
	ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: "bob@new.example"}).want("让他重新注册", 200, "")
	tab := r.tab()
	tab.login("alice", alicePassword).want("登录", 200, "")
	r.read = len(r.smtp.Mails())
	tab.startOwnEmail("alice@example.com").want("要码", 202, "")
	r.settle()
	mails := r.smtp.Mails()
	tab.finishOwnEmail("alice@example.com", sixDigits.FindString(mails[len(mails)-1].Body)).want("确认", 200, "")
	for _, want := range []database.AuditLog{
		{UserID: 1, Action: "change_email", RequestBody: `{"from":"bob@example.com","to":"bob@new.example"}`, Target: &database.AuditTarget{Name: "bob@example.com"}},
		{UserID: 1, Action: "reregister", RequestBody: `{"email":"bob@new.example"}`, Target: &database.AuditTarget{Name: "bob@new.example"}},
		{UserID: alice, Action: "change_email", RequestBody: `{"from":"n/a","to":"alice@example.com"}`, Target: &database.AuditTarget{Name: "alice"}},
	} {
		if !r.auditHas(func(e *database.AuditLog) bool {
			return e.UserID == want.UserID && e.Action == want.Action && e.Resource == "user" && e.RequestBody == want.RequestBody && e.Success && e.Target.Name == want.Target.Name
		}) {
			t.Errorf("没有这一条：%+v %+v", want, want.Target)
		}
	}
}

// 改邮箱撞了名单里别人的：什么都没改，他也不该被退出
func TestChangeMemberEmail_TakenLeavesHimSignedIn(t *testing.T) {
	r := newProgramRig(t)
	membershiptest.Listed(t, r.db, "taken@example.com", 1)
	tab, id := r.local("alice")
	program := r.connect(tab, programaccesstest.Web)
	r.ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: "Taken@example.com"}).want("撞了别人的", 409, "email_taken")
	if status, _ := program.status(); tab.me() != "alice" || status != http.StatusOK {
		t.Errorf("没改成：现在是 %q，程序 %d", tab.me(), status)
	}
}
