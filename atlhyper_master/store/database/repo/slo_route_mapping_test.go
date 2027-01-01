package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 删一条路由映射按集群 + 域名 + 路径 + 后端（表的唯一键）：同一域名的别的路径、同一路径的别的后端、别的集群不动
func TestSLORouteMapping_DeleteByDomainAndPath(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now()
	for _, m := range []database.SLORouteMapping{
		{ClusterID: "c1", Domain: "shop.example.com", PathPrefix: "/api", ServiceKey: "shop/api"},
		{ClusterID: "c1", Domain: "shop.example.com", PathPrefix: "/admin", ServiceKey: "shop/admin"},
		{ClusterID: "c1", Domain: "shop.example.com", PathPrefix: "/api", ServiceKey: "shop/api-canary"},
		{ClusterID: "c2", Domain: "shop.example.com", PathPrefix: "/api", ServiceKey: "shop/api"},
	} {
		m.CreatedAt, m.UpdatedAt = now, now
		if err := db.SLO.UpsertRouteMapping(ctx, &m); err != nil {
			t.Fatal(err)
		}
	}
	for _, del := range [][2]string{{"/admin", "shop/admin"}, {"/api", "shop/api-canary"}} {
		if err := db.SLO.DeleteRouteMapping(ctx, "c1", "shop.example.com", del[0], del[1]); err != nil {
			t.Fatal(err)
		}
	}
	c1, err := db.SLO.GetAllRouteMappings(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(c1) != 1 || c1[0].PathPrefix != "/api" || c1[0].ServiceKey != "shop/api" {
		t.Errorf("c1 剩下：%+v", c1)
	}
	if c2, _ := db.SLO.GetAllRouteMappings(ctx, "c2"); len(c2) != 1 {
		t.Errorf("别的集群不动：%+v", c2)
	}
}
