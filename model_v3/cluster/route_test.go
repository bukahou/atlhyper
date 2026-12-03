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
