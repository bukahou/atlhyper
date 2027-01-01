package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 又确认了一次身份：换成新的一条，旧的访问令牌当场失效，⛔ 不会跟着变成「刚确认过」；拿旧的刷新令牌来续期认得出是刚换掉的，不算被盗
func TestReplace_OldTokensDieWithTheOldSession(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	ctx := context.Background()
	old, elsewhere := mustStart(t, m, u), mustStart(t, m, u)
	clock.advance(time.Hour)
	if login, err := m.VerifyAccessToken(ctx, mustRefresh(t, m, old).AccessToken); err != nil || m.ConfirmedRecently(login.AuthenticatedAt) {
		t.Fatalf("续期不算又认证了一次：%+v %v", login, err)
	}
	next, err := m.Replace(ctx, old.SessionID, u, SignIn{Method: database.AuthMethodPassword, At: clock.t})
	if err != nil {
		t.Fatal(err)
	}
	login, err := m.VerifyAccessToken(ctx, next.AccessToken)
	if err != nil || next.SessionID == old.SessionID || !m.ConfirmedRecently(login.AuthenticatedAt) {
		t.Fatalf("新的一条应当刚确认过：%+v %v", login, err)
	}
	clock.advance(-50 * time.Minute) // 旧的访问令牌（15 分钟）自己还没到期
	if _, err := m.VerifyAccessToken(ctx, old.AccessToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("旧的访问令牌应当跟着旧的一条作废：%v", err)
	}
	clock.advance(50 * time.Minute)
	if _, err := m.Refresh(ctx, old.RefreshToken); !errors.Is(err, ErrSessionReplaced) {
		t.Errorf("旧的刷新令牌：%v", err)
	}
	if _, err := m.Refresh(ctx, next.RefreshToken); err != nil {
		t.Errorf("新的一条不受影响：%v", err)
	}
	if _, err := m.Refresh(ctx, elsewhere.RefreshToken); err != nil {
		t.Errorf("别处的登录不受影响：%v", err)
	}
}

func mustRefresh(t *testing.T, m *Manager, tok *Tokens) *Tokens {
	t.Helper()
	next, err := m.Refresh(context.Background(), tok.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	return next
}

// 旧的已经不算数了（别处改了口令、被停用、退出）、或不是这个人的：换不出新的
func TestReplace_NeedsALiveSessionOfTheSameUser(t *testing.T) {
	m, db, _, u := newTestManager(t)
	ctx := context.Background()
	revoked := mustStart(t, m, u)
	if _, err := m.RevokeUser(ctx, u.ID, database.SessionRevokeCredentials); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Replace(ctx, revoked.SessionID, u, SignIn{Method: database.AuthMethodPassword}); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("作废了的：%v", err)
	}
	bob := &database.User{Username: "bob", Role: 1, Status: 1}
	if err := db.LocalAccount.Create(ctx, bob); err != nil {
		t.Fatal(err)
	}
	alices := mustStart(t, m, u)
	if _, err := m.Replace(ctx, alices.SessionID, bob, SignIn{Method: database.AuthMethodPassword}); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("别人的：%v", err)
	}
	if _, err := m.VerifyAccessToken(ctx, alices.AccessToken); err != nil {
		t.Errorf("没换成时原来的照旧：%v", err)
	}
	var n int
	if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM auth_sessions WHERE revoked_at IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Errorf("没换成时不该留下新的：%d %v", n, err)
	}
}

// 本人改了口令：别处的都退出，手里这一条留着；登出所有人只看建立的时刻
func TestRevokeOthersAndCreatedBefore(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	ctx := context.Background()
	here, there := mustStart(t, m, u), mustStart(t, m, u)
	if n, err := m.RevokeOthers(ctx, u.ID, here.SessionID, database.SessionRevokeCredentials); err != nil || n != 1 {
		t.Fatalf("应当作废 1 条：%d %v", n, err)
	}
	if _, err := m.VerifyAccessToken(ctx, here.AccessToken); err != nil {
		t.Errorf("手里这一条：%v", err)
	}
	if _, err := m.VerifyAccessToken(ctx, there.AccessToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("别处的：%v", err)
	}
	clock.advance(time.Minute)
	later := mustStart(t, m, u)
	if n, err := m.RevokeCreatedBefore(ctx, clock.t, database.SessionRevokeCredentials); err != nil || n != 1 {
		t.Errorf("只作废早于这一刻的：%d %v", n, err)
	}
	if _, err := m.VerifyAccessToken(ctx, later.AccessToken); err != nil {
		t.Errorf("这一刻建的不动：%v", err)
	}
}

func TestConfirmedRecently(t *testing.T) {
	m, _, clock, _ := newTestManager(t)
	for name, c := range map[string]struct {
		at   time.Time
		want bool
	}{
		"刚刚":          {clock.t, true},
		"十分钟整":        {clock.t.Add(-RecentWindow), true},
		"过了十分钟":       {clock.t.Add(-RecentWindow - time.Second), false},
		"不知道（升级前的会话）": {time.Time{}, false},
		"比现在晚得离谱（时钟被往回拨过）": {clock.t.Add(time.Hour), false},
	} {
		if got := m.ConfirmedRecently(c.at); got != c.want {
			t.Errorf("%s：%v，期望 %v", name, got, c.want)
		}
	}
}
