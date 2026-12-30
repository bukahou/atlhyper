package repo_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

func TestIncidentList_Filters(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for i, inc := range []struct{ id, state, sev string }{
		{"a", "incident", "critical"}, // 进行中，有人认领
		{"b", "warning", "high"},      // 进行中，没人认领
		{"c", "recovery", "critical"}, // 已恢复，要复盘、没有记录 → 等复盘
		{"d", "stable", "medium"},     // 已恢复，默认不需要 → 不算
		{"e", "stable", "high"},       // 已恢复，已确认 → 不算
		{"f", "stable", "medium"},     // 已恢复，有稿等确认 → 等复盘
	} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: inc.id, ClusterID: "c1", State: inc.state, Severity: inc.sev,
			Subject: "ns/deployment/x", StartedAt: t0.Add(time.Duration(i) * time.Minute), CreatedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.IncidentOwners.Set(ctx, &database.IncidentOwner{IncidentID: "a", UserID: 1, Name: "王", ClaimedAt: t0}); err != nil {
		t.Fatal(err)
	}
	for id, st := range map[string]string{"e": "confirmed", "f": "draft"} {
		if err := db.Postmortems.Save(ctx, &database.IncidentPostmortem{IncidentID: id, ClusterID: "c1", Status: st, SectionsJSON: "{}", ItemsJSON: "[]", UpdatedAt: t0}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(opts database.AIOpsIncidentQueryOpts) []string {
		opts.ClusterID = "c1"
		list, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		n, err := db.AIOpsIncident.Count(ctx, opts)
		if err != nil || n != len(list) {
			t.Fatalf("个数与列表不一致：%d %d %v", n, len(list), err)
		}
		var out []string
		for _, inc := range list {
			out = append(out, inc.ID)
		}
		return out
	}
	check := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s：期望 %v，实际 %v", name, want, got)
			return
		}
		set := map[string]bool{}
		for _, g := range got {
			set[g] = true
		}
		for _, w := range want {
			if !set[w] {
				t.Errorf("%s：期望 %v，实际 %v", name, want, got)
				return
			}
		}
	}
	check("进行中", ids(database.AIOpsIncidentQueryOpts{Phase: "active"}), "a", "b")
	check("已恢复", ids(database.AIOpsIncidentQueryOpts{Phase: "resolved"}), "c", "d", "e", "f")
	check("没人认领", ids(database.AIOpsIncidentQueryOpts{Unowned: true}), "b")
	check("等复盘", ids(database.AIOpsIncidentQueryOpts{PostmortemPending: true, PostmortemPendingStatuses: []string{"none", "draft"},
		PostmortemRequiredSeverities: []string{"critical", "high"}}), "c", "f")
	check("等复盘（没给严重度）", ids(database.AIOpsIncidentQueryOpts{PostmortemPending: true, PostmortemPendingStatuses: []string{"none", "draft"}}), "f")
}

// 默认按最近一次出问题（最后一次复发，没复发过为开始时刻）排：早开始、今天刚复发的排在前面
func TestIncidentList_OrdersByLastActivity(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for _, inc := range []struct {
		id    string
		start time.Time
	}{{"old-recurred", t0}, {"mid", t0.Add(24 * time.Hour)}, {"new", t0.Add(48 * time.Hour)}} {
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: inc.id, ClusterID: "c1", State: "recovery", Severity: "high",
			Subject: "ns/service/" + inc.id, StartedAt: inc.start, CreatedAt: inc.start}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []struct {
		at   time.Time
		kind string
	}{{t0.Add(time.Hour), "recovery_started"}, {t0.Add(72 * time.Hour), "recurrence"}, {t0.Add(73 * time.Hour), "recovery_started"}} {
		if err := db.AIOpsIncident.AddTimeline(ctx, &database.AIOpsIncidentTimeline{IncidentID: "old-recurred", Timestamp: e.at, EventType: e.kind}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := db.AIOpsIncident.List(ctx, database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, inc := range list {
		got = append(got, inc.ID)
	}
	if len(got) != 3 || got[0] != "old-recurred" || got[1] != "new" || got[2] != "mid" {
		t.Errorf("最近复发的排第一，其余按开始时间：%v", got)
	}
}

// 事件页：还没好的在前，开了好几天的不被后来已经好了的压下去；翻页时也是这个顺序
func TestIncidentList_ActiveFirst(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for i, inc := range []struct{ id, state string }{{"open-old", "incident"}, {"done-old", "stable"}, {"open-new", "warning"}, {"watching", "recovery"}, {"done-new", "stable"}} {
		at := t0.Add(time.Duration(i) * 24 * time.Hour)
		if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: inc.id, ClusterID: "c1", State: inc.state, Severity: "high", Subject: "ns/service/" + inc.id, StartedAt: at, CreatedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	list := func(opts database.AIOpsIncidentQueryOpts) string {
		rows, err := db.AIOpsIncident.List(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		return strings.Join(ids, " ")
	}
	if got := list(database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: 10, ActiveFirst: true}); got != "open-new open-old done-new watching done-old" {
		t.Errorf("还没好的在前：%s", got)
	}
	if got := list(database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: 2, Offset: 1, ActiveFirst: true}); got != "open-old done-new" {
		t.Errorf("第二页接着：%s", got)
	}
	if got := list(database.AIOpsIncidentQueryOpts{ClusterID: "c1", Limit: 10}); got != "done-new watching open-new done-old open-old" {
		t.Errorf("没要时照旧按时间：%s", got)
	}
}
