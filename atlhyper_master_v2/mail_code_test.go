package atlhyper_master_v2

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
	"AtlHyper/atlhyper_master_v2/gateway/handler/admin"
)

const newPassword = "a brand new password"

// 名单里的人第一次来：收码 → 设密码 → 就登录进来了，等级是名单上的；之后凭邮箱与密码登录。码只能用一次，密码不合要求时不消耗码
func TestMailCode_FirstTime(t *testing.T) {
	r := newMailRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	ops.post("/api/v2/user/add", admin.AddMembersRequest{Emails: []string{"alice@example.com"}, Role: 2}).want("加进名单", 200, "")

	alice := r.tab()
	alice.startPassword(" Alice@Example.com ").want("要码", 202, "")
	mail := r.nextMail("第一次设密码")
	code := sixDigits.FindString(mail.Body)
	if mail.To != "alice@example.com" || mail.Language != "zh" || code == "" || !strings.Contains(mail.Body, r.base) || !strings.Contains(mail.Body, "10 分钟") {
		t.Fatalf("%+v", mail)
	}
	alice.finishPassword("alice@example.com", code, "too short").want("不合要求时不消耗码", 400, "invalid_params")
	alice.finishPassword("ALICE@example.com", code, newPassword).want("设密码", 200, "")
	var me struct {
		Data struct {
			Level int
			User  struct{ Email string }
		}
	}
	alice.send(http.MethodGet, "/api/v2/auth/me", "").want("登录进来了", 200, "").into(&me)
	if me.Data.Level != 2 || me.Data.User.Email != "alice@example.com" || alice.refresh == "" || alice.device == "" {
		t.Errorf("%+v", me)
	}
	r.tab().finishPassword("alice@example.com", code, "somebody else's one").want("码只能用一次", 400, "mail_code_invalid")
	r.tab().login("alice@example.com", newPassword).want("之后凭邮箱与密码", 200, "")
	if n := r.count(`SELECT COUNT(*) FROM users WHERE email = 'alice@example.com' AND registered_at IS NOT NULL AND kind = 'local'`); n != 1 {
		t.Errorf("该记成注册过的一行，有 %d 行", n)
	}
	if !r.auditHas(func(l *database.AuditLog) bool {
		return l.Action == "use" && l.Resource == "mail_code" && l.Success && l.Target != nil && l.Target.Name == "alice@example.com"
	}) {
		t.Error("审计里没有他凭码设好密码这一条")
	}
}

// 忘了密码：新密码能登、旧的不能；以前的登录与连着的外部程序全断，这台登录好了
func TestMailCode_Forgot(t *testing.T) {
	base := newProgramRig(t)
	r := withMail(base.externalLoginRig)
	there, id := base.local("alice")
	r.exec(`UPDATE users SET email = 'alice@example.com', email_verified = 1 WHERE id = ?`, id) // 有名单之前建的账号，邮箱已经确认过
	program := base.connect(there, programaccesstest.Web)

	here := r.tab()
	here.startPassword("alice@example.com").want("要码", 202, "")
	code := r.nextCode("忘了密码", "alice@example.com")
	done := here.finishPassword("alice@example.com", code, newPassword).want("设新的", 200, "")
	if !strings.Contains(done.raw, `"sessionsKept":false`) || !strings.Contains(done.raw, `"programsKept":false`) {
		t.Errorf("写明都退干净了：%s", done.raw)
	}
	if here.me() != "alice" {
		t.Errorf("这台该登录好了：%q", here.me())
	}
	there.send(http.MethodGet, "/api/v2/auth/account/programs", "").want("以前的登录", 401, "session_expired")
	program.wantCut("忘了密码之后", programaccesstest.Web)
	r.tab().login("alice", alicePassword).want("旧密码", 401, "bad_credentials")
	r.tab().login("alice", newPassword).want("新密码，凭账号名", 200, "")
	r.tab().login("alice@example.com", newPassword).want("新密码，凭邮箱", 200, "")
	r.noMail("改好了不另寄通知")
}

// 名单外、停用、用外部账号、还没注册、注册过、注册过又停用、邮箱没确认过：要码与交错码的回答逐字节一样，只有该收的人收到信
func TestMailCode_NobodyCanTell(t *testing.T) {
	r := newMailRig(t)
	r.waitAvailable(true)
	r.member(aliceUpstream, 1)
	r.newBrowser().signIn(aliceUpstream, "/")
	membershiptest.Listed(t, r.db, "new@example.com", 1)
	gone := membershiptest.Listed(t, r.db, "disabled@example.com", 1)
	r.registered("bob@example.com")
	r.noted("old", "old@example.com")
	out := r.registered("stopped@example.com")
	r.exec(`UPDATE users SET status = 0 WHERE id IN (?, ?)`, gone, out)
	r.read = len(r.smtp.Mails())
	r.anotherMinute()

	who := []string{"nobody@example.com", "disabled@example.com", "alice@example.com", "stopped@example.com", "old@example.com", "new@example.com", "bob@example.com"}
	for step, do := range map[string]func(email string) answer{
		"要码":       func(email string) answer { return r.tab().startPassword(email) },
		"交错码":      func(email string) answer { return r.tab().finishPassword(email, "000000", newPassword) },
		"没有码":      func(email string) answer { return r.tab().finishPassword(email, "", newPassword) },
		"密码不合要求":   func(email string) answer { return r.tab().finishPassword(email, "000000", "short") },
		"密码是常见的那种": func(email string) answer { return r.tab().finishPassword(email, "000000", "password1234") },
	} {
		first := do(who[0])
		for _, email := range who[1:] {
			got := do(email)
			for _, changing := range []string{"Date", "X-Ratelimit-Remaining", "X-Ratelimit-Reset"} { // 每次请求都不同，与填的是谁无关
				got.header.Del(changing)
				first.header.Del(changing)
			}
			if got.status != first.status || got.raw != first.raw || !sameHeaders(got.header, first.header) {
				t.Errorf("%s：%s 是 %d %s %v，名单外是 %d %s %v", step, email, got.status, got.raw, got.header, first.status, first.raw, first.header)
			}
		}
	}
	r.settle()
	var to []string
	for _, m := range r.smtp.Mails()[r.read:] {
		to = append(to, m.To)
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"bob@example.com", "new@example.com"}) {
		t.Errorf("寄给了 %v", to)
	}
}

func sameHeaders(a, b http.Header) bool {
	if len(a) != len(b) {
		return false
	}
	for name, values := range a {
		if !slices.Equal(values, b[name]) {
			return false
		}
	}
	return true
}

// registered 名单上的一个人，已经凭邮箱里的码设好了密码；返回编号
func (r *mailRig) registered(email string) int64 {
	r.t.Helper()
	id := membershiptest.Listed(r.t, r.db, email, 1)
	r.setByMail(email, alicePassword)
	return id
}

// setByMail 走一遍收码、设密码，返回登录好了的浏览器
func (r *mailRig) setByMail(email, password string) *webTab {
	r.t.Helper()
	tab := r.tab()
	tab.startPassword(email).want("要码", 202, "")
	tab.finishPassword(email, r.nextCode("设密码", email), password).want("设密码", 200, "")
	return tab
}

// 只有三种别的回答，都与这个邮箱在不在名单里无关
func TestMailCode_OtherAnswers(t *testing.T) {
	r := newMailRig(t, func(c *config.AppConfig) { c.Server.LoginRateLimitPerMinute = 4 })
	tab := r.tab()
	var problem struct{ Field, Problem string }
	tab.startPassword("not an address").want("不像邮箱", 400, "invalid_params").into(&problem)
	if problem.Field != "email" || problem.Problem != "format" {
		t.Errorf("%+v", problem)
	}
	tab.startPassword(" ").want("没填", 400, "invalid_params").into(&problem)
	if problem.Problem != "required" {
		t.Errorf("%+v", problem)
	}
	r.useMail(false)
	tab.startPassword("nobody@example.com").want("没配发信", 409, "mail_not_configured")
	tab.post("/api/v2/auth/password/start", map[string]any{"email": "nobody@example.com", "language": "xx"}).want("没有这种语言", 400, "invalid_params")
	if got := tab.startPassword("nobody@example.com"); got.status != 429 {
		t.Errorf("来得太勤：%d %s", got.status, got.raw)
	}
}

// 码试错 5 次作废，过期作废；同一个码几处一起交只成一处
func TestMailCode_WrongExpiredTwice(t *testing.T) {
	r := newMailRig(t)
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	tab := r.tab()
	tab.startPassword("alice@example.com").want("要码", 202, "")
	code := r.nextCode("第一封", "alice@example.com")
	for range 5 {
		tab.finishPassword("alice@example.com", wrongCode(code), newPassword).want("错码", 400, "mail_code_invalid")
	}
	tab.finishPassword("alice@example.com", code, newPassword).want("试错 5 次之后对的也不行", 400, "mail_code_invalid")

	r.anotherMinute()
	tab.startPassword("alice@example.com").want("再要", 202, "")
	code = r.nextCode("第二封", "alice@example.com")
	r.exec(`UPDATE idp_local_codes SET expires_at = 1`)
	tab.finishPassword("alice@example.com", code, newPassword).want("过期了", 400, "mail_code_invalid")

	r.anotherMinute()
	tab.startPassword("alice@example.com").want("第三次要", 202, "")
	code = r.nextCode("第三封", "alice@example.com")
	answers := make([]answer, 4)
	var all sync.WaitGroup
	for i := range answers {
		all.Go(func() { answers[i] = r.tab().finishPassword("alice@example.com", code, newPassword) })
	}
	all.Wait()
	done := 0
	for _, a := range answers {
		if a.status == http.StatusOK {
			done++
		} else {
			a.want("没抢到的", 400, "mail_code_invalid")
		}
	}
	if done != 1 {
		t.Errorf("同一个码成了 %d 处", done)
	}
}

func wrongCode(code string) string {
	if code[0] == '9' {
		return "0" + code[1:]
	}
	return string(code[0]+1) + code[1:]
}

// 一分钟之内再要：回答一样、不再寄，上一封里的码还能用
func TestMailCode_OncePerMinute(t *testing.T) {
	r := newMailRig(t)
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	tab := r.tab()
	first := tab.startPassword("alice@example.com").want("要码", 202, "")
	code := r.nextCode("第一封", "alice@example.com")
	if again := tab.startPassword("alice@example.com").want("马上又要", 202, ""); again.raw != first.raw {
		t.Errorf("%s\n%s", first.raw, again.raw)
	}
	r.noMail("一分钟之内")
	tab.finishPassword("alice@example.com", code, newPassword).want("上一封里的码还能用", 200, "")

	// 说好一分钟之后能再寄：从登录页要的码隔几秒才开始寄，先后两次最多会近 5 秒，到时候仍要寄得出
	membershiptest.Listed(t, r.db, "bob@example.com", 1)
	tab.startPassword("bob@example.com").want("要码", 202, "")
	r.nextCode("第一封", "bob@example.com")
	r.exec(`UPDATE idp_local_counters SET first_fail_at = first_fail_at - 56, decay_from = decay_from - 56 WHERE dimension LIKE 'send%'`)
	tab.startPassword("bob@example.com").want("到了时候再要", 202, "")
	r.nextCode("到了时候", "bob@example.com")
}

// 发件服务器拒收：回答照旧，设置页看得到没寄成与类别，看不到寄给谁、码是什么
func TestMailCode_MailBroken(t *testing.T) {
	r := newMailRig(t)
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	r.smtp.Refuse(true)
	r.tab().startPassword("alice@example.com").want("要码", 202, "")
	r.noMail("拒收了")
	var settings struct {
		Data struct {
			AccountMails []struct{ SentAt, Kind, Status, ErrorKind string }
		}
	}
	got := ops.send(http.MethodGet, "/api/v2/notify/smtp", "").want("发信设置", 200, "").into(&settings)
	if m := settings.Data.AccountMails; len(m) != 1 || m[0].Kind != "first_password" || m[0].Status != "failed" || m[0].ErrorKind != "rejected" || m[0].SentAt == "" {
		t.Errorf("%s", got.raw)
	}
	if strings.Contains(got.raw, "alice") {
		t.Errorf("不该写寄给谁：%s", got.raw)
	}
}

// 没配发信：不能要码，还没注册的人用注册链接进来。配上之后两条路都行：平时自己收码，信收不到、码用不了时管理员照样能给链接
func TestMailCode_LinkBesidesMail(t *testing.T) {
	r := newMailRig(t)
	r.useMail(false)
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	var rules struct{ Data account.RulesView }
	rulesNow := func() account.RulesView {
		r.tab().send(http.MethodGet, "/api/v2/auth/account-rules", "").want("规则", 200, "").into(&rules)
		return rules.Data
	}
	if rulesNow().CanMailCode {
		t.Error("没配发信，不能说能寄")
	}
	_, code := r.invite(ops, "bob@example.com")
	bob := r.tab()
	bob.setPassword(code, newPassword).want("凭链接设密码", 200, "")
	if bob.me() == "" {
		t.Error("设好就登录进来")
	}

	waiting, _ := r.invite(ops, "alice@example.com")
	if row := r.row(ops, "alice@example.com"); !slices.Contains(row.Actions, model.MemberSetupCode) {
		t.Errorf("没配发信时该能给链接：%v", row.Actions)
	}
	r.useMail(true)
	if v := rulesNow(); !v.CanMailCode || v.CodeDigits != 6 || v.CodeMinutes != 10 || v.CodeResendSeconds != 60 {
		t.Errorf("%+v", v)
	}
	if row := r.row(ops, "alice@example.com"); !slices.Contains(row.Actions, model.MemberSetupCode) {
		t.Errorf("配了发信也能给链接：%v", row.Actions)
	}
	ops.post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: waiting}).want("配了发信", 200, "")
	r.setByMail("alice@example.com", newPassword)
	ops.post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: waiting}).want("注册过的，密码归他自己", 409, "member_protected")
}

// 别人替他反复要码、交错码，那之后一天里他收到的码都用不了：还没注册的，管理员给一条链接就进得来
func TestMailCode_LinkWhenCodesAreUsedUp(t *testing.T) {
	r := newMailRig(t)
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	stranger, alice := r.tab(), r.tab()
	stranger.from = "198.51.100.9"
	for range 2 {
		r.anotherMinute()
		stranger.startPassword("alice@example.com").want("替她要码", 202, "")
		code := r.nextCode("码", "alice@example.com")
		for range 5 {
			stranger.finishPassword("alice@example.com", wrongCode(code), newPassword).want("错码", 400, "mail_code_invalid")
		}
	}
	r.exec(`UPDATE idp_local_counters SET first_fail_at = first_fail_at - 660, decay_from = decay_from - 660 WHERE dimension LIKE 'send%'`) // 过了 11 分钟
	alice.startPassword("alice@example.com").want("本人要码", 202, "")
	alice.finishPassword("alice@example.com", r.nextCode("本人的", "alice@example.com"), newPassword).want("（对照）填对了也用不了", 400, "mail_code_invalid")
	var link issued
	r.admin().post("/api/v2/user/setup-code", admin.UserIDRequest{UserID: id}).want("给链接", 200, "").into(&link)
	alice.setPassword(&link.Data, newPassword).want("凭链接设", 200, "")
	r.tab().login("alice@example.com", newPassword).want("进得来", 200, "")
}

// row 成员页上这个邮箱的那一行
func (r *mailRig) row(ops *webTab, email string) admin.UserDTO {
	r.t.Helper()
	for _, u := range ops.members() {
		if u.Email == email {
			return u
		}
	}
	r.t.Fatalf("名单上没有 %s", email)
	return admin.UserDTO{}
}

// 密码被服务器上的命令收回过的人（注册过、现在没有密码）：收码照样设得了
func TestMailCode_PasswordTakenBack(t *testing.T) {
	r := newMailRig(t)
	id := r.registered("alice@example.com")
	if _, err := r.accounts.IssueSetupCode(t.Context(), 0, id, true); err != nil {
		t.Fatal(err)
	}
	r.tab().login("alice@example.com", alicePassword).want("旧密码收回了", 401, "bad_credentials")
	r.anotherMinute()
	r.setByMail("alice@example.com", newPassword)
	r.tab().login("alice@example.com", newPassword).want("新密码", 200, "")
}

// 要码与交码之间他被删、被停用、被改了邮箱、被外部账号占走：都是「码不对」那一个回答，库里不留半截
func TestMailCode_GoneInBetween(t *testing.T) {
	for what, registered := range map[string]bool{"还没注册": false, "注册过": true} {
		for change, do := range map[string]func(r *mailRig, id int64){
			"删了":    func(r *mailRig, id int64) { r.remove(id) },
			"停用了":   func(r *mailRig, id int64) { r.exec(`UPDATE users SET status = 0 WHERE id = ?`, id) },
			"改了邮箱":  func(r *mailRig, id int64) { r.changeEmail(id, "other@example.com") },
			"重新注册了": func(r *mailRig, id int64) { r.changeEmail(id, "alice@example.com") },
			"外部账号占走了": func(r *mailRig, id int64) {
				if registered {
					r.changeEmail(id, "alice@example.com")
				}
				r.waitAvailable(true)
				r.newBrowser().signIn(aliceUpstream, "/")
			},
		} {
			if change == "重新注册了" && !registered {
				continue // 还没注册的本来就是这一种
			}
			t.Run(what+change, func(t *testing.T) {
				r := newMailRig(t)
				var id int64
				if registered {
					id = r.registered("alice@example.com")
					r.anotherMinute()
				} else {
					id = membershiptest.Listed(t, r.db, "alice@example.com", 1)
				}
				tab := r.tab()
				tab.startPassword("alice@example.com").want("要码", 202, "")
				code := r.nextCode("码", "alice@example.com")
				do(r, id)
				before := r.leftovers(id)
				tab.finishPassword("alice@example.com", code, newPassword).want("交码", 400, "mail_code_invalid")
				if tab.me() != "" {
					t.Error("不该登录进来")
				}
				if after := r.leftovers(id); after != before {
					t.Errorf("库里留下了东西：%q → %q", before, after)
				}
				r.tab().login("alice@example.com", newPassword).want("没设上", 401, "bad_credentials")
			})
		}
	}
}

// leftovers 这个人在库里的样子：账号那一行与有没有密码
func (r *mailRig) leftovers(id int64) string {
	r.t.Helper()
	var out string
	if err := r.db.Conn.QueryRow(`SELECT COALESCE((SELECT kind || '/' || status || '/' || COALESCE(email, '') || '/' || email_verified || '/' || (registered_at IS NOT NULL) FROM users WHERE id = ?), 'gone')
		|| '/' || (SELECT COUNT(*) FROM idp_local_passwords WHERE user_id = CAST(? AS TEXT) AND password_hash <> '')`, id, id).Scan(&out); err != nil {
		r.t.Fatal(err)
	}
	return out
}

func (r *mailRig) admin() *webTab {
	r.t.Helper()
	ops := r.tab()
	ops.login("ops", opsPassword).want("管理员", 200, "")
	return ops
}

func (r *mailRig) remove(id int64) {
	r.t.Helper()
	r.admin().post("/api/v2/user/delete", admin.UserIDRequest{UserID: id}).want("删人", 200, "")
}

func (r *mailRig) changeEmail(id int64, email string) {
	r.t.Helper()
	r.admin().post("/api/v2/user/change-email", admin.ChangeEmailRequest{UserID: id, Email: email}).want("改邮箱", 200, "")
}

// 管理员改了他的邮箱：旧邮箱收到通知（三种语言，写着是哪个 AtlHyper，不写新邮箱）；还没注册过的不寄
func TestMailCode_OldAddressIsTold(t *testing.T) {
	r := newMailRig(t)
	id := r.registered("alice@example.com")
	r.changeEmail(id, "alice@new.example")
	mail := r.nextMail("旧邮箱的通知")
	if mail.To != "alice@example.com" || !strings.Contains(mail.Body, r.base) || strings.Contains(mail.Body+mail.Subject, "new.example") ||
		!strings.Contains(mail.Body, "邮箱") || !strings.Contains(mail.Body, "メールアドレス") || !strings.Contains(mail.Body, "email address") {
		t.Errorf("%+v", mail)
	}
	r.anotherMinute()
	r.setByMail("alice@new.example", newPassword)
	typo := membershiptest.Listed(t, r.db, "tpyo@example.com", 1)
	r.changeEmail(typo, "typo@example.com")
	r.noMail("还没注册过")
}

// 两种信分开算每小时的上限：第一次设的用完了，忘了密码的照寄；用完了的不寄、设置页上写着一行
func TestMailCode_HourlyLimitPerKind(t *testing.T) {
	r := newMailRig(t)
	r.registered("bob@example.com")
	r.anotherMinute()
	for range 59 {
		r.exec(`INSERT INTO account_mails (kind, status, sent_at) SELECT 'first_password', 'success', MAX(sent_at) FROM account_mails`)
	}
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	for range 2 {
		r.tab().startPassword("alice@example.com").want("要码", 202, "")
	}
	r.noMail("第一次设密码的这一个小时用完了")
	if n := r.count(`SELECT COUNT(*) FROM account_mails WHERE kind = 'first_password' AND status = 'failed' AND error_kind = 'hourly_limit'`); n != 1 {
		t.Errorf("该记一行，有 %d 行", n)
	}
	r.tab().startPassword("bob@example.com").want("要码", 202, "")
	r.nextCode("忘了密码的照寄", "bob@example.com")
}
