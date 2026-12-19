package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

func routeRows(t *testing.T, conn *sql.DB, clusterID, domain string) []*database.SLORouteMapping {
	t.Helper()
	d := &sloDialect{}
	q, args := d.SelectRouteMappingsByDomain(clusterID, domain)
	rows, err := conn.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []*database.SLORouteMapping
	for rows.Next() {
		m, err := d.ScanRouteMapping(rows)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// 第 78 版：路由映射按（集群，域名，路径，后端）唯一，同一域名同一路径可以有几个后端。
// 第 77 版的已有库（一条路由来的 /、一条 Ingress 来的 /api）升级后原样读回（编号、各字段都不变）；
// 新旧库都能在同一路径再写一个后端、同一个后端再写一次是更新、按后端删一条不动同路径的另一个
func TestMigrate_RouteMappingPerBackend(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 77); err != nil {
		t.Fatalf("迁到第 77 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO slo_route_mapping (id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at)
		VALUES (7, 'c1', 'shop.example.com', '/', '', 'shop', 1, 'shop/checkout', 'checkout', 0, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z'),
		       (9, 'c1', 'shop.example.com', '/api', 'shop-ing', 'shop', 0, 'shop/api', 'api', 8080, '2026-12-01T00:00:00Z', '2026-12-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	before := routeRows(t, existing, "c1", "shop.example.com")
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 77 版升级: %v", err)
	}
	after := routeRows(t, existing, "c1", "shop.example.com")
	if len(after) != len(before) {
		t.Fatalf("升级后的行数：%d，升级前 %d", len(after), len(before))
	}
	for i := range before {
		if *after[i] != *before[i] {
			t.Errorf("第 %d 行升级后变了：%+v，升级前 %+v", i, after[i], before[i])
		}
	}

	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	d := &sloDialect{}
	now := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	gateway := &database.SLORouteMapping{ClusterID: "c1", Domain: "shop.example.com", PathPrefix: "/", Namespace: "shop", TLS: true,
		ServiceKey: "shop/gateway", ServiceName: "gateway", CreatedAt: now, UpdatedAt: now}
	for label, conn := range map[string]*sql.DB{"第 77 版的已有库": existing, "空库": fresh} {
		base := len(routeRows(t, conn, "c1", "shop.example.com"))
		for range 2 { // 第二次是同一行的更新
			q, args := d.UpsertRouteMapping(gateway)
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatalf("%s：同一路径再写一个后端: %v", label, err)
			}
		}
		if got := routeRows(t, conn, "c1", "shop.example.com"); len(got) != base+1 {
			t.Fatalf("%s：写两次同一个后端只多一行：%d → %d", label, base, len(got))
		}
		q, args := d.DeleteRouteMapping("c1", "shop.example.com", "/", "shop/gateway")
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：按后端删: %v", label, err)
		}
		got := routeRows(t, conn, "c1", "shop.example.com")
		if len(got) != base {
			t.Fatalf("%s：删掉 shop/gateway 之后：%+v", label, got)
		}
		for _, m := range got {
			if m.ServiceKey == "shop/gateway" {
				t.Errorf("%s：shop/gateway 没删掉", label)
			}
		}
	}
	if got := routeRows(t, existing, "c1", "shop.example.com"); got[0].ServiceKey != "shop/checkout" || got[0].ID != 7 {
		t.Errorf("同一路径的另一个后端不动：%+v", got[0])
	}
}

// 第 78 版退回第 77 版：同一域名同一路径的几个后端只留排序后的第一个（与第 77 版的代码对 HTTPRoute 域名写的那一条相同）
func TestMigrate_RouteMappingPerBackend_Down(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 78); err != nil {
		t.Fatalf("迁到第 78 版: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO slo_route_mapping (cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at)
		VALUES ('c1', 'shop.example.com', '/', '', 'shop', 1, 'shop/gateway', 'gateway', 0, '2026-12-19T00:00:00Z', '2026-12-19T00:00:00Z'),
		       ('c1', 'shop.example.com', '/', '', 'shop', 1, 'shop/checkout', 'checkout', 0, '2026-12-19T00:00:00Z', '2026-12-19T00:00:00Z'),
		       ('c1', 'shop.example.com', '/api', 'shop-ing', 'shop', 0, 'shop/api', 'api', 8080, '2026-12-19T00:00:00Z', '2026-12-19T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 77); err != nil {
		t.Fatalf("退回第 77 版: %v", err)
	}
	got := routeRows(t, db, "c1", "shop.example.com")
	if len(got) != 2 || got[0].PathPrefix != "/" || got[0].ServiceKey != "shop/checkout" || got[1].ServiceKey != "shop/api" || got[1].ServicePort != 8080 {
		t.Fatalf("退回后：%+v", got)
	}
}
