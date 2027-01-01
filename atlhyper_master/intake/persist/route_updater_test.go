package persist

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// recordingSLORepo 只记下写入的路由映射（读回的就是写入的这些，不会删）
type recordingSLORepo struct {
	database.SLORepository
	mappings []*database.SLORouteMapping
}

func (r *recordingSLORepo) UpsertRouteMapping(_ context.Context, m *database.SLORouteMapping) error {
	r.mappings = append(r.mappings, m)
	return nil
}

func (r *recordingSLORepo) GetAllRouteMappings(context.Context, string) ([]*database.SLORouteMapping, error) {
	return r.mappings, nil
}

// 用 Gateway API HTTPRoute 的集群（没有 Ingress）：按快照里的路由认域名；
// 同一域名同一路径也有 Ingress 时由 Ingress 的那条（有路径、端口）顶替：路由的那条不写，Ingress 的在路由的之后写
func TestSyncSnapshot_RoutesThenIngresses(t *testing.T) {
	repo := &recordingSLORepo{}
	u := NewRouteUpdater(repo)
	snap := &cluster.ClusterSnapshot{
		Routes: []cluster.HostRoute{
			{Host: "shop.example.com", Backends: []string{"shop/web"}},
			{Host: "both.example.com", Backends: []string{"both/web"}},
		},
		Ingresses: []cluster.Ingress{{
			Summary: cluster.IngressSummary{Namespace: "both", Name: "both-ing"},
			Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "both.example.com", Paths: []cluster.IngressPath{{Path: "/",
				Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "web", PortNumber: 8080}}}}}}},
		}},
	}
	u.syncSnapshot(context.Background(), "c1", snap)
	if len(repo.mappings) != 2 {
		t.Fatalf("一条路由 + 一条 Ingress（被顶替的路由那条不写）：%d", len(repo.mappings))
	}
	shop := repo.mappings[0]
	if shop.Domain != "shop.example.com" || shop.ServiceKey != "shop/web" || shop.Namespace != "shop" || shop.ServiceName != "web" || shop.PathPrefix != "/" {
		t.Errorf("路由来的映射：%+v", shop)
	}
	if last := repo.mappings[1]; last.Domain != "both.example.com" || last.IngressName != "both-ing" || last.ServicePort != 8080 {
		t.Errorf("Ingress 的那条后写：%+v", last)
	}
}

// memorySLORepo 路由映射存在内存里（按集群 + 域名 + 路径 + 后端一条，与表的唯一键相同）
type memorySLORepo struct {
	database.SLORepository
	rows map[string]*database.SLORouteMapping
}

func (r *memorySLORepo) key(cluster, domain, path, serviceKey string) string {
	return cluster + "|" + domain + "|" + path + "|" + serviceKey
}

func (r *memorySLORepo) UpsertRouteMapping(_ context.Context, m *database.SLORouteMapping) error {
	r.rows[r.key(m.ClusterID, m.Domain, m.PathPrefix, m.ServiceKey)] = m
	return nil
}

func (r *memorySLORepo) GetAllRouteMappings(_ context.Context, clusterID string) ([]*database.SLORouteMapping, error) {
	var out []*database.SLORouteMapping
	for _, m := range r.rows {
		if m.ClusterID == clusterID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (r *memorySLORepo) DeleteRouteMapping(_ context.Context, clusterID, domain, pathPrefix, serviceKey string) error {
	delete(r.rows, r.key(clusterID, domain, pathPrefix, serviceKey))
	return nil
}

func (r *memorySLORepo) domains(clusterID string) map[string]bool {
	out := map[string]bool{}
	for _, m := range r.rows {
		if m.ClusterID == clusterID {
			out[m.Domain+m.PathPrefix] = true
		}
	}
	return out
}

// 从路由、Ingress 删掉的域名，下一次同步时从映射表里删掉；别的集群的不动；
// 本轮路由或 Ingress 没采到（沿用旧数据或留空）时不删
func TestSyncSnapshot_RemovesGoneDomains(t *testing.T) {
	repo := &memorySLORepo{rows: map[string]*database.SLORouteMapping{}}
	repo.rows[repo.key("c2", "other.example.com", "/", "")] = &database.SLORouteMapping{ClusterID: "c2", Domain: "other.example.com", PathPrefix: "/"}
	u := NewRouteUpdater(repo)
	ing := func(host, path string) cluster.Ingress {
		return cluster.Ingress{Summary: cluster.IngressSummary{Namespace: "shop", Name: "ing"},
			Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: host, Paths: []cluster.IngressPath{{Path: path,
				Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "web", PortNumber: 80}}}}}}}}
	}
	full := &cluster.ClusterSnapshot{
		Routes:    []cluster.HostRoute{{Host: "a.example.com", Backends: []string{"shop/web"}}, {Host: "b.example.com", Backends: []string{"shop/web"}}},
		Ingresses: []cluster.Ingress{ing("c.example.com", "/api"), ing("c.example.com", "/admin")},
	}
	u.syncSnapshot(context.Background(), "c1", full)
	if got := repo.domains("c1"); len(got) != 4 {
		t.Fatalf("第一次同步：%v", got)
	}

	// b 的路由删了、c 的 /admin 删了
	less := &cluster.ClusterSnapshot{
		Routes:    []cluster.HostRoute{{Host: "a.example.com", Backends: []string{"shop/web"}}},
		Ingresses: []cluster.Ingress{ing("c.example.com", "/api")},
	}
	u.syncSnapshot(context.Background(), "c1", less)
	got := repo.domains("c1")
	if len(got) != 2 || !got["a.example.com/"] || !got["c.example.com/api"] {
		t.Errorf("删掉的域名与路径要从映射表里去掉：%v", got)
	}
	if len(repo.domains("c2")) != 1 {
		t.Error("别的集群的映射不动")
	}

	// 本轮路由没采到：快照里的路由是空的，但不能据此删
	for _, kind := range []string{"routes", "ingresses"} {
		stale := &cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: kind, Unavailable: true}}}
		u.syncSnapshot(context.Background(), "c1", stale)
		if got := repo.domains("c1"); len(got) != 2 {
			t.Errorf("%s 没采到时不删：%v", kind, got)
		}
	}
}

// countingSLORepo 数写了几次
type countingSLORepo struct {
	*memorySLORepo
	writes int
}

func (r *countingSLORepo) UpsertRouteMapping(ctx context.Context, m *database.SLORouteMapping) error {
	r.writes++
	return r.memorySLORepo.UpsertRouteMapping(ctx, m)
}

// 每收一份快照同步一次，几秒一次：没变的不写，变了的只写那一条
func TestSyncSnapshot_WritesOnlyChanges(t *testing.T) {
	repo := &countingSLORepo{memorySLORepo: &memorySLORepo{rows: map[string]*database.SLORouteMapping{}}}
	u := NewRouteUpdater(repo)
	snap := func(port int32) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{
			Routes: []cluster.HostRoute{{Host: "a.example.com", Backends: []string{"shop/web", "shop/api"}}, {Host: "b.example.com", Backends: []string{"shop/web"}}},
			Ingresses: []cluster.Ingress{{Summary: cluster.IngressSummary{Namespace: "shop", Name: "ing"},
				Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "c.example.com", Paths: []cluster.IngressPath{{Path: "/",
					Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "web", PortNumber: port}}}}}}}}},
		}
	}
	for _, c := range []struct {
		name string
		port int32
		want int
	}{{"第一次全写", 80, 4}, {"没有变", 80, 0}, {"只有一条的端口变了", 81, 1}, {"又没有变", 81, 0}} {
		repo.writes = 0
		u.syncSnapshot(context.Background(), "c1", snap(c.port))
		if repo.writes != c.want {
			t.Errorf("%s：写了 %d 条，要 %d", c.name, repo.writes, c.want)
		}
	}
}
