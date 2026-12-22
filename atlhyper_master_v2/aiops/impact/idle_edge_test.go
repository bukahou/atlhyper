package impact

import (
	"testing"
)

// 调用方 → 被调方那条边最近没调用（依赖图管理器标了 Idle、按在用的边重建了邻接表）：调用方不再算被连带；
// 对照：同一份快照、边在用时照常记（TestImpact_CallerFailuresRecorded）
func TestImpact_IdleCallEdgeNotFollowed(t *testing.T) {
	snap := failingSnap()
	graph := graphOf(snap)
	marked := false
	for _, e := range graph.Edges {
		if e.Type == "calls" && e.From == gatewaySvc && e.To == checkoutSvc {
			e.Idle, marked = true, true
		}
	}
	if !marked {
		t.Fatal("图上没有 gateway → checkout 的调用边")
	}
	graph.RebuildIndex()
	got := Find(graph, checkoutGroup, []string{checkoutPod}, EvidenceFrom(snap, map[string]int{shopHost: 3}, true))
	if f := findingOf(got, gatewaySvc); f != nil {
		t.Fatalf("最近没调用的边不该把调用方算成被连带：%+v", *f)
	}
	control := Find(graphOf(snap), checkoutGroup, []string{checkoutPod}, EvidenceFrom(snap, map[string]int{shopHost: 3}, true))
	if findingOf(control, gatewaySvc) == nil {
		t.Fatal("对照：边在用时调用方照常记")
	}
}
