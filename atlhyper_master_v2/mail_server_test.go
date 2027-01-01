package atlhyper_master_v2

import (
	"fmt"
	"net/http"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/notify/notifier/channel/channeltest"
)

// useServer 用这条登录把发件服务器换成 server
func (w *webTab) useServer(server *channeltest.SMTPServer) answer {
	w.r.t.Helper()
	return w.send(http.MethodPut, "/api/v2/notify/smtp", fmt.Sprintf(`{"host":"127.0.0.1","port":%d,"user":"x@example.net","password":"placeholder-password","tls":false,"fromAddress":""}`, server.Port()))
}

// registeredAs 同 registered，role 级，登录着
func (r *mailRig) registeredAs(email string, role int) *webTab {
	r.t.Helper()
	r.exec(`UPDATE users SET role = ? WHERE id = ?`, role, r.registered(email))
	tab := r.tab()
	tab.login(email, alicePassword).want("登录", 200, "")
	return tab
}

// 登录的验证码从发件服务器寄出去，所以换它的人等于能设任何人的密码：只有管理员能改，看还是 2 级
func TestMailServer_OnlyAdminsChangeIt(t *testing.T) {
	r := newMailRig(t)
	boss, operator := r.registeredAs("boss@example.com", 3), r.registeredAs("operator@example.com", 2)
	other := channeltest.StartSMTP(t)
	operator.send(http.MethodGet, "/api/v2/notify/smtp", "").want("2 级看", 200, "")
	if got := operator.useServer(other); got.status != http.StatusForbidden {
		t.Fatalf("2 级改：%d %s", got.status, got.raw)
	}
	r.anotherMinute()
	r.tab().startPassword("boss@example.com").want("要码", 202, "")
	r.nextCode("还从原来那一台寄", "boss@example.com")
	if mails := other.Mails(); len(mails) != 0 {
		t.Errorf("寄到了别处：%+v", mails)
	}

	boss.useServer(other).want("管理员改", 200, "")
	r.anotherMinute()
	r.tab().startPassword("operator@example.com").want("要码", 202, "")
	r.settle()
	if mails := other.Mails(); len(mails) != 1 || mails[0].To != "operator@example.com" {
		t.Errorf("换了之后从新的那一台寄：%+v", mails)
	}
}

// 与改别人的邮箱同一档：登录很久了的要先确认是本人
func TestMailServer_ConfirmsWhoItIsFirst(t *testing.T) {
	r := newMailRig(t)
	boss, other := r.registeredAs("boss@example.com", 3), channeltest.StartSMTP(t)
	r.exec(`UPDATE auth_sessions SET authenticated_at = '2026-01-01T00:00:00Z'`)
	var need account.ReauthFailure
	boss.useServer(other).want("登录很久了", 403, "reauth_required").into(&need)
	if need.Method != "password" {
		t.Errorf("要写明怎么确认：%+v", need)
	}
	if now, err := r.db.NotifySMTP.Get(t.Context()); err != nil || now.Port != r.smtp.Port() {
		t.Errorf("没确认就不该改：%+v %v", now, err)
	}
	boss.post("/api/v2/auth/session/confirm", map[string]any{"password": alicePassword}).want("确认是本人", 200, "")
	boss.useServer(other).want("确认之后", 200, "")
}
