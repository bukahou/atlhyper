package wiring

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/bukahou/akasha/pkg/idp/conformance/fakeupstream"

	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/query"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/localaccounts/localaccountstest"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/repo"
)

const externalCookieSecret = "external-login-cookie-secret-placeholder-not-real"

// externalLoginRig 真的起一个主控的 HTTP 服务（与 master.go 同样的装配、真的 SQLite），外加一个假的上游：
// 状态 cookie、PKCE、nonce、换票、验签都是真的
type externalLoginRig struct {
	t        *testing.T
	db       *database.DB
	up       *fakeupstream.Server
	base     string
	external *externallogin.ExternalLogin
	accounts *localaccounts.LocalAccounts
	programs *programaccess.ProgramAccess
	service  service.Service
	config   *config.AppConfig
}

func newExternalLoginRig(t *testing.T, configure ...func(*config.AppConfig)) *externalLoginRig {
	t.Helper()
	return newRigOn(t, databasetest.Open(t), configure...)
}

// newRigOn 同上，用给的库
func newRigOn(t *testing.T, db *database.DB, configure ...func(*config.AppConfig)) *externalLoginRig {
	t.Helper()
	up := fakeupstream.New(t)
	r := &externalLoginRig{t: t, up: up, db: db, base: fmt.Sprintf("http://127.0.0.1:%d", freePort(t))}
	r.config = &config.AppConfig{}
	r.config.Server.PublicURL = r.base
	r.config.Encryption.Key = localaccountstest.RootKey
	r.config.OIDC = config.OIDCConfig{Issuer: up.URL, ClientID: up.ClientID, ClientSecret: up.ClientSecret, CookieSecret: externalCookieSecret, ProviderID: "google", DisplayName: "Google"}
	for _, c := range configure {
		c(r.config)
	}
	options, err := repoOptions(r.config)
	if err != nil {
		t.Fatal(err)
	}
	repo.Init(r.db, r.db.Engine.Dialect(), options...)

	// 登录类入口的限次读全局配置；这里一个地址要试很多次，没写就放宽
	previous := config.GlobalConfig.Server.LoginRateLimitPerMinute
	config.GlobalConfig.Server.LoginRateLimitPerMinute = cmp.Or(r.config.Server.LoginRateLimitPerMinute, 1000)
	t.Cleanup(func() { config.GlobalConfig.Server.LoginRateLimitPerMinute = previous })

	r.config.JWT.SecretKey = "external-login-test-secret-placeholder"
	r.config.Session = config.SessionConfig{AccessTTL: 15 * time.Minute, IdleTimeout: time.Hour, MaxLifetime: 24 * time.Hour}
	sessions := NewSessions(r.config, r.db)
	r.config.AI.ToolTimeout = 5 * time.Second
	programs, err := NewProgramAccess(context.Background(), r.config, r.db, programaccesstest.ServeDocuments(t))
	if err != nil {
		t.Fatal(err)
	}
	r.programs = programs
	mailConfig := accountMailConfig(r.config, r.db)
	mailConfig.Delay = func() time.Duration { return 0 } // 从登录页要的码平时隔几秒才寄；一条测试要等十几封
	mail := accountmail.NewMailer(mailConfig)
	accounts, err := NewLocalAccounts(context.Background(), r.config, r.db, sessions, programs, mail)
	if err != nil {
		t.Fatal(err)
	}
	r.accounts = accounts
	q := query.NewQueryService(query.QueryServiceDeps{UserRepo: r.db.User, IdentityRepo: r.db.UserIdentity, LocalAccounts: accounts, ServiceAccountRepo: r.db.ServiceAccount, APITokenRepo: r.db.APIToken,
		NotifyRepos: settingsquery.NotifyRepos{SMTP: r.db.NotifySMTP, AccountMails: r.db.AccountMail}})
	userOps := NewMemberService(r.config, r.db, sessions, accounts, programs, mail)
	svc := service.NewService(q, nil, nil, nil, nil, userOps, nil, operations.NewNotifyService(operations.NotifyRepos{SMTP: r.db.NotifySMTP}, RecentIdentity(r.config, sessions)), operations.NewServiceAccountService(r.db.ServiceAccount, r.db.APIToken, RecentIdentity(r.config, sessions)))
	r.service = svc
	external, err := NewExternalLogin(r.config, r.db, svc, userOps.SignOutEverywhere, sessions)
	if err != nil {
		t.Fatal(err)
	}
	r.external = external
	var mcpEntry gateway.MCPEntry
	if programs.Enabled() {
		mcpEntry = newRigMCP(r, svc)
	}
	server := gateway.NewServer(gateway.Config{Port: portOf(t, r.base), Service: svc, Sessions: sessions, Database: r.db, ExternalLogin: external, LocalAccounts: accounts, MCP: mcpEntry, Programs: programs})
	external.Start()
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		http.DefaultClient.CloseIdleConnections() // 客户端多开着没用上的连接，网关要等满 5 秒才当它闲着
		external.Stop()
		if err := server.Stop(); err != nil {
			t.Errorf("停网关：%v", err)
		}
	})
	return r
}

// freePort 挑一个现在空着的端口。不用系统给的（:0）：那是出站连接用的那一段里的，
// 从挑出来到真的监听之间，别的测试往外连的时候会把它占去
func freePort(t *testing.T) int {
	t.Helper()
	for range 200 {
		port := 20000 + rand.IntN(10000)
		l, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err != nil {
			continue // 有人在用，换一个
		}
		l.Close()
		return port
	}
	t.Fatal("20000–29999 里没有挑到空着的端口")
	return 0
}

func portOf(t *testing.T, base string) (port int) {
	t.Helper()
	if _, err := fmt.Sscanf(base, "http://127.0.0.1:%d", &port); err != nil {
		t.Fatal(err)
	}
	return port
}

// waitAvailable 等到登录方式的接口说能用（want）或不能用
func (r *externalLoginRig) waitAvailable(want bool) {
	r.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		var body struct {
			Data []struct {
				ID, DisplayName string
				Available       bool
			}
		}
		r.getJSON("/api/v2/auth/providers", "", &body)
		if len(body.Data) != 1 || body.Data[0].ID != "google" || body.Data[0].DisplayName != "Google" {
			r.t.Fatalf("登录方式 %+v", body)
		}
		if body.Data[0].Available == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	r.t.Fatalf("等了 20 秒，能不能用仍不是 %v", want)
}

func (r *externalLoginRig) getJSON(path, bearer string, into any) int {
	r.t.Helper()
	return r.send(http.MethodGet, path, bearer, "", into)
}

func (r *externalLoginRig) send(method, path, bearer, body string, into any) int {
	r.t.Helper()
	req, err := http.NewRequest(method, r.base+path, strings.NewReader(body))
	if err != nil {
		r.t.Fatal(err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if into != nil {
		if err := json.Unmarshal(raw, into); err != nil {
			r.t.Fatalf("%s %s：%d %s", method, path, resp.StatusCode, raw)
		}
	}
	return resp.StatusCode
}

// browser 一个浏览器：有自己的 cookie，跳转一步一步自己走
type browser struct {
	r      *externalLoginRig
	client *http.Client
}

func (r *externalLoginRig) newBrowser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{r: r, client: &http.Client{Jar: jar, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// get 打开一个地址，返回应答与它要跳去的地址
func (b *browser) get(address string) (*http.Response, *url.URL) {
	b.r.t.Helper()
	resp, err := b.client.Get(address)
	if err != nil {
		b.r.t.Fatal(err)
	}
	_ = resp.Body.Close()
	to, _ := resp.Location()
	return resp, to
}

// begin 点登录按钮：返回上游登录页的地址
func (b *browser) begin(next string) *url.URL {
	b.r.t.Helper()
	resp, to := b.get(b.r.base + "/api/v2/auth/federation/google/start?next=" + url.QueryEscape(next))
	if resp.StatusCode != http.StatusFound || to == nil {
		b.r.t.Fatalf("出发：%d", resp.StatusCode)
	}
	return to
}

// callbackAs 在上游以 who 登录：返回上游要浏览器回来的地址（带着授权码）
func (b *browser) callbackAs(authorize *url.URL, who conformance.TestUser) string {
	b.r.t.Helper()
	b.r.up.Approve(authorize.Query().Get("state"), who)
	resp, to := b.get(authorize.String())
	if resp.StatusCode != http.StatusFound || to == nil {
		b.r.t.Fatalf("上游没有放行：%d", resp.StatusCode)
	}
	return to.String()
}

// landing 回到本站之后落在哪、带着什么；refresh 是登录成功时 Cookie 里的刷新令牌
type landing struct {
	url.Values
	refresh string
}

// finish 打开回调地址，走到页面的回调页
func (b *browser) finish(callback string) landing {
	b.r.t.Helper()
	resp, to := b.get(callback)
	if resp.StatusCode != http.StatusFound || to == nil || to.Path != "/auth/callback" || to.RawQuery != "" {
		b.r.t.Fatalf("回调：%d 跳到 %v", resp.StatusCode, to)
	}
	fragment, err := url.ParseQuery(to.EscapedFragment())
	if err != nil {
		b.r.t.Fatal(err)
	}
	l := landing{Values: fragment}
	for _, c := range resp.Cookies() {
		if c.Name == account.SessionCookieName {
			l.refresh = c.Value
		}
	}
	return l
}

// signIn 从点按钮走到回来
func (b *browser) signIn(who conformance.TestUser, next string) landing {
	b.r.t.Helper()
	return b.finish(b.callbackAs(b.begin(next), who))
}

// member 一个已经用外部账号注册过的人，role 级（从加进名单到注册的路见 external_login_members_test.go）；返回编号
func (r *externalLoginRig) member(who conformance.TestUser, role int) int64 {
	r.t.Helper()
	return membershiptest.External(r.t, r.db, membershiptest.ExternalMember{Issuer: r.up.URL, Subject: who.Key, Name: who.Name, Email: who.Email, Role: role})
}

// named 一个有账号名、设好口令的本地账号（有名单之前建的那种），1 级，没有登录着的；返回编号
func (r *externalLoginRig) named(name string) int64 {
	r.t.Helper()
	id := localaccountstest.Member(r.t, r.db, r.accounts, name, alicePassword, 1)
	if _, err := r.db.Conn.Exec(`DELETE FROM auth_sessions WHERE user_id = ?`, id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// me 页面到回调页之后做的：用 Cookie 里的刷新令牌换访问令牌，再问自己是谁、能做什么
func (r *externalLoginRig) me(l landing) (access string, me account.AuthMeResponse) {
	r.t.Helper()
	if l.Get("ok") != "1" || l.refresh == "" {
		r.t.Fatalf("没登录上：%v", l.Values)
	}
	req, _ := http.NewRequest(http.MethodPost, r.base+"/api/v2/auth/session/refresh", nil)
	req.Header.Set(account.SessionRequestHeader, account.SessionRequestHeaderValue)
	req.AddCookie(&http.Cookie{Name: account.SessionCookieName, Value: l.refresh})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var renewed account.SessionResponse
	if err := json.NewDecoder(resp.Body).Decode(&renewed); err != nil || resp.StatusCode != http.StatusOK {
		r.t.Fatalf("换访问令牌：%d %v", resp.StatusCode, err)
	}
	var body struct{ Data account.AuthMeResponse }
	r.getJSON("/api/v2/auth/me", renewed.Data.AccessToken, &body)
	return renewed.Data.AccessToken, body.Data
}

// audits 审计记录，新的在前；后台写，等到至少有 n 条
func (r *externalLoginRig) audits(n int) []*database.AuditLog {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		logs, err := r.db.Audit.List(context.Background(), database.AuditQueryOpts{Limit: 100})
		if err != nil {
			r.t.Fatal(err)
		}
		if len(logs) >= n || time.Now().After(deadline) {
			return logs
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *externalLoginRig) people() []*database.User {
	r.t.Helper()
	people, err := r.db.User.ListPeople(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	return people
}
