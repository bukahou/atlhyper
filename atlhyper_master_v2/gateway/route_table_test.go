package gateway

import (
	"net/http"
	"slices"
	"testing"
)

// RegisteredRoutes 与注册时登记的声明一一对应，路径写成规格里的样子
func TestRegisteredRoutes_MirrorsSpecs(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	r.handle(routeSpec{method: mGet, path: "/probe-subtree/{$}", perm: pClusterRead, audited: true}, func(http.ResponseWriter, *http.Request) {})

	got := r.RegisteredRoutes()
	if len(got) != len(r.specs) {
		t.Fatalf("RegisteredRoutes %d 条，登记了 %d 条", len(got), len(r.specs))
	}
	last := got[len(got)-1]
	if last != (RouteDecl{Method: "GET", Path: "/probe-subtree/", Permission: "cluster.read", Audited: true}) {
		t.Errorf("最后一条 = %+v", last)
	}
	for _, d := range got {
		if d.Method == "GET" && d.Path == "/health" && d.Permission != "" {
			t.Errorf("open 注册的路由权限应为空：%+v", d)
		}
	}
}

// 按模块条件注册的几组都在完整路由表里（AI 对话、GitHub、外部身份登录）
func TestFullRouteTable_IncludesOptionalModules(t *testing.T) {
	keys := map[string]bool{}
	for _, d := range FullRouteTable() {
		keys[d.Method+" "+d.Path] = true
	}
	for _, want := range []string{
		"GET /health",
		"POST /api/v2/ai/chat",
		"GET /api/github/repos",
		"GET /api/v2/auth/federation/{provider}/start",
		"GET /api/v2/auth/federation/{provider}/callback",
	} {
		if !keys[want] {
			t.Errorf("完整路由表里没有 %s", want)
		}
	}
}

// 测试路由器（权限、审计、方法等守卫都遍历它）与完整路由表注册的是同一批路由：
// 一边打开了新的条件模块、另一边没打开时这里失败
func TestTestRouter_SameRoutesAsFullTable(t *testing.T) {
	r, _ := testRouterWithSpecs(t)
	key := func(d RouteDecl) string { return d.Method + " " + d.Path + " " + d.Permission }
	var test, full []string
	for _, d := range r.RegisteredRoutes() {
		test = append(test, key(d))
	}
	for _, d := range FullRouteTable() {
		full = append(full, key(d))
	}
	slices.Sort(test)
	slices.Sort(full)
	if !slices.Equal(test, full) {
		t.Errorf("测试路由器 %d 条，完整路由表 %d 条，两边不一致", len(test), len(full))
		for _, k := range full {
			if !slices.Contains(test, k) {
				t.Errorf("测试路由器缺 %s", k)
			}
		}
		for _, k := range test {
			if !slices.Contains(full, k) {
				t.Errorf("完整路由表缺 %s", k)
			}
		}
	}
}
