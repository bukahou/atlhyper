package hourstats

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
)

// 机器与网址按整点各存一份；没有读数的整点不写空行
func TestHistory_StoresHoursWithReadings(t *testing.T) {
	w := newWorld(testNow.Add(-24*time.Hour), testNow, 4)
	// 断过一阵：中间六小时一份读数都没有
	start, gap := testNow.Truncate(time.Hour).Add(-20*time.Hour), testNow.Truncate(time.Hour).Add(-12*time.Hour)
	w.addHistory(start, gap)
	w.addHistory(gap.Add(6*time.Hour), testNow)
	db := openDB(t)
	fillAll(t, newService(t, db, w, testNow))

	for _, part := range []string{history.PartMachines, history.PartSites} {
		rows := hourRows(t, db, part)
		if len(rows) != 13 { // 20 小时减去断的 6 小时，减去最早的那一小时（见 TestHistory_FirstHourMayBeHalfGone）
			t.Errorf("%s 存了 %d 小时", part, len(rows))
		}
		for hour, r := range rows {
			if at := time.Unix(hour, 0).UTC(); !at.Before(gap) && at.Before(gap.Add(6*time.Hour)) || len(r.Payload) == 0 {
				t.Errorf("%s 没有读数的 %s 也存了一行", part, at)
			}
		}
	}
	hour := gap.Add(-time.Hour)
	machines := historyOf(t, hourRows(t, db, history.PartMachines)[hour.Unix()].Payload).Machines
	low := float64(hour.Hour())
	if len(machines) != 2 || machines[0].Node != "node-1" || machines[0].CPU != (history.Band{Lo: low, Avg: low + 2.5, Hi: low + 5, N: 6}) || machines[1].CPU.Hi != 2*(low+5) {
		t.Errorf("机器：%+v", machines)
	}
	sites := historyOf(t, hourRows(t, db, history.PartSites)[hour.Unix()].Payload).Sites
	if len(sites) != 1 || sites[0].Backend != "shop/web" || sites[0].Requests != 6*(10+int64(hour.Hour())) || sites[0].Errors != 6 {
		t.Errorf("网址：%+v", sites)
	}
	if len(hourRows(t, db, apm.HourPartServices)) == 0 {
		t.Error("服务的那一份没有存")
	}
}

// ClickHouse 里最早的那个整点可能已经过期了一半，数出来的个数看不出来：不存
func TestHistory_FirstHourMayBeHalfGone(t *testing.T) {
	w := newWorld(testNow.Add(-24*time.Hour), testNow, 4)
	w.addHistory(testNow.Add(-24*time.Hour), testNow)
	halfGone := testNow.Truncate(time.Hour).Add(-10 * time.Hour)
	w.expire(halfGone.Add(30 * time.Minute))
	db := openDB(t)
	s := newService(t, db, w, testNow)
	fillAll(t, s)
	s.now = func() time.Time { return testNow.Add(checkEvery) }
	fillAll(t, s)
	rows := hourRows(t, db, history.PartMachines)
	if _, stored := rows[halfGone.Unix()]; stored {
		t.Error("过期了一半的小时存下来了")
	}
	if _, stored := rows[halfGone.Add(time.Hour).Unix()]; !stored {
		t.Error("后一个小时是完整的，应存下")
	}
}

// 旧版 Station 只认链路与日志的：机器与网址那两类停下来隔一会儿再问，另外两类照旧；换成新版后把还有的几天补上
func TestHistory_OldStation(t *testing.T) {
	w := newWorld(testNow.Add(-3*24*time.Hour), testNow, 4)
	w.addHistory(testNow.Add(-3*24*time.Hour), testNow)
	w.refuseHistory = command.CodeInvalidParams
	db := openDB(t)
	now := testNow
	s := newService(t, db, w, testNow)
	s.now = func() time.Time { return now }
	fillAll(t, s)
	if n := strings.Count(names(w.take()), "query_metrics.hour_stats"); n != 1 {
		t.Errorf("旧版 Station 不认，十分钟里却问了 %d 次", n)
	}
	if isDirect(t, s, traces(command.TraceListServices)) {
		t.Error("链路那几份应照旧由各小时合")
	}
	w.refuseHistory = ""
	now = now.Add(unsupportedFor)
	fillAll(t, s)
	if got := len(hourRows(t, db, history.PartMachines)); got != 3*24-1 {
		t.Errorf("换成新版之后补了 %d 小时", got)
	}
}

// 机器与网址一直查不成时只有它们隔着重试，链路与日志不跟着等
func TestHistory_FailsAlone(t *testing.T) {
	w := newWorld(testNow.Add(-24*time.Hour), testNow, 4)
	w.addHistory(testNow.Add(-24*time.Hour), testNow)
	w.refuseHistory = command.CodeFailed
	now := testNow
	s := newService(t, openDB(t), w, testNow)
	s.now = func() time.Time { return now }
	fillAll(t, s)
	failing := s.fill.clusters["c1"].pauses[groupHistory]
	for range 5 { // 9:56 又没查成，下一次要等到 10:26
		now = failing.retryAt
		s.fillCluster(context.Background(), "c1")
	}
	w.take()
	now = testNow.Truncate(time.Hour).Add(time.Hour + settleDelay)
	if fillAll(t, s); !now.Before(failing.retryAt) || names(w.take()) != "query_logs.hour_stats query_traces.hour_stats" {
		t.Errorf("新的一小时没有照常备；机器与网址 %s 才再试", failing.retryAt)
	}
}
