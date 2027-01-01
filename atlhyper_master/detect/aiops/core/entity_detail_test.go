package core

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/shared/aiops"
)

const detailCluster = "cluster-a"

// entityDetailEngine shop/gateway 调用 shop/checkout；shop/db 与两者都没有边，但同一时段也有异常
func entityDetailEngine() *engine {
	g := aiops.NewDependencyGraph(detailCluster)
	g.AddNode("shop/service/gateway", "service", "shop", "gateway", nil)
	g.AddNode("shop/service/checkout", "service", "shop", "checkout", nil)
	g.AddNode("shop/service/db", "service", "shop", "db", nil)
	g.AddEdge("shop/service/gateway", "shop/service/checkout", "calls", 1)
	g.RebuildIndex()
	anomalies := []*aiops.AnomalyResult{
		{EntityKey: "shop/service/gateway", MetricName: "error_rate", IsAnomaly: true, Score: 0.8, Deviation: 4, DetectedAt: 1000},
		{EntityKey: "shop/service/checkout", MetricName: "avg_latency", IsAnomaly: true, Score: 0.7, Deviation: 3.5, DetectedAt: 990},
		{EntityKey: "shop/service/db", MetricName: "avg_latency", IsAnomaly: true, Score: 0.9, Deviation: 5, DetectedAt: 980},
	}
	e := &engine{corr: correlator.NewCorrelator(), scorer: risk.NewScorer(nil), anomalyCache: map[string][]*aiops.AnomalyResult{detailCluster: anomalies}}
	e.corr.Update(detailCluster, g)
	e.scorer.SetClock(func() time.Time { return time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC) })
	e.scorer.Calculate(detailCluster, g, anomalies)
	return e
}

// 实体详情只带沿依赖图找到的上下游：同一时段、但与它没有边的异常不进这个实体的详情
func TestGetEntityRisk_OnlyDependencyNeighbors(t *testing.T) {
	e := entityDetailEngine()
	d := e.GetEntityRisk(detailCluster, "shop/service/gateway")
	if d == nil {
		t.Fatal("gateway 应有风险详情")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "shop/service/db") {
		t.Errorf("与 gateway 没有边的 db 不应出现在 gateway 的详情里：%s", raw)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, ok := fields["causalChain"]; ok {
		t.Errorf("详情里不应再有按时间排的全集群异常：%s", fields["causalChain"])
	}

	// 其余内容照旧：自己的异常指标、依赖图上的下游
	if len(d.Metrics) != 1 || d.Metrics[0].MetricName != "error_rate" {
		t.Errorf("自己的异常指标：%+v", d.Metrics)
	}
	if len(d.CausalTree) != 1 || d.CausalTree[0].EntityKey != "shop/service/checkout" || d.CausalTree[0].Direction != "downstream" || d.CausalTree[0].EdgeType != "calls" {
		t.Errorf("依赖图上下游：%+v", d.CausalTree)
	}

	// 对照：db 自己的详情里有它的异常（数据还在，只是不挂到别的实体上）
	db := e.GetEntityRisk(detailCluster, "shop/service/db")
	if db == nil || len(db.Metrics) != 1 || db.Metrics[0].MetricName != "avg_latency" || len(db.CausalTree) != 0 {
		t.Errorf("db 的详情：%+v", db)
	}
}
