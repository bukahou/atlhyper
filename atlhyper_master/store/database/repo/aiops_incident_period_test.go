package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 按开始时间切的周期左闭右开：正好落在分界上的事件只进后一个周期
func TestIncidentList_PeriodIsHalfOpen(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	boundary := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC) // 某个时区的周一零点
	for _, c := range []struct {
		id string
		at time.Time
	}{
		{"before", boundary.Add(-time.Second)},
		{"on", boundary},
		{"after", boundary.Add(time.Second)},
		{"prev-start", boundary.AddDate(0, 0, -7)},
	} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: c.id, ClusterID: "c1", State: "warning", Severity: "low",
			Subject: "shop/deployment/" + c.id, StartedAt: c.at, CreatedAt: c.at}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(opts database.AIOpsIncidentQueryOpts) map[string]bool {
		opts.ClusterID, opts.Limit = "c1", 100
		list, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		n, err := db.AIOpsIncident.Count(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		if n != len(list) {
			t.Errorf("数量 %d 与列表 %d 不一致", n, len(list))
		}
		out := map[string]bool{}
		for _, inc := range list {
			out[inc.ID] = true
		}
		return out
	}
	prev := ids(database.AIOpsIncidentQueryOpts{From: boundary.AddDate(0, 0, -7), To: boundary})
	this := ids(database.AIOpsIncidentQueryOpts{From: boundary, To: boundary.AddDate(0, 0, 7)})
	if prev["on"] || !this["on"] {
		t.Errorf("正好在分界上的只进后一周：上一周 %v，这一周 %v", prev, this)
	}
	// 对照：不在分界上的各进各的；上一周的起点算在上一周里
	if !prev["before"] || !prev["prev-start"] || this["before"] || !this["after"] || prev["after"] || len(prev) != 2 || len(this) != 2 {
		t.Errorf("上一周 %v，这一周 %v", prev, this)
	}
}
