package concentrator

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 调用关系每条一个环：同一分钟取最新、按分钟成点、超过 1 小时的点不再输出
func TestConcentrator_EdgeSeries(t *testing.T) {
	c := NewConcentrator()
	// 落在某一分钟的第 30 秒：「同一分钟再写」加 1 秒不会跨到下一分钟（正好在 :59 秒跑时原来会跨）
	now := time.Now().Truncate(time.Minute).Add(-30 * time.Second)
	shopDB := apm.TopologyEdge{Source: "shop/checkout", Target: "postgresql:orders", RPS: 2, AvgMs: 4, P95Ms: 10, ErrorRate: 0}
	shopPay := apm.TopologyEdge{Source: "shop/checkout", Target: "shop/payment", RPS: 1, AvgMs: 20, P95Ms: 50, ErrorRate: 0.1}

	c.IngestEdges([]apm.TopologyEdge{shopDB, shopPay}, now.Add(-2*time.Minute))
	shopDB.P95Ms = 30
	c.IngestEdges([]apm.TopologyEdge{shopDB}, now.Add(-time.Minute))
	shopDB.P95Ms = 90 // 同一分钟再写：取最新
	c.IngestEdges([]apm.TopologyEdge{shopDB}, now.Add(-time.Minute).Add(time.Second))
	c.IngestEdges([]apm.TopologyEdge{{Source: "old/a", Target: "old/b"}}, now.Add(-2*time.Hour)) // 早就过期

	got := c.FlushEdgeSeries()
	if len(got) != 2 {
		t.Fatalf("应有 2 条调用关系：%+v", got)
	}
	db, pay := got[0], got[1]
	if db.Target != "postgresql:orders" || pay.Target != "shop/payment" {
		t.Fatalf("按调用方、下游排序：%s %s", db.Target, pay.Target)
	}
	if len(db.Points) != 2 || db.Points[0].P95Ms != 10 || db.Points[1].P95Ms != 90 {
		t.Errorf("数据库那条：%+v", db.Points)
	}
	if len(pay.Points) != 1 || pay.Points[0].ErrorRate != 0.1 {
		t.Errorf("下游服务那条：%+v", pay.Points)
	}
}
