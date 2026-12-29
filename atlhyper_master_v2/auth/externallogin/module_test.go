package externallogin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/account/accounttest"
	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master_v2/auth/membership"
	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/common/logger/loggertest"
)

func validConfig() Config {
	return Config{
		PublicURL: "https://atlhyper.example.com", CookieSecret: strings.Repeat("cookie-placeholder/", 2),
		Providers: []Provider{{ID: "google", DisplayName: "Google", Issuer: federation.GoogleIssuer, IdentityKey: federation.GoogleIssuer,
			ClientID: "client-placeholder", ClientSecret: "secret-placeholder"}},
	}
}

// 要登记的回调地址：逐字就是这一个，末尾多不多一个斜杠都一样
func TestCallbackURL(t *testing.T) {
	cfg := validConfig()
	for _, publicURL := range []string{"https://atlhyper.example.com", "https://atlhyper.example.com/"} {
		cfg.PublicURL = publicURL
		if got, err := cfg.CallbackURL("google"); err != nil || got != "https://atlhyper.example.com/api/v2/auth/federation/google/callback" {
			t.Errorf("%s：%q %v", publicURL, got, err)
		}
	}
}

// 签发方与身份键原样交给内核，不动末尾的斜杠；Google 另要它让人选账号
func TestUpstreamOf(t *testing.T) {
	for _, c := range []struct{ issuer, key string }{
		{"https://id.example.com", "https://id.example.com"},
		{"https://id.example.com/", "https://id.example.com/"},
		{"https://new.example.com", "https://old.example.com/"},
		{federation.GoogleIssuer, federation.GoogleIssuer},
	} {
		p := validConfig().Providers[0]
		p.Issuer, p.IdentityKey = c.issuer, c.key
		u := upstreamOf(p)
		if u.IdentityKey != c.key || u.IssuerURL != c.issuer || u.Name != "google" || u.ClientID != p.ClientID || u.ClientSecret != p.ClientSecret {
			t.Errorf("%+v → %+v", c, u)
		}
		if askAccount := u.Prompt == "select_account"; askAccount != (c.issuer == federation.GoogleIssuer) {
			t.Errorf("%s 的 prompt 是 %q", c.issuer, u.Prompt)
		}
	}
}

// 配置写错在启动时就失败
func TestNewExternalLogin_RejectsBadConfig(t *testing.T) {
	accounts := openTestDB(t).SocialAccount
	for label, breakIt := range map[string]func(*Config){
		"对外地址带路径":    func(c *Config) { c.PublicURL = "https://example.com/atlhyper" },
		"对外地址没有协议":   func(c *Config) { c.PublicURL = "atlhyper.example.com" },
		"上游名有大写":     func(c *Config) { c.Providers[0].ID = "Google" },
		"issuer 是明文": func(c *Config) { c.Providers[0].Issuer = "http://id.example.com" },
		"密钥太短":       func(c *Config) { c.CookieSecret = "short" },
		"没有客户端密钥":    func(c *Config) { c.Providers[0].ClientSecret = "" },
		"没有身份键":      func(c *Config) { c.Providers[0].IdentityKey = "" },
		"一家都没有":      func(c *Config) { c.Providers = nil },
		"两家同名":       func(c *Config) { c.Providers = append(c.Providers, c.Providers[0]) },
	} {
		cfg := validConfig()
		cfg.Accounts = accounts
		if _, err := NewExternalLogin(cfg); err != nil {
			t.Fatalf("没改坏时应装得起来：%v", err)
		}
		breakIt(&cfg)
		if _, err := NewExternalLogin(cfg); err == nil {
			t.Errorf("%s：应失败", label)
		}
	}
}

// 按钮上的名字：认得出是哪一家就用它的；已经不在配置里的，只开着一家时就是那一家，几家时写记着的，⛔ 不给空的
func TestDisplayNameOf(t *testing.T) {
	one := &ExternalLogin{cfg: Config{Providers: []Provider{{ID: "google", DisplayName: "Google"}}}}
	two := &ExternalLogin{cfg: Config{Providers: []Provider{{ID: "google", DisplayName: "Google"}, {ID: "corp", DisplayName: "Corp"}}}}
	for _, c := range []struct {
		m              *ExternalLogin
		upstream, want string
	}{
		{one, "google", "Google"}, {one, "accounts.google.com", "Google"}, {one, "", "Google"},
		{two, "corp", "Corp"}, {two, "accounts.google.com", "accounts.google.com"}, {two, "", "external"},
	} {
		if got := c.m.displayNameOf(c.upstream); got != c.want {
			t.Errorf("开着 %d 家时 %q → %q，want %q", len(c.m.cfg.Providers), c.upstream, got, c.want)
		}
	}
}

// 几家一起装：各自的回调地址，按配置的次序画按钮；新账号记着自己是哪一家来的
func TestSeveralProviders(t *testing.T) {
	db := openTestDB(t)
	cfg := validConfig()
	cfg.Accounts = db.SocialAccount
	cfg.Providers = append(cfg.Providers, Provider{ID: "corp", DisplayName: "Corp", Issuer: "https://id.example.com", IdentityKey: "https://id.example.com", ClientID: "c", ClientSecret: "s"})
	m, err := NewExternalLogin(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := cfg.CallbackURL("corp"); err != nil || got != "https://atlhyper.example.com/api/v2/auth/federation/corp/callback" {
		t.Errorf("%q %v", got, err)
	}
	rec := httptest.NewRecorder()
	m.Providers(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/providers", nil))
	if want := `{"message":"获取成功","data":[{"id":"google","displayName":"Google","available":false},{"id":"corp","displayName":"Corp","available":false}]}` + "\n"; rec.Body.String() != want {
		t.Error(rec.Body)
	}
	store := accountsOfUpstreams{newStore(db), m.nameOfKey}
	for key, want := range map[string]string{federation.GoogleIssuer: "google", "https://id.example.com": "corp"} {
		email := "alice@" + want + ".example"
		membershiptest.Listed(t, db, email, 1)
		u := &account.User{InternalID: "k-" + want, Name: "Alice", Email: email, EmailVerified: true}
		if err := store.CreateUserWithIdentity(t.Context(), u, &account.FederatedIdentity{Provider: key, Subject: "same-subject"}); err != nil {
			t.Fatal(err)
		}
		if made, err := db.SocialAccount.GetByID(t.Context(), accountID(u.ID)); err != nil || made.Upstream != want {
			t.Errorf("%s 来的记成了 %+v %v", key, made, err)
		}
	}
}

// 几家共用的账号存储照样守内核的全部约定
func TestAccountsOfUpstreams_KernelContract(t *testing.T) {
	accounttest.Run(t, func(t *testing.T) accounttest.Env {
		db := openTestDB(t)
		store := newStore(db)
		store.members = listedFirst{membership.NewMembership(db.Members), db, &atomic.Int64{}}
		return accounttest.Env{Store: accountsOfUpstreams{store, func(string) string { return "example" }}, Tag: "t", NoUsernames: true}
	})
}

// 第一次来的人：邮箱要上游说验证过；配置限制了的，邮箱要在里面、或域名在里面（不含子域名）
func TestAdmit(t *testing.T) {
	list := AllowList{Emails: []string{"alice@example.org"}, Domains: []string{"example.com"}}
	for _, c := range []struct {
		list     AllowList
		email    string
		verified bool
		want     bool
	}{
		{AllowList{}, "anyone@example.net", true, true},
		{AllowList{}, "anyone@example.net", false, false},
		{list, "alice@example.org", true, true},
		{list, "Alice@Example.ORG", true, true},
		{list, "alice@example.org", false, false},
		{list, "bob@example.org", true, false},
		{list, "bob@example.com", true, true},
		{list, "bob@example.com", false, false},
		{list, "bob@sub.example.com", true, false},
		{list, "bob@notexample.com", true, false},
		{list, "bob@example.com@evil.example.net", true, false},
		{list, "@example.com", true, false},
		{list, "", true, false},
	} {
		m := &ExternalLogin{cfg: Config{Allowed: c.list}}
		if got := m.admit(context.Background(), account.UpstreamIdentity{Email: c.email, EmailVerified: c.verified}); got != c.want {
			t.Errorf("%+v %q（验证过 = %v）= %v，want %v", c.list, c.email, c.verified, got, c.want)
		}
	}
}

// 以前的账号记着的签发方只差末尾的斜杠：启动时提醒；一样的、完全不相干的不提
func TestWarnAboutTrailingSlash(t *testing.T) {
	db := openTestDB(t)
	membershiptest.External(t, db, membershiptest.ExternalMember{Issuer: "https://id.example.com/", Subject: "s"})
	_, logs := loggertest.CaptureExport(t)
	for issuer, warned := range map[string]bool{"https://id.example.com": true, "https://id.example.com/": false, "https://other.example.com": false} {
		logs.Reset()
		cfg := validConfig()
		cfg.Providers[0].Issuer, cfg.Providers[0].IdentityKey, cfg.Accounts = issuer, issuer, db.SocialAccount
		m, err := NewExternalLogin(cfg)
		if err != nil {
			t.Fatal(err)
		}
		m.warnAboutTrailingSlash()
		if got := strings.Contains(logs.String(), "MASTER_OIDC_IDENTITY_KEY"); got != warned {
			t.Errorf("%s：提醒 = %v，want %v（%s）", issuer, got, warned, logs)
		}
	}
}
