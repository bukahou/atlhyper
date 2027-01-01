package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 列表的迷你曲线与详情的三张图跟页面的时间窗：用按窗口查到的分桶曲线（每点是那一桶），不用快照里最近 1 小时的滚动采样；桶长随数据给出
func TestServiceSeries_FollowWindow(t *testing.T) {
	t0 := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	rolling := make([]cluster.APMTimePoint, 60)
	for i := range rolling {
		rolling[i] = cluster.APMTimePoint{Timestamp: t0.Add(7*24*time.Hour - time.Duration(60-i)*time.Minute), RPS: 99, SuccessRate: 1, P95Ms: 999}
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 1, SpanCount: 10, SuccessRate: 1, P95Ms: 50}},
		APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: rolling}},
	}}
	week := make([]cluster.APMTimePoint, 168)
	for i := range week {
		week[i] = cluster.APMTimePoint{Timestamp: t0.Add(time.Duration(i) * time.Hour), RPS: 2, SuccessRate: 0.5, P95Ms: 40, P50Ms: 10, P99Ms: 80}
	}
	win := &model.APMWindow{Series: []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", StepSeconds: 3600, Points: week}}}

	list := serviceListView(withAPMWindow(snap, win), nil, nil, recentReleases{}, apm.ServiceScope{})
	if len(list.Items) != 1 {
		t.Fatalf("列表：%+v", list)
	}
	if s := list.Items[0].Series; len(s.RPS) != 60 || s.RPS[0] != 2 || s.P95Ms[0] != 40 {
		t.Errorf("迷你曲线用窗口的分桶曲线（最多 60 点）：%+v", s)
	}
	if list.SeriesStepSeconds != 3600 {
		t.Errorf("列表给出曲线的桶长：%d", list.SeriesStepSeconds)
	}

	d := serviceDetail(withAPMWindow(snap, win), "c1", "shop", "checkout", nil, nil)
	if d == nil {
		t.Fatal("详情")
	}
	if len(d.Series.At) != 168 || d.Series.RPS[0] != 2 || d.Series.ErrorPct[0] != 50 || d.Series.StepSeconds != 3600 {
		t.Errorf("详情三张图用窗口的整段分桶曲线（不截成 60 点）、带桶长：points=%d step=%d first=%v", len(d.Series.At), d.Series.StepSeconds, d.Series.RPS[:1])
	}
}
