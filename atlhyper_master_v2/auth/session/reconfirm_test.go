package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/auth/reconfirm"
)

const day = 24 * time.Hour

func schedule(corp time.Duration) *reconfirm.Schedule {
	return reconfirm.NewSchedule(map[string]time.Duration{"google": 0, "corp": corp})
}

// 用外部账号登录的：从在那边认证的时刻算起，到了天数续期就被拒、整条登录作废，说得出要去哪一家；一直在用也一样。
// 不要确认的那一家、用密码登录的不受影响
func TestRefresh_ExternalSignInHasToBeConfirmedAgain(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	m.cfg.Reconfirm = schedule(7 * day)
	ctx := context.Background()
	start := func(in SignIn) *Tokens {
		t.Helper()
		tok, err := m.Start(ctx, u, in)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	signedIn := clock.t
	corp := start(SignIn{Method: database.AuthMethodOIDC, Upstream: "corp", At: signedIn.Add(-time.Hour)}) // 在那边认证比建会话早
	google := start(SignIn{Method: database.AuthMethodOIDC, Upstream: "google"})
	password := start(SignIn{Method: database.AuthMethodPassword})
	refresh := func(tok **Tokens) error {
		next, err := m.Refresh(ctx, (*tok).RefreshToken)
		if err == nil {
			*tok = next
		}
		return err
	}
	for range 6 {
		clock.advance(day)
		for _, tok := range []**Tokens{&corp, &google, &password} {
			if err := refresh(tok); err != nil {
				t.Fatalf("还没到天数：%v", err)
			}
		}
	}
	clock.t = signedIn.Add(7*day - time.Hour - time.Second)
	if err := refresh(&corp); err != nil {
		t.Fatalf("差一秒：%v", err)
	}
	clock.t = signedIn.Add(7*day - time.Hour)
	for range 2 { // 别的标签页拿着同一张随后又来：说法一样
		err := refresh(&corp)
		var refused *Refused
		if !errors.Is(err, ErrReconfirm) || !errors.As(err, &refused) || refused.SignInWith != "corp" || refused.User == nil || refused.User.ID != u.ID {
			t.Fatalf("到了天数：%v %+v", err, refused)
		}
		clock.advance(time.Minute)
	}
	if _, err := m.VerifyAccessToken(ctx, corp.AccessToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("续期被拒之后，手里的访问令牌也不算数了：%v", err)
	}
	clock.t = signedIn.Add(8 * day) // 早过了那一家的天数
	for name, tok := range map[string]**Tokens{"不要确认的那一家": &google, "密码登录": &password} {
		if err := refresh(tok); err != nil {
			t.Errorf("%s：%v", name, err)
		}
	}

	// 登完是一条新的登录，重新计时
	again := start(SignIn{Method: database.AuthMethodOIDC, Upstream: "corp"})
	clock.advance(6 * day)
	if err := refresh(&again); err != nil {
		t.Errorf("重新登录之后：%v", err)
	}
}

// 照现在的配置算：天数改小、那一家去掉之后，已有的登录下一次续期就被拒；改大、改回不要的照常
func TestRefresh_ReconfirmFollowsTheConfiguration(t *testing.T) {
	for label, c := range map[string]struct {
		now        *reconfirm.Schedule
		refused    bool
		signInWith string
	}{
		"没动":          {schedule(30 * day), false, ""},
		"改小":          {schedule(2 * day), true, "corp"},
		"改成不要":        {schedule(0), false, ""},
		"这一家去掉了":      {reconfirm.NewSchedule(map[string]time.Duration{"google": 0}), true, ""},
		"没有这份安排":      {nil, false, ""},
		"外部登录整个关了":    {reconfirm.NewSchedule(nil), true, ""},
		"改小了，还没到新的天数": {schedule(4 * day), false, ""},
	} {
		t.Run(label, func(t *testing.T) {
			m, _, clock, u := newTestManager(t)
			m.cfg.Reconfirm = schedule(30 * day)
			tok, err := m.Start(context.Background(), u, SignIn{Method: database.AuthMethodOIDC, Upstream: "corp"})
			if err != nil {
				t.Fatal(err)
			}
			clock.advance(3 * day)
			m.cfg.Reconfirm = c.now
			_, err = m.Refresh(context.Background(), tok.RefreshToken)
			if errors.Is(err, ErrReconfirm) != c.refused || !c.refused && err != nil {
				t.Fatalf("%v", err)
			}
			var refused *Refused
			if errors.As(err, &refused) && refused.SignInWith != c.signInWith {
				t.Errorf("让他去 %q，应为 %q", refused.SignInWith, c.signInWith)
			}
		})
	}
}

// 升级前的登录没有记哪一家、什么时候认证的：开着的都不要确认就照常，有一家要就得重新登录
func TestRefresh_SignInsFromBeforeTheUpgrade(t *testing.T) {
	for label, c := range map[string]struct {
		corp    time.Duration
		refused bool
	}{"都不要确认": {0, false}, "有一家要": {7 * day, true}} {
		m, db, clock, u := newTestManager(t)
		m.cfg.Reconfirm = schedule(c.corp)
		tok, err := m.Start(context.Background(), u, SignIn{Method: database.AuthMethodOIDC})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Conn.Exec(`UPDATE auth_sessions SET authenticated_at = NULL, upstream = NULL`); err != nil {
			t.Fatal(err)
		}
		clock.advance(time.Minute)
		if _, err := m.Refresh(context.Background(), tok.RefreshToken); errors.Is(err, ErrReconfirm) != c.refused || !c.refused && err != nil {
			t.Errorf("%s：%v", label, err)
		}
	}
}

// 停用的说停用；用过的刷新令牌过了宽限期又出现仍按被盗处理，不因为正好该确认了就不说
func TestRefresh_ReconfirmDoesNotHideOtherReasons(t *testing.T) {
	m, db, clock, u := newTestManager(t)
	m.cfg.Reconfirm = schedule(day)
	ctx := context.Background()
	stolen, err := m.Start(ctx, u, SignIn{Method: database.AuthMethodOIDC, Upstream: "corp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, stolen.RefreshToken); err != nil {
		t.Fatal(err)
	}
	clock.advance(2 * day)
	if _, err := m.Refresh(ctx, stolen.RefreshToken); !errors.Is(err, ErrTokenReused) {
		t.Errorf("用过的又出现：%v", err)
	}
	tok, err := m.Start(ctx, u, SignIn{Method: database.AuthMethodOIDC, Upstream: "corp"})
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(2 * day)
	if _, err := db.Conn.Exec(`UPDATE users SET status = 0 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(ctx, tok.RefreshToken); !errors.Is(err, ErrUserInactive) {
		t.Errorf("停用的：%v", err)
	}
}
