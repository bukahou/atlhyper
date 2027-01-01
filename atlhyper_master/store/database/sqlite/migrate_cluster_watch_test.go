package sqlite

import "testing"

// 已经在看的集群升级上来：登记的时刻与最早一条变更记录取早的；空库是空的，之后第一次收到快照才记
func TestMigrate_ClusterWatchStarted(t *testing.T) {
	t.Run("空库", func(t *testing.T) {
		db := openTestDB(t)
		if err := migrate(db); err != nil {
			t.Fatal(err)
		}
		if got := scalar(t, db, `SELECT COUNT(*) FROM cluster_watch_started`); got != "0" {
			t.Errorf("空库：%s", got)
		}
	})
	t.Run("上一版", func(t *testing.T) {
		db := openTestDBAt(t, 93)
		for _, q := range []string{
			`INSERT INTO clusters (cluster_id, name, created_at, updated_at) VALUES ('c1', 'a', '2026-01-10T00:00:00Z', '2026-01-10T00:00:00Z'), ('c2', 'b', '2026-01-11T00:00:00Z', '2026-01-11T00:00:00Z')`,
			`INSERT INTO change_events (id, cluster_id, at, kind, entity_key, detail, source) VALUES ('e1', 'c1', '2026-01-05T00:00:00Z', 'scale', 'shop/deployment/checkout', '{}', 'k8s'), ('e2', 'c3', '2026-01-06T00:00:00Z', 'scale', 'shop/deployment/checkout', '{}', 'k8s')`,
		} {
			if _, err := db.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		if err := migrate(db); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[string]string{"c1": "2026-01-05T00:00:00Z", "c2": "2026-01-11T00:00:00Z", "c3": "2026-01-06T00:00:00Z"} {
			if got := scalar(t, db, `SELECT started_at FROM cluster_watch_started WHERE cluster_id = ?`, id); got != want {
				t.Errorf("%s：%s，应为 %s", id, got, want)
			}
		}
	})
}
