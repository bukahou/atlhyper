package repo

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

func TestWorkloadImages_SaveReplacesAndRemoves(t *testing.T) {
	db := sqlitetest.Open(t)
	Init(db, sqlite.NewDialect())
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	save := func(rows []database.WorkloadImages, gone ...string) {
		t.Helper()
		if err := db.WorkloadImages.Save(t.Context(), "c1", rows, gone); err != nil {
			t.Fatal(err)
		}
	}
	// 写进哪个集群看参数，不看行里的
	save([]database.WorkloadImages{{ClusterID: "c2", EntityKey: "shop/StatefulSet/db", Images: "a", SeenAt: at}, {EntityKey: "shop/DaemonSet/log", Images: "x", SeenAt: at}})
	save([]database.WorkloadImages{{EntityKey: "shop/StatefulSet/db", Images: "b", SeenAt: at.Add(time.Hour)}}, "shop/DaemonSet/log", "shop/DaemonSet/none")

	got, err := db.WorkloadImages.ListByCluster(t.Context(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	want := database.WorkloadImages{ClusterID: "c1", EntityKey: "shop/StatefulSet/db", Images: "b", SeenAt: at.Add(time.Hour)}
	if len(got) != 1 || got[0] != want {
		t.Errorf("读回 %+v，应只有 %+v", got, want)
	}
	if other, err := db.WorkloadImages.ListByCluster(t.Context(), "c2"); err != nil || len(other) != 0 {
		t.Errorf("别的集群应为空：%+v %v", other, err)
	}

	if _, err := db.Conn.Exec(`UPDATE workload_images SET seen_at = 'yesterday'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.WorkloadImages.ListByCluster(t.Context(), "c1"); err == nil || !strings.Contains(err.Error(), "shop/StatefulSet/db") {
		t.Errorf("时刻读不出来时要报出是哪一行：%v", err)
	}
}
