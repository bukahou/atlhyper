package sqlite

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/schema"
)

// 第 71 版：处理人加 awaiting（转交后等对方接手）。第 70 版的已有处理人行（含改版前转交出去、对方还没点的）升级后都算已接手，
// 读出来与以前一样；新旧库都能记「等待接手」
func TestMigrate_IncidentOwnerAwaiting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	existing := openTestDB(t)
	p, err := goose.NewProvider(goose.DialectSQLite3, existing, schema.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 70); err != nil {
		t.Fatalf("迁到第 70 版: %v", err)
	}
	if _, err := existing.Exec(`INSERT INTO incident_owners (incident_id, user_id, name, claimed_at) VALUES ('inc-old', 7, 'bob', '2026-12-01T05:01:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 70 版升级: %v", err)
	}
	d := &incidentOwnerDialect{}
	q, args := d.Select("inc-old")
	old, err := d.ScanRow(existing.QueryRow(q, args...))
	if err != nil || old.Awaiting || old.UserID != 7 || old.ClaimedAt.Format("2006-01-02T15:04:05Z") != "2026-12-01T05:01:00Z" {
		t.Fatalf("旧行读出来与以前一样（已接手）：%+v %v", old, err)
	}
	fresh := openTestDB(t)
	if err := migrate(fresh); err != nil {
		t.Fatalf("空库: %v", err)
	}
	for label, conn := range map[string]*sql.DB{"第 70 版的已有库": existing, "空库": fresh} {
		q, args := d.Upsert(&database.IncidentOwner{IncidentID: "inc-new", UserID: 8, Name: "carol", ClaimedAt: old.ClaimedAt, Awaiting: true})
		if _, err := conn.Exec(q, args...); err != nil {
			t.Fatalf("%s：写等待接手: %v", label, err)
		}
		q, args = d.Select("inc-new")
		got, err := d.ScanRow(conn.QueryRow(q, args...))
		if err != nil || !got.Awaiting {
			t.Errorf("%s：等待接手读回：%+v %v", label, got, err)
		}
	}
}
