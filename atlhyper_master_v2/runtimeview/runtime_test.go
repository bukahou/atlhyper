package runtimeview

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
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

// 结论：占满的连接池优先（带从什么时候起）；没接入时没有结论
func TestBuild_Insight(t *testing.T) {
	sat := Build(&apm.RuntimeData{StepSeconds: 60, Series: []apm.RuntimeSeries{
		series(apm.RuntimePoolUsed, "orders", 10), series(apm.RuntimePoolMax, "orders", 10), series(apm.RuntimePoolPending, "orders", 3),
	}}, 1, t0, t0.Add(time.Hour))
	if sat.Insight == nil || sat.Insight.Headline.Code != "runtime.pool_saturated" || sat.Insight.Tone != model.ToneCrit ||
		len(sat.Insight.Detail) != 1 || sat.Insight.Detail[0].Code != "runtime.saturated_since" {
		t.Errorf("占满：%+v", sat.Insight)
	}
	ok := Build(&apm.RuntimeData{StepSeconds: 60, Series: []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 42)}}, 1, t0, t0.Add(time.Hour))
	if ok.Insight == nil || ok.Insight.Headline.Code != "runtime.ok" || len(ok.Insight.Detail) != 2 || ok.Insight.Detail[0].Params["count"] != float64(42) || ok.Insight.Detail[1].Code != "runtime.pools_none" {
		t.Errorf("正常：%+v", ok.Insight)
	}
	if none := Build(nil, 1, t0, t0.Add(time.Hour)); none.Insight != nil {
		t.Errorf("没接入时没有结论：%+v", none.Insight)
	}
}

// 行数到了上限截掉了更早的：页面要能写出「只画了 … 以后的」
func TestBuild_Truncated(t *testing.T) {
	from := t0.Add(30 * time.Minute)
	data := &apm.RuntimeData{StepSeconds: 60, Language: apm.RuntimeLangGo, Pods: []string{"p1"},
		Series: []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 40, 41)}, TruncatedFrom: &from}
	r := Build(data, 1, t0, t0.Add(time.Hour))
	if r.TruncatedFrom == nil || *r.TruncatedFrom != from.Format(time.RFC3339) {
		t.Errorf("截断要标出从哪一格起：%v", r.TruncatedFrom)
	}
	data.TruncatedFrom = nil
	if r := Build(data, 1, t0, t0.Add(time.Hour)); r.TruncatedFrom != nil {
		t.Errorf("没截断时为 null：%v", *r.TruncatedFrom)
	}
}

// JVM 的回收停顿：右上角是整段时间的 P99，卡片里画每格的 P99；Go 没有这一项，曲线是空数组
func TestBuild_GCPauseSeries(t *testing.T) {
	jvm := &apm.RuntimeData{
		StepSeconds: 60, Language: apm.RuntimeLangJVM, Pods: []string{"p1"},
		Series:         []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 40, 41)},
		Quantiles:      []apm.RuntimeQuantile{{Metric: apm.RuntimeGCPause, P95: 8, P99: 12, Count: 300}},
		QuantileSeries: []apm.RuntimeSeries{series(apm.RuntimeGCPause, "", 9, 12)},
	}
	r := Build(jvm, 1, t0, t0.Add(time.Hour))
	if r.GCPauseP99Ms == nil || *r.GCPauseP99Ms != 12 {
		t.Fatalf("整段时间的 P99：%v", r.GCPauseP99Ms)
	}
	if len(r.GCPauseSeries) != 2 || r.GCPauseSeries[1].Value != 12 || r.GCPauseSeries[0].At != t0.Format(time.RFC3339) {
		t.Errorf("每格的 P99：%+v", r.GCPauseSeries)
	}
	goSvc := Build(&apm.RuntimeData{Language: apm.RuntimeLangGo, Series: []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 40)}}, 1, t0, t0.Add(time.Hour))
	if goSvc.GCPauseSeries == nil || len(goSvc.GCPauseSeries) != 0 {
		t.Errorf("Go 没有这一项：%+v", goSvc.GCPauseSeries)
	}
}

// 协程与堆曲线上的「平时的范围」：取基线的同名两项（与服务详情「平时的范围」同一份）；没接入时不给
func TestAttachBands(t *testing.T) {
	ranges := []model.ServiceMetricRange{
		{Metric: "apm_p99_latency", Unit: "ms", Low: 100, High: 300},
		{Metric: "runtime_goroutines", Unit: "count", Baseline: 180, Low: 153, High: 207, Samples: 500, LearnAfter: 100},
		{Metric: "runtime_heap_bytes", Unit: "bytes", Baseline: 1e8, Low: 8e7, High: 1.2e8, Learning: true, Samples: 40, LearnAfter: 100},
	}
	r := Build(&apm.RuntimeData{StepSeconds: 60, Series: []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 180)}}, 1, t0, t0.Add(time.Hour))
	AttachBands(r, ranges)
	if r.GoroutinesBand == nil || r.GoroutinesBand.Low != 153 || r.GoroutinesBand.High != 207 {
		t.Errorf("协程的平时范围：%+v", r.GoroutinesBand)
	}
	if r.HeapBytesBand == nil || !r.HeapBytesBand.Learning {
		t.Errorf("堆还在学也照给（页面不画带、写还在学）：%+v", r.HeapBytesBand)
	}
	none := Build(&apm.RuntimeData{StepSeconds: 60, Series: []apm.RuntimeSeries{series(apm.RuntimeGoroutines, "", 180)}}, 1, t0, t0.Add(time.Hour))
	AttachBands(none, ranges[:1])
	if none.GoroutinesBand != nil || none.HeapBytesBand != nil {
		t.Errorf("基线里没有这两项时为 null：%+v %+v", none.GoroutinesBand, none.HeapBytesBand)
	}
	off := Build(nil, 1, t0, t0.Add(time.Hour))
	AttachBands(off, ranges)
	if off.GoroutinesBand != nil || off.HeapBytesBand != nil {
		t.Error("没接入时不给带")
	}
}
