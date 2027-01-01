package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 从外面打得开的确认：每个域名一条、按集群分开，又确认一次换成新的，能撤回
func TestProbeOutside(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	for _, row := range []database.ProbeOutside{
		{ClusterID: "c1", Host: "shop.example.com", ConfirmedBy: "alice", ConfirmedAt: at},
		{ClusterID: "c1", Host: "shop.example.com", ConfirmedBy: "bob", ConfirmedAt: at.Add(time.Hour)},
		{ClusterID: "c2", Host: "shop.example.com", ConfirmedBy: "carol", ConfirmedAt: at},
	} {
		if err := db.ProbeOutside.Save(ctx, &row); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ProbeOutside.List(ctx, "c1")
	if err != nil || len(got) != 1 || got["shop.example.com"].ConfirmedBy != "bob" || !got["shop.example.com"].ConfirmedAt.Equal(at.Add(time.Hour)) {
		t.Fatalf("%+v %v", got, err)
	}
	if err := db.ProbeOutside.Delete(ctx, "c1", "shop.example.com"); err != nil {
		t.Fatal(err)
	}
	mine, _ := db.ProbeOutside.List(ctx, "c1")
	others, _ := db.ProbeOutside.List(ctx, "c2")
	if len(mine) != 0 || len(others) != 1 {
		t.Errorf("撤回：%v，别的集群 %v", mine, others)
	}
}

// 第一次有回应的时刻与第一次打开成功的各记各的
func TestProbeAnswered_ApartFromOpened(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	if err := db.ProbeAnswered.Save(ctx, "c1", map[string]time.Time{"api.example.com": at}); err != nil {
		t.Fatal(err)
	}
	answered, err := db.ProbeAnswered.List(ctx, "c1")
	opened, _ := db.ProbeOpened.List(ctx, "c1")
	if err != nil || !answered["api.example.com"].Equal(at) || len(opened) != 0 {
		t.Errorf("有回应 %v、打开成功 %v，%v", answered, opened, err)
	}
}
