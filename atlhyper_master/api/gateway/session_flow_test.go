package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/gateway/handler"
	accountHandler "AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/query"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/auth/membership"
	"AtlHyper/atlhyper_master/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// sessionFlow 真实的 SQLite、服务层、会话模块与路由（装配与 master.go 一致），时钟可拨
type sessionFlow struct {
	t     *testing.T
	h     http.Handler
	db    *database.DB
	now   time.Time
	alice *database.User
}

func newSessionFlow(t *testing.T) *sessionFlow {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	f := &sessionFlow{t: t, db: db, now: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	mgr := session.NewSessionManager(session.Config{Secret: "flow-test-secret-placeholder", AccessTTL: 15 * time.Minute,
		IdleTimeout: 7 * 24 * time.Hour, MaxLifetime: 30 * 24 * time.Hour, Now: func() time.Time { return f.now }}, db.AuthSessions)
	accounts := localaccountstest.New(t, db, mgr, func(c *localaccounts.Config) { c.Now = func() time.Time { return f.now } })
	q := query.NewQueryService(query.QueryServiceDeps{UserRepo: db.User, IdentityRepo: db.UserIdentity, LocalAccounts: accounts, ServiceAccountRepo: db.ServiceAccount, APITokenRepo: db.APIToken})
	svc := service.NewService(q, nil, nil, nil, nil, operations.NewUserService(db.User, mgr, accounts, programaccesstest.Off(t, db), operations.NewRecentIdentity(mgr, "google"), membership.NewMembership(db.Members), accountmail.NewMailer(accountmail.Config{SMTP: db.NotifySMTP, Log: db.AccountMail})), nil, nil,
		operations.NewServiceAccountService(db.ServiceAccount, db.APIToken, operations.NewRecentIdentity(mgr, "google")))
	alice, err := db.User.GetByID(context.Background(), localaccountstest.Member(t, db, accounts, "alice", "placeholder-pass", 1))
	if err != nil {
		t.Fatal(err)
	}
	f.alice = alice
	router := NewRouter(svc, db, stubAI{}, nil, stubGitHub{}, mgr)
	router.SetLocalAccounts(accounts)
	router.SetPrograms(programaccesstest.Off(t, db), nil)
	f.h = router.Handler()
	return f
}

func (f *sessionFlow) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

// login 密码登录，返回访问令牌与 Cookie 里的刷新令牌
func (f *sessionFlow) login() (access, refresh string) {
	f.t.Helper()
	rec := f.do(httptest.NewRequest(http.MethodPost, "/api/v2/user/login", strings.NewReader(`{"username":"alice","password":"placeholder-pass"}`)))
	if rec.Code != http.StatusOK {
		f.t.Fatalf("登录 %d %s", rec.Code, rec.Body)
	}
	return f.session(rec)
}

func (f *sessionFlow) session(rec *httptest.ResponseRecorder) (access, refresh string) {
	f.t.Helper()
	var body accountHandler.SessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Data.AccessToken == "" {
		f.t.Fatalf("响应里没有访问令牌：%s", rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == accountHandler.SessionCookieName {
			refresh = c.Value
		}
	}
	if refresh == "" {
		f.t.Fatal("Cookie 里没有刷新令牌")
	}
	return body.Data.AccessToken, refresh
}

func (f *sessionFlow) post(path, refresh string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, nil)
	req.Header.Set(accountHandler.SessionRequestHeader, accountHandler.SessionRequestHeaderValue)
	req.AddCookie(&http.Cookie{Name: accountHandler.SessionCookieName, Value: refresh})
	return f.do(req)
}

// me 带访问令牌读当前主体：返回用户名（访客为空）
func (f *sessionFlow) me(access string) string {
	req := httptest.NewRequest(http.MethodGet, "/api/v2/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	var body struct {
		Data struct {
			User *struct{ Username string } `json:"user"`
		} `json:"data"`
	}
	_ = json.Unmarshal(f.do(req).Body.Bytes(), &body)
	if body.Data.User == nil {
		return ""
	}
	return body.Data.User.Username
}

// 登录 → 访问令牌可用 → 刷新换新 → 退出：旧访问令牌立刻失效、刷新令牌换不了；受限接口回 401 session_expired
func TestSessionFlow_LoginRefreshLogout(t *testing.T) {
	f := newSessionFlow(t)
	access, refresh := f.login()
	if got := f.me(access); got != "alice" {
		t.Fatalf("登录后是 %q", got)
	}
	f.now = f.now.Add(14 * time.Minute)
	rec := f.post("/api/v2/auth/session/refresh", refresh)
	if rec.Code != http.StatusOK {
		t.Fatalf("刷新 %d %s", rec.Code, rec.Body)
	}
	access2, refresh2 := f.session(rec)
	if refresh2 == refresh || f.me(access2) != "alice" {
		t.Fatal("刷新应换一对新的令牌")
	}
	if rec := f.post("/api/v2/auth/session/logout", refresh2); rec.Code != http.StatusOK {
		t.Fatalf("退出 %d", rec.Code)
	}
	if got := f.me(access2); got != "" {
		t.Errorf("退出后旧访问令牌应立刻失效，仍是 %q", got)
	}
	if rec := f.post("/api/v2/auth/session/refresh", refresh2); rec.Code != http.StatusUnauthorized {
		t.Errorf("退出后刷新令牌换不了：%d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/user/list", nil)
	req.Header.Set("Authorization", "Bearer "+access2)
	rec = f.do(req)
	var body handler.ViewError
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	if rec.Code != http.StatusUnauthorized || body.Code != handler.CodeSessionExpired {
		t.Errorf("失效的令牌访问受限接口：%d %+v", rec.Code, body)
	}
}

// 用过的刷新令牌过了宽限期又出现：整条登录作废（新换出去的也不能用），记一条审计；正常续期不记审计
func TestSessionFlow_ReuseRevokesAndAudits(t *testing.T) {
	f := newSessionFlow(t)
	_, refresh := f.login()
	rec := f.post("/api/v2/auth/session/refresh", refresh)
	access2, refresh2 := f.session(rec)
	f.now = f.now.Add(session.ReuseGrace + time.Second)
	if rec := f.post("/api/v2/auth/session/refresh", refresh); rec.Code != http.StatusUnauthorized {
		t.Fatalf("重用应被拒：%d", rec.Code)
	}
	if got := f.me(access2); got != "" {
		t.Errorf("整条作废后访问令牌失效，仍是 %q", got)
	}
	if rec := f.post("/api/v2/auth/session/refresh", refresh2); rec.Code != http.StatusUnauthorized {
		t.Errorf("整条作废后新令牌也换不了：%d", rec.Code)
	}

	var logs []*database.AuditLog
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) { // 审计是异步写的
		logs, _ = f.db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 50})
		if len(logs) >= 2 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	revokes := 0
	for _, l := range logs {
		if strings.Contains(l.RequestBody+l.ErrorMessage, "atlr_") {
			t.Errorf("审计里不能有刷新令牌：%+v", l)
		}
		if l.Action == "revoke" && l.Resource == "session" {
			revokes++
			if l.Username != "alice" || !l.Success {
				t.Errorf("重用的审计应记在 alice 名下：%+v", l)
			}
		}
	}
	if revokes != 1 {
		t.Errorf("只有认出重用那一次记审计（两次正常续期、一次作废后的拒绝都不记）：%d 条，共 %d 条", revokes, len(logs))
	}
}

// 退出只在确实作废了一条会话时记审计（记在那个用户名下）：不带 Cookie、Cookie 认不出、同一个 Cookie 再退一次都照样回成功、清 Cookie，但不记
func TestSessionFlow_LogoutAuditsOnlyEndedSession(t *testing.T) {
	f := newSessionFlow(t)
	noCookie := httptest.NewRequest(http.MethodPost, "/api/v2/auth/session/logout", nil)
	noCookie.Header.Set(accountHandler.SessionRequestHeader, accountHandler.SessionRequestHeaderValue)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"不带 Cookie":  f.do(noCookie),
		"Cookie 认不出": f.post("/api/v2/auth/session/logout", "atlr_placeholder-not-a-session"),
	} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Set-Cookie"), "Max-Age=0") {
			t.Errorf("%s：照样回成功并清 Cookie：%d %q", name, rec.Code, rec.Header().Get("Set-Cookie"))
		}
	}
	_, refresh := f.login()
	if rec := f.post("/api/v2/auth/session/logout", refresh); rec.Code != http.StatusOK {
		t.Fatalf("退出 %d", rec.Code)
	}
	if rec := f.post("/api/v2/auth/session/logout", refresh); rec.Code != http.StatusOK {
		t.Fatalf("再退一次 %d", rec.Code)
	}

	var logouts []*database.AuditLog
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) { // 审计是异步写的：等到登录与那一次退出都写进来，再多等一会儿看有没有别的
		logs, _ := f.db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 50})
		logouts = logouts[:0]
		sawLogin := false
		for _, l := range logs {
			switch l.Action {
			case "logout":
				logouts = append(logouts, l)
			case "login":
				sawLogin = true
			}
		}
		if sawLogin && len(logouts) >= 1 {
			time.Sleep(200 * time.Millisecond)
			logs, _ = f.db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 50})
			logouts = logouts[:0]
			for _, l := range logs {
				if l.Action == "logout" {
					logouts = append(logouts, l)
				}
			}
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(logouts) != 1 {
		for _, l := range logouts {
			t.Logf("退出的审计：用户 %q 状态码 %d", l.Username, l.StatusCode)
		}
		t.Fatalf("只有作废了会话的那一次记审计：%d 条", len(logouts))
	}
	if l := logouts[0]; l.Username != "alice" || !l.Success {
		t.Errorf("退出的审计记在 alice 名下：%+v", l)
	}
}

// 不对别的站开放：响应里没有任何跨域放行头，预检也不放行（刷新与退出要带自定义请求头，跨源页面发不出去靠的就是这一点）
func TestGateway_NoCrossOriginAccess(t *testing.T) {
	f := newSessionFlow(t)
	fromElsewhere := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Origin", "https://other.example.com")
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		req.Header.Set("Access-Control-Request-Headers", strings.ToLower(accountHandler.SessionRequestHeader))
		return f.do(req)
	}
	me := fromElsewhere(http.MethodGet, "/api/v2/auth/me")
	if me.Code != http.StatusOK {
		t.Fatalf("对照：不经跨域的读照常：%d", me.Code)
	}
	preflight := fromElsewhere(http.MethodOptions, "/api/v2/auth/session/refresh")
	if preflight.Code/100 == 2 {
		t.Errorf("预检不应通过：%d", preflight.Code)
	}
	for what, rec := range map[string]*httptest.ResponseRecorder{"读": me, "预检": preflight} {
		for name := range rec.Header() {
			if strings.HasPrefix(name, "Access-Control-") {
				t.Errorf("%s的响应带了 %s：%q", what, name, rec.Header().Get(name))
			}
		}
	}
}
