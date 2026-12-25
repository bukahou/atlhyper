package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// 被节点赶走、对象还留着的 Pod：刚结束的还算在那台节点上，过一刻钟就不算；在跑的不受影响，原来的图不改
func TestEndedPods_LeaveNodes(t *testing.T) {
	pod := func(name, phase string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, NodeName: "node-3"}, Status: cluster.PodStatus{Phase: phase}}
	}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod("cart-old", "Failed"), pod("cart-new", "Running")}}
	graph := aiops.NewDependencyGraph("c1")
	graph.AddNode("_cluster/node/node-3", "node", "", "node-3", nil)
	for _, p := range snap.Pods {
		graph.AddNode("shop/pod/"+p.Summary.Name, "pod", "shop", p.Summary.Name, nil)
		graph.AddEdge("shop/pod/"+p.Summary.Name, "_cluster/node/node-3", "runs_on", 1)
	}
	var ended endedPods
	for _, c := range []struct {
		after time.Duration
		edges int
	}{{0, 2}, {14 * time.Minute, 2}, {16 * time.Minute, 1}} {
		ended.observe("c1", snap, linkT0.Add(c.after))
		if got := ended.leaveNodes("c1", graph, linkT0.Add(c.after)); len(got.Edges) != c.edges || len(graph.Edges) != 2 {
			t.Errorf("结束 %v 后有 %d 条边，应为 %d；原图 %d 条", c.after, len(got.Edges), c.edges, len(graph.Edges))
		}
	}
}
