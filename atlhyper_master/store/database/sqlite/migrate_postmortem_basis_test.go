package sqlite

import (
	"database/sql"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 第 87 版：复盘记草稿的依据与有没有人改过。第 86 版的稿：起草之后又保存过、或人从空白写的算改过，刚起草完的与没有稿的不算
func TestMigrate_PostmortemDraftBasis(t *testing.T) {
	t.Parallel()
	existing := openTestDBAt(t, 86)
	for _, r := range [][4]string{
		{"fresh", "draft", "2026-12-01T00:10:00Z", "2026-12-01T00:10:00Z"},
		{"touched", "draft", "2026-12-01T00:10:00Z", "2026-12-01T00:30:00Z"},
		{"human", "draft", "", "2026-12-01T00:30:00Z"},
		{"none", "none", "", "2026-12-01T00:30:00Z"},
	} {
		if _, err := existing.Exec(`INSERT INTO incident_postmortems (incident_id, cluster_id, status, drafted_at, updated_at) VALUES (?, 'c1', ?, ?, ?)`, r[0], r[1], r[2], r[3]); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate(existing); err != nil {
		t.Fatalf("从第 86 版升级: %v", err)
	}
	d := &postmortemDialect{}
	read := func(conn *sql.DB, id string) *database.IncidentPostmortem {
		t.Helper()
		q, args := d.Select(id)
		rows, err := conn.Query(q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		if !rows.Next() {
			t.Fatalf("没有 %s", id)
		}
		p, err := d.ScanRow(rows)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for id, edited := range map[string]bool{"fresh": false, "touched": true, "human": true, "none": false} {
		if p := read(existing, id); p.Edited != edited || p.DraftReportID != 0 || !p.DraftEvidenceAt.IsZero() {
			t.Errorf("%s：改过 = %v：%+v", id, edited, p)
		}
	}
	at := time.Date(2026, 12, 1, 0, 10, 0, 0, time.UTC)
	for label, conn := range map[string]*sql.DB{"第 86 版的已有库": existing, "空库": openLatestTestDB(t)} {
		for _, id := range []string{"new", "new"} { // 第二次走更新
			q, args := d.Upsert(&database.IncidentPostmortem{IncidentID: id, ClusterID: "c1", Status: "draft", SectionsJSON: "{}", ItemsJSON: "[]", DraftedAt: at,
				DraftEvidenceAt: at.Add(-time.Minute), DraftReportID: 42, Edited: true, UpdatedAt: at})
			if _, err := conn.Exec(q, args...); err != nil {
				t.Fatalf("%s：%v", label, err)
			}
		}
		if p := read(conn, "new"); !p.Edited || p.DraftReportID != 42 || !p.DraftEvidenceAt.Equal(at.Add(-time.Minute)) {
			t.Errorf("%s：写得进读得出：%+v", label, p)
		}
	}
}
