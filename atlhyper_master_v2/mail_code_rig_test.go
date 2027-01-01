package atlhyper_master_v2

import (
	"context"
	"net/http"
	"regexp"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/notify/notifier/channel/channeltest"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
)

// mailRig 配了发件服务器（假的，收下的信看得到）的主控
type mailRig struct {
	*externalLoginRig
	smtp *channeltest.SMTPServer
	read int // 看过几封了
}

func newMailRig(t *testing.T, configure ...func(*config.AppConfig)) *mailRig {
	t.Helper()
	return withMail(newLocalRig(t, configure...))
}

func withMail(base *externalLoginRig) *mailRig {
	base.t.Helper()
	r := &mailRig{externalLoginRig: base, smtp: channeltest.StartSMTP(base.t)}
	r.useMail(true)
	return r
}

// useMail 在设置里配上、去掉发件服务器
func (r *mailRig) useMail(on bool) {
	r.t.Helper()
	if err := repo.SetEncryptionKeys(localaccountstest.RootKey); err != nil {
		r.t.Fatal(err)
	}
	settings := &database.NotifySMTP{}
	if on {
		settings = &database.NotifySMTP{Host: "127.0.0.1", Port: r.smtp.Port(), User: "atlhyper@example.com", Password: "placeholder-smtp-password"}
	}
	if err := r.db.NotifySMTP.Save(context.Background(), settings); err != nil {
		r.t.Fatal(err)
	}
}

// nextMail 等下一封没看过的信
func (r *mailRig) nextMail(what string) channeltest.Mail {
	r.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if mails := r.smtp.Mails(); len(mails) > r.read {
			r.read++
			return mails[r.read-1]
		}
		time.Sleep(10 * time.Millisecond)
	}
	r.t.Fatalf("%s：等不到信", what)
	return channeltest.Mail{}
}

var sixDigits = regexp.MustCompile(`\b\d{6}\b`)

// nextCode 等下一封信，取出里面的码；信要是寄给 to 的
func (r *mailRig) nextCode(what, to string) string {
	r.t.Helper()
	mail := r.nextMail(what)
	code := sixDigits.FindString(mail.Body)
	if mail.To != to || code == "" {
		r.t.Fatalf("%s：%+v", what, mail)
	}
	return code
}

// noMail 该做的都做完之后，一封新的都没有
func (r *mailRig) noMail(what string) {
	r.t.Helper()
	r.settle()
	if mails := r.smtp.Mails(); len(mails) != r.read {
		r.t.Fatalf("%s：不该寄信 %+v", what, mails[r.read:])
	}
}

// settle 等请求之外的事都做完
func (r *mailRig) settle() {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := r.accounts.WaitMail(ctx); err != nil {
		r.t.Fatal(err)
	}
}

// anotherMinute 让「隔一分钟才能再寄」过去：把记着的时刻都往前挪
func (r *mailRig) anotherMinute() {
	r.t.Helper()
	if _, err := r.db.Conn.Exec(`UPDATE idp_local_counters SET first_fail_at = first_fail_at - 61, decay_from = decay_from - 61 WHERE dimension LIKE 'send%'`); err != nil {
		r.t.Fatal(err)
	}
}

func (w *webTab) startPassword(email string) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/password/start", map[string]any{"email": email, "language": "zh"})
}

func (w *webTab) finishPassword(email, code, password string) answer {
	w.r.t.Helper()
	return w.post("/api/v2/auth/password/finish", map[string]any{"email": email, "code": code, "newPassword": password})
}

// account 我的账号页要的那几样
func (w *webTab) account() map[string]any {
	w.r.t.Helper()
	var body struct {
		Data struct{ Account map[string]any }
	}
	w.send(http.MethodGet, "/api/v2/auth/me", "").want("我的账号", 200, "").into(&body)
	return body.Data.Account
}
