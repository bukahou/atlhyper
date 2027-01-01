package services

import (
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// baselineEngine 只给基线的引擎
type baselineEngine struct {
	querytest.MockAIOpsEngine
	baselines map[string]*aiops.EntityBaseline
}

func (e *baselineEngine) GetBaseline(_, key string) *aiops.EntityBaseline { return e.baselines[key] }

func checkoutSnap() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Pods:     checkoutPods(2, 2),
		OTel:     &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 10, SpanCount: 10, SuccessRate: 1}}},
	}
}

// 延迟图上的「平时的范围」：基线里 P99 的平时范围（与「平时的范围」卡同一个算法）；冷启动标 learning；没有基线时为 null
func TestServiceDetail_P99Band(t *testing.T) {
	key := aiops.EntityKey("shop", "service", "checkout")
	for name, c := range map[string]struct {
		states []*aiops.BaselineState
		want   *model.ServiceMetricRange
	}{
		"有基线": {[]*aiops.BaselineState{{MetricName: "apm_rps", EMA: 5, Count: 500}, {MetricName: "apm_p99_latency", EMA: 200, Variance: 400, Count: 500}},
			&model.ServiceMetricRange{Metric: "apm_p99_latency", Unit: "ms", Baseline: 200, Low: 140, High: 260, Samples: 500, LearnAfter: aiops.ColdStartMinCount}},
		"还在学": {[]*aiops.BaselineState{{MetricName: "apm_p99_latency", EMA: 200, Variance: 400, Count: 40}},
			&model.ServiceMetricRange{Metric: "apm_p99_latency", Unit: "ms", Baseline: 200, Low: 140, High: 260, Learning: true, Samples: 40, LearnAfter: aiops.ColdStartMinCount}},
		"基线里没有 P99": {[]*aiops.BaselineState{{MetricName: "apm_rps", EMA: 5, Count: 500}}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			eng := &baselineEngine{baselines: map[string]*aiops.EntityBaseline{key: {States: c.states}}}
			q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": checkoutSnap()}}, eng)
			d, err := q.GetServiceDetail(t.Context(), "c1", "shop", "checkout", nil, nil)
			if err != nil || d == nil {
				t.Fatalf("%v %v", d, err)
			}
			got := d.Series.P99Band
			if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
				t.Errorf("得到 %+v，期望 %+v", got, c.want)
			}
		})
	}
}

// 「自己的资源」：这个服务的 Pod 里现在用量占上限最高的那个（CPU、内存各一个）；没有上限或没有用量的不算；顶着上限的线随响应给
func TestServiceDetail_Usage(t *testing.T) {
	snap := checkoutSnap()
	limits := func(cpu, mem string) []cluster.PodContainerDetail {
		return []cluster.PodContainerDetail{{Name: "app", Limits: map[string]string{"cpu": cpu, "memory": mem}}}
	}
	snap.Pods[0].Containers = limits("500m", "512Mi")
	snap.Pods[0].Status.CPUUsage, snap.Pods[0].Status.MemoryUsage = "100m", "256Mi" // 20%、50%
	snap.Pods[1].Containers = limits("", "512Mi")                                   // 没写 CPU 上限
	snap.Pods[1].Status.CPUUsage, snap.Pods[1].Status.MemoryUsage = "900m", "500Mi" // 内存 97.7%
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	d, err := q.GetServiceDetail(t.Context(), "c1", "shop", "checkout", nil, nil)
	if err != nil || d == nil {
		t.Fatalf("%v %v", d, err)
	}
	u := d.Usage
	if u.CPU == nil || *u.CPU != (model.ServiceUsageTop{Pod: "checkout-0", Pct: 20}) {
		t.Errorf("CPU 只算写了上限的 Pod：%+v", u.CPU)
	}
	if u.Memory == nil || *u.Memory != (model.ServiceUsageTop{Pod: "checkout-1", Pct: 97.7}) {
		t.Errorf("内存取占上限最高的 Pod：%+v", u.Memory)
	}
	if u.TightPct != 95 {
		t.Errorf("顶着上限的线与容量页同一个（95%%）：%v", u.TightPct)
	}

	bare := checkoutSnap()
	q = NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": bare}}, nil)
	if d, _ := q.GetServiceDetail(t.Context(), "c1", "shop", "checkout", nil, nil); d == nil || d.Usage.CPU != nil || d.Usage.Memory != nil {
		t.Errorf("没有用量与上限时两项都为 null：%+v", d)
	}
}
