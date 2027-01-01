package tools

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

type fakePodSeries struct {
	asked []string
	w     podmetrics.Window
	view  *model.PodSeriesView
	err   error
}

func (f *fakePodSeries) PodSeries(_ context.Context, clusterID, ns, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	f.asked = append(f.asked, clusterID+"/"+ns+"/"+pod+"/"+metric)
	f.w = w
	return f.view, f.err
}

func (f *fakePodSeries) WorkloadSeries(ctx context.Context, clusterID, ns, _, name, metric string, w podmetrics.Window) (*model.PodSeriesView, error) {
	return f.PodSeries(ctx, clusterID, ns, name, metric, w)
}

var refsNow = time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC)

func memoryView(limit *float64, n int) *model.PodSeriesView {
	v := &model.PodSeriesView{Limit: limit, Points: []model.PodSeriesPoint{}}
	for i := 0; i < n; i++ {
		r := float64(50 + i)
		v.Points = append(v.Points, model.PodSeriesPoint{At: refsNow.Add(time.Duration(i-n) * time.Minute).Format(time.RFC3339), Value: float64((100 + i) << 20), LimitRatio: &r})
	}
	return v
}

func podRef(t *testing.T, pods *fakePodSeries, allow toolkit.PermissionCheck) model.ChatRef {
	t.Helper()
	r := NewRefResolver(fakeSnaps{refsSnapshot()}, nil, nil, pods)
	r.now = func() time.Time { return refsNow }
	got := r.ResolveRefs(context.Background(), "c1", allow, []toolkit.Ref{{Kind: toolkit.RefPod, Namespace: "data", Name: "db-0"}})
	if len(got.Refs) != 1 {
		t.Fatalf("Pod 卡片：%+v", got.Refs)
	}
	return got.Refs[0]
}

func TestResolveRefs_PodMemoryCurve(t *testing.T) {
	all := func(string) bool { return true }
	limit := float64(512 << 20)
	pods := &fakePodSeries{view: memoryView(&limit, 35)}
	c := podRef(t, pods, all)
	if len(pods.asked) != 1 || pods.asked[0] != "c1/data/db-0/"+metrics.PodMetricMemory || pods.w.Step != time.Minute ||
		!pods.w.To.Equal(refsNow) || pods.w.To.Sub(pods.w.From) != time.Duration(model.ChatRefPoints)*time.Minute {
		t.Fatalf("取最近半小时、每分钟一格的内存：%v %+v", pods.asked, pods.w)
	}
	if c.Metric != model.ChatRefPodMemory || c.Unit != "percent" || len(c.Points) != model.ChatRefPoints || *c.Value != 84 || c.Points[0] != 55 {
		t.Errorf("有上限：占上限的百分比、最后 30 个点：%+v", c)
	}
	if c.Status != "CrashLoopBackOff" {
		t.Errorf("状态照样带上：%q", c.Status)
	}

	c = podRef(t, &fakePodSeries{view: memoryView(nil, 3)}, all)
	if c.Metric != model.ChatRefPodMemory || c.Unit != "bytes" || *c.Value != float64(102<<20) {
		t.Errorf("没有上限：画字节：%+v", c)
	}
}

func TestResolveRefs_PodMemoryFallback(t *testing.T) {
	all := func(string) bool { return true }
	for name, pods := range map[string]*fakePodSeries{
		"没有数据": {view: memoryView(nil, 0)},
		"取不到":  {err: errors.New("agent down")},
	} {
		if c := podRef(t, pods, all); c.Metric != model.ChatRefPodStatus || *c.Value != 6 || len(c.Points) != 0 {
			t.Errorf("%s：退回状态与重启次数：%+v", name, c)
		}
	}
	pods := &fakePodSeries{view: memoryView(nil, 3)}
	noMetrics := func(p string) bool { return p == toolkit.PermClusterRead }
	if c := podRef(t, pods, noMetrics); c.Metric != model.ChatRefPodStatus || len(pods.asked) != 0 {
		t.Errorf("看不了指标的人不取曲线：%+v %v", c, pods.asked)
	}
}
