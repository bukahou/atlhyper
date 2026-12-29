package localaccounts

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/localaccount"
	"golang.org/x/crypto/bcrypt"

	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/database"
)

func wantCode(t *testing.T, what string, err error, code localaccount.Code) {
	t.Helper()
	if localaccount.CodeOf(err) != code {
		t.Errorf("%s：%v，应为 %s", what, err, code)
	}
}

// 从建号走到「怀疑被盗」：码只能用一次、重发的让旧的作废；口令不合要求时码还在；改口令时登录全部退出，改的这台也是；
// 按被盗重置时旧口令当场作废、登录全部退出。三处换口令都告诉外面
func TestLifecycle(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id, err := r.Create(ctx, 0, NewAccount{Username: "alice", DisplayName: "Alice", Email: "alice@Example.com", Role: 2})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := r.db.User.GetByID(ctx, id); u == nil || u.Role != 2 || u.Status != 1 || u.DisplayName != "Alice" || u.Email != "alice@example.com" || u.EmailVerified {
		t.Errorf("建出来的 %+v", u)
	}
	_, err = r.SignIn(ctx, "alice", "", Client{})
	wantCode(t, "还没设口令", err, localaccount.CodeInvalidCredentials)

	first, err := r.IssueSetupCode(ctx, 0, id, false)
	if err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(first.Link)
	if err != nil || link.Host != "atlhyper.example.com" || link.Path != SetPasswordPath || link.RawQuery != "" {
		t.Fatalf("链接 %s：码只许放在片段里（片段不发往服务器）", first.Link)
	}
	if v, _ := url.ParseQuery(link.EscapedFragment()); v.Get("username") != "alice" || v.Get("code") != first.Code {
		t.Errorf("片段 %v", v)
	}
	if want := r.at.Add(r.Rules().SetupCodeTTL); !first.ExpiresAt.Equal(want) {
		t.Errorf("到期 %v，应为 %v", first.ExpiresAt, want)
	}
	second, _ := r.IssueSetupCode(ctx, 0, id, false)
	_, err = r.AcceptSetupCode(ctx, "alice", first.Code, "correct horse battery", Client{})
	wantCode(t, "重发过的旧码", err, localaccount.CodeInvalidCode)
	_, err = r.AcceptSetupCode(ctx, "alice", second.Code, "short", Client{})
	wantCode(t, "太短", err, localaccount.CodePasswordRejected)
	set, err := r.AcceptSetupCode(ctx, "Alice", strings.ToLower(second.Code), "correct horse battery", Client{})
	if err != nil || set.SignedIn == nil || !r.alive(set.SignedIn) || set.SignedIn.Device == "" {
		t.Fatalf("口令不合要求时码还在，换一个再交：%+v %v", set, err)
	}
	_, err = r.AcceptSetupCode(ctx, "alice", second.Code, "another long password", Client{})
	wantCode(t, "用过的码", err, localaccount.CodeInvalidCode)

	here, there := set.SignedIn, r.signIn("alice", "correct horse battery", Client{})
	_, err = r.ChangePassword(ctx, id, "not the password", "a brand new password", Client{})
	wantCode(t, "原口令不对", err, localaccount.CodeInvalidCredentials)
	_, err = r.ChangePassword(ctx, id, "correct horse battery", "correct horse battery", Client{})
	wantCode(t, "和现在的一样", err, localaccount.CodePasswordRejected)
	if !r.alive(here) || !r.alive(there) {
		t.Error("没改成时谁都不该掉线")
	}
	changed, err := r.ChangePassword(ctx, id, "correct horse battery", "a brand new password", Client{})
	if err != nil || changed.SessionsKept || changed.ProgramsKept || changed.Device == "" {
		t.Fatalf("%+v %v", changed, err)
	}
	if r.alive(there) || r.alive(here) {
		t.Error("改完口令，以前的登录还在")
	}

	again := r.signIn("alice", "a brand new password", Client{})
	stolen, err := r.IssueSetupCode(ctx, 0, id, true)
	if err != nil || stolen.EndedSessions != 1 || r.alive(again) {
		t.Errorf("怀疑被盗：登录全部退出 %+v %v", stolen, err)
	}
	_, err = r.SignIn(ctx, "alice", "a brand new password", Client{})
	wantCode(t, "怀疑被盗之后的旧口令", err, localaccount.CodeInvalidCredentials)
	if want := []int64{id, id, id}; len(r.replaced) != len(want) {
		t.Errorf("设口令、改口令、按被盗重置各告诉外面一次：%v", r.replaced)
	}
	r.at = r.at.Add(r.Rules().SetupCodeTTL + time.Minute)
	_, err = r.AcceptSetupCode(ctx, "alice", stolen.Code, "yet another password", Client{})
	wantCode(t, "过期的码", err, localaccount.CodeInvalidCode)
}

// 口令换了，连着的外部程序也要断开：都在他以前的登录退出之后（反过来的话，拿着旧登录的人能在两步之间再点一次允许）；
// 没断干净时口令照样换好、照实说出来。「忘了密码」发码不断：旧口令那时还管用
func TestCredentialsReplaced_AfterTheOldSessionsAreGone(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	here, there := r.signIn("alice", "correct horse battery", Client{}), r.signIn("alice", "correct horse battery", Client{})
	var before []*SignedIn // 这几条登录在断开程序的那一刻必须已经不算数了
	r.onReplaced = func(got int64) error {
		for _, in := range before {
			if r.alive(in) {
				t.Errorf("断开程序时以前的登录还在")
			}
		}
		if got != id {
			t.Errorf("断开的是 %d", got)
		}
		return errors.New("disk I/O error")
	}
	r.replaced = nil
	before = []*SignedIn{here, there}
	changed, err := r.ChangePassword(ctx, id, "correct horse battery", "a brand new password", Client{})
	if err != nil || !changed.ProgramsKept || len(r.replaced) != 1 {
		t.Fatalf("改口令：%+v %v", changed, err)
	}
	forgot, err := r.IssueSetupCode(ctx, 0, id, false)
	if err != nil || forgot.ProgramsKept || len(r.replaced) != 1 {
		t.Fatalf("忘了密码：%+v %v，断开了 %d 次", forgot, err, len(r.replaced))
	}
	before = []*SignedIn{r.signIn("alice", "a brand new password", Client{})}
	set, err := r.AcceptSetupCode(ctx, "alice", forgot.Code, "yet another password", Client{})
	if err != nil || !set.ProgramsKept || set.SignedIn == nil {
		t.Fatalf("凭码设口令：%+v %v", set, err)
	}
	before = []*SignedIn{set.SignedIn}
	stolen, err := r.IssueSetupCode(ctx, 0, id, true)
	if err != nil || !stolen.ProgramsKept || stolen.Code == "" || len(r.replaced) != 3 {
		t.Fatalf("怀疑被盗：%+v %v，断开了 %d 次", stolen, err, len(r.replaced))
	}
	r.onReplaced = nil
	if again, err := r.IssueSetupCode(ctx, 0, id, true); err != nil || again.ProgramsKept {
		t.Errorf("再来一次、断干净了：%+v %v", again, err)
	}
}

// 「忘了密码」：码用掉之前旧口令照样能登、已有的登录不动；本人这期间自己改了口令，码就作废
func TestSetupCode_ForgottenKeepsTheOldPassword(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	in := r.signIn("alice", "correct horse battery", Client{})
	code, err := r.IssueSetupCode(ctx, 0, id, false)
	if err != nil || code.EndedSessions != 0 || !r.alive(in) {
		t.Fatalf("%+v %v", code, err)
	}
	r.signIn("alice", "correct horse battery", Client{})
	if _, err := r.ChangePassword(ctx, id, "correct horse battery", "a brand new password", Client{}); err != nil {
		t.Fatal(err)
	}
	_, err = r.AcceptSetupCode(ctx, "alice", code.Code, "yet another password", Client{})
	wantCode(t, "口令换过之后的码", err, localaccount.CodeInvalidCode)
}

// 连错到锁住：没登录过的地方口令对了也不放行，账号在不在回答一样；登录过的设备照样登得进、改得了口令；解锁之后都能登
func TestLockout_KnownDeviceStillGetsIn(t *testing.T) {
	t.Parallel()
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	device := r.signIn("alice", "correct horse battery", Client{}).Device
	if device == "" {
		t.Fatal("登录成功要给设备凭据")
	}
	rules := r.Rules()
	for _, name := range []string{"alice", "nobody"} {
		for i := range rules.LockThreshold {
			_, err := r.SignIn(ctx, name, "wrong", Client{Address: "203.0.113.7"})
			if i < rules.LockThreshold-1 {
				wantCode(t, name, err, localaccount.CodeInvalidCredentials)
			}
		}
		_, err := r.SignIn(ctx, name, "correct horse battery", Client{})
		var locked *localaccount.Error
		if !errors.As(err, &locked) || locked.Code != localaccount.CodeThrottled || locked.Dimension != localaccount.DimensionAccount ||
			locked.RetryAfter <= 0 || locked.RetryAfter > rules.MaxLockout {
			t.Errorf("%s 锁住了：%v", name, err)
		}
	}
	in := r.signIn("alice", "correct horse battery", Client{Device: device})
	r.at = r.at.Add(time.Minute)
	changed, err := r.ChangePassword(ctx, id, "correct horse battery", "a brand new password", Client{Device: in.Device})
	if err != nil {
		t.Fatalf("锁着时本人登录过的设备改得了口令：%v", err)
	}
	r.signIn("alice", "a brand new password", Client{Device: changed.Device}) // 改的这台拿着换好的凭据，还锁着也登得回来
	_, err = r.SignIn(ctx, "alice", "a brand new password", Client{Device: device})
	wantCode(t, "换口令之前签的设备凭据不再认", err, localaccount.CodeThrottled)

	users, _ := r.db.User.ListPeople(ctx)
	states, err := r.States(ctx, users)
	if err != nil || !states[id].HasPassword || !states[id].LockedUntil.After(r.at) {
		t.Errorf("成员页看得到锁到什么时候：%+v %v", states, err)
	}
	if err := r.Unlock(ctx, 1, "alice"); err != nil {
		t.Fatal(err)
	}
	if states, _ = r.States(ctx, users); !states[id].LockedUntil.IsZero() {
		t.Errorf("解锁之后：%+v", states)
	}
	r.signIn("alice", "a brand new password", Client{})
}

// 同一个地址合计错得太多时那个地址都登不了，别的地址不受影响；IPv6 按 /64 算一个；认不准来源时不按来源锁
func TestLockout_BySource(t *testing.T) {
	t.Parallel()
	fill := func(r *rig, address func(i int) string) {
		for i := range 50 {
			_, _ = r.SignIn(context.Background(), "nobody-"+string(rune('a'+i/8)), "wrong", Client{Address: address(i)})
		}
	}
	ctx := context.Background()
	r := newRig(t)
	r.member("alice", "correct horse battery")
	fill(r, func(i int) string { return "2001:db8:1:2::" + string(rune('1'+i%9)) })
	_, err := r.SignIn(ctx, "alice", "correct horse battery", Client{Address: "2001:db8:1:2:ffff::1"})
	var locked *localaccount.Error
	if !errors.As(err, &locked) || locked.Dimension != localaccount.DimensionSource {
		t.Errorf("同一段 /64：%v", err)
	}
	r.signIn("alice", "correct horse battery", Client{Address: "2001:db8:1:3::1"})
	r.signIn("alice", "correct horse battery", Client{Address: ""}) // 认不出来源：跳过这一维，不会和谁共用一个键

	off := newRig(t, func(c *Config) { c.SourceKnown = false })
	off.member("alice", "correct horse battery")
	fill(off, func(int) string { return "10.0.0.1" })
	off.signIn("alice", "correct horse battery", Client{Address: "10.0.0.1"})
}

// 以前的 bcrypt 口令照样登，登录一次就地换成 argon2id，之后仍是同一个口令
func TestSignIn_UpgradesOldHashes(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	u := &database.User{Username: "Old.Name", Role: 1, Status: 1} // 以前能建出带大写的
	if err := r.db.LocalAccount.Create(ctx, u); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-pass"), bcrypt.DefaultCost) // 比现在的 12 位短：只管新设的
	if _, err := r.db.Conn.Exec(`INSERT INTO idp_local_passwords (user_id, password_hash) VALUES (?, ?)`, string(kernelID(u.ID)), string(hash)); err != nil {
		t.Fatal(err)
	}
	in := r.signIn("Old.Name", "old-pass", Client{Address: "203.0.113.7"})
	if !r.alive(in) {
		t.Error("就地换算法不算换口令，这次登录要留着")
	}
	var stored string
	if err := r.db.Conn.QueryRow(`SELECT password_hash FROM idp_local_passwords`).Scan(&stored); err != nil || !strings.HasPrefix(stored, "$argon2id$") {
		t.Errorf("存着的 %q %v", stored, err)
	}
	r.signIn("Old.Name", "old-pass", Client{})
	if got, _ := r.db.User.GetByID(ctx, u.ID); got.LastLoginAt == nil || got.LastLoginIP != "" {
		t.Errorf("最近登录 %+v", got)
	}
}

// 停用的：口令对了才说停用；发不了设定码
func TestDisabledAccount(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	if err := r.db.User.ChangeStatus(ctx, id, database.UserStatusDisabled); err != nil {
		t.Fatal(err)
	}
	_, err := r.SignIn(ctx, "alice", "wrong", Client{})
	wantCode(t, "口令不对", err, localaccount.CodeInvalidCredentials)
	_, err = r.SignIn(ctx, "alice", "correct horse battery", Client{})
	wantCode(t, "口令对", err, localaccount.CodeAccountDisabled)
	_, err = r.IssueSetupCode(ctx, 0, id, false)
	wantCode(t, "发设定码", err, localaccount.CodeAccountDisabled)
}

// 第三方账号与服务账号发不了设定码：对本地账号这一面不存在
func TestSetupCode_OnlyForLocalAccounts(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	social := &database.SocialUser{InternalID: "k", Status: 1, Upstream: "google"}
	if err := r.db.SocialAccount.CreateWithIdentity(ctx, social, &database.SocialIdentity{Issuer: "https://id.example.com", Subject: "s"}); err != nil {
		t.Fatal(err)
	}
	bot := &database.User{Username: "ci-bot", Status: 1}
	if err := r.db.ServiceAccount.Create(ctx, bot); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]int64{"第三方": social.ID, "服务账号": bot.ID, "没有的编号": 999, "零": 0} {
		if _, err := r.IssueSetupCode(ctx, 0, id, true); err == nil {
			t.Errorf("%s：不该发得出", name)
		}
	}
}

// 再确认一次身份：每次都真的核对口令（刚登录的人填错也不通过），通过后换成新的一条；换口令之后手里那条已经不算数的换不成
func TestConfirmPassword(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	in := r.signIn("alice", "correct horse battery", Client{})
	login := Login{UserID: id, SessionID: in.Tokens.SessionID}
	_, err := r.ConfirmPassword(ctx, login, "wrong", Client{})
	wantCode(t, "刚登录、填错", err, localaccount.CodeInvalidCredentials)
	r.at = r.at.Add(time.Hour)
	in.Tokens = must(r.sessions.Refresh(ctx, in.Tokens.RefreshToken))
	tokens, err := r.ConfirmPassword(ctx, login, "correct horse battery", Client{})
	if err != nil {
		t.Fatal(err)
	}
	now, err := r.sessions.VerifyAccessToken(ctx, tokens.AccessToken)
	if err != nil || !r.sessions.ConfirmedRecently(now.AuthenticatedAt) || r.alive(in) {
		t.Errorf("换成新的一条、刚确认过，原来的不算数：%+v %v", now, err)
	}
	if _, err := r.ConfirmPassword(ctx, login, "correct horse battery", Client{}); !errors.Is(err, session.ErrSessionEnded) {
		t.Errorf("拿已经换掉的那条来：%v", err)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// 登录、续期、确认是本人与改口令并发很多轮：改完之后，凭旧口令、旧登录得到的一条都不留
func TestChangePassword_RacingTheOldLogins(t *testing.T) {
	t.Parallel()
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "password-number-000")
	old := "password-number-000"
	in := r.signIn("alice", old, Client{})
	survived := map[string]int{}
	won := map[string]int{}
	for round := range 24 {
		next := "password-number-" + string(rune('a'+round/10)) + string(rune('0'+round%10)) + "x"
		device, raced := Client{Device: in.Device}, map[string]*session.Tokens{}
		var mu sync.Mutex
		var wg sync.WaitGroup
		race := func(what string, get func() (*session.Tokens, error)) {
			wg.Go(func() {
				time.Sleep(time.Duration(round%8) * 5 * time.Millisecond)
				if tokens, err := get(); err == nil {
					mu.Lock()
					raced[what] = tokens
					mu.Unlock()
				}
			})
		}
		signIn := func() (*session.Tokens, error) {
			got, err := r.SignIn(ctx, "alice", old, device)
			if err != nil {
				return nil, err
			}
			return got.Tokens, nil
		}
		race("登录", signIn)
		race("又一次登录", signIn)
		race("续期", func() (*session.Tokens, error) { return r.sessions.Refresh(ctx, in.Tokens.RefreshToken) })
		race("确认是本人", func() (*session.Tokens, error) {
			return r.ConfirmPassword(ctx, Login{UserID: id, SessionID: in.Tokens.SessionID}, old, device)
		})
		changed, err := r.ChangePassword(ctx, id, old, next, device)
		wg.Wait()
		if err != nil || changed.SessionsKept {
			t.Fatalf("第 %d 轮改口令：%+v %v", round, changed, err)
		}
		for what, tokens := range raced {
			won[what]++
			if r.alive(&SignedIn{Tokens: tokens}) {
				survived[what]++
			}
		}
		if r.alive(in) {
			survived["原来的"]++
		}
		old = next
		in = r.signIn("alice", old, Client{Device: changed.Device})
	}
	if len(survived) > 0 {
		t.Errorf("改完口令之后还活着的：%v", survived)
	}
	if len(won) != 4 {
		t.Errorf("四样都要有赶在前面做成的，不然没有比到：%v", won)
	}
}

// swapPassword 建会话那一刻把口令换掉：正好落在内核最后一次核对之后
type swapPassword struct {
	Sessions
	swap func()
}

func (s *swapPassword) Start(ctx context.Context, u *database.User, in session.SignIn) (*session.Tokens, error) {
	if s.swap != nil {
		swap := s.swap
		s.swap = nil
		swap()
	}
	return s.Sessions.Start(ctx, u, in)
}

// 内核说口令对了、会话还没写进库的那一刻口令换了：这次登录不算，不留下会话
func TestSignIn_PasswordSwappedBeforeTheSessionIsWritten(t *testing.T) {
	var swapper *swapPassword
	r := newRig(t, func(c *Config) { swapper = &swapPassword{Sessions: c.Sessions}; c.Sessions = swapper })
	ctx := context.Background()
	id := r.member("alice", "correct horse battery")
	swapper.swap = func() {
		if _, err := r.db.Conn.Exec(`UPDATE idp_local_passwords SET password_hash = '$argon2id$swapped' WHERE user_id = ?`, string(kernelID(id))); err != nil {
			t.Error(err)
		}
	}
	_, err := r.SignIn(ctx, "alice", "correct horse battery", Client{})
	wantCode(t, "口令刚好换掉", err, localaccount.CodeInvalidCredentials)
	var open int
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE revoked_at IS NULL`).Scan(&open); err != nil || open != 1 {
		t.Errorf("只该剩设口令时的那一条，实际 %d 条 %v", open, err)
	}
}

// 轮换根密钥：旧的还留着时，换之前发的设定码与登录过的设备照旧认；拿掉之后都不认，口令不受影响
func TestRootKeyRotation(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id := r.member("alice", "correct horse battery")
	device := r.signIn("alice", "correct horse battery", Client{}).Device
	bob, _ := r.Create(ctx, 0, NewAccount{Username: "bob"})
	code, _ := r.IssueSetupCode(ctx, 0, bob, false)
	for range r.Rules().LockThreshold {
		_, _ = r.SignIn(ctx, "alice", "wrong", Client{})
	}
	with := func(key string, previous ...string) *LocalAccounts {
		cfg := r.cfg
		cfg.RootKey, cfg.PreviousRootKeys = key, previous
		return must(NewLocalAccounts(cfg))
	}
	const rotated = "a-rotated-root-key-placeholder-not-real"
	if _, err := with(rotated).SignIn(ctx, "alice", "correct horse battery", Client{Device: device}); localaccount.CodeOf(err) != localaccount.CodeThrottled {
		t.Errorf("旧密钥拿掉之后不认设备凭据：%v", err)
	}
	if _, err := with(rotated).AcceptSetupCode(ctx, "bob", code.Code, "correct horse battery", Client{}); localaccount.CodeOf(err) != localaccount.CodeInvalidCode {
		t.Errorf("旧密钥拿掉之后不认设定码：%v", err)
	}
	keeping := with(rotated, r.cfg.RootKey, "short")
	if _, err := keeping.SignIn(ctx, "alice", "correct horse battery", Client{Device: device}); err != nil {
		t.Errorf("旧密钥还在时照旧认设备凭据：%v", err)
	}
	if _, err := keeping.AcceptSetupCode(ctx, "bob", code.Code, "correct horse battery", Client{}); err != nil {
		t.Errorf("旧密钥还在时照旧认设定码：%v", err)
	}
	if err := with(rotated).Unlock(ctx, 0, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := with(rotated).SignIn(ctx, "alice", "correct horse battery", Client{}); err != nil {
		t.Errorf("口令与根密钥无关：%v", err)
	}
	_ = id
	if _, err := NewLocalAccounts(Config{DB: r.db.Conn, Users: r.db.LocalAccount, Sessions: r.sessions, RootKey: "too-short"}); err == nil {
		t.Error("根密钥太短时应当装配失败")
	}
}

// 删除：口令、待用的码、会话都不留；disable 不许时什么都不动
func TestDelete_LeavesNothingBehind(t *testing.T) {
	r, ctx := newRig(t), context.Background()
	id, keep := r.member("alice", "correct horse battery"), r.member("bob", "correct horse battery")
	in := r.signIn("alice", "correct horse battery", Client{})
	if _, err := r.IssueSetupCode(ctx, 0, id, false); err != nil {
		t.Fatal(err)
	}
	refused := errors.New("不许")
	if err := r.Delete(ctx, 1, id, func(context.Context) error { return refused }); !errors.Is(err, refused) || !r.alive(in) {
		t.Fatalf("不许时什么都不动：%v", err)
	}
	if err := r.Delete(ctx, 1, id, func(ctx context.Context) error { return r.db.User.ChangeStatus(ctx, id, 0) }); err != nil {
		t.Fatal(err)
	}
	left := func(id int64) (n int) {
		uid := string(kernelID(id))
		if err := r.db.Conn.QueryRow(`SELECT (SELECT COUNT(*) FROM users WHERE id = ?1) + (SELECT COUNT(*) FROM idp_local_passwords WHERE user_id = ?1)
			+ (SELECT COUNT(*) FROM idp_local_codes WHERE subject = ?1) + (SELECT COUNT(*) FROM auth_sessions WHERE user_id = ?1)`, uid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if left(id) != 0 {
		t.Errorf("还留着 %d 行", left(id))
	}
	if left(keep) == 0 {
		t.Error("别人的不该动")
	}
}

// 设定码的链接指着的页面，网页里真的有
func TestSetPasswordPath_IsAPage(t *testing.T) {
	if _, err := os.Stat("../../../atlhyper_web/src/app/(next)" + SetPasswordPath + "/page.tsx"); err != nil {
		t.Error(err)
	}
}
