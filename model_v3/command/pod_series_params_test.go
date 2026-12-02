package command

import (
	"testing"

	"AtlHyper/model_v3/metrics"
)

func TestQueryMetricsParams_PodSeries(t *testing.T) {
	from, to := "2026-12-01T00:00:00Z", "2026-12-01T01:00:00Z"
	pod := func(edit func(*QueryMetricsParams)) QueryMetricsParams {
		p := QueryMetricsParams{SubAction: MetricsGetPodSeries, Namespace: "shop", Pod: "checkout-7d9f8c-abcde",
			Metric: metrics.PodMetricMemory, StartTime: from, EndTime: to, StepSeconds: 60}
		if edit != nil {
			edit(&p)
		}
		return p
	}
	workload := func(edit func(*QueryMetricsParams)) QueryMetricsParams {
		p := QueryMetricsParams{SubAction: MetricsGetWorkloadSeries, Namespace: "shop", Metric: metrics.PodMetricCPU,
			Owners: []metrics.PodOwner{{Name: "checkout-7d9f8c"}, {Name: "checkout-5b6c7d"}}, StartTime: from, EndTime: to, StepSeconds: 60}
		if edit != nil {
			edit(&p)
		}
		return p
	}
	many := make([]metrics.PodOwner, MaxPodOwners+1)
	for i := range many {
		many[i] = metrics.PodOwner{Name: "rs"}
	}
	cases := []struct {
		name string
		p    QueryMetricsParams
		ok   bool
	}{
		{"一个 Pod 齐全", pod(nil), true},
		{"缺 Pod", pod(func(p *QueryMetricsParams) { p.Pod = "" }), false},
		{"缺命名空间", pod(func(p *QueryMetricsParams) { p.Namespace = "" }), false},
		{"不认识的指标", pod(func(p *QueryMetricsParams) { p.Metric = "disk" }), false},
		{"只给 since 不给起止", pod(func(p *QueryMetricsParams) { p.StartTime, p.EndTime, p.Since = "", "", "1h" }), false},
		{"格宽太小", pod(func(p *QueryMetricsParams) { p.StepSeconds = 10 }), false},
		{"格宽太大", pod(func(p *QueryMetricsParams) { p.StepSeconds = MaxPodSeriesStep + 1 }), false},
		{"点太多", pod(func(p *QueryMetricsParams) { p.EndTime = "2026-12-03T00:00:00Z" }), false},
		{"超过保留期", pod(func(p *QueryMetricsParams) { p.EndTime, p.StepSeconds = "2026-12-10T00:00:00Z", MaxPodSeriesStep }), false},
		{"工作负载齐全", workload(nil), true},
		{"StatefulSet 序号", workload(func(p *QueryMetricsParams) { p.Owners = []metrics.PodOwner{{Name: "db", Ordinal: true}} }), true},
		{"没有控制器", workload(func(p *QueryMetricsParams) { p.Owners = nil }), false},
		{"控制器没名字", workload(func(p *QueryMetricsParams) { p.Owners = []metrics.PodOwner{{Name: ""}} }), false},
		{"控制器太多", workload(func(p *QueryMetricsParams) { p.Owners = many }), false},
	}
	for _, c := range cases {
		err := c.p.Validate()
		if (err == nil) != c.ok {
			t.Errorf("%s：err = %v，期望通过 = %v", c.name, err, c.ok)
		}
	}
}

// 参数经 Command.Params（map）走一圈不变：控制器清单是嵌套的
func TestQueryMetricsParams_PodSeriesRoundTrip(t *testing.T) {
	in := QueryMetricsParams{SubAction: MetricsGetWorkloadSeries, Namespace: "shop", Metric: metrics.PodMetricCPU,
		Owners: []metrics.PodOwner{{Name: "db", Ordinal: true}}, StartTime: "2026-12-01T00:00:00Z", EndTime: "2026-12-01T01:00:00Z", StepSeconds: 60}
	var out QueryMetricsParams
	if err := ParseParams(in.ToParams(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Owners) != 1 || out.Owners[0].Name != "db" || !out.Owners[0].Ordinal || out.StepSeconds != 60 {
		t.Errorf("走一圈后：%+v", out)
	}
}

func TestPodOwner_Prefix(t *testing.T) {
	if p := (metrics.PodOwner{Name: "checkout-7d9f8c"}).Prefix(); p != "checkout-7d9f8c-" {
		t.Errorf("Pod 名 = 控制器名 + \"-\" + 后缀：%q", p)
	}
}
