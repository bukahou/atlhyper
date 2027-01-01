package atlhyper_master_v2

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master_v2/auth/programaccess/programaccesstest"
	"AtlHyper/atlhyper_master_v2/gateway/handler/account"
)

// 不登录就能来的两处（授权端点、登录），同一段 IPv6 /64 里的地址算一个来源：库里只多出一个来源的份；别处的人照常登录
func TestSourceLimits_OneIPv6Network(t *testing.T) {
	const loginsPerMinute = 20
	r := newProgramRig(t, func(c *config.AppConfig) { c.Server.LoginRateLimitPerMinute = loginsPerMinute })
	from := func(i int) string { return fmt.Sprintf("2001:db8:1:2::%x", i+1) }

	q := url.Values{"response_type": {"code"}, "client_id": {programaccesstest.Web.ID}, "redirect_uri": {programaccesstest.Web.Callback}, "resource": {r.endpoint()},
		"state": {"s"}, "code_challenge": {challengeOf("verifier-verifier-verifier-verifier-verifier-1")}, "code_challenge_method": {"S256"}}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for i := range 300 {
		req, _ := http.NewRequest(http.MethodGet, r.base+"/oauth/authorize?"+q.Encode(), nil)
		req.Header.Set(clientIPHeaderForTest, from(i))
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	var rows int
	if err := r.db.Conn.QueryRow(`SELECT COUNT(*) FROM idp_mcp_requests`).Scan(&rows); err != nil || rows == 0 || rows > 60 {
		t.Errorf("来了 300 次，库里多出 %d 行（%v），应为一个来源每分钟的 60 行", rows, err)
	}

	tried := 0
	for i := range 60 {
		tab := r.tab()
		tab.from = from(i)
		if tab.login("nobody", "wrong password here").code() == "bad_credentials" {
			tried++
		}
	}
	if tried == 0 || tried > loginsPerMinute {
		t.Errorf("试了 60 次密码，真的核对了 %d 次，应为一个来源每分钟的 %d 次以内", tried, loginsPerMinute)
	}
	r.tab().login("ops", opsPassword).want("别处的人登录", 200, "")
}

// 登录类的几处（账号密码、设定码、外部账号回来）：放进来的每一次都有审计，被限次挡掉的不写 —— 不然挡了也照样一次写一行库，
// 还和正常登录抢着写
func TestSourceLimits_BlockedSignInsAreNotAudited(t *testing.T) {
	const perMinute = 5
	r := newProgramRig(t, func(c *config.AppConfig) { c.Server.LoginRateLimitPerMinute = perMinute })
	for _, c := range []struct {
		what string
		send func(tab *webTab) int
	}{
		{"密码", func(tab *webTab) int { return tab.login("nobody", "wrong password here").status }},
		{"设定码", func(tab *webTab) int {
			return tab.post("/api/v2/auth/setup", account.SetupRequest{Username: "nobody", Code: "wrong", Password: "a long enough one"}).status
		}},
		{"外部账号回来", func(tab *webTab) int {
			return tab.send(http.MethodGet, "/api/v2/auth/federation/google/callback?error=access_denied", "").status
		}},
	} {
		before, blocked := len(r.audits(1)), 0
		for range perMinute + 10 {
			tab := r.tab()
			tab.from = "198.51.100.66"
			if c.send(tab) == http.StatusTooManyRequests {
				blocked++
			}
		}
		if blocked != 10 {
			t.Errorf("%s：挡了 %d 次，应为 10", c.what, blocked)
		}
		r.audits(before + perMinute)
		time.Sleep(200 * time.Millisecond) // 审计在回答之后才写：多出来的也该写进去了
		if got := len(r.audits(1)) - before; got != perMinute {
			t.Errorf("%s：放进来 %d 次，审计 %d 条", c.what, perMinute, got)
		}
	}
}
