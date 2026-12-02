package slo

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/model_v3/cluster"
)

// recordingSLORepo 只记下写入的路由映射（其余方法不会被调用）
type recordingSLORepo struct {
	database.SLORepository
	mappings []*database.SLORouteMapping
}

func (r *recordingSLORepo) UpsertRouteMapping(_ context.Context, m *database.SLORouteMapping) error {
	r.mappings = append(r.mappings, m)
	return nil
}

// 用 Gateway API HTTPRoute 的集群（没有 Ingress）：按快照里的路由认域名；
// 同一域名也有 Ingress 时，Ingress 的那条（有路径、端口）后写、覆盖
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
	if len(repo.mappings) != 3 {
		t.Fatalf("两条路由 + 一条 Ingress：%d", len(repo.mappings))
	}
	shop := repo.mappings[0]
	if shop.Domain != "shop.example.com" || shop.ServiceKey != "shop/web" || shop.Namespace != "shop" || shop.ServiceName != "web" || shop.PathPrefix != "/" {
		t.Errorf("路由来的映射：%+v", shop)
	}
	if last := repo.mappings[2]; last.Domain != "both.example.com" || last.IngressName != "both-ing" || last.ServicePort != 8080 {
		t.Errorf("Ingress 的那条后写：%+v", last)
	}
}
