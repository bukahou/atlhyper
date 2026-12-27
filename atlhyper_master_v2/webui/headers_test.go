package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 每个响应都带；网页另写明哪几段内联脚本能跑，⛔ 没有放开所有内联脚本与 eval
func TestSecurityHeaders(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	const policy = "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; img-src 'self' data: blob:; connect-src 'self'; style-src 'self' " + toastStyles + "; script-src 'self'"
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"接口":  get(t, WithSecurityHeaders(api), "/api/v2/auth/me"),
		"网页":  get(t, WithSecurityHeaders(newTestHandler(t)), "/"),
		"找不到": get(t, WithSecurityHeaders(newTestHandler(t)), "/no-such-page"),
		"跳转":  get(t, WithSecurityHeaders(newTestHandler(t)), "/overview"),
		"脚本":  get(t, WithSecurityHeaders(newTestHandler(t)), "/theme-boot.js"),
	} {
		for header, want := range map[string]string{
			"X-Frame-Options": "DENY", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin", "Strict-Transport-Security": "max-age=15552000",
		} {
			if got := rec.Header().Values(header); len(got) != 1 || got[0] != want {
				t.Errorf("%s 的 %s = %q", name, header, got)
			}
		}
		csp := rec.Header().Values("Content-Security-Policy")
		if len(csp) != 1 || !strings.HasPrefix(csp[0], policy) || strings.Contains(csp[0], "unsafe") {
			t.Errorf("%s 的内容安全策略 = %q", name, csp)
		}
		if isPage := name == "网页" || name == "找不到"; strings.HasSuffix(csp[0], "; script-src 'self'") == isPage {
			t.Errorf("%s 的内容安全策略 = %q", name, csp)
		}
	}
}

// 指纹按发出去的内容算：每页只许自己的那几段
func TestScriptHashes(t *testing.T) {
	h := newTestHandler(t)
	// printf '%s' '(self.__next_f=self.__next_f||[]).push([0])' | openssl dgst -sha256 -binary | base64
	const boot = "'sha256-OBTN3RiyCV4Bq7dFqZ5a2pAXjnCcCYeTJMO2I/LYKeo='"
	home, login := get(t, h, "/").Header().Get("Content-Security-Policy"), get(t, h, "/login").Header().Get("Content-Security-Policy")
	if !strings.HasSuffix(home, "script-src 'self' "+boot) {
		t.Errorf("首页：%s", home)
	}
	if _, scripts, _ := strings.Cut(login, "script-src "); strings.Count(scripts, "'sha256-") != 2 || !strings.Contains(login, boot) {
		t.Errorf("登录页：%s", login)
	}
	a, b := get(t, h, "/services/shop/a").Header().Get("Content-Security-Policy"), get(t, h, "/services/shop/b").Header().Get("Content-Security-Policy")
	if a == b {
		t.Errorf("换了名字指纹没跟着变：%s", a)
	}
}
