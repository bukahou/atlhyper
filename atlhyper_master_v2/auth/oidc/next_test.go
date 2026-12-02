package oidc

import "testing"

func TestIsSafeNext(t *testing.T) {
	for _, s := range []string{"/", "/observe/logs", "/incidents/inc-1?tab=chain#top", "/settings/notify?tab=rule&x=%2F"} {
		if !isSafeNext(s) {
			t.Errorf("站内地址应放行：%q", s)
		}
	}
	// 浏览器解析网址时会先删掉制表符与换行，"/\t/evil" 就成了 "//evil"（协议相对 → 站外）
	for _, s := range []string{
		"", "observe", "//evil.example", `/\evil.example`, "/\t/evil.example", "/\n/evil.example",
		"/\r/evil.example", "/\x00x", "/x\x7f", "https://evil.example/", "/a\\b",
	} {
		if isSafeNext(s) {
			t.Errorf("应拦下：%q", s)
		}
	}
}

func TestOnAuthenticated_ControlCharNextDropped(t *testing.T) {
	assertNextDropped(t, "/\t/evil.example")
}
