package atlhyper_master_v2

import (
	"net/http"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/auth/localaccounts"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

// noted 有名单之前就有的本地账号（见 named），那时顺手填过 email，没有人证明过是不是他的；返回编号
func (r *externalLoginRig) noted(name, email string) int64 {
	r.t.Helper()
	id := r.named(name)
	r.exec(`UPDATE users SET email = ?, email_verified = 0 WHERE id = ?`, email, id)
	return id
}

func (w *webTab) startOwnEmail(email string) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/account/email/start", map[string]any{"email": email, "language": "zh"})
}

func (w *webTab) finishOwnEmail(email, code string) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/account/email/finish", map[string]any{"email": email, "code": code})
}

// 以前填的邮箱，本人没确认之前：不能拿来登录，要码的回答照旧、什么都不寄，改密码凭现在的密码；
// 本人在「我的账号」里确认一次之后，和别人一样
func TestUnconfirmedEmail_UntilTheOwnerConfirmsIt(t *testing.T) {
	r := newMailRig(t)
	r.exec(`UPDATE users SET role = 3 WHERE id = ?`, r.noted("alice", "alice@example.com"))
	alice, stranger, ops := r.tab(), r.tab(), r.admin()
	stranger.startPassword("alice@example.com").want("要码的回答照旧", 202, "")
	r.noMail("没确认过的不寄")
	stranger.finishPassword("alice@example.com", "123456", newPassword).want("和码不对一样", 400, "mail_code_invalid")
	stranger.login("alice@example.com", alicePassword).want("不能拿它登录", 401, "bad_credentials")

	alice.login("alice", alicePassword).want("账号名照样", 200, "")
	wantAccount(t, "没确认过", alice.account(), map[string]any{"passwordBy": "current", "canAddEmail": true, "emailUnconfirmed": true, "suggestedEmail": "alice@example.com"})
	alice.ownCode().want("改密码不凭码", 409, "password_proof_changed")
	if row := ops.members()["alice"]; row.SignInIssue != model.EmailUnconfirmed || row.Email != "alice@example.com" {
		t.Errorf("成员页要看得出来：%+v", row)
	}
	membershiptest.Listed(t, r.db, "taken@example.com", 1)
	alice.startOwnEmail("taken@example.com").want("名单里别人的", 409, "email_taken")

	alice.startOwnEmail("Alice@example.com").want("要码", 202, "")
	alice.finishOwnEmail("alice@example.com", r.nextCode("确认邮箱", "alice@example.com")).want("确认", 200, "")
	wantAccount(t, "确认之后", alice.account(), map[string]any{"passwordBy": "code"})
	if row := ops.members()["alice"]; row.SignInIssue != "" {
		t.Errorf("确认之后：%+v", row)
	}
	alice.startOwnEmail("other@example.com").want("确认过的归管理员换", 409, "email_already_set")
	r.tab().login("alice@example.com", alicePassword).want("能拿来登录", 200, "")
	r.anotherMinute()
	r.setByMail("alice@example.com", newPassword)
}

// 确认的可以是另一个；以前填的不是邮箱的，同一条路就有了
func TestUnconfirmedEmail_MayBeAnother(t *testing.T) {
	r := newMailRig(t)
	for name, was := range map[string]string{"alice": "alcie@example.com", "bob": "n/a"} {
		r.noted(name, was)
		tab := r.tab()
		tab.login(name, alicePassword).want("登录", 200, "")
		suggested := was
		if name == "bob" {
			suggested = ""
		}
		wantAccount(t, name, tab.account(), map[string]any{"passwordBy": "current", "canAddEmail": true, "emailUnconfirmed": true, "suggestedEmail": suggested})
		right := name + "@example.com"
		tab.startOwnEmail(right).want("要码", 202, "")
		tab.finishOwnEmail(right, r.nextCode("换一个", right)).want("补上", 200, "")
		r.tab().login(right, alicePassword).want("能拿来登录", 200, "")
		r.anotherMinute()
	}
	r.tab().startPassword("alcie@example.com").want("原来填的", 202, "")
	r.noMail("已经不在名单上")
}

// 管理员让他重新注册：那一行回到还没注册，他用寄到那里的码设第一个密码，也就证明了邮箱是他的
func TestUnconfirmedEmail_RegisterAgain(t *testing.T) {
	r := newMailRig(t)
	id := r.noted("alice", "alice@example.com")
	ops := r.admin()
	ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: "alice@example.com"}).want("让她重新注册", 200, "")
	r.nextMail("给旧邮箱的通知")
	if row := ops.members()["alice"]; row.SignInIssue != "" || row.RegisteredAt != "" {
		t.Errorf("还没注册的不算没确认：%+v", row)
	}
	wantAccount(t, "凭码注册的", r.setByMail("alice@example.com", newPassword).account(), map[string]any{"passwordBy": "code"})
	r.tab().login("alice@example.com", newPassword).want("邮箱", 200, "")
	r.tab().login("alice", newPassword).want("账号名", 200, "")
}

// 凭注册链接设密码的，链接是管理员转交的，不证明邮箱是他的：有账号名的照旧只认账号名，邮箱等他自己确认；
// 没有账号名的只有邮箱这一个登录名，那是管理员当成钥匙写进名单的，就用它登录
func TestUnconfirmedEmail_RegisteredByLink(t *testing.T) {
	r := newMailRig(t)
	r.useMail(false)
	ops := r.admin()
	old := r.noted("alice", "alice@example.com")
	ops.post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: old, Email: "alice@example.com"}).want("让她重新注册", 200, "")
	link := func(id int64) *admin.SetupCodeView {
		var code issued
		ops.post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: id}).want("给链接", 200, "").into(&code)
		return &code.Data
	}
	alice, bob := r.tab(), r.tab()
	alice.setPassword(link(old), newPassword).want("凭链接设", 200, "")
	_, invited := r.invite(ops, "bob@example.com")
	bob.setPassword(invited, newPassword).want("凭链接设", 200, "")
	wantAccount(t, "有账号名、没配发信", alice.account(), map[string]any{"passwordBy": "current", "emailUnconfirmed": true, "suggestedEmail": "alice@example.com"})
	r.useMail(true)
	wantAccount(t, "有账号名", alice.account(), map[string]any{"passwordBy": "current", "canAddEmail": true, "emailUnconfirmed": true, "suggestedEmail": "alice@example.com"})
	wantAccount(t, "没有账号名", bob.account(), map[string]any{"passwordBy": "code"})
	r.tab().login("alice@example.com", newPassword).want("有账号名的，邮箱还不行", 401, "bad_credentials")
	r.tab().login("alice", newPassword).want("账号名", 200, "")
	r.tab().login("bob@example.com", newPassword).want("没有账号名的", 200, "")
	if state := ops.members()["alice"]; slices.Contains(state.Actions, model.MemberSetupCode) {
		t.Errorf("注册过的不给链接：%+v", state)
	}
}

// 在服务器上跑命令给的链接也一样
func TestUnconfirmedEmail_LinkFromTheCommand(t *testing.T) {
	r := newMailRig(t)
	id := r.noted("alice", "alice@example.com")
	issued, err := r.accounts.IssueSetupCode(t.Context(), 0, id, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.accounts.AcceptSetupCode(t.Context(), issued.Username, issued.Code, newPassword, localaccounts.Client{}); err != nil {
		t.Fatal(err)
	}
	r.tab().startPassword("alice@example.com").want("要码", 202, "")
	r.noMail("还是没确认过")
	r.tab().login("alice", newPassword).want("账号名", 200, "")
	if got := r.tab().login("alice@example.com", newPassword); got.status != http.StatusUnauthorized {
		t.Errorf("邮箱：%d", got.status)
	}
}
