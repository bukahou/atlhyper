package gateway

import (
	"net/http"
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
