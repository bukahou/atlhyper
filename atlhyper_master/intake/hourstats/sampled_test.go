package hourstats

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

func hourStatsOf(t *testing.T, count, errors int64, estimated float64) apm.RequestStats {
	t.Helper()
	latency, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(20e6)}, []uint64{uint64(count)})
	if err != nil {
		t.Fatal(err)
	}
	return apm.RequestStats{Count: count, Errors: errors, SumNs: uint64(count) * 20e6, MinNs: 20e6, MaxNs: 20e6, Latency: latency, Estimated: estimated}
}

// 只送来一成链路的几个小时合起来：每秒次数按估计的一共几个算，收到的个数与错误率照原样；存着的旧小时没有估计，按收到的算
func TestCompose_Sampled(t *testing.T) {
	now := testNow.Truncate(time.Hour)
	w := span{from: now.Add(-2 * time.Hour), to: now}
	g := &gathered{traces: []*apm.HourStats{
		{Services: []apm.HourService{{Hour: now.Unix() - 7200, Name: "checkout", Namespace: "shop", LatestNs: 1, RequestStats: hourStatsOf(t, 360, 36, 3600)}},
			Operations: []apm.HourOperation{{Hour: now.Unix() - 7200, Service: "checkout", Namespace: "shop", Operation: "GET /", RequestStats: hourStatsOf(t, 360, 36, 3600)}}},
		{Services: []apm.HourService{{Hour: now.Unix() - 3600, Name: "checkout", Namespace: "shop", LatestNs: 2, RequestStats: hourStatsOf(t, 3600, 360, 0)}}},
	}}
	rows, err := servicesOf(g, w)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v %v", rows, err)
	}
	if r := rows[0]; r.RPS != 1 || r.SpanCount != 3960 || r.EstimatedRequests() != 7200 || r.SuccessRate != 0.9 {
		t.Errorf("每秒 %v 个、收到 %d 个、一共 %d 个、成功率 %v", r.RPS, r.SpanCount, r.EstimatedRequests(), r.SuccessRate)
	}
	ops, err := operationsOf(g, w)
	if err != nil || len(ops) != 1 || ops[0].RPS != 0.5 || ops[0].Weight != 10 {
		t.Errorf("接口：%+v %v", ops, err)
	}
	topo, err := topologyOf(g, w)
	if err != nil || len(topo.Nodes) != 1 || topo.Nodes[0].RPS != 1 {
		t.Errorf("依赖图：%+v %v", topo, err)
	}
	series, err := serviceSeriesOf(g, w, 3600, "checkout", apm.ServiceScope{})
	if err != nil || len(series.Points) == 0 || series.Points[0].RPS != 1 || series.Points[0].ErrorCount != 360 {
		t.Errorf("曲线：%+v %v", series, err)
	}
}
