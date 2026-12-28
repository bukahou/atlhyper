package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/httprate"

	"AtlHyper/atlhyper_master_v2/gateway/clientip"
)

// RateLimitByClientIP 按客户端地址限流（每分钟 perMinute 次，超出返回 429）。
// 算在哪个键上见 clientip.RateKey：IPv6 一段 /64 算一个；没配可信头时所有请求共用 TCP 对端（入口代理）这一个键。
func RateLimitByClientIP(perMinute int, clientIPHeader string) func(http.Handler) http.Handler {
	return httprate.Limit(perMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			return clientip.RateKey(r, clientIPHeader), nil
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"请求过于频繁，请稍后再试"}`))
		}),
	)
}

// RateLimitByCaller 按调用者限流（每分钟 perMinute 次，超出返回 429 rate_limited，Retry-After 给秒数）：
// 登录的人按用户（换地址不绕过），访客按客户端地址（同 RateLimitByClientIP）。要放在认证之后（读登录主体）
func RateLimitByCaller(perMinute int, clientIPHeader string) func(http.Handler) http.Handler {
	return httprate.Limit(perMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) {
			if p := GetPrincipal(r.Context()); !p.IsGuest() {
				return "user:" + strconv.FormatInt(p.UserID, 10), nil
			}
			return "ip:" + clientip.RateKey(r, clientIPHeader), nil
		}),
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"请求过于频繁，请稍后再试","code":"rate_limited"}`))
		}),
	)
}
