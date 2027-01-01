package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 失联关闭的事件不算恢复：平均恢复时间与「最后恢复」都不含它
func TestIncidentsOverview_LostClosedNotRecovery(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	start := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	closedAt := start.Add(48 * time.Hour)
	// 失联关闭：一直在警告里，31 分钟后主体没有数据而关闭；库里的时长算到关闭时刻
	lostAt := time.Date(2026, 11, 26, 5, 31, 0, 0, time.UTC)
	lost := &aiops.Incident{ID: "lost", Severity: "medium", State: aiops.StateStable, StartedAt: lostAt.Add(-31 * time.Minute),
		ResolvedAt: &lostAt, CloseReason: aiops.CloseReasonStale, DurationS: 31 * 60}
	thisWeek := []*aiops.Incident{
		{ID: "closed", Severity: "low", State: aiops.StateStable, StartedAt: start, ResolvedAt: &closedAt, CloseReason: aiops.CloseReasonRecovered, DurationS: 600},
		{ID: "watching", Severity: "high", State: aiops.StateRecovery, StartedAt: start, DurationS: 3 * 3600},
		lost,
	}
	o := incidentsOverview(thisWeek, nil, nil, thisWeek, nil, weekStart, tokyo)
	if o.MTTRSeconds == nil || *o.MTTRSeconds != (600+3*3600)/2 {
		t.Errorf("平均恢复只算观察期满关闭的与恢复观察中的：%v", o.MTTRSeconds)
	}
	if o.MTTR.Closed != 1 || o.MTTR.Recovering != 1 || o.MTTR.Ongoing != 0 || o.MTTR.Lost != 1 {
		t.Errorf("口径：%+v", o.MTTR)
	}
	// 失联关闭的那起比另两起都结束得晚，但它不是恢复：最后恢复是恢复观察中那起的 04:00
	if querytest.Deref(o.LastResolvedAt) != "2026-11-25T04:00:00Z" {
		t.Errorf("最后恢复不含失联关闭的：%s", querytest.Deref(o.LastResolvedAt))
	}
	if o.Last7d != 3 {
		t.Errorf("最近 7 天的数照样含它：%d", o.Last7d)
	}

	// 只有失联关闭的：没有可算的恢复
	only := incidentsOverview([]*aiops.Incident{lost}, nil, nil, []*aiops.Incident{lost}, nil, weekStart, tokyo)
	if only.MTTRSeconds != nil || only.LastResolvedAt != nil || only.MTTR.Closed != 0 || only.MTTR.Lost != 1 {
		t.Errorf("只有失联关闭的：平均恢复与最后恢复都为空：%v %v %+v", only.MTTRSeconds, querytest.Deref(only.LastResolvedAt), only.MTTR)
	}
}

// 对照：关闭原因没有记下的旧数据（空串）照旧算观察期满关闭
func TestIncidentsOverview_LegacyCloseReasonStillRecovered(t *testing.T) {
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	weekStart := time.Date(2026, 11, 24, 0, 0, 0, 0, tokyo)
	start := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	closedAt := start.Add(48 * time.Hour)
	legacy := []*aiops.Incident{{ID: "old", Severity: "low", State: aiops.StateStable, StartedAt: start, ResolvedAt: &closedAt, DurationS: 900}}
	o := incidentsOverview(legacy, nil, nil, legacy, nil, weekStart, tokyo)
	if o.MTTRSeconds == nil || *o.MTTRSeconds != 900 || o.MTTR.Closed != 1 || o.MTTR.Lost != 0 || querytest.Deref(o.LastResolvedAt) != "2026-11-25T01:15:00Z" {
		t.Errorf("旧数据：%v %+v %s", o.MTTRSeconds, o.MTTR, querytest.Deref(o.LastResolvedAt))
	}
}

// 处理人一栏：没人认领、因失联关闭的不说「自己恢复的」；对照：观察期满关闭的照旧，有人认领的照旧
func TestWithOwners_LostClosedNotSelfRecovered(t *testing.T) {
	q := &AIOpsQuery{Owners: &fakeOwners{m: map[string]*database.IncidentOwner{"c": {IncidentID: "c", UserID: 1}}}}
	at := time.Date(2026, 12, 4, 14, 32, 0, 0, time.UTC)
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateStable, ResolvedAt: &at, CloseReason: aiops.CloseReasonStale},
		{ID: "b", State: aiops.StateStable, ResolvedAt: &at, CloseReason: aiops.CloseReasonRecovered},
		{ID: "c", State: aiops.StateStable, ResolvedAt: &at, CloseReason: aiops.CloseReasonStale},
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	want := []string{aiops.OwnerLostClosed, aiops.OwnerSelfRecovered, aiops.OwnerClaimed}
	for i, inc := range list {
		if inc.OwnerStatus != want[i] {
			t.Errorf("%s：%s，应为 %s", inc.ID, inc.OwnerStatus, want[i])
		}
	}
}
