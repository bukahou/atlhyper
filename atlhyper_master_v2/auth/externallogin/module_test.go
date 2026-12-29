package externallogin

import (
	"context"
	"strings"
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
	"github.com/bukahou/akasha/pkg/idp/federation"

	"AtlHyper/atlhyper_master_v2/auth/membership/membershiptest"
	"AtlHyper/common/logger/loggertest"
)

func validConfig() Config {
	return Config{
		PublicURL: "https://atlhyper.example.com", ProviderID: "google", DisplayName: "Google", Issuer: federation.GoogleIssuer, IdentityKey: federation.GoogleIssuer,
		ClientID: "client-placeholder", ClientSecret: "secret-placeholder", CookieSecret: strings.Repeat("cookie-placeholder/", 2),
	}
}

// 要登记的回调地址：逐字就是这一个，末尾多不多一个斜杠都一样
func TestCallbackURL(t *testing.T) {
	cfg := validConfig()
	for _, publicURL := range []string{"https://atlhyper.example.com", "https://atlhyper.example.com/"} {
		cfg.PublicURL = publicURL
		if got, err := cfg.CallbackURL(); err != nil || got != "https://atlhyper.example.com/api/v2/auth/federation/google/callback" {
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
		cfg := validConfig()
		cfg.Issuer, cfg.IdentityKey = c.issuer, c.key
		u := upstreamOf(cfg)
		if u.IdentityKey != c.key || u.IssuerURL != c.issuer || u.Name != "google" || u.ClientID != cfg.ClientID || u.ClientSecret != cfg.ClientSecret {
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
		"上游名有大写":     func(c *Config) { c.ProviderID = "Google" },
		"issuer 是明文": func(c *Config) { c.Issuer = "http://id.example.com" },
		"密钥太短":       func(c *Config) { c.CookieSecret = "short" },
		"没有客户端密钥":    func(c *Config) { c.ClientSecret = "" },
		"没有身份键":      func(c *Config) { c.IdentityKey = "" },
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
		cfg.Issuer, cfg.IdentityKey, cfg.Accounts = issuer, issuer, db.SocialAccount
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
