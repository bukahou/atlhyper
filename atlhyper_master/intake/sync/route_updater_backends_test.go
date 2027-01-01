package sync

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/cluster"
)

// openMappingRepo 迁移好的空库：路由映射按表真实的唯一键写、读、删
func openMappingRepo(t *testing.T) database.SLORepository {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db.SLO
}

func mappingsOf(t *testing.T, r database.SLORepository, domain string) []*database.SLORouteMapping {
	t.Helper()
	got, err := r.GetRouteMappingsByDomain(context.Background(), "c1", domain)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// mappingShape 一条映射里与时间、编号无关的字段
type mappingShape struct {
	domain, path, ingress, namespace, key, name string
	tls                                         bool
	port                                        int
}

func shapesOf(rows []*database.SLORouteMapping) []mappingShape {
	out := make([]mappingShape, 0, len(rows))
	for _, m := range rows {
		out = append(out, mappingShape{m.Domain, m.PathPrefix, m.IngressName, m.Namespace, m.ServiceKey, m.ServiceName, m.TLS, m.ServicePort})
	}
	return out
}

func sameShapes(t *testing.T, label string, got []*database.SLORouteMapping, want []mappingShape) {
	t.Helper()
	g := shapesOf(got)
	if len(g) != len(want) {
		t.Fatalf("%s：%+v，want %+v", label, g, want)
	}
	for i := range want {
		if g[i] != want[i] {
			t.Errorf("%s 第 %d 条：%+v，want %+v", label, i, g[i], want[i])
		}
	}
}

// HTTPRoute 一个域名转到两个后端：映射表里两个都在（路径都记作 /）；上一版代码写下的那一条（排序后的第一个）原地更新、不重复；
// 对照：只有一个后端的域名与原来逐字段相同。后端从路由里去掉后，下一轮删掉它那一条
func TestSyncSnapshot_HTTPRouteEveryBackend(t *testing.T) {
	r := openMappingRepo(t)
	ctx := context.Background()
	old := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := r.UpsertRouteMapping(ctx, &database.SLORouteMapping{ClusterID: "c1", Domain: "shop.example.com", PathPrefix: "/",
		Namespace: "shop", TLS: true, ServiceKey: "shop/checkout", ServiceName: "checkout", CreatedAt: old, UpdatedAt: old}); err != nil {
		t.Fatal(err)
	}
	oldID := mappingsOf(t, r, "shop.example.com")[0].ID

	u := NewRouteUpdater(r)
	u.syncSnapshot(ctx, "c1", &cluster.ClusterSnapshot{Routes: []cluster.HostRoute{
		{Host: "shop.example.com", Backends: []string{"shop/checkout", "shop/gateway"}},
		{Host: "web.example.com", Backends: []string{"web/site"}},
	}})
	shop := mappingsOf(t, r, "shop.example.com")
	sameShapes(t, "两个后端的域名", shop, []mappingShape{
		{"shop.example.com", "/", "", "shop", "shop/checkout", "checkout", true, 0},
		{"shop.example.com", "/", "", "shop", "shop/gateway", "gateway", true, 0},
	})
	if shop[0].ID != oldID {
		t.Errorf("上一版写下的那一条要原地更新：编号 %d → %d", oldID, shop[0].ID)
	}
	sameShapes(t, "一个后端的域名", mappingsOf(t, r, "web.example.com"), []mappingShape{
		{"web.example.com", "/", "", "web", "web/site", "site", true, 0},
	})

	u.syncSnapshot(ctx, "c1", &cluster.ClusterSnapshot{Routes: []cluster.HostRoute{
		{Host: "shop.example.com", Backends: []string{"shop/gateway"}},
		{Host: "web.example.com", Backends: []string{"web/site"}},
	}})
	sameShapes(t, "去掉 shop/checkout 之后", mappingsOf(t, r, "shop.example.com"), []mappingShape{
		{"shop.example.com", "/", "", "shop", "shop/gateway", "gateway", true, 0},
	})

	// 路由这一轮没采到：快照里沿用的旧数据不能据此删
	u.syncSnapshot(ctx, "c1", &cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: "routes", Unavailable: true}}})
	if n := len(mappingsOf(t, r, "shop.example.com")); n != 1 {
		t.Errorf("路由没采到时不删：%d 条", n)
	}
}

// 对照：Ingress 的域名与原来一样。旧版 Agent 合并的路由把一个 Ingress 对象的每个域名都配上这个对象的全部后端，
// 所以 Ingress 里出现的域名照旧只取路由的第一个后端：Ingress 有 / 路径时由 Ingress 的那条顶替，没有时另留一条 /
func TestSyncSnapshot_IngressHostsUnchanged(t *testing.T) {
	r := openMappingRepo(t)
	path := func(p, svc string, port int32) cluster.IngressPath {
		return cluster.IngressPath{Path: p, Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: svc, PortNumber: port}}}
	}
	ing := cluster.Ingress{
		Summary: cluster.IngressSummary{Namespace: "shop", Name: "shop-ing"},
		Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{
			{Host: "a.example.com", Paths: []cluster.IngressPath{path("/", "web", 80), path("/api", "api", 8080)}},
			{Host: "b.example.com", Paths: []cluster.IngressPath{path("/admin", "admin", 9090)}},
		}},
	}
	merged := []string{"shop/admin", "shop/api", "shop/web"} // 旧版 Agent 按这个 Ingress 对象给两个域名配的
	NewRouteUpdater(r).syncSnapshot(context.Background(), "c1", &cluster.ClusterSnapshot{
		Routes:    []cluster.HostRoute{{Host: "a.example.com", Backends: merged}, {Host: "b.example.com", Backends: merged}},
		Ingresses: []cluster.Ingress{ing},
	})
	sameShapes(t, "a（Ingress 有 /）", mappingsOf(t, r, "a.example.com"), []mappingShape{
		{"a.example.com", "/", "shop-ing", "shop", "shop/web", "web", false, 80},
		{"a.example.com", "/api", "shop-ing", "shop", "shop/api", "api", false, 8080},
	})
	sameShapes(t, "b（Ingress 没有 /）", mappingsOf(t, r, "b.example.com"), []mappingShape{
		{"b.example.com", "/", "", "shop", "shop/admin", "admin", true, 0},
		{"b.example.com", "/admin", "shop-ing", "shop", "shop/admin", "admin", false, 9090},
	})
}
