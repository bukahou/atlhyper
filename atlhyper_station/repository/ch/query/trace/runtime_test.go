package trace

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

var rt0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func TestAggregateRuntime(t *testing.T) {
	samples := []runtimeSample{
		{at: rt0, name: "go.goroutine.count", pod: "p1", value: 100},
		{at: rt0, name: "go.goroutine.count", pod: "p2", value: 80},
		{at: rt0.Add(time.Minute), name: "go.goroutine.count", pod: "p1", value: 120},
		{at: rt0, name: "go.memory.used", pod: "p1", attrs: map[string]string{"go.memory.type": "other"}, value: 1 << 20},
		{at: rt0, name: "go.memory.used", pod: "p1", attrs: map[string]string{"go.memory.type": "stack"}, value: 999}, // 栈不算
		// 新旧两种连接池名都认，按池分
		{at: rt0, name: "db.client.connection.count", pod: "p1", attrs: map[string]string{"db.client.connection.state": "used", "db.client.connection.pool.name": "orders"}, value: 10},
		{at: rt0, name: "db.client.connection.count", pod: "p2", attrs: map[string]string{"db.client.connection.state": "used", "db.client.connection.pool.name": "orders"}, value: 10},
		{at: rt0, name: "db.client.connections.max", pod: "p1", attrs: map[string]string{"pool.name": "cache"}, value: 50},
		{at: rt0, name: "something.else", pod: "p3", value: 1},
	}
	out := aggregateRuntime(samples, nil)
	if out.Language != apm.RuntimeLangGo || len(out.Pods) != 2 || out.Pods[0] != "p1" {
		t.Fatalf("语言与在上报的 Pod（不认识的指标不算）：%+v", out)
	}
	find := func(metric, pool string) *apm.RuntimeSeries {
		for i := range out.Series {
			if out.Series[i].Metric == metric && out.Series[i].Pool == pool {
				return &out.Series[i]
			}
		}
		return nil
	}
	g := find(apm.RuntimeGoroutines, "")
	if g == nil || len(g.Points) != 2 || g.Points[0].Value != 180 || g.Points[1].Value != 120 {
		t.Errorf("各 Pod 合计、按时间排：%+v", g)
	}
	if h := find(apm.RuntimeHeapBytes, ""); h == nil || h.Points[0].Value != 1<<20 {
		t.Errorf("只取 go.memory.type = other：%+v", h)
	}
	if u := find(apm.RuntimePoolUsed, "orders"); u == nil || u.Points[0].Value != 20 {
		t.Errorf("连接池在用按池合计：%+v", u)
	}
	if m := find(apm.RuntimePoolMax, "cache"); m == nil || m.Points[0].Value != 50 {
		t.Errorf("旧名也认：%+v", m)
	}
}

func TestAggregateRuntime_Histograms(t *testing.T) {
	hists := []runtimeHist{
		// 累计型：取首尾之差；单位秒 → 毫秒
		{name: "db.client.connection.wait_time", attrs: map[string]string{"db.client.connection.pool.name": "orders"}, temporality: 2,
			first: []uint64{0, 0, 0}, last: []uint64{10, 80, 10}, bounds: []float64{0.01, 0.1}},
		{name: "jvm.gc.duration", temporality: 1, total: []uint64{90, 10}, bounds: []float64{0.005}},
	}
	out := aggregateRuntime(nil, hists)
	if out.Language != apm.RuntimeLangJVM || len(out.Quantiles) != 2 {
		t.Fatalf("%+v", out)
	}
	for _, q := range out.Quantiles {
		switch q.Metric {
		case apm.RuntimePoolWait:
			if q.Pool != "orders" || q.Count != 100 || math.Abs(q.P95-100) > 1e-6 {
				t.Errorf("等连接：%+v", q)
			}
		case apm.RuntimeGCPause:
			if q.Count != 100 || math.Abs(q.P99-5) > 1e-6 {
				t.Errorf("回收停顿：%+v", q)
			}
		}
	}
}

func TestHistogramDelta(t *testing.T) {
	if got := histogramDelta(runtimeHist{temporality: 2, first: []uint64{5, 5}, last: []uint64{7, 9}}); got[0] != 2 || got[1] != 4 {
		t.Errorf("累计型取差：%v", got)
	}
	if got := histogramDelta(runtimeHist{temporality: 2, first: []uint64{5, 5}, last: []uint64{1, 2}}); got[0] != 1 {
		t.Errorf("中途归零时取最后：%v", got)
	}
}

func TestHistogramQuantile(t *testing.T) {
	counts, bounds := []uint64{50, 50, 0}, []float64{10, 20}
	if got := histogramQuantile(counts, bounds, 0.5); got != 10 {
		t.Errorf("中位在第一个桶的上界：%v", got)
	}
	if got := histogramQuantile(counts, bounds, 0.75); got != 15 {
		t.Errorf("桶内插值：%v", got)
	}
	if got := histogramQuantile([]uint64{0, 0, 5}, bounds, 0.99); got != 20 {
		t.Errorf("最后一个桶没有上界，取它的下界：%v", got)
	}
	if got := histogramQuantile(nil, nil, 0.9); got != 0 {
		t.Errorf("没有计数：%v", got)
	}
}

func TestRuntimeWhereAndStep(t *testing.T) {
	where, args := runtimeWhere("checkout", apm.ServiceScope{Namespace: "shop"}, metricNames(apm.RuntimeSumSources), time.Hour, "", "")
	if !strings.Contains(where, "ServiceName = ?") || !strings.HasSuffix(where, sqlpart.ServiceNamespaceExpr("")+" = ?") {
		t.Errorf("服务与命名空间：%s", where)
	}
	if args[0] != "checkout" || args[len(args)-1] != "shop" {
		t.Errorf("参数顺序：%v", args)
	}
	if strings.Contains(where, "'deployment.environment") {
		t.Errorf("不给环境时不按环境筛（与改之前一样）：%s", where)
	}
	dev := "dev"
	ew, eargs := runtimeWhere("checkout", apm.ServiceScope{Namespace: "shop", Env: &dev}, metricNames(apm.RuntimeSumSources), time.Hour, "", "")
	if !strings.HasSuffix(ew, sqlpart.EnvExpr("")+" = ?") || eargs[len(eargs)-1] != "dev" || eargs[len(eargs)-2] != "shop" {
		t.Errorf("给了环境：%s %v", ew, eargs)
	}
	if step := runtimeStep(time.Hour, "", ""); step != 60 {
		t.Errorf("1 小时 60 个点：%d", step)
	}
	if step := runtimeStep(5*time.Minute, "", ""); step != minRuntimeStep {
		t.Errorf("至少 15 秒：%d", step)
	}
}

// 详情按环境看运行时：每一条查询（各 Pod 合计、直方图）都按命名空间与环境筛，带时间范围与 LIMIT
func TestGetRuntime_FilterByEnv(t *testing.T) {
	c := querytest.NewSQLCapture(t)
	none := ""
	if _, err := (&runtimeRepository{client: c}).GetRuntime(context.Background(), "checkout", "shop", &none, time.Hour, "", ""); err != nil {
		t.Fatal(err)
	}
	if len(c.Queries) < 2 {
		t.Fatalf("查询条数：%d", len(c.Queries))
	}
	for _, q := range c.Queries {
		if !strings.Contains(q, sqlpart.EnvExpr("")+" = ?") || !strings.Contains(q, sqlpart.ServiceNamespaceExpr("")+" = ?") || !strings.Contains(q, "LIMIT") {
			t.Errorf("没按命名空间与环境筛或没有 LIMIT：\n%s", q)
		}
	}
}
