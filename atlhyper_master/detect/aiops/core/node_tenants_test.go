package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/detect/aiops/nodedown"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 节点失联、上面的 Pod 都搬走之后才开的服务事件，照样归到节点那一起下面；节点好了以后不再这样算，别的服务不受影响
func TestNodeTenants_MovedPodsStillBelong(t *testing.T) {
	const cart, orders, lost, other = "shop/service/cart", "shop/service/orders", "_cluster/node/node-1", "_cluster/node/node-2"
	on := func(cartNode string) *aiops.DependencyGraph {
		g := aiops.NewDependencyGraph("c1")
		for _, e := range [][3]string{{cart, "shop/pod/cart-1", "selects"}, {"shop/pod/cart-1", cartNode, "runs_on"}, {orders, "shop/pod/orders-1", "selects"}, {"shop/pod/orders-1", other, "runs_on"}} {
			for _, key := range e[:2] {
				ns, typ, name := aiops.SplitEntityKey(key)
				g.AddNode(key, typ, ns, name, nil)
			}
			g.AddEdge(e[0], e[1], e[2], 1)
		}
		g.RebuildIndex()
		return g
	}
	at := time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC)
	down := []nodedown.Episode{{Node: "node-1", Since: at}}
	rootsNow := func(n *nodeTenants, g *aiops.DependencyGraph) map[string]string {
		members := subjectMembers(g, nil)
		linked := n.link("c1", g, members)
		roots := map[string]string{}
		for id, l := range grouping.Group([]grouping.Candidate{
			{IncidentID: "node", SubjectKey: lost, StartedAt: at, Members: members[lost]},
			{IncidentID: "cart", SubjectKey: cart, StartedAt: at.Add(5 * time.Minute), Members: members[cart]},
			{IncidentID: "orders", SubjectKey: orders, StartedAt: at.Add(5 * time.Minute), Members: members[orders]},
		}, linked) {
			roots[id] = l.RootIncidentID
		}
		return roots
	}
	var n nodeTenants
	n.observe("c1", on(lost), nil, nil)
	n.observe("c1", on(lost), nil, down)
	n.observe("c1", on(other), nil, down) // 搬走了，出事的节点上一个 Pod 都不剩
	if got := rootsNow(&n, on(other)); got["cart"] != "node" || got["orders"] != "" {
		t.Errorf("搬走之后：%v，要 cart 归到节点、orders 不归", got)
	}
	n.observe("c1", on(other), nil, nil)
	if got := rootsNow(&n, on(other)); len(got) != 0 {
		t.Errorf("节点好了以后：%v，都不归", got)
	}
}
