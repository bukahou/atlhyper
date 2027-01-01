package cogroup

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

func nodeOpened(id, subject string, at time.Time) Opened {
	return Opened{IncidentID: id, ClusterID: "c1", Rule: NodeRule("n1"), Subject: subject, OpenedAt: at, Anchor: AnchorOf(NodeRule("n1"), subject)}
}

// 节点那一起是代表，不论先后：先开立的组员等它来；它来了之后前后窗口之内的都归进来，之后开立的加入
func TestNode_AnchorIsRepresentativeWhateverTheOrder(t *testing.T) {
	tr := NewTracker()
	tr.SetExclude(func(string, string) bool { return true }) // 已挂到因果源头下的也归进节点组
	t0 := time.Date(2026, 12, 9, 9, 3, 34, 0, time.UTC)
	if c := tr.Observe(nodeOpened("inc-pod-a", "shop/deployment/a", t0)); c != nil {
		t.Fatalf("节点那一起还没来，先不成组：%+v", c)
	}
	if h := tr.Hold("inc-pod-a"); h.GroupID != "" || !h.Until.Equal(t0.Add(time.Duration(model.NodeGroupWaitSeconds)*time.Second)) {
		t.Errorf("组员先等节点那一起：%+v", h)
	}
	tr.Observe(nodeOpened("inc-pod-b", "redis/statefulset/b", t0))
	c := tr.Observe(nodeOpened("inc-node", "_cluster/node/n1", t0.Add(20*time.Second)))
	if c == nil || c.GroupID != "inc-node" || len(c.Assigned) != 3 || c.Assigned[0] != "inc-node" {
		t.Fatalf("节点那一起来了：成组，代表是它、排第一：%+v", c)
	}
	if h := tr.Hold("inc-node"); !h.Representative || !h.Until.Equal(t0.Add(20*time.Second).Add(time.Duration(model.NodeGroupWaitSeconds)*time.Second)) {
		t.Errorf("代表等一阵再查（组员陆续开立）：%+v", h)
	}
	if h := tr.Hold("inc-pod-a"); h.GroupID != "inc-node" || h.Representative {
		t.Errorf("组员不查：%+v", h)
	}
	c = tr.Observe(nodeOpened("inc-svc", "chat/service/c", t0.Add(90*time.Second)))
	if c == nil || c.GroupID != "inc-node" || len(c.Assigned) != 1 {
		t.Errorf("之后开立的加入：%+v", c)
	}
	far := tr.Observe(nodeOpened("inc-late", "x/deployment/y", t0.Add(20*time.Second+time.Duration(model.NodeGroupWindowSeconds+1)*time.Second)))
	if far != nil {
		t.Errorf("窗口外的不加入：%+v", far)
	}
	if KindOf(NodeRule("n1")) != model.CoGroupKindNode || !IsNodeRule(NodeRule("n1")) || IsReplicaRule(NodeRule("n1")) {
		t.Error("节点规则的种类")
	}
}

// 只有节点那一起（没有组员）不成组，它的调查也等一阵；别的节点的不归进来；重启后放回认得出代表
func TestNode_AloneOtherNodeAndRestore(t *testing.T) {
	tr := NewTracker()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	if c := tr.Observe(nodeOpened("inc-node", "_cluster/node/n1", t0)); c != nil {
		t.Fatalf("只有它自己：%+v", c)
	}
	if h := tr.Hold("inc-node"); h.GroupID != "" || h.Until.IsZero() {
		t.Errorf("没有组员时也等一阵：%+v", h)
	}
	other := Opened{IncidentID: "inc-x", ClusterID: "c1", Rule: NodeRule("n2"), Subject: "a/deployment/x", OpenedAt: t0}
	if c := tr.Observe(other); c != nil {
		t.Errorf("别的节点的不归进来：%+v", c)
	}

	restored := NewTracker()
	restored.Restore([]Opened{
		{IncidentID: "inc-node", ClusterID: "c1", Rule: NodeRule("n1"), Subject: "_cluster/node/n1", OpenedAt: t0, GroupID: "inc-node", Anchor: true},
		{IncidentID: "inc-a", ClusterID: "c1", Rule: NodeRule("n1"), Subject: "a/deployment/a", OpenedAt: t0, GroupID: "inc-node"},
	})
	if c := restored.Observe(nodeOpened("inc-b", "b/deployment/b", t0.Add(time.Minute))); c == nil || c.GroupID != "inc-node" || len(c.Assigned) != 1 {
		t.Errorf("重启后之后开立的照样加入：%+v", c)
	}
}

// 节点那一起复发（又出事）：按复发的时刻重新算窗口，之后开立的组员照样加入
func TestNode_AnchorRecurs(t *testing.T) {
	tr := NewTracker()
	t0 := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	tr.Observe(nodeOpened("inc-node", "_cluster/node/n1", t0))
	tr.Observe(nodeOpened("inc-a", "a/deployment/a", t0))
	again := t0.Add(40 * time.Minute)
	tr.Observe(nodeOpened("inc-node", "_cluster/node/n1", again))
	if c := tr.Observe(nodeOpened("inc-b", "b/deployment/b", again.Add(time.Minute))); c == nil || c.GroupID != "inc-node" || len(c.Assigned) != 1 {
		t.Errorf("复发后开立的加入原组：%+v", c)
	}
}
