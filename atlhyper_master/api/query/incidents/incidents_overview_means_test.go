package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 恢复的两个数：两段各 5 分钟、中间好了 50 分钟的一起 ⇒ 首次异常到最终回落 3,600 秒，几段相加 600 秒；
// 没复发过的一起两个数相同。平均：(3600+1200)/2 与 (600+1200)/2
func TestIncidentsOverview_SpanAndActiveMeans(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	start := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	recurred := &aiops.Incident{ID: "twice", Severity: "high", State: aiops.StateRecovery, StartedAt: start, DurationS: 3600, Recurrence: 1}
	recurred.ActiveSeconds, recurred.Episodes = 600, 2
	once := &aiops.Incident{ID: "once", Severity: "low", State: aiops.StateRecovery, StartedAt: start, DurationS: 1200}
	once.ActiveSeconds = 1200
	o := incidentsOverview([]*aiops.Incident{recurred, once}, []*aiops.Incident{recurred}, nil, nil, nil, weekStart, tokyo)
	if o.MTTRSeconds == nil || *o.MTTRSeconds != 2400 {
		t.Fatalf("首次异常到最终回落的平均：%v", o.MTTRSeconds)
	}
	if o.ActiveMeanSeconds == nil || *o.ActiveMeanSeconds != 900 {
		t.Fatalf("几段相加的平均：%v", o.ActiveMeanSeconds)
	}
	if o.ActiveMeanPrevWeekSeconds == nil || *o.ActiveMeanPrevWeekSeconds != 600 || *o.MTTRPrevWeekSeconds != 3600 {
		t.Fatalf("上一周：%v %v", o.ActiveMeanPrevWeekSeconds, o.MTTRPrevWeekSeconds)
	}
}

// 失联关闭的两个数都不算（单列几起）；只剩失联关闭的时两个数都是 null
func TestIncidentsOverview_LostNotInEitherMean(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	start := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	closedAt := start.Add(48 * time.Hour)
	lost := &aiops.Incident{ID: "lost", Severity: "high", State: aiops.StateStable, StartedAt: start, ResolvedAt: &closedAt,
		CloseReason: aiops.CloseReasonStale, DurationS: 40 * 3600}
	lost.ActiveSeconds = 40 * 3600
	ok := &aiops.Incident{ID: "ok", Severity: "low", State: aiops.StateRecovery, StartedAt: start, DurationS: 600}
	ok.ActiveSeconds = 600
	o := incidentsOverview([]*aiops.Incident{lost, ok}, []*aiops.Incident{lost}, nil, nil, nil, weekStart, tokyo)
	if o.MTTRSeconds == nil || *o.MTTRSeconds != 600 || o.ActiveMeanSeconds == nil || *o.ActiveMeanSeconds != 600 || o.MTTR.Lost != 1 {
		t.Fatalf("失联关闭的不进平均：%v %v %+v", o.MTTRSeconds, o.ActiveMeanSeconds, o.MTTR)
	}
	if o.MTTRPrevWeekSeconds != nil || o.ActiveMeanPrevWeekSeconds != nil || o.MTTRPrevWeek.Lost != 1 {
		t.Fatalf("上一周只有失联关闭的：%v %v %+v", o.MTTRPrevWeekSeconds, o.ActiveMeanPrevWeekSeconds, o.MTTRPrevWeek)
	}
}

// 正好在看的人那天零点开始的事件只进那一天（左闭右开）；同一批事件换个时区，切出来的天不同
func TestIncidentsOverview_DayBoundaries(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		zone  string
		daily [7]int
	}{
		// 东京：11-24 00:00 JST 正好是一周的起点 ⇒ 只进第 0 天；11-25 00:00 JST 正好零点 ⇒ 只进第 1 天；11-29 23:30 UTC 是东京 11-30 08:30 ⇒ 第 6 天
		{"Asia/Tokyo", [7]int{1, 1, 0, 0, 0, 0, 1}},
		// UTC：一周从 11-24 00:00 UTC 起；11-23 15:00 UTC 不在这一周；11-24 15:00 UTC 是第 0 天；11-29 23:30 UTC 是第 5 天
		{"UTC", [7]int{1, 0, 0, 0, 0, 1, 0}},
	}
	starts := []time.Time{
		time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC), // 东京 11-24 00:00
		time.Date(2026, 11, 24, 15, 0, 0, 0, time.UTC), // 东京 11-25 00:00
		time.Date(2026, 11, 29, 23, 30, 0, 0, time.UTC),
	}
	for _, c := range cases {
		loc, _ := time.LoadLocation(c.zone)
		today := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
		weekStart := today.AddDate(0, 0, -6)
		var thisWeek []*aiops.Incident
		for i, s := range starts {
			if !s.Before(weekStart) { // 查询层：started_at >= From
				thisWeek = append(thisWeek, &aiops.Incident{ID: string(rune('a' + i)), Severity: "low", State: aiops.StateIncident, StartedAt: s})
			}
		}
		o := incidentsOverview(thisWeek, nil, nil, nil, nil, weekStart, loc)
		var got [7]int
		for i, d := range o.Daily {
			got[i] = d.Warning + d.Critical
		}
		if got != c.daily || o.TZ != c.zone {
			t.Errorf("%s：%v（%s），want %v", c.zone, got, o.TZ, c.daily)
		}
	}
}
