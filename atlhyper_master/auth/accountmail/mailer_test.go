package accountmail

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount/messages"

	"AtlHyper/atlhyper_master/notify/notifier/channel/channeltest"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/common/logger/loggertest"
)

const site = "https://atlhyper.example.com"

// smtpSettings 设置里的发件服务器；nil = 没配
type smtpSettings struct{ now *database.NotifySMTP }

func (s *smtpSettings) Get(context.Context) (*database.NotifySMTP, error) { return s.now, nil }

type rig struct {
	*Mailer
	t        *testing.T
	db       *database.DB
	server   *channeltest.SMTPServer
	settings *smtpSettings
	at       time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	r := &rig{t: t, db: db, server: channeltest.StartSMTP(t), at: time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)}
	r.settings = &smtpSettings{&database.NotifySMTP{Host: "127.0.0.1", Port: r.server.Port(), User: "atlhyper@example.com", Password: "placeholder-smtp-password"}}
	r.Mailer = NewMailer(Config{SMTP: r.settings, Log: db.AccountMail, PublicURL: site + "/", Now: func() time.Time { return r.at }})
	return r
}

func codeFor(kind Kind, language wording.Language) (context.Context, messages.Message) {
	return WithLetter(context.Background(), kind, language), messages.Message{To: "alice@example.com", Code: "428517", ValidFor: 10 * time.Minute}
}

func (r *rig) recent() []database.AccountMail {
	r.t.Helper()
	mails, err := r.db.AccountMail.ListRecent(context.Background(), 1000)
	if err != nil {
		r.t.Fatal(err)
	}
	return mails
}

// 四种验证码信、三种语言各写各的：码、管多久、是哪一个 AtlHyper、不是本人怎么办，一样不少，没有没填上的空
func TestCodeLetters(t *testing.T) {
	r := newRig(t)
	bodies, subjects := map[string]bool{}, map[string]bool{}
	for _, language := range wording.Languages() {
		for _, kind := range []Kind{FirstPassword, ForgotPassword, ChangePassword, AddEmail} {
			ctx, msg := codeFor(kind, language)
			if err := r.SendMessage(ctx, msg); err != nil {
				t.Fatal(err)
			}
			mails := r.server.Mails()
			m := mails[len(mails)-1]
			if m.To != "alice@example.com" || m.Language != string(language) || strings.Contains(m.Subject, "428517") {
				t.Errorf("%s %s：%+v", kind, language, m)
			}
			for _, want := range []string{"428517", "10", site} {
				if !strings.Contains(m.Body, want) {
					t.Errorf("%s %s 里没有 %q：%s", kind, language, want, m.Body)
				}
			}
			if strings.ContainsAny(m.Body+m.Subject, "{}") || strings.Contains(m.Body, "\n\n\n") || strings.Count(m.Body, "\n\n") != 3 {
				t.Errorf("%s %s：%s", kind, language, m.Body)
			}
			bodies[m.Body], subjects[m.Subject] = true, true
		}
	}
	if len(bodies) != 12 || len(subjects) != 12 {
		t.Errorf("12 封信只有 %d 种正文、%d 种标题", len(bodies), len(subjects))
	}
}

// 给旧邮箱的通知三种语言都有；让他重新注册的是另一种说法；没配 MASTER_PUBLIC_URL 时不留空
func TestChangedLetter(t *testing.T) {
	r := newRig(t)
	r.EmailChanged(context.Background(), "alice@example.com", "alice@new.example")
	r.EmailChanged(context.Background(), "bob@example.com", "bob@example.com")
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	mails := r.server.Mails()
	if len(mails) != 2 || mails[0].Body == mails[1].Body {
		t.Fatalf("%+v", mails)
	}
	for _, m := range mails {
		for _, t3 := range []copyText{chinese, japanese, english} {
			subject, not := t3.changedSubject, t3.resetSubject
			if m.To == "bob@example.com" { // 邮箱没变
				subject, not = not, subject
			}
			if !strings.Contains(m.Body, t3.ask) || !strings.Contains(m.Subject, subject) || strings.Contains(m.Subject, not) {
				t.Errorf("%+v", m)
			}
		}
		if strings.Contains(m.Body, "new.example") || strings.ContainsAny(m.Body, "{}") {
			t.Errorf("%s", m.Body)
		}
	}
	nowhere := NewMailer(Config{SMTP: r.settings, Log: r.db.AccountMail})
	for language, want := range map[wording.Language]string{wording.English: "member list of AtlHyper and", wording.Chinese: "你在 AtlHyper 的成员名单里", wording.Japanese: "AtlHyper のメンバーに"} {
		if got := nowhere.codeLetter(letter{FirstPassword, language}, "428517", time.Minute).Body; !strings.Contains(got, want) {
			t.Errorf("%s", got)
		}
	}
	if got := r.codeLetter(letter{FirstPassword, wording.Chinese}, "428517", time.Minute).Body; !strings.Contains(got, "）的成员名单里") {
		t.Errorf("%s", got)
	}
}

// 只寄标明了是哪种信的验证码：内核另外要寄的通知、没标的，不寄也不记
func TestSendMessage_OnlyOurLetters(t *testing.T) {
	r := newRig(t)
	marked, msg := codeFor(ForgotPassword, wording.Chinese)
	notice := msg
	notice.Notice, notice.Code = messages.NoticeRecoveryCompleted, ""
	for name, send := range map[string]func() error{
		"通知":  func() error { return r.SendMessage(marked, notice) },
		"没有标": func() error { return r.SendMessage(context.Background(), msg) },
	} {
		if err := send(); err != nil || len(r.server.Mails()) != 0 || len(r.recent()) != 0 {
			t.Errorf("%s：%v %v %v", name, err, r.server.Mails(), r.recent())
		}
	}
}

// 没寄成：记着类别；日志与错误里没有收件人、码、密码（对端的回话里带着收件人）
func TestSendMessage_FailureKeepsSecretsOut(t *testing.T) {
	_, local := loggertest.CaptureExport(t)
	r := newRig(t)
	r.server.Refuse(true)
	ctx, msg := codeFor(ForgotPassword, wording.Chinese)
	err := r.SendMessage(ctx, msg)
	if err == nil {
		t.Fatal("该报没寄成")
	}
	for _, secret := range []string{"alice@example.com", "428517", "placeholder-smtp-password"} {
		if strings.Contains(err.Error(), secret) || strings.Contains(local.String(), secret) {
			t.Errorf("露出了 %q：%v\n%s", secret, err, local)
		}
	}
	r.settings.now = nil // 刚去掉了发件服务器
	if err := r.SendMessage(ctx, msg); err == nil || r.MessageAvailable(ctx) {
		t.Errorf("没配：%v", err)
	}
	got := r.recent()
	if len(got) != 2 || got[1].Status != "failed" || got[1].ErrorKind != "rejected" || got[0].ErrorKind != "config" || got[1].Kind != "forgot_password" || !got[1].SentAt.Equal(r.at) {
		t.Errorf("%+v", got)
	}
}

// 每种信一个小时最多 60 封，各算各的；同时来的几封也不会超；没寄成的也算。过了这一个小时又寄得了。超了的一个小时只记一行
func TestHourlyLimit(t *testing.T) {
	r := newRig(t)
	ctx, msg := codeFor(ForgotPassword, wording.Chinese)
	begin := func(n int) (began int64) {
		var count atomic.Int64
		done := make(chan struct{})
		for range n {
			go func() {
				defer func() { done <- struct{}{} }()
				id, err := r.db.AccountMail.Begin(context.Background(), string(ForgotPassword), r.at, r.at.Add(-limitWindow), HourlyLimit)
				if err != nil {
					t.Error(err)
				}
				if id != 0 {
					count.Add(1)
				}
			}()
		}
		for range n {
			<-done
		}
		return count.Load()
	}
	if got := begin(HourlyLimit + 20); got != HourlyLimit {
		t.Fatalf("同时来 %d 封，放过了 %d 封", HourlyLimit+20, got)
	}
	r.at = r.at.Add(59 * time.Minute)
	for range 3 {
		if room, err := r.HasRoom(ctx, ForgotPassword); room || err != nil {
			t.Errorf("这一个小时用完了：%v %v", room, err)
		}
	}
	if err := r.SendMessage(ctx, msg); !errors.Is(err, errOverLimit) || len(r.server.Mails()) != 0 {
		t.Errorf("问过之后别处刚用完：%v", err)
	}
	if room, err := r.HasRoom(ctx, FirstPassword); !room || err != nil {
		t.Errorf("别的信照寄：%v %v", room, err)
	}
	over := 0
	for _, m := range r.recent() {
		if m.ErrorKind == database.AccountMailHourlyLimit {
			over++
		}
	}
	if over != 1 {
		t.Errorf("超了的记了 %d 行", over)
	}
	r.at = r.at.Add(2 * time.Minute)
	if room, err := r.HasRoom(ctx, ForgotPassword); !room || err != nil {
		t.Errorf("过了一个小时：%v %v", room, err)
	}
	if n, err := r.db.AccountMail.DeleteBefore(ctx, r.at.Add(-30*time.Minute)); err != nil || n != HourlyLimit || len(r.recent()) != 1 {
		t.Errorf("清掉旧的：%d %v 剩 %d", n, err, len(r.recent()))
	}
}

// 请求之外做：不随请求取消，停机时等得到；做到一半等不及就说一声；太多时丢掉这一件，不让请求等
func TestLater(t *testing.T) {
	r := newRig(t)
	request, cancel := context.WithCancel(context.WithValue(context.Background(), letterKey{}, letter{kind: AddEmail}))
	release, seen := make(chan struct{}), make(chan error, 1)
	r.Later(request, "t", func(ctx context.Context) error {
		<-release
		if l, _ := ctx.Value(letterKey{}).(letter); l.kind != AddEmail {
			t.Error("请求里带着的东西丢了")
		}
		seen <- ctx.Err()
		return nil
	})
	cancel()
	short, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if err := r.Wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("还没做完：%v", err)
	}
	var ran atomic.Int64
	for range maxInBackground + 10 {
		r.Later(context.Background(), "t", func(context.Context) error { <-release; ran.Add(1); return nil })
	}
	close(release)
	if err := r.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-seen; err != nil {
		t.Errorf("请求取消了，它也跟着停了：%v", err)
	}
	if got := ran.Load(); got != maxInBackground-1 {
		t.Errorf("同时做的有 %d 件", got+1)
	}
}
