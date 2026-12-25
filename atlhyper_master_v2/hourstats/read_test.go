package hourstats

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

// 直接读一个小时：备好的给出各服务的请求数与日志条数，与造的数据一条条数出来的相同；没备好的说没有；没有数据的小时是空的，不是没有
func TestServicesHour(t *testing.T) {
	ctx := context.Background()
	w := newWorld(testNow.Add(-20*time.Hour), testNow, 6)
	db := openDB(t)
	s := newService(t, db, w, testNow)
	if h, err := s.ServicesHour(ctx, "c1", testNow.Add(-3*time.Hour)); h != nil || err != nil {
		t.Fatalf("还没备：%+v %v", h, err)
	}
	fillAll(t, s)
	hour := testNow.Add(-3 * time.Hour).Truncate(time.Hour)
	want, wantLogs := int64(0), int64(0)
	for _, f := range w.spans {
		if !f.client && hourOf(f.at) == hour.Unix() {
			want++
		}
	}
	for _, r := range w.logHours(hourParamsOf(hour)).Levels {
		wantLogs += r.Count
	}
	again := newService(t, db, w, testNow) // 主控重启之后照样读得到
	h, err := again.ServicesHour(ctx, "c1", hour.Add(25*time.Minute))
	if err != nil || h == nil || !h.LogsStored {
		t.Fatalf("备好的小时：%+v %v", h, err)
	}
	got, gotLogs := int64(0), int64(0)
	for _, r := range h.Services {
		got += r.Count
	}
	for _, r := range h.Logs {
		gotLogs += r.Count
	}
	if want == 0 || wantLogs == 0 || got != want || gotLogs != wantLogs {
		t.Errorf("请求 %d（应是 %d），日志 %d（应是 %d）", got, want, gotLogs, wantLogs)
	}
	rows, ok, err := again.OperationsHour(ctx, "c1", hour.Add(25*time.Minute))
	operations := map[string]bool{}
	got = 0
	for _, r := range rows {
		got += r.Count
		operations[r.Namespace+"/"+r.Service+"@"+r.Environment+" "+r.Operation] = true
	}
	if err != nil || !ok || got != want || len(operations) != len(rows) || len(rows) < len(h.Services) {
		t.Errorf("各接口：%d 行、一共 %d 个请求（应是 %d），%v %v", len(rows), got, want, ok, err)
	}
	if rows, ok, err := s.OperationsHour(ctx, "c1", testNow); rows != nil || ok || err != nil {
		t.Errorf("还没过去的小时，各接口：%v %v %v", rows, ok, err)
	}
	if h, err := s.ServicesHour(ctx, "c1", testNow.Add(-30*time.Hour)); err != nil || h == nil || len(h.Services) != 0 || !h.LogsStored {
		t.Errorf("没有数据的小时应是空的：%+v %v", h, err)
	}
	if h, err := s.ServicesHour(ctx, "c1", testNow); h != nil || err != nil {
		t.Errorf("还没过去的小时：%+v %v", h, err)
	}
}

// hourParamsOf 只要这一个小时的日志
func hourParamsOf(hour time.Time) command.HourStatsParams {
	return command.HourStatsParams{Parts: []string{logmodel.HourPartLevels}, Ranges: []command.HourRange{{From: hour, To: hour.Add(time.Hour)}}}
}
