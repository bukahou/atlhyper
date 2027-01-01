package atlhyper_master

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bukahou/akasha/pkg/idp/conformance"
	"github.com/bukahou/akasha/pkg/idp/conformance/fakeupstream"
	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master/api/gateway/handler/account"
	"AtlHyper/atlhyper_master/api/gateway/handler/admin"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/membership/membershiptest"
	"AtlHyper/atlhyper_master/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/atlhyper_master/wiring"
)

// fakeProvider 照几家的写法配的一家，对着 up
func fakeProvider(name string, up *fakeupstream.Server) config.OIDCProvider {
	return config.OIDCProvider{Name: name, DisplayName: strings.ToUpper(name[:1]) + name[1:], Issuer: up.URL, ClientID: up.ClientID, ClientSecret: up.ClientSecret}
}

// withProviders 改成几家的写法
func withProviders(providers ...config.OIDCProvider) func(*config.AppConfig) {
	return func(c *config.AppConfig) {
		c.OIDC = config.OIDCConfig{CookieSecret: externalCookieSecret, Named: providers}
	}
}

// buttons 登录页上的按钮，写成「上游名 名字 能不能用」
func (r *externalLoginRig) buttons() []string {
	r.t.Helper()
	var body struct {
		Data []struct {
			ID, DisplayName string
			Available       bool
		}
	}
	r.getJSON("/api/v2/auth/providers", "", &body)
	var out []string
	for _, b := range body.Data {
		state := "用不了"
		if b.Available {
			state = "能用"
		}
		out = append(out, b.ID+" "+b.DisplayName+" "+state)
	}
	return out
}

func (r *externalLoginRig) waitButtons(want ...string) {
	r.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !slices.Equal(r.buttons(), want) {
		if time.Now().After(deadline) {
			r.t.Fatalf("按钮是 %q，应为 %q", r.buttons(), want)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// beginVia 点某一家的按钮，返回那边登录页的地址；用不了时落在本站的回调页
func (b *browser) beginVia(provider, next string) *url.URL {
	b.r.t.Helper()
	resp, to := b.get(b.r.base + "/api/v2/auth/federation/" + provider + "/start?next=" + url.QueryEscape(next))
	if resp.StatusCode != http.StatusFound || to == nil {
		b.r.t.Fatalf("从 %s 出发：%d", provider, resp.StatusCode)
	}
	return to
}

// via 用某一家登录，从点按钮走到回来
func (b *browser) via(provider string, up *fakeupstream.Server, who conformance.TestUser, next string) landing {
	b.r.t.Helper()
	authorize := b.beginVia(provider, next)
	up.Approve(authorize.Query().Get("state"), who)
	_, back := b.get(authorize.String())
	if back == nil {
		b.r.t.Fatalf("%s 没有放行", provider)
	}
	return b.finish(back.String())
}

// memberOf 用某一家注册过的人
func (r *externalLoginRig) memberOf(provider string, up *fakeupstream.Server, who conformance.TestUser, role int) int64 {
	r.t.Helper()
	return membershiptest.External(r.t, r.db, membershiptest.ExternalMember{Issuer: up.URL, Subject: who.Key, Upstream: provider, Name: who.Name, Email: who.Email, Role: role})
}

// tabOf 登录好的浏览器
func (r *externalLoginRig) tabOf(l landing) *webTab {
	r.t.Helper()
	access, _ := r.me(l)
	tab := r.tab()
	tab.access, tab.refresh = access, l.refresh
	return tab
}

// 编号一样、邮箱不同，在两家是两个账号，互不相通；名字后面跟着是哪一家。一个邮箱只用一家：换一家来，说得出原来用的是哪家。
// 从一家出发、拿着回来的地址去另一家的回调，不认
func TestExternalLogin_TwoProvidersAreTwoAccounts(t *testing.T) {
	google, corp := fakeupstream.New(t), fakeupstream.New(t)
	r := newExternalLoginRig(t, withProviders(fakeProvider("google", google), fakeProvider("corp", corp)))
	r.waitButtons("google Google 能用", "corp Corp 能用")
	atCorp := changed(aliceUpstream, "alice@corp.example")
	first, second := r.memberOf("google", google, aliceUpstream, 1), r.memberOf("corp", corp, atCorp, 2)
	for _, c := range []struct {
		provider string
		up       *fakeupstream.Server
		who      conformance.TestUser
		id       int64
		level    int
		name     string
	}{{"google", google, aliceUpstream, first, 1, "Alice (google)"}, {"corp", corp, atCorp, second, 2, "Alice (corp)"}} {
		_, me := r.me(r.newBrowser().via(c.provider, c.up, c.who, "/slo"))
		if me.User.ID != c.id || me.Level != c.level || me.User.Name != c.name || me.User.Upstream != c.provider {
			t.Errorf("从 %s 进来的是 %+v，%d 级", c.provider, me.User, me.Level)
		}
	}
	if n := len(r.people()); n != 2 {
		t.Errorf("有 %d 个账号", n)
	}

	b := r.newBrowser()
	authorize := b.beginVia("google", "/")
	google.Approve(authorize.Query().Get("state"), aliceUpstream)
	_, back := b.get(authorize.String())
	if l := b.finish(strings.Replace(back.String(), "/federation/google/", "/federation/corp/", 1)); l.Get("error") != "state" || l.refresh != "" {
		t.Errorf("拿 google 回来的地址去 corp：%v", l.Values)
	}

	r.wantRefused("不在名单里", r.newBrowser().via("corp", corp, bobUpstream, "/slo"), externallogin.ReasonNotListed)
	r.memberOf("google", google, bobUpstream, 1)
	r.wantRefused("他原来用的是另一家", r.newBrowser().via("corp", corp, bobUpstream, "/slo"), externallogin.ReasonRegisteredWithExternal, "registeredWith", "google")
	if n := r.count(`SELECT COUNT(*) FROM users WHERE display_name = 'Bob'`); n != 1 {
		t.Errorf("Bob 有 %d 个账号", n)
	}
}

// 一家连不上：主控照常起来，它的按钮用不了、点了说得清，另一家照常能登录；恢复之后自己变回来
func TestExternalLogin_OneProviderDown(t *testing.T) {
	google := fakeupstream.New(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "down", http.StatusServiceUnavailable) }))
	defer down.Close()
	corp := config.OIDCProvider{Name: "corp", DisplayName: "Corp", Issuer: down.URL, ClientID: "corp-client", ClientSecret: "placeholder"}
	r := newExternalLoginRig(t, withProviders(corp, fakeProvider("google", google)))
	r.waitButtons("corp Corp 用不了", "google Google 能用")
	r.memberOf("google", google, aliceUpstream, 1)
	if _, me := r.me(r.newBrowser().via("google", google, aliceUpstream, "")); me.Level != 1 {
		t.Errorf("另一家照常：%+v", me)
	}
	if to := r.newBrowser().beginVia("corp", "/slo"); to.Path != "/auth/callback" || to.EscapedFragment() != "error=unavailable&next=%2Fslo" {
		t.Errorf("点了连不上的那一家：%v", to)
	}
}

// 只有一家时的写法换成几家的写法，库还是那个库：原来的人还是原来的账号，等级都在，要登记的回调地址也没变
func TestExternalLogin_SwitchingToSeveralProvidersKeepsThePeople(t *testing.T) {
	db := sqlitetest.Open(t)
	before := newRigOn(t, db)
	id := before.member(aliceUpstream, 2)
	before.waitAvailable(true)
	if _, me := before.me(before.newBrowser().signIn(aliceUpstream, "")); me.User.ID != id {
		t.Fatalf("对照：%+v", me.User)
	}
	redirect := before.newBrowser().begin("/").Query().Get("redirect_uri")

	corp := fakeupstream.New(t)
	after := newRigOn(t, db, withProviders(fakeProvider("google", before.up), fakeProvider("corp", corp)))
	after.waitButtons("google Google 能用", "corp Corp 能用")
	if _, me := after.me(after.newBrowser().via("google", before.up, aliceUpstream, "")); me.User.ID != id || me.Level != 2 || me.User.Name != "Alice (google)" {
		t.Errorf("换写法之后 %+v，%d 级", me.User, me.Level)
	}
	if now := after.newBrowser().beginVia("google", "/").Query().Get("redirect_uri"); strings.TrimPrefix(now, after.base) != strings.TrimPrefix(redirect, before.base) {
		t.Errorf("回调地址从 %s 变成了 %s", redirect, now)
	}
	if n := len(after.people()); n != 1 {
		t.Errorf("有 %d 个账号", n)
	}
}

// 不说邮箱验证过没有的那一家：写了信任的域名，名单里的人才进得来；没写就不信，那一行还等着
func TestExternalLogin_TrustedDomains(t *testing.T) {
	for label, c := range map[string]struct {
		trusted config.DomainList
		email   string
		want    string
	}{
		"信任的域名":       {config.DomainList{"example.com"}, "Alice@Example.com", ""},
		"没写":          {nil, "alice@example.com", federation.ReasonNotAdmitted},
		"别的域名":        {config.DomainList{"example.com"}, "alice@evil-example.com", federation.ReasonNotAdmitted},
		"信任的是它的上一级域名": {config.DomainList{"example.com"}, "alice@sub.example.com", federation.ReasonNotAdmitted},
	} {
		t.Run(label, func(t *testing.T) {
			up, front := fakeupstream.New(t), &unverifiedUpstream{}
			front.unverified.Store(true)
			corp := fakeProvider("corp", up)
			corp.Issuer, corp.TrustedDomains = front.serve(t, up.URL), c.trusted
			r := newExternalLoginRig(t, withProviders(corp))
			r.waitButtons("corp Corp 能用")
			membershiptest.Listed(t, r.db, database.NormalizeEmail(c.email), 2)
			l := r.newBrowser().via("corp", up, conformance.TestUser{Key: "sub-alice", Email: c.email, Name: "Alice"}, "")
			if l.Get("error") != c.want || (l.Get("ok") == "1") != (c.want == "") {
				t.Fatalf("%v，want %q", l.Values, c.want)
			}
			if registered := r.count(`SELECT COUNT(*) FROM users WHERE registered_at IS NOT NULL`) == 1; registered != (c.want == "") {
				t.Errorf("名单里那一行注册了没有 = %v", registered)
			}
		})
	}
}

// signedInAgo 他全部的登录与最近一次登录都是 d 之前的（真的等不了这么多天）
func (r *externalLoginRig) signedInAgo(userID int64, d time.Duration) {
	r.t.Helper()
	at := time.Now().Add(-d).UTC().Format(time.RFC3339)
	for _, query := range []string{`UPDATE auth_sessions SET authenticated_at = ? WHERE user_id = ?`, `UPDATE users SET last_login_at = ? WHERE id = ?`} {
		if _, err := r.db.Conn.Exec(query, at, userID); err != nil {
			r.t.Fatal(err)
		}
	}
}

// 到了天数：网页的续期被拒，说得出要用哪一家重新登录，Cookie 清掉；连着的外部程序也续不了。重新登录一次，两样都恢复。
// 另一家不要确认的、用密码登录的不受影响
func TestExternalLogin_ConfirmAgainAfterSomeDays(t *testing.T) {
	google, corp := fakeupstream.New(t), fakeupstream.New(t)
	weekly := fakeProvider("corp", corp)
	weekly.ReauthDays = 7
	r := newProgramRig(t, withProviders(fakeProvider("google", google), weekly))
	r.waitButtons("google Google 能用", "corp Corp 能用")
	refresh := func(tab *webTab) answer { return tab.post("/api/v2/auth/session/refresh", nil) }
	atCorp := changed(aliceUpstream, "alice@corp.example")
	type person struct {
		tab     *webTab
		program *connection
	}
	people := map[string]person{}
	for name, up := range map[string]*fakeupstream.Server{"google": google, "corp": corp} {
		who := aliceUpstream
		if name == "corp" {
			who = atCorp
		}
		id := r.memberOf(name, up, who, 1)
		tab := r.tabOf(r.newBrowser().via(name, up, who, ""))
		people[name] = person{tab, r.connect(tab, programaccesstest.Web)}
		r.signedInAgo(id, 6*24*time.Hour)
		refresh(tab).want(name+" 第 6 天", 200, "")
		if status, reason := people[name].program.renew(programaccesstest.Web); status != http.StatusOK {
			t.Fatalf("%s 的程序第 6 天：%d %s", name, status, reason)
		}
		people[name] = person{tab, r.connect(tab, programaccesstest.Web)}
		r.signedInAgo(id, 7*24*time.Hour+time.Minute)
	}

	refresh(people["google"].tab).want("不要确认的那一家", 200, "")
	if status, reason := people["google"].program.renew(programaccesstest.Web); status != http.StatusOK {
		t.Errorf("不要确认的那一家的程序：%d %s", status, reason)
	}
	refresh(r.ops).want("密码登录的", 200, "")

	alice := people["corp"]
	var ended account.SessionEndedFailure
	refused := refresh(alice.tab).want("到了天数", 401, "session_expired").into(&ended)
	if ended.SignInAgain == nil || ended.SignInAgain.Provider != "corp" {
		t.Errorf("要去哪一家没说清：%s", refused.raw)
	}
	if alice.tab.refresh != "" {
		t.Error("登录的 Cookie 应当清掉")
	}
	if alice.tab.me() != "" {
		t.Error("手里的访问令牌也不算数了")
	}
	if status, reason := alice.program.renew(programaccesstest.Web); status != http.StatusBadRequest || reason != "invalid_grant" {
		t.Errorf("程序的续期：%d %s", status, reason)
	}
	alice.program.wantAlive("程序手里那张用到它自己到期")

	back := r.newBrowser().via("corp", corp, atCorp, "/incidents?state=open")
	if back.Get("next") != "/incidents?state=open" {
		t.Errorf("登完回到 %q", back.Get("next"))
	}
	refresh(r.tabOf(back)).want("重新登录之后", 200, "")
	if status, reason := alice.program.renew(programaccesstest.Web); status != http.StatusOK {
		t.Errorf("本人重新登录之后，程序接着能续：%d %s", status, reason)
	}
}

// 要先确认是本人的事：去这个账号自己的那一家
func TestExternalLogin_ReauthGoesToTheirOwnProvider(t *testing.T) {
	google, corp := fakeupstream.New(t), fakeupstream.New(t)
	r := newExternalLoginRig(t, withProviders(fakeProvider("google", google), fakeProvider("corp", corp)))
	r.waitButtons("google Google 能用", "corp Corp 能用")
	bob := r.memberOf("google", google, bobUpstream, 1)
	id := r.memberOf("corp", corp, aliceUpstream, 3)
	tab := r.tabOf(r.newBrowser().via("corp", corp, aliceUpstream, ""))
	r.signedInAgo(id, time.Hour)
	promote := func(tab *webTab) answer {
		return tab.post("/api/v2/user/update-role", admin.UpdateRoleRequest{UserID: bob, Role: new(database.UserRoleAdmin)})
	}
	var need struct{ Method, Provider string }
	promote(tab).want("登录了一小时", 403, "reauth_required").into(&need)
	if need.Method != string(model.ReauthExternal) || need.Provider != "corp" {
		t.Fatalf("去 %+v 确认", need)
	}
	promote(r.tabOf(r.newBrowser().via(need.Provider, corp, aliceUpstream, ""))).want("确认之后", 200, "")
}

// 某一家写错：装不起来，而且说得出是哪一家
func TestExternalLogin_NamesTheProviderWrittenWrong(t *testing.T) {
	cfg := &config.AppConfig{}
	cfg.Server.PublicURL, cfg.Encryption.Key = "https://atlhyper.example.com", "encryption-key-placeholder-not-real-0123456789"
	withProviders(
		config.OIDCProvider{Name: "google", Issuer: "https://accounts.google.com", ClientID: "a", ClientSecret: "b"},
		config.OIDCProvider{Name: "corp", Issuer: "http://id.example.com", ClientID: "a", ClientSecret: "b"},
	)(cfg)
	if err := wiring.CheckSignInConfig(cfg); err == nil || !strings.Contains(err.Error(), "corp") || !strings.Contains(err.Error(), "MASTER_OIDC_") {
		t.Errorf("%v", err)
	}
}
