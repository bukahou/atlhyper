package cogroup

import (
	"testing"
	"time"
)

// 同一组副本先后出同样的事：同一个集群、同一个命名空间、同一种信号与原因、同一个容器名，30 分钟内 2 起就归成一组
func TestReplicaRule_TwoWithinThirtyMinutesFormGroup(t *testing.T) {
	rule := ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "cache")
	if rule == "" || !IsReplicaRule(rule) || IsReplicaRule(probe) {
		t.Fatalf("规则：%q", rule)
	}
	tr := NewTracker()
	if c := tr.Observe(opened("inc-1", "shop/pod/cache-0", rule, t0)); c != nil {
		t.Fatalf("1 起不成组：%+v", c)
	}
	c := tr.Observe(opened("inc-2", "shop/pod/cache-1", rule, t0.Add(8*time.Minute)))
	if c == nil || c.GroupID != "inc-1" || len(c.Assigned) != 2 {
		t.Fatalf("30 分钟内 2 起成组，代表是先开立的：%+v", c)
	}
	// 代表开立后 30 分钟之内再来一起：加入
	if c := tr.Observe(opened("inc-3", "shop/pod/cache-2", rule, t0.Add(29*time.Minute))); c == nil || c.GroupID != "inc-1" {
		t.Fatalf("窗口内加入：%+v", c)
	}
	// 超过 30 分钟：不加入
	if c := tr.Observe(opened("inc-4", "shop/pod/cache-3", rule, t0.Add(31*time.Minute))); c != nil && c.GroupID == "inc-1" {
		t.Errorf("窗口外不加入：%+v", c)
	}
}

// 不同的容器名、不同的原因、不同的命名空间：各算各的
func TestReplicaRule_DifferentContainerNotGrouped(t *testing.T) {
	tr := NewTracker()
	tr.Observe(opened("inc-1", "shop/pod/cache-0", ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "cache"), t0))
	for i, rule := range []string{
		ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "sidecar"),
		ReplicaRule("shop", "StoreCluster", "container_crash", "Error", "cache"),
		ReplicaRule("other", "StoreCluster", "container_crash", "OOMKilled", "cache"),
	} {
		if c := tr.Observe(opened("inc-x"+string(rune('a'+i)), "x", rule, t0.Add(time.Minute))); c != nil {
			t.Errorf("不同的容器名 / 原因 / 命名空间不成组：%q %+v", rule, c)
		}
	}
	if ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "") != "" {
		t.Error("认不出容器名时不归组（规则为空）")
	}
}

// 已挂到因果源头下的事件（拓扑归并有 rootIncidentId）不归进副本组
func TestReplicaRule_LinkedExcluded(t *testing.T) {
	rule := ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "cache")
	tr := NewTracker()
	tr.SetExclude(func(clusterID, incidentID string) bool { return incidentID == "inc-1" })
	tr.Observe(opened("inc-1", "shop/pod/cache-0", rule, t0))
	if c := tr.Observe(opened("inc-2", "shop/pod/cache-1", rule, t0.Add(time.Minute))); c != nil {
		t.Errorf("有因果源头的那一起不算进来，只剩 1 起不成组：%+v", c)
	}
	if c := tr.Observe(opened("inc-3", "shop/pod/cache-2", rule, t0.Add(2*time.Minute))); c == nil || c.GroupID != "inc-2" || len(c.Assigned) != 2 {
		t.Errorf("其余两起照常成组：%+v", c)
	}
}

// 副本组的代表不等 30 分钟：照只有自己时那样等一小会儿就查（后来的组员加入后由重查补上）
func TestReplicaRule_RepresentativeDoesNotWaitWindow(t *testing.T) {
	rule := ReplicaRule("shop", "StoreCluster", "container_crash", "OOMKilled", "cache")
	tr := NewTracker()
	tr.Observe(opened("inc-1", "shop/pod/cache-0", rule, t0))
	tr.Observe(opened("inc-2", "shop/pod/cache-1", rule, t0.Add(time.Minute)))
	h := tr.Hold("inc-1")
	if !h.Representative || h.GroupID != "inc-1" || h.Until.After(t0.Add(time.Minute)) {
		t.Errorf("代表等到开立后一小会儿为止：%+v", h)
	}
	if lone := NewTracker(); lone.Observe(opened("inc-9", "shop/pod/cache-9", rule, t0)) == nil {
		if h := lone.Hold("inc-9"); h.Until.After(t0.Add(time.Minute)) {
			t.Errorf("只有自己时也不等 30 分钟：%+v", h)
		}
	}
}
