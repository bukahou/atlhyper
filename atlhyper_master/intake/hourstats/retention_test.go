package hourstats

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
)

// purgeAll 每小时的清理那一步
func purgeAll(t testing.TB, s *Service, now time.Time) {
	t.Helper()
	for _, r := range s.Retentions() {
		if _, err := r.Purge(context.Background(), now.Add(-r.Keep)); err != nil {
			t.Fatalf("%s：%v", r.Name, err)
		}
	}
}

// 服务、机器、网址按小时留 90 天，接口、调用、日志照旧一个月；都多留一天
func TestRetentions_Hours(t *testing.T) {
	db := openDB(t)
	parts := []string{apm.HourPartServices, history.PartMachines, history.PartSites, apm.HourPartOperations, apm.HourPartCalls, partLogs}
	var rows []database.HourStatsRow
	for _, part := range parts {
		for _, days := range []int{1, 30, 32, 90, 92} {
			rows = append(rows, rowOf("c1", part, testNow.Truncate(time.Hour).Unix()-int64(days)*86400, 5, nil, testNow))
		}
	}
	if err := db.HourStats.Save(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	s := newService(t, db, &world{}, testNow)
	purgeAll(t, s, testNow)
	for i, part := range parts {
		want := 4 // 1、30、32、90 天前的
		if i >= 3 {
			want = 2
		}
		if got := len(hourRows(t, db, part)); got != want || len(s.index["c1"][part]) != want {
			t.Errorf("%s 库里剩 %d 行、目录里 %d 行，应为 %d", part, got, len(s.index["c1"][part]), want)
		}
	}
}
