package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"

	"github.com/pressly/goose/v3"
)

// 第 65 版：事件成员的 K8s 事件。空库与第 64 版的已有库（带一起旧事件、一行被连带对象）各迁一遍，之后：
// 同一条（对象、原因、文字哈希）多次写只有一行（首次取早、最近与次数取大、不相加）；到上限后新的不插入、已有的照常更新；
// 按最近一次倒序读；旧事件没有任何行；事件删掉时一起删。被连带对象到上限后新的也不插入（影响 0 行）
func TestMigrate_IncidentK8sEvents(t *testing.T) {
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
	if _, err := p.UpTo(ctx, 64); err != nil {
		t.Fatalf("迁到第 64 版: %v", err)
	}
	execAll(t, existing,
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-old', 'c1', 'stable', 'high', 'shop/deployment/checkout', 'shop/pod/checkout-1', 0.8, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', 'detected')`,
		`INSERT INTO aiops_incident_impacts (incident_id, entity_key, cluster_id, kind, source, first_seen, last_seen)
			VALUES ('inc-old', 'shop/service/gateway', 'c1', 'service', 'caller_edge', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`)
	if err := migrate(existing); err != nil {
		t.Fatalf("第 64 版的已有库 migrate: %v", err)
	}
	for name, db := range map[string]*sql.DB{"空库": empty, "第64版的已有库": existing} {
		t.Run(name, func(t *testing.T) { checkK8sEventTable(t, db) })
	}
	var old int
	if err := existing.QueryRow(`SELECT COUNT(*) FROM aiops_incident_k8s_events WHERE incident_id = 'inc-old'`).Scan(&old); err != nil || old != 0 {
		t.Errorf("旧事件没有记下的 K8s 事件：%d %v", old, err)
	}
}

func checkK8sEventTable(t *testing.T, db *sql.DB) {
	db.SetMaxOpenConns(1)
	execAll(t, db, `PRAGMA foreign_keys = ON`,
		`INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, created_at, source)
			VALUES ('inc-co', 'c1', 'incident', 'high', 'shop/deployment/checkout', 'shop/pod/checkout-7d-a', 0.8, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', 'detected')`)
	d := &aIOpsIncidentDialect{}
	t0 := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	upsert := func(ev database.AIOpsIncidentK8sEvent, limit int) int64 {
		q, args := d.UpsertK8sEvent(&ev, limit)
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := res.RowsAffected()
		return n
	}
	pull := database.AIOpsIncidentK8sEvent{IncidentID: "inc-co", InvolvedKind: "Pod", Namespace: "shop", Name: "checkout-7d-a", Type: "Normal",
		Reason: "Pulling", Message: "Pulling image", MessageHash: "h1", FirstAt: t0, LastAt: t0.Add(time.Minute), Count: 6}
	upsert(pull, 3)
	again := pull
	again.FirstAt, again.LastAt, again.Count = t0.Add(-time.Minute), t0.Add(30*time.Second), 4
	upsert(again, 3)
	kill := pull
	kill.Reason, kill.Message, kill.MessageHash, kill.Count, kill.LastAt = "Killing", "Stopping container app", "h2", 5, t0.Add(2*time.Minute)
	upsert(kill, 3)
	node := database.AIOpsIncidentK8sEvent{IncidentID: "inc-co", InvolvedKind: "Node", Name: "node-a", Type: "Normal", Reason: "Rebooted",
		MessageHash: "h3", FirstAt: t0, LastAt: t0, Count: 1}
	upsert(node, 3)
	extra := node
	extra.Name = "node-b"
	if n := upsert(extra, 3); n != 0 {
		t.Errorf("到上限（3 行）后新的不插入：影响 %d 行", n)
	}
	kill.Count = 7
	if n := upsert(kill, 3); n != 1 {
		t.Errorf("到上限后已有的照常更新：影响 %d 行", n)
	}

	q, args := d.SelectK8sEvents("inc-co")
	rows, err := db.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		ev, err := d.ScanK8sEvent(rows)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s/%s %s ×%d %s~%s", ev.InvolvedKind, ev.Name, ev.Reason, ev.Count, ev.FirstAt.Format("15:04:05"), ev.LastAt.Format("15:04:05")))
	}
	rows.Close()
	want := []string{"Pod/checkout-7d-a Killing ×7 00:00:10~00:02:10", "Pod/checkout-7d-a Pulling ×6 23:59:10~00:01:10", "Node/node-a Rebooted ×1 00:00:10~00:00:10"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("按最近倒序、同一条一行（首次取早、最近与次数取大）：\n got %v\nwant %v", got, want)
	}

	// 被连带对象的上限：已有 1 个、上限 1 时新的影响 0 行，已有的照常更新
	gw := database.AIOpsIncidentImpact{IncidentID: "inc-co", ClusterID: "c1", EntityKey: "shop/service/gateway", Kind: "service", Source: "caller_edge", FirstSeen: t0, LastSeen: t0, FailedCalls: 6}
	affected := func(row database.AIOpsIncidentImpact) int64 {
		q, args := d.UpsertImpact(&row, 1)
		res, err := db.Exec(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := res.RowsAffected()
		return n
	}
	affected(gw)
	other := gw
	other.EntityKey = "shop/service/web"
	if n := affected(other); n != 0 {
		t.Errorf("被连带对象到上限后新的不插入：影响 %d 行", n)
	}
	gw.FailedCalls = 9
	if n := affected(gw); n != 1 {
		t.Errorf("被连带对象到上限后已有的照常更新：影响 %d 行", n)
	}

	execAll(t, db, `DELETE FROM aiops_incidents WHERE id = 'inc-co'`)
	var left int
	if err := db.QueryRow(`SELECT COUNT(*) FROM aiops_incident_k8s_events WHERE incident_id = 'inc-co'`).Scan(&left); err != nil || left != 0 {
		t.Errorf("事件删掉时一起删：剩 %d %v", left, err)
	}
}
