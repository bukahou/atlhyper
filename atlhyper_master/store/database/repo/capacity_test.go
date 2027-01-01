package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestCapacityResult_RoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	repo := db.CapacityResult

	if got, err := repo.Get(ctx, "c1", "forecast", "pod_slots"); err != nil || got != nil {
		t.Fatalf("没有时 nil, nil：%+v %v", got, err)
	}
	for _, key := range []string{"volume:data:db", "pod_slots"} {
		if err := repo.Upsert(ctx, &database.CapacityResult{ClusterID: "c1", Kind: "forecast", Key: key, ComputedAt: at, ResultJSON: `{"v":1}`}); err != nil {
			t.Fatal(err)
		}
	}
	_ = repo.Upsert(ctx, &database.CapacityResult{ClusterID: "c2", Kind: "forecast", Key: "pod_slots", ComputedAt: at, ResultJSON: `{}`})
	if err := repo.Upsert(ctx, &database.CapacityResult{ClusterID: "c1", Kind: "forecast", Key: "pod_slots", ComputedAt: at.Add(time.Hour), ResultJSON: `{"v":2}`}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "c1", "forecast", "pod_slots")
	if err != nil || got.ResultJSON != `{"v":2}` || !got.ComputedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("同一键覆盖：%+v %v", got, err)
	}
	list, err := repo.List(ctx, "c1", "forecast")
	if err != nil || len(list) != 2 || list[0].Key != "pod_slots" {
		t.Fatalf("只列本集群这一种、按键排序：%+v %v", list, err)
	}
	if err := repo.Delete(ctx, "c1", "forecast", "volume:data:db"); err != nil {
		t.Fatal(err)
	}
	if list, _ := repo.List(ctx, "c1", "forecast"); len(list) != 1 {
		t.Errorf("删掉一项：%d", len(list))
	}
}
