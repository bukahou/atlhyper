package convert

import (
	"math"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func row(service, env, name string, count, errors int64, avgMs, p95 float64) apm.OperationStats {
	return apm.OperationStats{ServiceName: service, Namespace: "shop", Environment: env, OperationName: name, SpanCount: count, ErrorCount: errors, SuccessRate: 1 - float64(errors)/float64(count), AvgDurationMs: avgMs, P95Ms: p95}
}

func TestTraceOperations_MostTimeFirst(t *testing.T) {
	sampled := row("media", "", "GET /list", 100, 0, 10, 20)
	sampled.Weight = 10 // 十个里送来一个：真的有 1000 个
	got := TraceOperations([]apm.OperationStats{
		row("gateway", "", "GET /health", 5000, 0, 0.1, 1), row("gateway", "", "GET /home", 100, 2, 25, 300), sampled, row("gateway", "dev", "GET /home", 9, 0, 9000, 9000),
	}, apm.ServiceScope{EnvGroup: apm.EnvGroupProduction}, nil, map[apm.ServiceRef]float64{{Namespace: "shop", Name: "gateway"}: 250}, "")
	var names []string
	for _, o := range got.Operations {
		names = append(names, o.Service+" "+o.Name)
	}
	if len(names) != 3 || names[0] != "media GET /list" || names[1] != "gateway GET /home" || names[2] != "gateway GET /health" {
		t.Fatalf("按一共占了多少时间排：%v", names)
	}
	first, second := got.Operations[0], got.Operations[1]
	if first.Requests != 1000 || first.TotalMs != 10000 || first.Sampling == nil || first.Sampling.Percent != 10 || first.BarPct != 100 || first.SharePct != 76.9 {
		t.Errorf("只送来一成链路的，次数与时间都乘回去：%+v", first)
	}
	if first.Slow || first.UsualMs != nil {
		t.Errorf("平时什么样还不知道，不说慢：%+v", first)
	}
	if !second.Slow || second.ErrorPct != 2 || second.BarPct != 25 || second.TotalMs != 2500 {
		t.Errorf("P95 300 毫秒，这个服务平时最慢 250：%+v", second)
	}
	if got.Total != 3 || got.Failed != 1 || got.Slow != 1 {
		t.Errorf("条数：%+v", got)
	}
	if len(got.Services) != 2 || got.Services[0] != (model.TraceOperationService{Name: "media", Namespace: "shop", Operations: 1}) || got.Services[1].Operations != 2 {
		t.Errorf("服务也按占用的时间排：%+v", got.Services)
	}
}

func TestTraceOperations_OtherColumns(t *testing.T) {
	rows := []apm.OperationStats{row("gateway", "", "often", 5000, 0, 1, 2), row("gateway", "", "slow", 10, 0, 90, 900), row("gateway", "", "broken", 20, 10, 5, 9)}
	for by, want := range map[string]string{"": "often", "requests": "often", "p95": "slow", "errors": "broken"} {
		got := TraceOperations(rows, apm.ServiceScope{}, nil, nil, by)
		if got.Operations[0].Name != want {
			t.Errorf("按 %q 排，第一个是 %s，应为 %s", by, got.Operations[0].Name, want)
		}
		for _, o := range got.Operations {
			if o.BarPct > 100 || (o.Name == "often") != (o.BarPct == 100) {
				t.Errorf("按 %q 排时条仍相对占用时间最多的那个：%+v", by, o)
			}
		}
	}
	if OperationSort("name") {
		t.Error("不认得的列")
	}
}

func TestTraceOperations_ManyKeepsTheCounts(t *testing.T) {
	var rows []apm.OperationStats
	for i := range maxTraceOperations + 20 {
		rows = append(rows, row("gateway", "", string(rune('a'+i%26))+string(rune('0'+i/26)), 10, 1, float64(i+1), 5))
	}
	got := TraceOperations(rows, apm.ServiceScope{}, nil, nil, "")
	if len(got.Operations) != maxTraceOperations || got.Total != len(rows) || got.Failed != len(rows) {
		t.Errorf("列 %d 个、一共 %d 个、有失败的 %d 个", len(got.Operations), got.Total, got.Failed)
	}
	if empty := TraceOperations(nil, apm.ServiceScope{}, nil, nil, ""); empty.Operations == nil || empty.Services == nil || empty.Total != 0 {
		t.Errorf("一个都没有时是空的列表：%+v", empty)
	}
}

// 出错占得再小也是出过错，不取整成 0
func TestErrorPercent_FewIsNotNone(t *testing.T) {
	for _, c := range []struct {
		total, failed int64
		want          float64
	}{{72456, 9, 0.01}, {1_000_000, 14, 0.0014}, {200, 3, 1.5}, {1_000_000, 0, 0}} {
		if got := errorPercent(1 - (1 - float64(c.failed)/float64(c.total))); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("%d 个里错 %d 个：%v，应为 %v", c.total, c.failed, got, c.want)
		}
	}
}

func TestOperationLatency_SampledCountsMultiplied(t *testing.T) {
	h, err := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(10e6), apm.LatencyBucketOf(500e6)}, []uint64{99, 1})
	if err != nil {
		t.Fatal(err)
	}
	spread, err := OperationSpreadOf([]apm.RequestStats{{Count: 100, Errors: 1, MinNs: 10e6, MaxNs: 500e6, Latency: h, Estimated: 400}})
	if err != nil {
		t.Fatal(err)
	}
	got := OperationLatency(spread, nil)
	var sum int64
	for _, b := range got.Bars {
		sum += b.Count
	}
	if got.Requests != 400 || sum != 400 || got.Sampling == nil || got.Bars[0].HeightPct != 100 || got.MaxMs != 500 {
		t.Errorf("收到 100 个、一个抵 4 个：%+v", got)
	}
	if empty := OperationLatency(&OperationSpread{}, nil); empty.Bars == nil || len(empty.Bars) != 0 || empty.Requests != 0 {
		t.Errorf("一个请求都没有：%+v", empty)
	}
}
