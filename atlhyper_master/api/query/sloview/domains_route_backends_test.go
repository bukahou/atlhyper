package sloview

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model/cluster"
)

// snapshotStore 只给路由映射更新器一份集群快照
type snapshotStore struct {
	datahub.Store
	snap *cluster.ClusterSnapshot
}

func (s snapshotStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }

// routedSource 入口的路由映射取自更新器按快照写进库里的那些（表真实的唯一键）
type routedSource struct {
	*fakeSource
	routes database.SLORepository
}

func (s routedSource) GetSLOAllDomains(ctx context.Context, clusterID string) ([]string, error) {
	return s.routes.GetAllDomains(ctx, clusterID)
}

func (s routedSource) GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error) {
	rows, err := s.routes.GetRouteMappingsByDomain(ctx, clusterID, domain)
	if err != nil {
		return nil, err
	}
	out := make([]*model.SLORouteMapping, 0, len(rows))
	for _, m := range rows {
		out = append(out, &model.SLORouteMapping{Domain: m.Domain, PathPrefix: m.PathPrefix, IngressName: m.IngressName, Namespace: m.Namespace,
			TLS: m.TLS, ServiceKey: m.ServiceKey, ServiceName: m.ServiceName, ServicePort: m.ServicePort})
	}
	return out, nil
}

// routedDomain 快照里的路由按更新器写进库，入口的读数与 twoBackendDomain 同一份（shop/gateway 不出错、shop/checkout 一小时全错）
func routedDomain(t *testing.T, routes []cluster.HostRoute) routedSource {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	if err := persist.NewRouteUpdater(db.SLO).Sync(snapshotStore{snap: &cluster.ClusterSnapshot{Routes: routes}}, "c1"); err != nil {
		t.Fatal(err)
	}
	return routedSource{fakeSource: withAgentCoverage(twoBackendDomain(), nil).fakeSource, routes: db.SLO}
}

// HTTPRoute 一个域名转到两个后端：入口的后端两个都在、「应有 2 个」，一小时燃烧率按两个合起来算（200 / 1,000 ⇒ 20 倍），
// 与按路径分流的入口（TestBackendCoverage_AllBackendsPresent）同一个口径
func TestDomains_HTTPRouteTwoBackends(t *testing.T) {
	src := routedDomain(t, []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/checkout", "shop/gateway"}}})
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if len(d.Services) != 2 || d.Services[0].ServiceKey != "shop/checkout" || d.Services[1].ServiceKey != "shop/gateway" {
		t.Fatalf("入口的后端：%+v", d.Services)
	}
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 20 {
		t.Fatalf("一小时燃烧率按两个后端合起来：%+v（有 %v）", r, ok)
	}
	if c := d.TargetCoverage; c == nil || c.Included != 2 || c.Expected != 2 || c.Basis != model.SLOBasisAllBackends || c.Unattributed != 0 {
		t.Fatalf("目标窗口的后端纳入情况：%+v", c)
	}
}

// 对照：只有一个后端的 HTTPRoute 与原来一样（入口只有它、「应有 1 个」，另一个后端的请求数进「归不到域名」）
func TestDomains_HTTPRouteOneBackend(t *testing.T) {
	src := routedDomain(t, []cluster.HostRoute{{Host: "shop.example.com", Backends: []string{"shop/gateway"}}})
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if len(d.Services) != 1 || d.Services[0].ServiceKey != "shop/gateway" || len(d.Services[0].Paths) != 1 || d.Services[0].Paths[0] != "/" {
		t.Fatalf("入口的后端：%+v", d.Services)
	}
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 0 {
		t.Fatalf("一小时燃烧率只按 shop/gateway：%+v（有 %v）", r, ok)
	}
	if c := d.TargetCoverage; c == nil || c.Included != 1 || c.Expected != 1 || c.Unattributed != 1 {
		t.Fatalf("目标窗口的后端纳入情况：%+v", c)
	}
}
