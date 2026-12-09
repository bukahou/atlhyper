package main

import (
	"strings"
	"testing"
)

// 一份小的对账结果：路由 /a 前端在调，/b 没人调，/c 只在死函数里调；前端另调了一个没有的路径，还有一处地址解析不出
func checkFixture() Result {
	routes := []Route{route("GET", "/api/v2/a"), route("GET", "/api/v2/b"), route("GET", "/api/v2/c"), route("GET", "/health")}
	web := WebCalls{
		Calls: []WebCall{
			call("GET", "/api/v2/a", true),
			call("GET", "/api/v2/c", false),
			call("PUT", "/api/v2/missing", true),
		},
		Unresolved: []WebUnresolved{{File: "src/api/x.ts", Line: 3, Text: "base + path"}},
	}
	return Reconcile(routes, nil, web, map[string]string{"GET /health": "探针"})
}

func TestGaps_CoversRouteAndWebGaps(t *testing.T) {
	var keys []string
	for _, g := range gaps(checkFixture()) {
		keys = append(keys, g.key)
		if gapHints[g.kind] == "" {
			t.Errorf("%s 这一类没有处理说明", g.kind)
		}
	}
	got := strings.Join(keys, "\n")
	want := strings.Join([]string{
		"called_unreachable GET /api/v2/c",
		"not_called GET /api/v2/b",
		"web_unmatched PUT /api/v2/missing",
		"web_unresolved ? src/api/x.ts base + path",
	}, "\n")
	if got != want {
		t.Errorf("差集：\n%s\n应为：\n%s", got, want)
	}
}

// 阳性对照：名单外的差集一条一条报出来；名单盖住的不报
func TestCheck_NewGapFails(t *testing.T) {
	res := checkFixture()
	pending := map[string]string{
		"called_unreachable GET /api/v2/c":          "原因",
		"web_unmatched PUT /api/v2/missing":         "原因",
		"web_unresolved ? src/api/x.ts base + path": "原因",
	}
	problems := Check(res, pending)
	if len(problems) != 1 || !strings.Contains(problems[0], "新差集：not_called GET /api/v2/b") {
		t.Errorf("应只报 /b 一条新差集：%q", problems)
	}
	pending["not_called GET /api/v2/b"] = "原因"
	if problems := Check(res, pending); len(problems) != 0 {
		t.Errorf("差集都在名单里应通过：%q", problems)
	}
}

// 只减不增：处理完的条目留在名单里、或没写原因，都不通过
func TestCheck_StaleOrReasonlessPendingFails(t *testing.T) {
	res := checkFixture()
	pending := map[string]string{
		"called_unreachable GET /api/v2/c":          "原因",
		"web_unmatched PUT /api/v2/missing":         "原因",
		"web_unresolved ? src/api/x.ts base + path": "原因",
		"not_called GET /api/v2/b":                  "",
		"not_called GET /api/v2/gone":               "原因",
	}
	got := strings.Join(Check(res, pending), "\n")
	for _, want := range []string{"已经不是差集：not_called GET /api/v2/gone", "没写原因：not_called GET /api/v2/b"} {
		if !strings.Contains(got, want) {
			t.Errorf("应报 %q，实际：\n%s", want, got)
		}
	}
}

// 「不需要界面」名单本身的错不能靠待定名单放过
func TestCheck_NoUIListErrorsFail(t *testing.T) {
	routes := []Route{route("GET", "/api/v2/a")}
	web := WebCalls{Calls: []WebCall{call("GET", "/api/v2/a", true)}}
	res := Reconcile(routes, nil, web, map[string]string{"GET /api/v2/a": "原因", "GET /api/v2/gone": "原因"})
	got := strings.Join(Check(res, nil), "\n")
	for _, want := range []string{"no_ui.go 里的 GET /api/v2/gone 已不在路由表", "no_ui.go 里的 GET /api/v2/a 前端却在调"} {
		if !strings.Contains(got, want) {
			t.Errorf("应报 %q，实际：\n%s", want, got)
		}
	}
}

// 仓库里的名单：每条都写了原因
func TestPendingGaps_HaveReasons(t *testing.T) {
	for k, reason := range pendingGaps {
		if reason == "" {
			t.Errorf("%s 没写原因", k)
		}
	}
}
