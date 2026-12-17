package risk

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 只用新证据重算：拿掉 Pod 上的异常后，Pod 与从它传过来的服务风险一起变成 0；评分器里记下的风险不变
func TestFreshFinalRisks_DropsPropagatedShare(t *testing.T) {
	g := aiops.NewDependencyGraph("c1")
	g.AddNode("shop/service/api", "service", "shop", "api", nil)
	g.AddNode("shop/pod/api-a", "pod", "shop", "api-a", nil)
	g.AddEdge("shop/service/api", "shop/pod/api-a", "selects", 1)
	g.RebuildIndex()
	podCrash := &aiops.AnomalyResult{EntityKey: "shop/pod/api-a", MetricName: "container_anomaly", Score: 0.9, IsAnomaly: true}
	s := NewScorer(nil)
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return at })
	s.Calculate("c1", g, []*aiops.AnomalyResult{podCrash}, nil)
	full := s.GetEntityRisk("c1", "shop/service/api").RFinal
	if full <= 0 {
		t.Fatalf("前置条件：服务应从 Pod 传到风险，实际 %.3f", full)
	}
	all := s.FreshFinalRisks("c1", g, []*aiops.AnomalyResult{podCrash}, func(*aiops.AnomalyResult) bool { return true })
	if all["shop/service/api"] != full {
		t.Fatalf("什么都不拿掉时应与 Calculate 相同：%.3f / %.3f", all["shop/service/api"], full)
	}
	fresh := s.FreshFinalRisks("c1", g, []*aiops.AnomalyResult{podCrash}, func(*aiops.AnomalyResult) bool { return false })
	if fresh["shop/pod/api-a"] != 0 || fresh["shop/service/api"] != 0 {
		t.Fatalf("拿掉 Pod 的异常后两者都应为 0：%v", fresh)
	}
	if s.GetEntityRisk("c1", "shop/service/api").RFinal != full {
		t.Fatal("重算不应改评分器记下的风险")
	}
}
