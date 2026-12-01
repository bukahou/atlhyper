package runtimeview

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var t0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func series(metric, pool string, values ...float64) apm.RuntimeSeries {
	s := apm.RuntimeSeries{Metric: metric, Pool: pool}
	for i, v := range values {
		s.Points = append(s.Points, apm.RuntimeValue{At: t0.Add(time.Duration(i) * time.Minute), Value: v})
	}
	return s
}

func TestBuild_NotInstrumented(t *testing.T) {
	for _, data := range []*apm.RuntimeData{nil, {Pods: []string{}}} {
		r := Build(data, 3, t0, t0.Add(time.Hour))
		if r.Instrumented || r.Reason != model.RuntimeNoMetrics || r.Pods.Total != 3 || r.Goroutines == nil || r.Pools == nil {
			t.Errorf("没上报：%+v", r)
		}
	}
}

func TestBuild(t *testing.T) {
	data := &apm.RuntimeData{
		StepSeconds: 60, Language: apm.RuntimeLangGo, Pods: []string{"p1", "p2"},
		Series: []apm.RuntimeSeries{
			series(apm.RuntimeGoroutines, "", 180, 190, 310),
			series(apm.RuntimeHeapBytes, "", 1e8, 1.1e8, 1.2e8),
			// orders：后两个点占满且有排队
			series(apm.RuntimePoolUsed, "orders", 20, 30, 30),
			series(apm.RuntimePoolMax, "orders", 30, 30, 30),
			series(apm.RuntimePoolPending, "orders", 0, 5, 17),
			// cache：接近上限
			series(apm.RuntimePoolUsed, "cache", 85),
			series(apm.RuntimePoolMax, "cache", 100),
			// noisy：没报上限
			series(apm.RuntimePoolUsed, "noisy", 3),
		},
		Quantiles: []apm.RuntimeQuantile{{Metric: apm.RuntimePoolWait, Pool: "orders", P95: 1100, P99: 1500, Count: 40}},
	}
	r := Build(data, 3, t0, t0.Add(time.Hour))
	if !r.Instrumented || r.Language != "go" || r.Pods.Reporting != 2 || r.Pods.Total != 3 || len(r.Goroutines) != 3 || r.GCPauseP99Ms != nil {
		t.Fatalf("基本信息：%+v", r)
	}
	if len(r.Pools) != 3 || r.Pools[0].Name != "orders" {
		t.Fatalf("占满的在前：%+v", r.Pools)
	}
	orders := r.Pools[0]
	if orders.State != model.RuntimePoolSaturated || *orders.Used != 30 || *orders.Pending != 17 || orders.WaitP95Ms == nil || *orders.WaitP95Ms != 1100 {
		t.Errorf("orders：%+v", orders)
	}
	if len(r.Anomalies) != 1 || r.Anomalies[0].Since != t0.Add(time.Minute).Format(time.RFC3339) {
		t.Errorf("从第二个点起连续占满：%+v", r.Anomalies)
	}
	states := map[string]string{}
	for _, p := range r.Pools {
		states[p.Name] = p.State
	}
	if states["cache"] != model.RuntimePoolBusy || states["noisy"] != model.RuntimePoolUnknown {
		t.Errorf("接近上限、没报上限：%v", states)
	}
	if len(r.Metrics) != 6 {
		t.Errorf("报了哪些：%v", r.Metrics)
	}
}

func TestTotalPods(t *testing.T) {
	snap := &cluster.ClusterSnapshot{}
	snap.Pods = []cluster.Pod{
		{Summary: cluster.PodSummary{Name: "db-0", Namespace: "data", OwnerKind: "StatefulSet", OwnerName: "db"}},
		{Summary: cluster.PodSummary{Name: "db-1", Namespace: "data", OwnerKind: "StatefulSet", OwnerName: "db"}},
		{Summary: cluster.PodSummary{Name: "x", Namespace: "other", OwnerKind: "StatefulSet", OwnerName: "db"}},
	}
	if n := TotalPods(snap, "data", "db"); n != 2 {
		t.Errorf("同名工作负载的 Pod：%d", n)
	}
	if n := TotalPods(nil, "data", "db"); n != 0 {
		t.Errorf("没有快照：%d", n)
	}
}
