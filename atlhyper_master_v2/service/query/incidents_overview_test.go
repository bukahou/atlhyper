package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

func TestIncidentsOverview(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	resolved := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	thisWeek := []*aiops.Incident{
		// 东京 11-30 08:00（UTC 11-29 23:00）：按东京算是 11-30
		{ID: "a", SubjectName: "checkout", Severity: "critical", State: aiops.StateIncident, StartedAt: time.Date(2026, 11, 29, 23, 0, 0, 0, time.UTC)},
		{ID: "b", SubjectName: "gateway", Severity: "medium", State: aiops.StateWarning, StartedAt: time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)},
		{ID: "c", SubjectName: "search", Severity: "low", State: aiops.StateStable, StartedAt: time.Date(2026, 11, 24, 3, 0, 0, 0, time.UTC), ResolvedAt: &resolved, DurationS: 600},
	}
	prevWeek := []*aiops.Incident{{ID: "p", Severity: "high", ResolvedAt: &resolved, DurationS: 900}}
	stats := &aiops.IncidentStats{TopRootCauses: []aiops.RootCauseCount{{EntityKey: "data/pod/inventory-db-0", Count: 3}, {EntityKey: "shop/service/gateway", Count: 2}}}
	// 进行中的另查、不限开始时间：10 天前开始还没结束的 old 也算，且开始得最早
	old := &aiops.Incident{ID: "old", SubjectName: "ledger", Severity: "high", State: aiops.StateIncident, StartedAt: time.Date(2026, 11, 20, 3, 0, 0, 0, time.UTC)}
	active := []*aiops.Incident{thisWeek[0], thisWeek[1], old}
	o := incidentsOverview(thisWeek, prevWeek, active, stats, weekStart, tokyo)
	if o.Active != 3 || o.ActiveFirst == nil || o.ActiveFirst.ID != "old" {
		t.Errorf("进行中三起（含 7 天前开始的），开始得最早的是 old：%d %+v", o.Active, o.ActiveFirst)
	}
	if o.Last7d != 3 || o.Last7dSevere != 1 {
		t.Errorf("7 天 / 严重：%d / %d", o.Last7d, o.Last7dSevere)
	}
	if o.MTTRSeconds == nil || *o.MTTRSeconds != 600 || o.MTTRPrevWeekSeconds == nil || *o.MTTRPrevWeekSeconds != 900 {
		t.Errorf("平均恢复：%v %v", o.MTTRSeconds, o.MTTRPrevWeekSeconds)
	}
	if o.Daily[0].Day != "2026-11-24" || o.Daily[0].Warning != 1 || o.Daily[6].Day != "2026-11-30" || o.Daily[6].Critical != 1 || o.Daily[2].Warning != 1 {
		t.Errorf("按东京的日历切天：%+v", o.Daily)
	}
	if len(o.Recurring) != 2 || o.Recurring[0].Name != "inventory-db-0" {
		t.Errorf("反复出现的：%+v", o.Recurring)
	}
	if empty := incidentsOverview(nil, nil, nil, nil, weekStart, tokyo); empty.MTTRSeconds != nil || empty.ActiveFirst != nil || empty.Recurring == nil || len(empty.Daily) != 7 {
		t.Errorf("没有事件时：平均恢复为 null，天数照样 7 个：%+v", empty)
	}
}
