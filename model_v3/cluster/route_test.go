package cluster

import (
	"reflect"
	"testing"
)

func TestHostRoutesFrom(t *testing.T) {
	got := HostRoutesFrom(map[string][]string{
		"shop.example.com":  {"shop/web", "shop/api"},
		"a.example.com":     {"a/web"},
		"":                  {"x/y"}, // 通配：没有域名
		"empty.example.com": nil,     // 没有后端
	})
	want := []HostRoute{
		{Host: "a.example.com", Backends: []string{"a/web"}},
		{Host: "shop.example.com", Backends: []string{"shop/api", "shop/web"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("按域名排、后端排序、跳过没有域名或没有后端的：%+v", got)
	}
	if HostRoutesFrom(nil) == nil {
		t.Error("没有路由时是空列表")
	}
}

// 入口：Agent 合并好的路由（HTTPRoute + Ingress）优先；旧版 Agent 没带时从 Ingress 推（域名 → 同命名空间的后端服务）
func TestHostsOf(t *testing.T) {
	snap := &ClusterSnapshot{Routes: HostRoutesFrom(map[string][]string{
		"b.example.com": {"shop/web"}, "a.example.com": {"shop/web", "shop/api"}, "c.example.com": {"other/web"},
	})}
	if got := snap.HostsOf("shop/web"); len(got) != 2 || got[0] != "a.example.com" || got[1] != "b.example.com" {
		t.Errorf("经过 shop/web 的域名按字母序：%v", got)
	}
	if got := snap.HostsOf("shop/none"); len(got) != 0 {
		t.Errorf("没有对应的域名：%v", got)
	}
}

func TestEntryRoutes(t *testing.T) {
	withRoutes := &ClusterSnapshot{Routes: []HostRoute{{Host: "api.example.com", Backends: []string{"shop/gateway"}}},
		Ingresses: []Ingress{{Summary: IngressSummary{Namespace: "x"}, Spec: IngressSpec{Rules: []IngressRule{{Host: "old.example.com"}}}}}}
	if got := withRoutes.EntryRoutes(); len(got) != 1 || got[0].Host != "api.example.com" {
		t.Errorf("用合并好的路由：%+v", got)
	}
	old := &ClusterSnapshot{Ingresses: []Ingress{{Summary: IngressSummary{Namespace: "shop"}, Spec: IngressSpec{Rules: []IngressRule{
		{Host: "shop.example.com", Paths: []IngressPath{{Backend: &IngressBackend{Service: &IngressServiceBackend{Name: "web"}}}, {Backend: &IngressBackend{Service: &IngressServiceBackend{Name: "api"}}}}},
		{Host: "", Paths: []IngressPath{{Backend: &IngressBackend{Service: &IngressServiceBackend{Name: "x"}}}}},
	}}}}}
	got := old.EntryRoutes()
	if len(got) != 1 || got[0].Host != "shop.example.com" || len(got[0].Backends) != 2 || got[0].Backends[0] != "shop/api" {
		t.Errorf("从 Ingress 推：%+v", got)
	}
}

// 每个域名自己的后端，按 K8s Ingress 的语义：defaultBackend 只接没匹配上的请求；没写 host 的规则没有域名可归
func TestIngressHostBackends(t *testing.T) {
	svc := func(name string) *IngressBackend { return &IngressBackend{Service: &IngressServiceBackend{Name: name}} }
	path := func(p, pathType, name string) IngressPath {
		return IngressPath{Path: p, PathType: pathType, Backend: svc(name)}
	}
	ing := func(ns string, def *IngressBackend, rules ...IngressRule) Ingress {
		return Ingress{Summary: IngressSummary{Namespace: ns}, Spec: IngressSpec{DefaultBackend: def, Rules: rules}}
	}
	cases := []struct {
		name string
		ings []Ingress
		want map[string][]string
	}{
		{"几个域名各归各的", []Ingress{ing("shop", nil,
			IngressRule{Host: "a.example.com", Paths: []IngressPath{path("/", "Prefix", "web"), path("/api", "Prefix", "api"), path("/old", "Prefix", "web")}},
			IngressRule{Host: "b.example.com", Paths: []IngressPath{path("/", "Prefix", "admin")}})},
			map[string][]string{"a.example.com": {"shop/api", "shop/web"}, "b.example.com": {"shop/admin"}}},
		{"没写 host 的规则不归给别的域名", []Ingress{ing("shop", nil,
			IngressRule{Host: "a.example.com", Paths: []IngressPath{path("/", "Prefix", "web")}},
			IngressRule{Paths: []IngressPath{path("/", "Prefix", "fallback")}})},
			map[string][]string{"a.example.com": {"shop/web"}}},
		{"有兜底路径的域名用不到 defaultBackend；没有的、没写路径的归它", []Ingress{ing("shop", svc("fallback"),
			IngressRule{Host: "full.example.com", Paths: []IngressPath{path("/", "ImplementationSpecific", "web")}},
			IngressRule{Host: "api.example.com", Paths: []IngressPath{path("/api", "Prefix", "api")}},
			IngressRule{Host: "exact.example.com", Paths: []IngressPath{path("/", "Exact", "web")}},
			IngressRule{Host: "bare.example.com"})},
			map[string][]string{"full.example.com": {"shop/web"}, "api.example.com": {"shop/api", "shop/fallback"},
				"exact.example.com": {"shop/fallback", "shop/web"}, "bare.example.com": {"shop/fallback"}}},
		{"同一个域名分写在两个 Ingress 里：兜底路径在另一个里也算", []Ingress{
			ing("shop", svc("fallback"), IngressRule{Host: "a.example.com", Paths: []IngressPath{path("/api", "Prefix", "api")}}),
			ing("shop", nil, IngressRule{Host: "a.example.com", Paths: []IngressPath{path("/", "Prefix", "web")}})},
			map[string][]string{"a.example.com": {"shop/api", "shop/web"}}},
		{"没有后端的域名也列出；只有 defaultBackend 的没有域名", []Ingress{
			ing("shop", nil, IngressRule{Host: "a.example.com", Paths: []IngressPath{{Path: "/", PathType: "Prefix"}}}), ing("shop", svc("fallback"))},
			map[string][]string{"a.example.com": {}}},
	}
	for _, c := range cases {
		if got := IngressHostBackends(c.ings); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：%v，want %v", c.name, got, c.want)
		}
	}
}
