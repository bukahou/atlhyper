package webui

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// 旧地址跳到新地址，查询串带上。右边是原来网页服务给的 Location
func TestRedirects_OldAddresses(t *testing.T) {
	h := newTestHandler(t)
	for from, to := range map[string]string{
		"/next":                    "/",
		"/next/services":           "/services",
		"/next/services?x=1&y=%2F": "/services?x=1&y=%2F",
		"/next/services/shop/checkout?tab=events": "/services/shop/checkout?tab=events",
		"/next/a%2Fb/%E4%B8%AD":                   "/a%2Fb/%E4%B8%AD",

		"/aiops/incidents?incident=inc-1":       "/incidents/inc-1?incident=inc-1",
		"/aiops/incidents?foo=2&incident=a%20b": "/incidents/a%20b?foo=2&incident=a%20b",
		"/aiops/incidents?incident=%E4%B8%AD":   "/incidents/%E4%B8%AD?incident=%E4%B8%AD",
		"/aiops/incidents?incident=inc%2F1":     "/incidents/inc%2F1?incident=inc%2F1",
		"/aiops/incidents?incident=":            "/incidents?incident=",
		"/aiops/incidents?foo=1":                "/incidents?foo=1",
		"/aiops/incidents":                      "/incidents",

		"/overview": "/", "/overview?x=1": "/?x=1", "/Overview": "/", "/aiops/chat": "/ask", "/aiops/topology": "/services/map", "/aiops/risk": "/services",
		"/observe/apm": "/services", "/observe/logs?service=a": "/logs?service=a", "/observe/metrics": "/infra", "/observe/slo": "/slo",
		"/cluster/node": "/infra", "/cluster/pod": "/infra/resources/pod", "/cluster/deployment": "/infra/resources/deployment",
		"/cluster/statefulset": "/infra/resources/statefulset", "/cluster/daemonset": "/infra/resources/daemonset", "/cluster/job": "/infra/resources/job",
		"/cluster/cronjob": "/infra/resources/cronjob", "/cluster/service": "/infra/resources/service", "/cluster/ingress": "/infra/resources/ingress",
		"/cluster/netpol": "/infra/resources/networkpolicy", "/cluster/pv": "/infra/resources/persistentvolume", "/cluster/pvc": "/infra/resources/persistentvolumeclaim",
		"/cluster/sa": "/infra/resources/serviceaccount", "/cluster/namespace": "/infra/resources/namespace", "/cluster/quota": "/infra/resources/resourcequota",
		"/cluster/limit": "/infra/resources/limitrange", "/cluster/event": "/infra/resources/event",
		"/admin/audit": "/settings/audit", "/admin/commands": "/settings/audit", "/admin/clusters": "/settings/clusters", "/admin/users": "/settings/members",
		"/admin/roles": "/settings/members", "/admin/service-accounts": "/settings/members", "/settings/notif": "/settings/notify", "/about": "/settings/about",
		"/settings/github": "/settings/code?tab=github", "/settings/github?code=abc&state=1": "/settings/code?code=abc&state=1&tab=github", "/settings/github?tab=x": "/settings/code?tab=github",

		"/services/": "/services", "/services/?x=1": "/services?x=1", "/services//map": "/services/map", "//services": "/services", "/services/shop/a%2Fb/": "/services/shop/a%2Fb",
	} {
		rec := get(t, h, from)
		if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != to {
			t.Errorf("%s 得到 %d %q，要 %q", from, rec.Code, rec.Header().Get("Location"), to)
		}
	}
	if rec := get(t, h, "/cluster/foo"); rec.Code != http.StatusNotFound {
		t.Errorf("没有这个旧地址：%d", rec.Code)
	}
}

// 不论地址怎么写，都只在本站里跳
func TestRedirects_StayOnThisSite(t *testing.T) {
	h := newTestHandler(t)
	for _, from := range []string{
		"//evil.example", "//evil.example/", "///evil.example//", "//evil.example/overview", "/next//evil.example", "/next/%2Fevil.example", "/next/%2F%2Fevil.example/",
		"/next/%5Cevil.example", "/next/https:%2F%2Fevil.example", "/next/%09/evil.example", "/next/evil.example/..//", "/%5C%5Cevil.example/",
		"/aiops/incidents?incident=//evil.example", "/aiops/incidents?incident=%2F%2Fevil.example", "/aiops/incidents?incident=..%2F..%2F%2Fevil.example", "/aiops/incidents?incident=%5Cevil.example",
	} {
		// 浏览器解析之前会去掉制表符与换行、把反斜杠当斜杠
		to := strings.NewReplacer("\t", "", "\n", "", `\`, "/").Replace(get(t, h, from).Header().Get("Location"))
		if to == "" {
			continue // 不跳，当成找不到
		}
		base, _ := url.Parse("https://atlhyper.example")
		if target, err := base.Parse(to); err != nil || target.Host != base.Host || strings.HasPrefix(target.EscapedPath(), "//") {
			t.Errorf("%s 跳到了 %q（%v）", from, to, err)
		}
	}
}
