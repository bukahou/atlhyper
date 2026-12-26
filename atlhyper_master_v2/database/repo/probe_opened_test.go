package repo_test

import (
	"context"
	"testing"
	"time"
)

// 第一次打开成功的时刻：按集群分开；已经记过的只往更早改（晚的不覆盖）
func TestProbeOpened_KeepsEarliest(t *testing.T) {
	db := openNotifyTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	save := func(cluster string, openedAt time.Time) {
		t.Helper()
		if err := db.ProbeOpened.Save(ctx, cluster, map[string]time.Time{"shop.example.com": openedAt}); err != nil {
			t.Fatal(err)
		}
	}
	read := func(cluster string) map[string]time.Time {
		t.Helper()
		got, err := db.ProbeOpened.List(ctx, cluster)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read("c1"); got == nil || len(got) != 0 {
		t.Fatalf("没记过：%v", got)
	}
	save("c1", at)
	save("c1", at.Add(time.Hour))
	if got := read("c1"); len(got) != 1 || !got["shop.example.com"].Equal(at) {
		t.Errorf("晚的不覆盖：%v", got)
	}
	save("c1", at.Add(-time.Hour))
	save("c2", at)
	if got := read("c1"); !got["shop.example.com"].Equal(at.Add(-time.Hour)) {
		t.Errorf("更早的要改：%v", got)
	}
	if got := read("c2"); !got["shop.example.com"].Equal(at) {
		t.Errorf("按集群分开：%v", got)
	}
}
