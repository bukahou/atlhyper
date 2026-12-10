package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func route(method, path string) Route { return Route{Method: method, Path: path, Permission: "x.read"} }

func call(method, path string, reachable bool) WebCall {
	return WebCall{Method: method, Path: path, File: "src/api/x.ts", Line: 1, How: "call", Reachable: reachable}
}

func statesOf(res Result) map[string]RouteState {
	out := map[string]RouteState{}
	for _, r := range res.Routes {
		out[routeKey(r.Method, r.Path)] = r.State
	}
	return out
}

func TestReconcile_RouteStates(t *testing.T) {
	routes := []Route{
		route("GET", "/api/v2/incidents"),
		route("GET", "/api/v2/incidents/stats"),
		route("GET", "/api/v2/incidents/{id}"),
		route("GET", "/api/v2/unused"),
		route("GET", "/api/v2/only-dead-code"),
		route("GET", "/api/v2/insights/a"),
		route("GET", "/api/v2/insights/b"),
		route("GET", "/api/v2/login/start"),
		route("POST", "/api/v2/items"),
		route("GET", "/api/v2/items"),
		route("GET", "/health"),
	}
	web := WebCalls{Calls: []WebCall{
		call("GET", "/api/v2/incidents", true),
		call("GET", "/api/v2/incidents/stats", true),
		call("GET", "/api/v2/incidents/{}", true), // 对 {id} 比对 stats 准，只算 {id}
		call("GET", "/api/v2/only-dead-code", false),
		call("GET", "/api/v2/insights/{}", true), // a、b 并列，说不准
		{Method: "", Path: "/api/v2/login/start", File: "src/api/auth.ts", Line: 9, How: "literal", Reachable: true},
		call("POST", "/api/v2/items", true),
	}}
	noUI := map[string]string{"GET /health": "探针"}

	got := statesOf(Reconcile(routes, nil, web, noUI))
	want := map[string]RouteState{
		"GET /api/v2/incidents":       StateCalled,
		"GET /api/v2/incidents/stats": StateCalled,
		"GET /api/v2/incidents/{id}":  StateCalled,
		"GET /api/v2/unused":          StateNotCalled,
		"GET /api/v2/only-dead-code":  StateCalledUnreachable,
		"GET /api/v2/insights/a":      StateCalledAmbiguous,
		"GET /api/v2/insights/b":      StateCalledAmbiguous,
		"GET /api/v2/login/start":     StateCalledPathOnly,
		"POST /api/v2/items":          StateCalled,
		"GET /api/v2/items":           StateNotCalled, // 同一路径的 POST 被调用不算 GET
		"GET /health":                 StateNoUI,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("状态\n得到 %v\n想要 %v", got, want)
	}
}

func TestReconcile_StrongestCallWins(t *testing.T) {
	routes := []Route{route("GET", "/api/v2/a/{id}"), route("GET", "/api/v2/a/b")}
	web := WebCalls{Calls: []WebCall{
		{Method: "", Path: "/api/v2/a/{}", How: "literal", Reachable: true}, // 只对上路径
		call("GET", "/api/v2/a/{}", false),                                  // 页面用不到
		call("GET", "/api/v2/a/{}", true),                                   // 页面用得到：以它为准
	}}
	got := statesOf(Reconcile(routes, nil, web, nil))
	if got["GET /api/v2/a/{id}"] != StateCalled {
		t.Errorf("GET /api/v2/a/{id} = %s，想要 called", got["GET /api/v2/a/{id}"])
	}
	if got["GET /api/v2/a/b"] != StateNotCalled {
		t.Errorf("GET /api/v2/a/b = %s，想要 not_called（{} 对它不如对 {id} 准）", got["GET /api/v2/a/b"])
	}
}

func TestReconcile_SpecDiff(t *testing.T) {
	routes := []Route{route("GET", "/api/v2/both"), route("GET", "/api/v2/route-only")}
	spec := []SpecOp{
		{Method: "GET", Path: "/api/v2/both", Summary: "两边都有"},
		{Method: "GET", Path: "/api/v2/spec-only"},
		{Method: "POST", Path: "/api/v2/both"},
	}
	res := Reconcile(routes, spec, WebCalls{}, nil)

	var notRegistered []string
	for _, op := range res.SpecNotRegistered {
		notRegistered = append(notRegistered, routeKey(op.Method, op.Path))
	}
	if want := []string{"GET /api/v2/spec-only", "POST /api/v2/both"}; !reflect.DeepEqual(notRegistered, want) {
		t.Errorf("规格有、后端没注册 = %v，想要 %v", notRegistered, want)
	}
	if len(res.RegisteredNotInSpec) != 1 || res.RegisteredNotInSpec[0].Path != "/api/v2/route-only" || res.RegisteredNotInSpec[0].InSpec {
		t.Errorf("后端有、规格没写 = %+v", res.RegisteredNotInSpec)
	}
	for _, r := range res.Routes {
		if r.Path == "/api/v2/both" && (!r.InSpec || r.Summary != "两边都有") {
			t.Errorf("两边都有的路由应带上规格的说明：%+v", r)
		}
	}
}

func TestReconcile_WebUnmatched(t *testing.T) {
	routes := []Route{route("GET", "/api/v2/things"), route("DELETE", "/api/v2/things")}
	web := WebCalls{Calls: []WebCall{
		call("PUT", "/api/v2/things", true),
		call("GET", "/api/v2/nowhere", true),
		{Method: "", Path: "/api/v2/also-nowhere", How: "literal"},
	}}
	res := Reconcile(routes, nil, web, nil)
	got := map[string]UnmatchedCall{}
	for _, u := range res.WebUnmatched {
		got[routeKey(u.Method, u.Path)] = u
	}
	if u := got["PUT /api/v2/things"]; u.Reason != UnmatchMethod || !reflect.DeepEqual(u.RouteMethods, []string{"DELETE", "GET"}) {
		t.Errorf("方法不对：%+v", u)
	}
	if u := got["GET /api/v2/nowhere"]; u.Reason != UnmatchNoRoute {
		t.Errorf("没有这个路径：%+v", u)
	}
	if u := got[" /api/v2/also-nowhere"]; u.Reason != UnmatchNoRoute {
		t.Errorf("方法未知、也没有这个路径：%+v", u)
	}
	if res.Counts.WebUnmatched != 3 {
		t.Errorf("Counts.WebUnmatched = %d", res.Counts.WebUnmatched)
	}
}

func TestReconcile_NoUIListChecks(t *testing.T) {
	routes := []Route{route("GET", "/health"), route("GET", "/api/v2/probe")}
	noUI := map[string]string{
		"GET /health":       "探针",
		"GET /api/v2/probe": "以为不用界面",
		"GET /api/v2/gone":  "路由已下线",
	}
	web := WebCalls{Calls: []WebCall{call("GET", "/api/v2/probe", true)}}
	res := Reconcile(routes, nil, web, noUI)

	if len(res.NoUIStale) != 1 || res.NoUIStale[0].Key != "GET /api/v2/gone" {
		t.Errorf("名单里已不在路由表的 = %+v", res.NoUIStale)
	}
	if len(res.NoUICalled) != 1 || res.NoUICalled[0].Path != "/api/v2/probe" {
		t.Errorf("名单里但前端在调的 = %+v", res.NoUICalled)
	}
	for _, r := range res.Routes {
		if r.State != StateNoUI || r.NoUIReason == "" {
			t.Errorf("名单里的路由状态应为 no_ui 并带原因：%+v", r)
		}
	}
}

func TestReconcile_Counts(t *testing.T) {
	routes := []Route{route("GET", "/a"), route("GET", "/b"), route("GET", "/health")}
	web := WebCalls{
		Calls:      []WebCall{call("GET", "/a", true), {Method: "GET", Path: "/a", File: "src/y.ts", Line: 3, How: "call", Reachable: true}},
		Unresolved: []WebUnresolved{{File: "src/z.ts", Line: 1, Text: "pick()"}},
	}
	res := Reconcile(routes, []SpecOp{{Method: "GET", Path: "/a"}}, web, map[string]string{"GET /health": "探针"})
	c := res.Counts
	if c.Routes != 3 || c.SpecOperations != 1 || c.WebCalls != 2 || c.WebDistinct != 1 || c.WebUnresolved != 1 || c.RegisteredNotInSpec != 2 {
		t.Errorf("Counts = %+v", c)
	}
	wantByState := map[RouteState]int{StateCalled: 1, StateNotCalled: 1, StateNoUI: 1, StateCalledUnreachable: 0, StateCalledAmbiguous: 0, StateCalledPathOnly: 0}
	if !reflect.DeepEqual(c.RoutesByState, wantByState) {
		t.Errorf("RoutesByState = %v", c.RoutesByState)
	}
	for _, r := range res.Routes {
		if r.Path == "/a" && len(r.CalledBy) != 2 {
			t.Errorf("/a 的调用处 = %+v", r.CalledBy)
		}
	}
	if len(res.WebUnresolved) != 1 {
		t.Errorf("WebUnresolved = %+v", res.WebUnresolved)
	}
}

func TestWriteSummary_ListsEveryCategory(t *testing.T) {
	routes := []Route{route("GET", "/api/v2/unused"), route("GET", "/health")}
	res := Reconcile(routes, []SpecOp{{Method: "GET", Path: "/api/v2/spec-only"}}, WebCalls{Calls: []WebCall{call("PUT", "/api/v2/unused", true)}}, map[string]string{"GET /health": "探针"})
	var buf bytes.Buffer
	writeSummary(&buf, res)
	out := buf.String()
	for _, want := range []string{
		"路由表 2 条 · 规格 1 个接口 · 前端调用 1 处",
		"后端有、前端没调用：1 条", "GET     /api/v2/unused",
		"不需要界面（名单：tools/apireconcile/no_ui.go）：1 条", "不需要界面：探针",
		"规格有、后端没注册：1 个", "/api/v2/spec-only",
		"后端有、规格没写：2 条",
		"前端调用了、后端没有：1 处", "方法不对，这个路径只有 GET",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("摘要里没有 %q\n%s", want, out)
		}
	}
}

func TestDecodeWebCalls_ReadsScriptOutput(t *testing.T) {
	raw := []byte(`{"calls":[{"method":"GET","path":"/api/v2/x/{}","file":"src/api/x.ts","line":7,"how":"call","reachable":true}],
		"unresolved":[{"file":"src/api/y.ts","line":2,"text":"pick()"}]}`)
	got, err := decodeWebCalls(raw)
	if err != nil {
		t.Fatal(err)
	}
	want := WebCalls{
		Calls:      []WebCall{{Method: "GET", Path: "/api/v2/x/{}", File: "src/api/x.ts", Line: 7, How: "call", Reachable: true}},
		Unresolved: []WebUnresolved{{File: "src/api/y.ts", Line: 2, Text: "pick()"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("得到 %+v", got)
	}
	if _, err := decodeWebCalls([]byte("not json")); err == nil {
		t.Error("不是 JSON 时应报错")
	}
}
