package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRateLimitByClientIP(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := RateLimitByClientIP(2, "CF-Connecting-IP")(ok)

	call := func(ip, xff string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v2/user/login", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("CF-Connecting-IP", ip)
		if xff != "" {
			req.Header.Set("X-Forwarded-For", xff)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if call("203.0.113.1", "") != http.StatusOK || call("203.0.113.1", "") != http.StatusOK {
		t.Fatal("上限内的请求应放行")
	}
	if got := call("203.0.113.1", "198.51.100.9"); got != http.StatusTooManyRequests {
		t.Fatalf("超过上限 = %d, want 429（换 X-Forwarded-For 不能绕过）", got)
	}
	if got := call("203.0.113.2", ""); got != http.StatusOK {
		t.Errorf("另一个客户端不受影响，实际 %d", got)
	}
}

// 会发 Agent 指令的接口按调用者限频：登录的人按用户（换地址不绕过、同一地址的别的用户不受影响），访客按地址；
// 超了 429，带 Retry-After 与 code rate_limited
func TestRateLimitByCaller(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	h := RateLimitByCaller(2, "CF-Connecting-IP")(ok)
	call := func(ip string, userID int64) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/services/gateway/series", nil)
		req.RemoteAddr = "10.0.0.5:1234"
		req.Header.Set("CF-Connecting-IP", ip)
		if userID > 0 {
			req = req.WithContext(WithPrincipal(req.Context(), Principal{UserID: userID, Level: RoleViewer}))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	if call("203.0.113.1", 0).Code != http.StatusOK || call("203.0.113.1", 0).Code != http.StatusOK {
		t.Fatal("上限内的访客请求应放行")
	}
	rec := call("203.0.113.1", 0)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"code":"rate_limited"`) {
		t.Fatalf("访客超了：%d %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if got := call("203.0.113.1", 7).Code; got != http.StatusOK {
		t.Errorf("同一地址登录的用户按用户算，不受访客影响：%d", got)
	}
	call("203.0.113.9", 7)
	if got := call("203.0.113.8", 7).Code; got != http.StatusTooManyRequests {
		t.Errorf("同一用户换地址不绕过：%d", got)
	}
	if got := call("203.0.113.2", 0).Code; got != http.StatusOK {
		t.Errorf("另一个访客不受影响：%d", got)
	}
}

// 一段 IPv6 /64 通常就是一个用户的网络，里面的地址随便换：算在一起，换地址不绕过；别的 /64 不受影响。两种按地址的限次一样
func TestRateLimits_OneIPv6NetworkIsOneSource(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	for name, limit := range map[string]func(int, string) func(http.Handler) http.Handler{"按地址": RateLimitByClientIP, "按调用者（访客）": RateLimitByCaller} {
		h := limit(2, "CF-Connecting-IP")(ok)
		call := func(ip string) int {
			req := httptest.NewRequest(http.MethodPost, "/api/v2/auth/session/login", nil)
			req.Header.Set("CF-Connecting-IP", ip)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec.Code
		}
		if a, b, c := call("2001:db8:1:2::1"), call("2001:db8:1:2::2"), call("2001:db8:1:2:ffff::3"); a != http.StatusOK || b != http.StatusOK || c != http.StatusTooManyRequests {
			t.Errorf("%s：同一段 /64 换着地址 = %d %d %d，第三次应为 429", name, a, b, c)
		}
		if got := call("2001:db8:1:3::1"); got != http.StatusOK {
			t.Errorf("%s：另一段 /64 不受影响，实际 %d", name, got)
		}
	}
}
