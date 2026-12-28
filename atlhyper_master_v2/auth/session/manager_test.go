package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/repo"
	"AtlHyper/atlhyper_master_v2/database/sqlite"
	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitetest"
)

// fakeClock 可拨动的时钟（不真等）
type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *fakeClock                   { return &fakeClock{t: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} }
func testSecret() string                     { return "session-test-secret-placeholder-not-real" }
func testConfig(c *fakeClock) Config {
	return Config{Secret: testSecret(), AccessTTL: 15 * time.Minute, IdleTimeout: 7 * 24 * time.Hour, MaxLifetime: 30 * 24 * time.Hour, Now: c.now}
}

// newTestManager 真实的 SQLite（与生产同一种库）+ 可拨动的时钟；库里一个启用中的人 alice
func newTestManager(t *testing.T) (*Manager, *database.DB, *fakeClock, *database.User) {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	u := &database.User{Username: "alice", PasswordHash: "placeholder-not-a-real-hash", Role: 1, Status: 1}
	if err := db.User.Create(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	clock := newClock()
	return NewSessionManager(testConfig(clock), db.AuthSessions), db, clock, u
}

func mustStart(t *testing.T, m *Manager, u *database.User) *Tokens {
	t.Helper()
	tok, err := m.Start(context.Background(), u, SignIn{Method: database.AuthMethodPassword})
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

// 登录：访问令牌 15 分钟、刷新令牌是不透明的随机串，库里只有哈希
func TestStart_IssuesShortAccessAndOpaqueRefresh(t *testing.T) {
	m, db, clock, u := newTestManager(t)
	tok := mustStart(t, m, u)
	if tok.AccessTTL != 15*time.Minute || tok.User.ID != u.ID {
		t.Errorf("访问令牌 %v 用户 %+v", tok.AccessTTL, tok.User)
	}
	if !strings.HasPrefix(tok.RefreshToken, "atlr_") || len(tok.RefreshToken) < 40 || strings.Count(tok.RefreshToken, ".") != 0 {
		t.Errorf("刷新令牌应是不透明的随机串：%q", tok.RefreshToken)
	}
	if !tok.RefreshExpiresAt.Equal(clock.t.Add(7 * 24 * time.Hour)) {
		t.Errorf("Cookie 到期取闲置与最长两个界限里早的：%v", tok.RefreshExpiresAt)
	}
	var plain int
	if err := db.Conn.QueryRow(`SELECT COUNT(*) FROM auth_refresh_tokens WHERE token_hash = ?`, tok.RefreshToken).Scan(&plain); err != nil || plain != 0 {
		t.Errorf("库里不能有刷新令牌原文：%d %v", plain, err)
	}
	if got, err := m.VerifyAccessToken(context.Background(), tok.AccessToken); err != nil || got.User.ID != u.ID || got.SessionID != tok.SessionID || !got.AuthenticatedAt.Equal(clock.t) {
		t.Errorf("访问令牌应能核对：%+v %v", got, err)
	}
}

// 刷新：每次换一张新的刷新令牌（轮换），旧的那张不能再换（过了宽限期再出现 = 整条作废）
func TestRefresh_RotatesEveryTime(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	first := mustStart(t, m, u)
	clock.advance(10 * time.Minute)
	second, err := m.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if second.RefreshToken == first.RefreshToken || second.AccessToken == first.AccessToken {
		t.Error("刷新要换一对新的令牌")
	}
	clock.advance(10 * time.Minute)
	third, err := m.Refresh(context.Background(), second.RefreshToken)
	if err != nil || third.RefreshToken == second.RefreshToken {
		t.Fatalf("新的那张能接着换：%v", err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), third.AccessToken); err != nil {
		t.Errorf("新访问令牌应有效：%v", err)
	}
}

// 用过的刷新令牌过了宽限期又出现：可能被盗，作废整条登录（连同已经换出去的新令牌与访问令牌）
func TestRefresh_ReuseRevokesWholeChain(t *testing.T) {
	m, db, clock, u := newTestManager(t)
	first := mustStart(t, m, u)
	second, err := m.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(ReuseGrace + time.Second)
	_, err = m.Refresh(context.Background(), first.RefreshToken)
	var refused *Refused
	if !errors.Is(err, ErrTokenReused) || !errors.As(err, &refused) || refused.User == nil || refused.User.ID != u.ID {
		t.Fatalf("重用应被认出并带上用户（记审计用）：%v", err)
	}
	if _, err := m.Refresh(context.Background(), second.RefreshToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("整条作废后新令牌也换不了：%v", err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), second.AccessToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("整条作废后访问令牌立刻失效：%v", err)
	}
	var reason string
	_ = db.Conn.QueryRow(`SELECT revoke_reason FROM auth_sessions`).Scan(&reason)
	if reason != database.SessionRevokeReuse {
		t.Errorf("作废原因：%q", reason)
	}
}

// 同一张刷新令牌在宽限期内被用两次（几个标签页同时刷新）：不算被盗，两次都换得到
func TestRefresh_ConcurrentUseWithinGrace(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	first := mustStart(t, m, u)
	a, err := m.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(ReuseGrace - time.Second)
	b, err := m.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatalf("宽限期内再用不算重用：%v", err)
	}
	if _, err := m.Refresh(context.Background(), a.RefreshToken); err != nil {
		t.Errorf("先换出的那张仍可用：%v", err)
	}
	if _, err := m.Refresh(context.Background(), b.RefreshToken); err != nil {
		t.Errorf("后换出的那张也可用：%v", err)
	}
}

// 闲置 7 天过期：一直在刷新就一直续；停 7 天不刷新就换不了
func TestRefresh_IdleExpiry(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	tok := mustStart(t, m, u)
	for i := 0; i < 3; i++ {
		clock.advance(6 * 24 * time.Hour)
		next, err := m.Refresh(context.Background(), tok.RefreshToken)
		if err != nil {
			t.Fatalf("第 %d 次（每次闲置 6 天）应能续：%v", i+1, err)
		}
		tok = next
	}
	clock.advance(7 * 24 * time.Hour)
	if _, err := m.Refresh(context.Background(), tok.RefreshToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("闲置满 7 天应过期：%v", err)
	}
}

// 最长 30 天：一直在用也必须重新登录；Cookie 与访问令牌的到期不超过这个界限
func TestRefresh_MaxLifetime(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	tok := mustStart(t, m, u)
	start := clock.t
	for clock.t.Sub(start) < 29*24*time.Hour {
		clock.advance(24 * time.Hour)
		next, err := m.Refresh(context.Background(), tok.RefreshToken)
		if err != nil {
			t.Fatalf("%v 时应能续：%v", clock.t.Sub(start), err)
		}
		tok = next
	}
	if !tok.RefreshExpiresAt.Equal(start.Add(30 * 24 * time.Hour)) {
		t.Errorf("快到最长界限时 Cookie 到期 = 最长界限：%v", tok.RefreshExpiresAt)
	}
	clock.advance(23*time.Hour + 50*time.Minute)
	last, err := m.Refresh(context.Background(), tok.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if last.AccessTTL != 10*time.Minute {
		t.Errorf("访问令牌不超过最长界限：%v", last.AccessTTL)
	}
	clock.advance(10 * time.Minute)
	if _, err := m.Refresh(context.Background(), last.RefreshToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("满 30 天必须重新登录：%v", err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), last.AccessToken); err == nil {
		t.Error("满 30 天访问令牌也失效")
	}
}

// 退出：当前这条立刻失效（刷新令牌、访问令牌都不能再用）；同一用户别的登录不受影响
func TestEnd_RevokesOnlyThisSession(t *testing.T) {
	m, _, _, u := newTestManager(t)
	here, other := mustStart(t, m, u), mustStart(t, m, u)
	got, err := m.End(context.Background(), here.RefreshToken)
	if err != nil || got == nil || got.ID != u.ID {
		t.Fatalf("退出应给出是谁（记审计用）：%+v %v", got, err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), here.AccessToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("退出后旧访问令牌立刻失效：%v", err)
	}
	if _, err := m.Refresh(context.Background(), here.RefreshToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("退出后刷新令牌换不了：%v", err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), other.AccessToken); err != nil {
		t.Errorf("别的登录不受影响：%v", err)
	}
	if got, err := m.End(context.Background(), "atlr_not-a-known-token"); got != nil || err != nil {
		t.Errorf("不认识的令牌退出什么也不做：%+v %v", got, err)
	}
}

// 作废这个用户的全部登录（停用账号、改密码时调）
func TestRevokeUser_EndsAllSessions(t *testing.T) {
	m, _, _, u := newTestManager(t)
	a, b := mustStart(t, m, u), mustStart(t, m, u)
	n, err := m.RevokeUser(context.Background(), u.ID, database.SessionRevokeUserDisabled)
	if err != nil || n != 2 {
		t.Fatalf("作废了 %d 条 %v", n, err)
	}
	for _, tok := range []*Tokens{a, b} {
		if _, err := m.VerifyAccessToken(context.Background(), tok.AccessToken); !errors.Is(err, ErrSessionEnded) {
			t.Errorf("访问令牌应失效：%v", err)
		}
		if _, err := m.Refresh(context.Background(), tok.RefreshToken); !errors.Is(err, ErrSessionEnded) {
			t.Errorf("刷新令牌应失效：%v", err)
		}
	}
}

// 被停用的账号刷不了（会话一并作废），访问令牌也立刻不认；删掉的账号会话随之消失
func TestRefresh_InactiveUser(t *testing.T) {
	m, db, _, u := newTestManager(t)
	tok := mustStart(t, m, u)
	u.Status = 0
	if err := db.User.Update(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), tok.AccessToken); !errors.Is(err, ErrUserInactive) {
		t.Errorf("停用后访问令牌不认：%v", err)
	}
	if _, err := m.Refresh(context.Background(), tok.RefreshToken); !errors.Is(err, ErrUserInactive) {
		t.Errorf("停用后刷不了：%v", err)
	}
	u.Status = 1
	if err := db.User.Update(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(context.Background(), tok.RefreshToken); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("停用时会话已作废，重新启用也不会复活：%v", err)
	}
	if _, err := m.Start(context.Background(), &database.User{ID: u.ID, Status: 0, Kind: database.UserKindLocal}, SignIn{Method: database.AuthMethodPassword}); !errors.Is(err, ErrUserInactive) {
		t.Errorf("停用的账号建不了会话：%v", err)
	}

	again := mustStart(t, m, u)
	if err := db.User.Delete(context.Background(), u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Refresh(context.Background(), again.RefreshToken); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("删掉的账号：会话随外键删除，令牌不认：%v", err)
	}
}

// 访问令牌：过期、签名不对、换了算法、没有会话编号（上线前签发的旧令牌）一律不认
func TestVerifyAccessToken_Rejects(t *testing.T) {
	m, _, clock, u := newTestManager(t)
	tok := mustStart(t, m, u)
	clock.advance(15*time.Minute + time.Second)
	if _, err := m.VerifyAccessToken(context.Background(), tok.AccessToken); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("过期：%v", err)
	}
	clock.advance(-time.Minute)

	sign := func(claims jwt.Claims, method jwt.SigningMethod, key any) string {
		s, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	exp := jwt.NewNumericDate(clock.t.Add(time.Hour))
	old := sign(jwt.MapClaims{"user_id": u.ID, "username": "alice", "role": 3, "exp": exp.Unix()}, jwt.SigningMethodHS256, []byte(testSecret()))
	if _, err := m.VerifyAccessToken(context.Background(), old); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("没有会话编号的旧令牌：%v", err)
	}
	other := sign(accessClaims{UserID: u.ID, SessionID: "x", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: exp}}, jwt.SigningMethodHS256, []byte("another-secret-placeholder"))
	if _, err := m.VerifyAccessToken(context.Background(), other); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("签名不对：%v", err)
	}
	none := sign(accessClaims{UserID: u.ID, SessionID: "x", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: exp}}, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType)
	if _, err := m.VerifyAccessToken(context.Background(), none); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("alg=none：%v", err)
	}
	forged := sign(accessClaims{UserID: u.ID, SessionID: "no-such-session", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: exp}}, jwt.SigningMethodHS256, []byte(testSecret()))
	if _, err := m.VerifyAccessToken(context.Background(), forged); !errors.Is(err, ErrSessionEnded) {
		t.Errorf("没有这条会话：%v", err)
	}
	if _, err := m.VerifyAccessToken(context.Background(), "not-a-jwt"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("不是 JWT：%v", err)
	}
}

// 刷新令牌：不认识、空串都不认
func TestRefresh_UnknownToken(t *testing.T) {
	m, _, _, _ := newTestManager(t)
	for _, raw := range []string{"", "atlr_unknown-placeholder"} {
		if _, err := m.Refresh(context.Background(), raw); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%q：%v", raw, err)
		}
	}
}

// 清理：作废或到期满一段时间的会话连同令牌删掉；还有效的不动
func TestPurgeEnded(t *testing.T) {
	m, db, clock, u := newTestManager(t)
	live := mustStart(t, m, u)
	ended := mustStart(t, m, u)
	if _, err := m.End(context.Background(), ended.RefreshToken); err != nil {
		t.Fatal(err)
	}
	clock.advance(time.Hour)
	n, err := db.AuthSessions.DeleteEndedBefore(context.Background(), clock.t)
	if err != nil || n != 1 {
		t.Fatalf("删了 %d 条 %v", n, err)
	}
	var tokens int
	_ = db.Conn.QueryRow(`SELECT COUNT(*) FROM auth_refresh_tokens`).Scan(&tokens)
	if tokens != 1 {
		t.Errorf("令牌随会话删除：剩 %d", tokens)
	}
	if _, err := m.Refresh(context.Background(), live.RefreshToken); err != nil {
		t.Errorf("有效的会话不动：%v", err)
	}
	tokens = 0
	_ = db.Conn.QueryRow(`SELECT COUNT(*) FROM auth_refresh_tokens`).Scan(&tokens)
	if tokens != 2 {
		t.Errorf("刷新后留下用过的与新换的两张：%d", tokens)
	}
}

// 会话记下什么时候认证的、经哪个上游，刷新不改它们；没给时刻的（账号密码登录）就是建会话的那一刻
func TestStart_RecordsWhenAndHowAuthenticated(t *testing.T) {
	m, db, clock, u := newTestManager(t)
	ctx := context.Background()
	stored := func(tok *Tokens) *database.AuthSession {
		t.Helper()
		claims, err := m.parseAccess(tok.AccessToken)
		if err != nil {
			t.Fatal(err)
		}
		s, _, err := db.AuthSessions.GetWithUser(ctx, claims.SessionID)
		if err != nil || s == nil || s.AuthenticatedAt == nil {
			t.Fatalf("会话 %+v %v", s, err)
		}
		return s
	}

	at := clock.t.Add(-3 * time.Second)
	external, err := m.Start(ctx, u, SignIn{Method: database.AuthMethodOIDC, Upstream: "google", At: at})
	if err != nil {
		t.Fatal(err)
	}
	clock.advance(time.Hour)
	renewed, err := m.Refresh(ctx, external.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	if s := stored(renewed); !s.AuthenticatedAt.Equal(at) || s.Upstream != "google" || s.Method != database.AuthMethodOIDC {
		t.Errorf("刷新之后：认证时刻 %v 上游 %q 方式 %q", s.AuthenticatedAt, s.Upstream, s.Method)
	}
	if s := stored(mustStart(t, m, u)); !s.AuthenticatedAt.Equal(clock.t) || s.Upstream != "" {
		t.Errorf("账号密码登录：认证时刻 %v 上游 %q", s.AuthenticatedAt, s.Upstream)
	}
}
