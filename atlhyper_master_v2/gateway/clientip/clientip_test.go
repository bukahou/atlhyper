package clientip

import (
	"net/http/httptest"
	"testing"
)

func TestFromRequest(t *testing.T) {
	cases := []struct {
		name    string
		header  string // 配置的可信头名
		headers map[string]string
		remote  string
		want    string
	}{
		{"没配可信头：取对端地址", "", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "10.0.0.5:4321", "10.0.0.5"},
		{"配了可信头且存在", "CF-Connecting-IP", map[string]string{"CF-Connecting-IP": "203.0.113.7"}, "10.0.0.5:4321", "203.0.113.7"},
		{"可信头里是 IPv6", "CF-Connecting-IP", map[string]string{"CF-Connecting-IP": "2001:db8::1"}, "10.0.0.5:4321", "2001:db8::1"},
		{"配了可信头但请求没带：回落对端地址", "CF-Connecting-IP", nil, "10.0.0.5:4321", "10.0.0.5"},
		{"可信头的值不是 IP：回落对端地址", "CF-Connecting-IP", map[string]string{"CF-Connecting-IP": "evil, 1.2.3.4"}, "10.0.0.5:4321", "10.0.0.5"},
		{"X-Forwarded-For 一律不信", "CF-Connecting-IP", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "10.0.0.5:4321", "10.0.0.5"},
		{"对端地址没有端口", "", nil, "10.0.0.5", "10.0.0.5"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = c.remote
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			if got := FromRequest(req, c.header); got != c.want {
				t.Errorf("FromRequest = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSource(t *testing.T) {
	for address, want := range map[string]string{
		"203.0.113.7": "203.0.113.7", "::ffff:203.0.113.7": "203.0.113.7", "2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64", "fe80::1%eth0": "fe80::/64",
		"": "", "unknown": "", "203.0.113.7:4321": "",
	} {
		if got := Source(address); got != want {
			t.Errorf("%q → %q，应为 %q", address, got, want)
		}
	}
}

// 限次的键：同一段 /64 是一个；认不准时退到对端，对端也不是 IP 就用它的原文，总有一个键
func TestRateKey(t *testing.T) {
	for _, c := range []struct{ header, remote, want string }{
		{"203.0.113.7", "10.0.0.5:4321", "203.0.113.7"},
		{"2001:db8:1:2::1", "10.0.0.5:4321", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:ffff::9", "10.0.0.5:4321", "2001:db8:1:2::/64"},
		{"2001:db8:1:3::1", "10.0.0.5:4321", "2001:db8:1:3::/64"},
		{"", "10.0.0.5:4321", "10.0.0.5"},
		{"", "[2001:db8:1:2::1]:4321", "2001:db8:1:2::/64"},
		{"", "@", "@"},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = c.remote
		req.Header.Set("CF-Connecting-IP", c.header)
		if got := RateKey(req, "CF-Connecting-IP"); got != c.want {
			t.Errorf("头 %q、对端 %q → %q，应为 %q", c.header, c.remote, got, c.want)
		}
	}
}
