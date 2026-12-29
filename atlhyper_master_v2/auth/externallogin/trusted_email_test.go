package externallogin

import (
	"testing"

	"github.com/bukahou/akasha/pkg/idp/account"
)

// 哪些邮箱信得过：那边说验证过的，或域名在这一家信任的域名里（⛔ 别家的不算、子域名不算）；没有邮箱的都不算
func TestEmailTrusted(t *testing.T) {
	m := &ExternalLogin{cfg: Config{Providers: []Provider{
		{ID: "google"},
		{ID: "corp", TrustedDomains: []string{"example.com", "example.org"}},
	}}}
	for _, c := range []struct {
		upstream, email string
		verified, want  bool
	}{
		{"google", "alice@example.com", true, true},
		{"google", "alice@example.com", false, false}, // 没写信任的域名就不信；corp 信的与它无关
		{"corp", "alice@elsewhere.example.net", true, true},
		{"corp", "alice@example.com", false, true},
		{"corp", "Alice@Example.COM", false, true},
		{"corp", "bob@example.org", false, true},
		{"corp", "alice@\u0130example.com", false, false}, {"corp", "alice@example\u200b.com", false, false},
		{"corp", "alice@evil-example.com", false, false},
		{"corp", "alice@example.com.evil.example.net", false, false},
		{"corp", "alice@sub.example.com", false, false},
		{"corp", "alice@example.net@example.com", false, false},
		{"corp", "alice@example.com@evil.example.net", false, false},
		{"corp", "@example.com", false, false},
		{"corp", "example.com", false, false},
		{"corp", "alice@", false, false},
		{"corp", "", false, false},
		{"corp", "", true, false},
		{"gone", "alice@example.com", false, false}, // 认不出是哪一家
		{"", "alice@example.com", false, false},
	} {
		if got := m.emailTrusted(c.upstream, account.UpstreamIdentity{Email: c.email, EmailVerified: c.verified}); got != c.want {
			t.Errorf("%s 说 %q（验证过 = %v）→ %v，want %v", c.upstream, c.email, c.verified, got, c.want)
		}
	}
}

// 第一次来的人只看邮箱信不信得过：信任的域名只对写了它的那一家有用
func TestAdmit_TrustedDomainOfThatUpstreamOnly(t *testing.T) {
	m := &ExternalLogin{cfg: Config{Providers: []Provider{
		{ID: "google", IdentityKey: "https://accounts.google.com"},
		{ID: "corp", IdentityKey: "https://id.example.com", TrustedDomains: []string{"example.com"}},
	}}}
	for key, want := range map[string]bool{"https://accounts.google.com": false, "https://id.example.com": true, "https://gone.example.com": false} {
		if got := m.admit(t.Context(), account.UpstreamIdentity{Provider: key, Email: "alice@example.com"}); got != want {
			t.Errorf("%s 没说验证过的邮箱：%v，want %v", key, got, want)
		}
	}
}
