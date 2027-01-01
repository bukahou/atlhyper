package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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
	// 并进源头的 child 不按归并视图数，但它比源头结束得晚：最后一起结束的时刻按它
	child := &aiops.Incident{ID: "child", State: aiops.StateRecovery, RootIncidentID: "c", StartedAt: time.Date(2026, 11, 24, 3, 5, 0, 0, time.UTC), DurationS: 1200}
	ended := []*aiops.Incident{thisWeek[2], prevWeek[0], child}
	o := incidentsOverview(thisWeek, prevWeek, active, ended, stats, weekStart, tokyo)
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
	if len(o.Recurring) != 2 || o.Recurring[0].Name != "inventory-db-0" || o.Recurring[0].Type != "pod" || o.Recurring[0].Namespace == "" {
		t.Errorf("反复出现的带类型与命名空间（同名的入口与工作负载分得开）：%+v", o.Recurring)
	}
	if querytest.Deref(o.LastResolvedAt) != "2026-11-24T03:25:00Z" {
		t.Errorf("最后一起结束的是并进源头的 child（03:05 + 20 分钟）：%s", querytest.Deref(o.LastResolvedAt))
	}
	if empty := incidentsOverview(nil, nil, nil, nil, nil, weekStart, tokyo); empty.MTTRSeconds != nil || empty.ActiveFirst != nil || empty.Recurring == nil || len(empty.Daily) != 7 {
		t.Errorf("没有事件时：平均恢复为 null，天数照样 7 个：%+v", empty)
	}
}

// 平均恢复时间：已经恢复的都算（已关闭的 + 恢复观察中的，量开始 → 进入恢复观察），还在异常中的不算；口径随数下发
func TestIncidentsOverview_RecoveryBasis(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	closedAt := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	start := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	thisWeek := []*aiops.Incident{
		{ID: "closed", Severity: "low", State: aiops.StateStable, StartedAt: start, ResolvedAt: &closedAt, DurationS: 600},
		{ID: "watching", Severity: "high", State: aiops.StateRecovery, StartedAt: start, DurationS: 3 * 3600},
		{ID: "live", Severity: "critical", State: aiops.StateIncident, StartedAt: start, DurationS: 5 * 3600},
		{ID: "warn", Severity: "medium", State: aiops.StateWarning, StartedAt: start, DurationS: 7200},
	}
	o := incidentsOverview(thisWeek, nil, nil, nil, nil, weekStart, tokyo)
	if o.MTTRSeconds == nil || *o.MTTRSeconds != (600+3*3600)/2 {
		t.Errorf("已关闭的 10 分钟 + 恢复观察中的 3 小时，平均 %v", o.MTTRSeconds)
	}
	want := model.RecoveryBasis{WindowDays: 7, Measure: model.RecoveryMeasureToRecovery, Closed: 1, Recovering: 1, Ongoing: 2}
	if o.MTTR != want {
		t.Errorf("口径：%+v", o.MTTR)
	}
	if o.MTTRPrevWeekSeconds != nil || o.MTTRPrevWeek.Closed+o.MTTRPrevWeek.Recovering != 0 || o.MTTRPrevWeek.WindowDays != 7 {
		t.Errorf("上一周没有：%v %+v", o.MTTRPrevWeekSeconds, o.MTTRPrevWeek)
	}
	if o.Last7dSevere != 2 || o.SevereFrom != "high" {
		t.Errorf("高及以上 2 起：%d %s", o.Last7dSevere, o.SevereFrom)
	}
}

// 「已经连续多久没事」从最后一起事件的异常结束算，不从观察期满关闭的时刻算
func TestLastResolved_UsesAnomalyEnd(t *testing.T) {
	start := time.Date(2026, 11, 28, 1, 0, 0, 0, time.UTC)
	closed := start.Add(48 * time.Hour)
	got := lastResolved([]*aiops.Incident{{State: aiops.StateStable, StartedAt: start, DurationS: 600, ResolvedAt: &closed}})
	if got == nil || *got != "2026-11-28T01:10:00Z" {
		t.Errorf("应是 01:10（开始 + 10 分钟），得到 %v", got)
	}
}

// 最近一起还在恢复观察期（异常已结束、观察期没满所以没有 ResolvedAt）：从它的异常结束算，不跳过它
func TestLastResolved_CountsRecovering(t *testing.T) {
	older := time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC)
	closed := older.Add(48 * time.Hour)
	recent := time.Date(2026, 11, 29, 11, 0, 0, 0, time.UTC)
	got := lastResolved([]*aiops.Incident{
		{State: aiops.StateRecovery, StartedAt: recent, DurationS: 600},
		{State: aiops.StateStable, StartedAt: older, DurationS: 600, ResolvedAt: &closed},
	})
	if got == nil || *got != "2026-11-29T11:10:00Z" {
		t.Errorf("观察期中的那起 11:10 结束，应从它算，得到 %v", querytest.Deref(got))
	}
	// 还在异常中的没有结束时刻，不算
	if got := lastResolved([]*aiops.Incident{{State: aiops.StateIncident, StartedAt: recent, DurationS: 600}}); got != nil {
		t.Errorf("进行中的事件不算结束：%v", *got)
	}
}
