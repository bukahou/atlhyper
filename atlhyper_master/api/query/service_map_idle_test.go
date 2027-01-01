package query

import (
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func idleMapSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "gateway", Namespace: "shop", SpanCount: 100}, {Name: "checkout", Namespace: "shop", SpanCount: 100}},
		APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{
				{Id: apm.ServiceNodeID("shop", "gateway", ""), Name: "gateway", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: apm.ServiceNodeID("shop", "checkout", ""), Name: "checkout", Namespace: "shop", Type: "service", SuccessRate: 1},
				{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database", SuccessRate: 1},
			},
			Edges: []apm.TopologyEdge{
				{Source: apm.ServiceNodeID("shop", "gateway", ""), Target: apm.ServiceNodeID("shop", "checkout", ""), RPS: 1},
				{Source: apm.ServiceNodeID("shop", "checkout", ""), Target: "postgresql:inv", RPS: 1},
			},
		},
	}}
}

// 依赖图（时间窗长于查询窗口时）上两端都是服务的线：AIOps 依赖图里这条调用标了最近没调用时标 idle；图例的那个数随响应给
func TestMarkIdleCalls(t *testing.T) {
	snap := idleMapSnapshot()
	graph := correlator.BuildFromSnapshot("c1", snap, snap.OTel, nil)
	if len(graph.Edges) == 0 {
		t.Fatal("前提：引擎的图里有调用边")
	}

	m := serviceMap(snap, nil, nil)
	markIdleCalls(m, snap, graph)
	if m.IdleAfterSeconds != int(aiops.CallsIdleAfter.Seconds()) || m.IdleAfterSeconds != 3600 {
		t.Errorf("idleAfterSeconds = %d", m.IdleAfterSeconds)
	}
	for _, e := range m.Edges {
		if e.Idle {
			t.Fatalf("对照：最近有调用的不标：%+v", e)
		}
	}

	for _, e := range graph.Edges {
		if e.Type == "calls" {
			e.Idle = true
		}
	}
	m = serviceMap(snap, nil, nil)
	markIdleCalls(m, snap, graph)
	marked := map[string]bool{}
	for _, e := range m.Edges {
		marked[e.Source+">"+e.Target] = e.Idle
	}
	gw, co := apm.ServiceNodeID("shop", "gateway", ""), apm.ServiceNodeID("shop", "checkout", "")
	if !marked[gw+">"+co] {
		t.Errorf("服务之间最近没调用的线要标：%v", marked)
	}
	if marked[co+">postgresql:inv"] {
		t.Errorf("调数据库的线不归这条规则：%v", marked)
	}

	m = serviceMap(snap, nil, nil)
	markIdleCalls(m, snap, nil)
	if m.IdleAfterSeconds != 3600 || m.Edges[0].Idle {
		t.Errorf("引擎没有图：只给图例的数，不标线：%+v", m)
	}
}
