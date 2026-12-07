package oidc

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeIssuer 只给 discovery 文档的登录方（回调带 error 时流程不换票、不取公钥）
func fakeIssuer(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token",
			"jwks_uri": srv.URL + "/jwks", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 登录方在回调里报告的错误：只有 access_denied（登录页取消，或登录方不允许这个账号）是 cancelled，
// 其余（server_error 等）是 upstream；两种各自带到前端的原因码（经真的登录流程，不是只调 onError）
func TestCallback_ProviderErrorReasons(t *testing.T) {
	issuer := fakeIssuer(t)
	m := testModule(newMemAccounts())
	m.cfg.Issuer, m.cfg.ClientID, m.cfg.RedirectURL = issuer.URL, "atlhyper", "https://atlhyper.example.com/api/v2/auth/oidc/callback"
	m.cfg.CookieSecret = strings.Repeat("k", 32)
	for providerError, want := range map[string]string{
		"access_denied":             "cancelled",
		"server_error":              "upstream",
		"temporarily_unavailable":   "upstream",
		"unauthorized_client":       "upstream",
		"invalid_request":           "upstream",
		"interaction_required":      "upstream",
		"consent_required_or_other": "upstream",
	} {
		rec := httptest.NewRecorder()
		m.Callback(rec, httptest.NewRequest(http.MethodGet, "/api/v2/auth/oidc/callback?error="+providerError+"&state=x", nil))
		if rec.Code != http.StatusFound {
			t.Fatalf("%s：code = %d（%s）", providerError, rec.Code, rec.Body.String())
		}
		if got := fragment(t, rec.Header().Get("Location")).Get("error"); got != want {
			t.Errorf("登录方报 %s → %q，want %q", providerError, got, want)
		}
	}
}
