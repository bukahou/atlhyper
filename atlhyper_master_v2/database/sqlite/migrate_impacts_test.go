package sqlite

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 64 版：被连带对象与取到过的证据类别两张新表。空库与第 63 版的已有库各迁一遍，之后：
// 同一个对象多次写只有一行（首次与经哪条路不变，最近、失败次数、峰值取大，峰值为空不覆盖）；证据类别重复记只留第一次；
// 只列进行中事件的；事件删掉时一起删
func TestMigrate_IncidentImpacts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	empty := openTestDB(t)
	if err := migrate(empty); err != nil {
		t.Fatalf("空库 migrate: %v", err)
	}
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 63); err != nil {
		t.Fatalf("迁到第 63 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
		VALUES ('inc-old', 'c1', 'stable', 'high', 'shop/deployment/checkout', 'shop/pod/checkout-1', 0.8, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'detected')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("第 63 版的已有库 migrate: %v", err)
	}
	for name, db := range map[string]*sql.DB{"空库": empty, "第63版的已有库": existing} {
		t.Run(name, func(t *testing.T) { checkImpactTables(t, db) })
	}
}

func checkImpactTables(t *testing.T, db *sql.DB) {
	db.SetMaxOpenConns(1)
	execAll(t, db, `PRAGMA foreign_keys = ON`,
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-co', 'c1', 'incident', 'high', 'shop/deployment/checkout', 'shop/pod/checkout-7d-a', 0.8, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'detected')`,
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-done', 'c1', 'recovery', 'high', 'shop/deployment/catalog', 'shop/pod/catalog-1', 0.8, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'detected')`)
	d := &aIOpsIncidentDialect{}
	t0 := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	pct := func(v float64) *float64 { return &v }
	upsert := func(row database.AIOpsIncidentImpact) {
		q, args := d.UpsertImpact(&row, 200)
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	gw := database.AIOpsIncidentImpact{IncidentID: "inc-co", ClusterID: "c1", EntityKey: "shop/service/gateway", Kind: "service",
		Via: "shop/service/checkout", Edge: "calls", Source: "caller_edge", FirstSeen: t0, LastSeen: t0, FailedCalls: 27, PeakErrorPct: pct(4.4)}
	upsert(gw)
	later := gw
	later.Via, later.FirstSeen, later.LastSeen, later.FailedCalls, later.PeakErrorPct = "shop/service/other", t0.Add(time.Minute), t0.Add(time.Minute), 5, pct(1.0)
	upsert(later)
	noPeak := gw
	noPeak.FirstSeen, noPeak.LastSeen, noPeak.PeakErrorPct = t0.Add(30*time.Second), t0.Add(30*time.Second), nil
	upsert(noPeak)
	upsert(database.AIOpsIncidentImpact{IncidentID: "inc-done", ClusterID: "c1", EntityKey: "shop/service/web", Kind: "service",
		Via: "shop/service/catalog", Edge: "calls", Source: "caller_edge", FirstSeen: t0, LastSeen: t0, FailedCalls: 9, PeakErrorPct: pct(2)})

	q, args := d.SelectImpacts("inc-co")
	rows := scanImpacts(t, db, d, q, args)
	if len(rows) != 1 {
		t.Fatalf("同一个对象只有一行：%d", len(rows))
	}
	r := rows[0]
	if r.Via != "shop/service/checkout" || !r.FirstSeen.Equal(t0) || !r.LastSeen.Equal(t0.Add(time.Minute)) || r.FailedCalls != 27 ||
		r.PeakErrorPct == nil || *r.PeakErrorPct != 4.4 {
		t.Errorf("合并后的一行 = %+v (peak %v)", *r, r.PeakErrorPct)
	}
	q, args = d.SelectActiveImpacts("c1")
	if active := scanImpacts(t, db, d, q, args); len(active) != 1 || active[0].IncidentID != "inc-co" {
		t.Errorf("只列进行中事件的：%+v", active)
	}
	for _, at := range []time.Time{t0, t0.Add(time.Minute)} {
		q, args = d.MarkImpactChecked("inc-co", "caller_edge", at)
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	if got := scalar(t, db, `SELECT COUNT(*) || ',' || MIN(checked_at) FROM aiops_incident_impact_checks WHERE incident_id = 'inc-co'`); got != "1,2026-01-01T00:00:10Z" {
		t.Errorf("证据类别重复记只留第一次：%s", got)
	}
	execAll(t, db, `DELETE FROM aiops_incidents WHERE id = 'inc-co'`)
	if got := scalar(t, db, `SELECT (SELECT COUNT(*) FROM aiops_incident_impacts WHERE incident_id = 'inc-co') + (SELECT COUNT(*) FROM aiops_incident_impact_checks)`); got != "0" {
		t.Errorf("事件删掉时被连带对象与证据类别一起删：剩 %s", got)
	}
}

func scanImpacts(t *testing.T, db *sql.DB, d *aIOpsIncidentDialect, q string, args []any) []*database.AIOpsIncidentImpact {
	t.Helper()
	rs, err := db.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	var out []*database.AIOpsIncidentImpact
	for rs.Next() {
		r, err := d.ScanImpact(rs)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}
