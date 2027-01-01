package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 被节点赶走、对象还留着的 Pod：接替它的好好的，一直算在那台节点上（毛病是它留下的）；过了一刻钟接替的自己又没就绪，
// 就不再算，之后一会儿好一会儿坏也不改；原来的图不动
func TestEndedPods_LeaveNodes(t *testing.T) {
	graph := aiops.NewDependencyGraph("c1")
	graph.AddNode("_cluster/node/node-3", "node", "", "node-3", nil)
	graph.AddNode("shop/pod/cart-old", "pod", "shop", "cart-old", nil)
	graph.AddEdge("shop/pod/cart-old", "_cluster/node/node-3", "runs_on", 1)
	subjects := map[string]string{"shop/pod/cart-old": "shop/deployment/cart", "shop/pod/cart-new": "shop/deployment/cart"}
	var ended endedPods
	for _, c := range []struct {
		minute int
		ready  string // 接替的那个就绪了没有（True / False）
		edges  int
	}{{0, "False", 1}, {2, "True", 1}, {40, "True", 1}, {41, "False", 0}, {42, "True", 0}} {
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "cart-old", NodeName: "node-3"}, Status: cluster.PodStatus{Phase: "Failed"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "cart-new", NodeName: "node-1", CreatedAt: linkT0}, Status: cluster.PodStatus{Phase: "Running",
				Conditions: []cluster.PodCondition{{Type: "Ready", Status: c.ready}}}},
		}}
		ended.observe("c1", snap, subjects, linkT0.Add(time.Duration(c.minute)*time.Minute))
		if got := ended.leaveNodes("c1", graph); len(got.Edges) != c.edges || len(graph.Edges) != 1 {
			t.Errorf("第 %d 分钟有 %d 条边，应为 %d；原图 %d 条", c.minute, len(got.Edges), c.edges, len(graph.Edges))
		}
	}
}
