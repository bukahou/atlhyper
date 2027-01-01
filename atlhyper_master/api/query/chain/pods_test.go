package chain

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type fakePods struct {
	mu    sync.Mutex
	asked []string
	w     podmetrics.Window
	reply map[string]*model.PodSeriesView
	err   error
}

func (f *fakePods) PodSeries(_ context.Context, clusterID, ns, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, clusterID+"/"+ns+"/"+pod+"/"+metric)
	f.w = w
	if f.err != nil {
		return nil, f.err
	}
	if v, ok := f.reply[pod]; ok {
		return v, nil
	}
	return &model.PodSeriesView{Points: []model.PodSeriesPoint{}}, nil
}

func pct(v float64) *float64 { return &v }

func TestBuild_PodLanes(t *testing.T) {
	withLimit, noLimit, quiet := member("shop", "pod", "checkout-1"), member("shop", "pod", "db-0"), member("shop", "pod", "idle-1")
	limit := float64(512 << 20)
	pods := &fakePods{reply: map[string]*model.PodSeriesView{
		"checkout-1": {Limit: &limit, Points: []model.PodSeriesPoint{
			{At: "2026-11-30T05:00:00Z", Value: 400 << 20, LimitRatio: pct(78.1)},
			{At: "2026-11-30T05:01:00Z", Value: 500 << 20, LimitRatio: pct(97.7)},
		}},
		"db-0": {Points: []model.PodSeriesPoint{{At: "2026-11-30T05:00:00Z", Value: 300 << 20}}},
	}}
	c := Build(context.Background(), detailOf(withLimit.EntityKey, withLimit, noLimit, quiet), nil, nil, pods, t0.Add(time.Hour))

	if len(pods.asked) != 3 || pods.asked[0][:3] != "c1/" || pods.w.Step != time.Minute ||
		pods.w.From.Format(time.RFC3339) != c.Window.From || !pods.w.To.Equal(t0.Add(26*time.Minute)) {
		t.Fatalf("每个 Pod 按链的时间轴取（每分钟一格，终点含最后一格）：%v %+v", pods.asked, pods.w)
	}
	for _, a := range pods.asked {
		if a[len(a)-len(metrics.PodMetricMemory):] != metrics.PodMetricMemory {
			t.Errorf("Pod 一环画内存：%s", a)
		}
	}
	l := lane(c, "checkout-1")
	if l.Status != "ok" || l.Metric == nil || l.Metric.Key != model.ChainMetricPodMemoryLimit || l.Metric.Unit != "percent" {
		t.Fatalf("有上限：画占上限的百分比：%+v", l)
	}
	if l.Values[8] == nil || *l.Values[8] != 78.1 || l.Values[9] == nil || *l.Values[9] != 97.7 || l.Values[10] != nil {
		t.Errorf("按时间对到下标（04:52 起算）：%v %v %v", l.Values[8], l.Values[9], l.Values[10])
	}
	d := lane(c, "db-0")
	if d.Metric == nil || d.Metric.Key != model.ChainMetricPodMemory || d.Metric.Unit != "bytes" || d.Values[8] == nil || *d.Values[8] != 300<<20 {
		t.Errorf("没有上限：画字节：%+v", d)
	}
	if q := lane(c, "idle-1"); q.Status != "unavailable" || q.Reason != model.ChainReasonNoPodMetrics {
		t.Errorf("没有数据：%+v", q)
	}
}

func TestBuild_PodLaneFailures(t *testing.T) {
	pod := member("shop", "pod", "checkout-1")
	c := Build(context.Background(), detailOf(pod.EntityKey, pod), nil, nil, &fakePods{err: errors.New("agent down")}, t0.Add(time.Hour))
	if l := lane(c, "checkout-1"); l.Status != "unavailable" || l.Reason != model.ChainReasonQueryFailed {
		t.Errorf("取曲线失败 ≠ 没有数据：%+v", l)
	}

	// 三天的事件：5 分钟一格，点数在上限内，照常取
	long := detailOf(pod.EntityKey, pod)
	long.DurationS = 3 * 24 * 3600
	pods := &fakePods{}
	c = Build(context.Background(), long, nil, nil, pods, t0.Add(4*24*time.Hour))
	if len(pods.asked) == 0 {
		t.Errorf("三天的事件按 5 分钟一格应照常取：%v", pods.asked)
	}
	// 5 分钟一格也超过上限（超过五天）：不取，标「太长」
	longer := detailOf(pod.EntityKey, pod)
	longer.DurationS = 6 * 24 * 3600
	pods = &fakePods{}
	c = Build(context.Background(), longer, nil, nil, pods, t0.Add(7*24*time.Hour))
	if l := lane(c, "checkout-1"); l.Status != "unavailable" || l.Reason != model.ChainReasonTooLong || len(pods.asked) != 0 {
		t.Errorf("时间轴太长时不取：%+v %v", l.Reason, pods.asked)
	}

	c = Build(context.Background(), detailOf(pod.EntityKey, pod), nil, nil, nil, t0.Add(time.Hour))
	if l := lane(c, "checkout-1"); l.Reason != model.ChainReasonNoPodMetrics {
		t.Errorf("没接上 Pod 曲线：%+v", l)
	}
}
