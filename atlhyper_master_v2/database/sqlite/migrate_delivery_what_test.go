package sqlite

import "testing"

// 第 106 版：送达记录加「出了什么事」，已有的记录为空串（标题照旧写）；空库也迁得上去；能退回第 105 版
func TestMigrate_DeliveryWhat_ExistingV105Database(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 105)
	if _, err := db.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, created_at, updated_at)
		VALUES ('b-1', 'incident:x', 't', 'firing', 'success', '2026-12-27T00:00:00Z', '2026-12-27T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	migrateTo(t, db, 106)
	if got := scalar(t, db, `SELECT what || '|' || alert_title FROM notify_deliveries WHERE batch_id = 'b-1'`); got != "|t" {
		t.Errorf("已有的送达记录：%q", got)
	}
	migrateDownTo(t, db, 105)
	if got := scalar(t, db, `SELECT alert_title FROM notify_deliveries WHERE batch_id = 'b-1'`); got != "t" {
		t.Errorf("退回之后：%q", got)
	}

	empty := openLatestTestDB(t)
	if _, err := empty.Exec(`INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, kind, status, what, created_at, updated_at)
		VALUES ('b-2', 'incident:y', 't', 'firing', 'success', '{}', '2026-12-27T00:00:00Z', '2026-12-27T00:00:00Z')`); err != nil {
		t.Errorf("新列应可写：%v", err)
	}
}
