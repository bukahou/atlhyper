package localaccounts

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"github.com/bukahou/akasha/pkg/idp/localaccount/messages"

	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/wording"
	"AtlHyper/atlhyper_master/store/database"
)

// mailbox 收下要寄的信，不真的寄；放到请求之外的事攒着，由测试决定什么时候做
type mailbox struct {
	mu    sync.Mutex // 内核几封一起寄
	sent  []messages.Message
	later []func(ctx context.Context) error
	full  bool // 这一个小时寄得太多
	// waited 停机时等过它
	waited bool
}

func (m *mailbox) SendMessage(_ context.Context, msg messages.Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if msg.Notice == "" {
		m.sent = append(m.sent, msg)
	}
	return nil
}
func (*mailbox) MessageAvailable(context.Context) bool                     { return true }
func (*mailbox) Configured(context.Context) (bool, error)                  { return true, nil }
func (m *mailbox) HasRoom(context.Context, accountmail.Kind) (bool, error) { return !m.full, nil }
func (m *mailbox) Wait(context.Context) error                              { m.waited = true; return nil }
func (m *mailbox) LaterUnhurried(ctx context.Context, _ string, job func(ctx context.Context) error) {
	m.later = append(m.later, func(context.Context) error { return job(context.WithoutCancel(ctx)) })
}

func newMailRig(t *testing.T) (*rig, *mailbox) {
	t.Helper()
	m := &mailbox{}
	return newRig(t, func(c *Config) { c.Mail = m }), m
}

// deliver 把攒着的都做完，返回寄出去的
func (r *rig) deliver(m *mailbox) []messages.Message {
	r.t.Helper()
	for _, job := range m.later {
		if err := job(context.Background()); err != nil {
			r.t.Fatal(err)
		}
	}
	m.later = nil
	if err := r.WaitMail(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	sent := m.sent
	m.sent = nil
	return sent
}

func (r *rig) codeFor(m *mailbox, email string) string {
	r.t.Helper()
	if err := r.MailPasswordCode(context.Background(), email, wording.Chinese, Client{}); err != nil {
		r.t.Fatal(err)
	}
	sent := r.deliver(m)
	if len(sent) != 1 {
		r.t.Fatalf("寄给 %s 的有 %d 封", email, len(sent))
	}
	return sent[0].Code
}

// closedRoster 请求里就来查名单的话算错
type closedRoster struct {
	Roster
	open  bool
	asked int
}

func (c *closedRoster) Find(ctx context.Context, on database.Queryer, email string) (membership.Standing, error) {
	if !c.open {
		c.asked++
	}
	return c.Roster.Find(ctx, on, email)
}

// 要码时请求里不查名单、不找账号、不发码：不管填的是谁，做的事一样多，快慢也就一样
func TestMailPasswordCode_WorkIsOutsideTheRequest(t *testing.T) {
	roster := &closedRoster{}
	m := &mailbox{}
	r := newRig(t, func(c *Config) { roster.Roster, c.Roster, c.Mail = c.Roster, roster, m })
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	for _, email := range []string{"alice@example.com", "nobody@example.com"} {
		if err := r.MailPasswordCode(t.Context(), email, wording.Chinese, Client{}); err != nil {
			t.Fatal(err)
		}
	}
	var counted int
	if err := r.db.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM idp_local_counters) + (SELECT COUNT(*) FROM idp_local_codes)`).Scan(&counted); err != nil {
		t.Fatal(err)
	}
	if roster.asked != 0 || counted != 0 || len(m.later) != 2 || len(m.sent) != 0 {
		t.Errorf("请求里查了 %d 次名单、留下 %d 行，请求之外 %d 件", roster.asked, counted, len(m.later))
	}
	roster.open = true
	if sent := r.deliver(m); len(sent) != 1 || sent[0].To != "alice@example.com" {
		t.Errorf("%+v", sent)
	}
}

// 不在名单里、停用、用外部账号的：内核一次都不调，不占任何名额
func TestMailPasswordCode_KernelNeverHearsOfStrangers(t *testing.T) {
	r, m := newMailRig(t)
	membershiptest.External(t, r.db, membershiptest.ExternalMember{Subject: "bob"})
	gone := membershiptest.Listed(t, r.db, "gone@example.com", 1)
	if _, err := r.db.Conn.Exec(`UPDATE users SET status = 0 WHERE id = ?`, gone); err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"nobody@example.com", "bob@example.com", "gone@example.com"} {
		if err := r.MailPasswordCode(t.Context(), email, wording.Chinese, Client{Address: "203.0.113.7"}); err != nil {
			t.Fatal(err)
		}
	}
	if sent := r.deliver(m); len(sent) != 0 {
		t.Errorf("%+v", sent)
	}
	var counted int
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_local_counters`).Scan(&counted); err != nil || counted != 0 {
		t.Errorf("占了 %d 份名额 %v", counted, err)
	}
	if err := r.kernel.Registration.Start(t.Context(), localaccount.RegistrationStart{Email: "nobody@example.com"}); localaccount.CodeOf(err) != localaccount.CodeAdmissionDenied {
		t.Errorf("没经过名单直接调内核的注册：%v", err)
	}
}

// 加得进名单的邮箱，内核也认、写法不变：不然他要不到码
func TestMailPasswordCode_EveryListedAddress(t *testing.T) {
	r, m := newMailRig(t)
	for _, email := range []string{"alice@example.com", "a.b+c@sub.example.co.jp", "x@xn--r8jz45g.jp", "1@2.example", "o'hara@ex-ample.com"} {
		if _, ok := membership.ParseEmail(email); !ok {
			t.Errorf("%s 该是邮箱", email)
		}
		membershiptest.Listed(t, r.db, email, 1)
		code := r.codeFor(m, email)
		if !regexp.MustCompile(`^\d{6}$`).MatchString(code) || r.Rules().CodeDigits != 6 {
			t.Errorf("码 %q，说是 %d 位", code, r.Rules().CodeDigits)
		}
		// 全角数字、中间带着空格也认
		wide := []rune(code)
		for i := range wide {
			wide[i] += '０' - '0'
		}
		if set, err := r.SetPasswordByCode(t.Context(), email, string(wide[:3])+" "+string(wide[3:])+"\n", "a brand new password", Client{}); err != nil || set.SignedIn == nil {
			t.Errorf("%s：%+v %v", email, set, err)
		}
	}
}

// 核对完码、口令写进去之前，管理员恰好换了他的邮箱：旧码的人占不到新邮箱那一行，不留口令。凭邮箱里的码、凭注册链接都一样
func TestFirstPassword_EmailChangedAtTheLastMoment(t *testing.T) {
	for name, set := range map[string]func(r *rig, m *mailbox, id int64) error{
		"凭邮箱里的码": func(r *rig, m *mailbox, _ int64) error {
			_, err := r.SetPasswordByCode(context.Background(), "alice@example.com", r.codeFor(m, "alice@example.com"), "a brand new password", Client{})
			return err
		},
		"凭注册链接": func(r *rig, _ *mailbox, id int64) error {
			code := must(r.IssueSetupCode(context.Background(), 1, id, false))
			_, err := r.AcceptSetupCode(context.Background(), code.Username, code.Code, "a brand new password", Client{})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, changed := &mailbox{}, false
			var r *rig
			r = newRig(t, func(c *Config) {
				c.Mail = m
				c.Roster = justBefore{c.Roster, func(id int64) error {
					changed = true
					_, err := r.db.Conn.Exec(`UPDATE users SET email = 'alice@new.example' WHERE id = ?`, id)
					return err
				}}
			})
			id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
			err := set(r, m, id)
			if !changed || !errors.Is(err, model.ErrMailCodeInvalid) && localaccount.CodeOf(err) != localaccount.CodeInvalidCode {
				t.Errorf("换过了没有 %v：%v", changed, err)
			}
			var left int
			if err := r.db.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM idp_local_passwords WHERE password_hash <> '') + (SELECT COUNT(*) FROM users WHERE registered_at IS NOT NULL)`).Scan(&left); err != nil || left != 0 {
				t.Errorf("留下了 %d 样 %v", left, err)
			}
		})
	}
}

// 这一个小时寄得太多：不让内核发码，信箱里上一封的码还能用；登录着的人直接告诉他
func TestMailCode_NoRoom(t *testing.T) {
	r, m := newMailRig(t)
	membershiptest.Listed(t, r.db, "alice@example.com", 1)
	code := r.codeFor(m, "alice@example.com")
	m.full = true
	r.at = r.at.Add(2 * time.Minute)
	if err := r.MailPasswordCode(t.Context(), "alice@example.com", wording.Chinese, Client{}); err != nil {
		t.Fatal(err)
	}
	if sent := r.deliver(m); len(sent) != 0 {
		t.Errorf("%+v", sent)
	}
	set, err := r.SetPasswordByCode(t.Context(), "alice@example.com", code, "a brand new password", Client{})
	if err != nil {
		t.Fatalf("上一封里的码还能用：%v", err)
	}
	err = r.MailOwnPasswordCode(t.Context(), set.SignedIn.Tokens.User.ID, wording.Chinese, Client{})
	wantCode(t, "登录着的人", err, localaccount.CodeThrottled)
}

// 一个来源一个小时最多用掉一半；认不准来源时不按来源算，不然所有人共用一份
func TestMailCode_PerSource(t *testing.T) {
	for known, want := range map[bool]int{true: mailsPerSource, false: mailsPerSource + 5} {
		m := &mailbox{}
		r := newRig(t, func(c *Config) { c.Mail, c.SourceKnown = m, known })
		for i := range mailsPerSource + 5 {
			email := string(rune('a'+i%26)) + string(rune('a'+i/26)) + "@example.com"
			membershiptest.Listed(t, r.db, email, 1)
			if err := r.MailPasswordCode(t.Context(), email, wording.Chinese, Client{Address: "203.0.113.7"}); err != nil {
				t.Fatal(err)
			}
		}
		if sent := r.deliver(m); len(sent) != want {
			t.Errorf("认得准来源 %v：寄了 %d 封，应为 %d", known, len(sent), want)
		}
	}
}

// 别处的登录没退出成、程序没断干净：口令已经换好了，照实说
func TestSetPasswordByCode_SomethingKept(t *testing.T) {
	r, m := newMailRig(t)
	id := membershiptest.Listed(t, r.db, "alice@example.com", 1)
	if _, err := r.SetPasswordByCode(t.Context(), "alice@example.com", r.codeFor(m, "alice@example.com"), "a brand new password", Client{}); err != nil {
		t.Fatal(err)
	}
	r.at = r.at.Add(2 * time.Minute)
	code := r.codeFor(m, "alice@example.com")
	r.onReplaced = func(int64) error { return errors.New("db locked") } // 登录没退出成的见 TestSessionsKept_SetByMailCode
	r.replaced = nil
	set, err := r.SetPasswordByCode(t.Context(), "alice@example.com", code, "another brand new one", Client{})
	if err != nil || !set.ProgramsKept || set.SessionsKept || set.SignedIn == nil || !slices.Equal(r.replaced, []int64{id}) {
		t.Errorf("%+v %v %v", set, err, r.replaced)
	}
}

// afterFind 查完名单之后、内核接手之前，另有人动了那一行
type afterFind struct {
	Roster
	do func()
}

func (a *afterFind) Find(ctx context.Context, on database.Queryer, email string) (membership.Standing, error) {
	standing, err := a.Roster.Find(ctx, on, email)
	if a.do != nil {
		do := a.do
		a.do = nil
		do()
	}
	return standing, err
}

// 交码的那一刻，查完名单他才被停用、删掉、换了邮箱、被外部账号占走：同样是「码不对」那一个回答，那一行不动、不留口令
func TestSetPasswordByCode_ChangedWhileSetting(t *testing.T) {
	for registered, changes := range map[bool]map[string]string{
		false: {"停用": `UPDATE users SET status = 0`, "删掉": `DELETE FROM users`, "换了邮箱": `UPDATE users SET email = 'alice@new.example'`,
			"外部账号占走": `UPDATE users SET kind = 'social', registered_at = '2026-12-01T00:00:00Z'`},
		true: {"停用": `UPDATE users SET status = 0`, "换了邮箱": `UPDATE users SET email = 'alice@new.example'`,
			"重新注册": `UPDATE users SET registered_at = NULL; DELETE FROM idp_local_passwords; DELETE FROM idp_local_codes`},
	} {
		for what, change := range changes {
			roster, m := &afterFind{}, &mailbox{}
			r := newRig(t, func(c *Config) { roster.Roster, c.Roster, c.Mail = c.Roster, roster, m })
			membershiptest.Listed(t, r.db, "alice@example.com", 1)
			code := r.codeFor(m, "alice@example.com")
			if registered {
				if _, err := r.SetPasswordByCode(t.Context(), "alice@example.com", code, "correct horse battery", Client{}); err != nil {
					t.Fatal(err)
				}
				r.at = r.at.Add(2 * time.Minute)
				code = r.codeFor(m, "alice@example.com")
			}
			var before string
			roster.do = func() {
				for statement := range strings.SplitSeq(change, "; ") {
					if _, err := r.db.Conn.Exec(statement); err != nil {
						t.Fatal(err)
					}
				}
				before = r.leftovers()
			}
			set, err := r.SetPasswordByCode(t.Context(), "alice@example.com", code, "a brand new password", Client{})
			if !errors.Is(err, model.ErrMailCodeInvalid) {
				t.Errorf("注册过 %v，%s：%+v %v", registered, what, set, err)
			}
			if after := r.leftovers(); before == "" || after != before {
				t.Errorf("注册过 %v，%s：%q → %q", registered, what, before, after)
			}
		}
	}
}

// leftovers 名单与口令现在的样子
func (r *rig) leftovers() string {
	r.t.Helper()
	var out string
	if err := r.db.Conn.QueryRow(`SELECT COALESCE((SELECT kind || '/' || status || '/' || email || '/' || email_verified || '/' || COALESCE(registered_at, '') FROM users), 'gone')
		|| '/' || COALESCE((SELECT password_hash FROM idp_local_passwords WHERE password_hash <> ''), 'none')`).Scan(&out); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// 停机时先等在途的验证码
func TestStop_WaitsForMail(t *testing.T) {
	r, m := newMailRig(t)
	r.Start()
	r.Stop()
	if !m.waited {
		t.Error("没有等")
	}
}
