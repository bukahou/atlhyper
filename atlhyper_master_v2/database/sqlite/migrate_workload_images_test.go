package sqlite

import "testing"

// 第 107 版：各 StatefulSet / DaemonSet 上次见到的镜像。上一版本的已有库升级后是空表；空库可写，同一个对象只有一行；能退回第 106 版
func TestMigrate_WorkloadImages_ExistingV106Database(t *testing.T) {
	t.Parallel()
	db := openTestDBAt(t, 106)
	migrateTo(t, db, 107)
	if got := scalar(t, db, `SELECT COUNT(*) FROM workload_images`); got != "0" {
		t.Errorf("升级后是空表：%q", got)
	}
	migrateDownTo(t, db, 106)
	if got := scalar(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE name = 'workload_images'`); got != "0" {
		t.Errorf("退回之后还在：%q", got)
	}

	empty := openLatestTestDB(t)
	const insert = `INSERT INTO workload_images (cluster_id, entity_key, images, seen_at) VALUES ('c1', 'watch/statefulset/station', '{}', '2026-12-27T00:00:00Z')`
	if _, err := empty.Exec(insert); err != nil {
		t.Fatalf("新表应可写：%v", err)
	}
	if _, err := empty.Exec(insert); err == nil {
		t.Error("同一个对象只有一行")
	}
}
