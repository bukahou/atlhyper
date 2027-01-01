package platformhealth

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const (
	network = model.PlatformRowNodeNetwork
	high    = model.PlatformRiskHigh
)

func node(name string) string { return "_cluster/node/" + name }

// 都通：四行都正常
func TestObserve_AllFine(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3", "node-4")
	l.expect(l.step(6))
	l.expectRow(network, model.ToneOK, model.PlatformNetworkOK)
	l.expectRow(model.PlatformRowDiskWrite, model.ToneOK, model.PlatformDiskOK)
	l.expectRow(model.PlatformRowEtcd, model.ToneOK, model.PlatformEtcdOK)
	l.expectRow(model.PlatformRowDNS, model.ToneOK, model.PlatformDNSOK)
	if v := l.tracker.View("c"); v.Tone != model.ToneOK || v.FromNode != "node-1" || v.CheckedAt == nil {
		t.Errorf("%+v", v)
	}
}

// 一台节点本身通、上面的 Pod 连着三轮不通：说是这一台；前两轮只写「再看几轮」，好了就没有
func TestNetwork_OneNodeBroken(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3", "node-4")
	l.step(1)
	l.podsDown["node-2"] = true
	first := l.now.Add(30 * time.Second)
	l.expect(l.step(2))
	if r := l.expectRow(network, model.ToneWarn, model.PlatformNetworkPending); r.Text.Params["rounds"] != 2 || r.Subject != "" {
		t.Errorf("还在看的那一行：%+v", r)
	}
	got := l.step(1)
	l.expect(got, fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
	if !got[0].Since.Equal(first) || got[0].Detail != "从 node-1 连不上 node-2 上的 Pod（试了 3 个，连着 3 轮一个都不通），节点本身是通的" {
		t.Errorf("%+v", got[0])
	}
	if r := l.expectRow(network, model.ToneCrit, model.PlatformNetworkBroken); r.Text.Params["node"] != "node-2" || r.Subject != node("node-2") {
		t.Errorf("%+v", r)
	}
	l.podsDown["node-4"] = true // 再坏一台：两处，一行里写几台
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformPodsUnreachable, high), fault(node("node-4"), aiops.PlatformPodsUnreachable, high))
	if r := l.expectRow(network, model.ToneCrit, model.PlatformNetworkBrokenMore); r.Text.Params["count"] != 2 {
		t.Errorf("%+v", r)
	}
	l.podsDown = map[string]bool{}
	l.expect(l.step(1))
}

// 整台不通：不当成 Pod 网络坏了（现有的「节点不就绪」管）；回来之后先等它安定
func TestNetwork_WholeNodeGone(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.nodeDown["node-2"] = true
	l.expect(l.step(5))
	if r := l.expectRow(network, model.ToneWarn, model.PlatformNetworkNodeUnreachable); r.Subject != node("node-2") {
		t.Errorf("%+v", r)
	}
	// 回来了、Pod 还没起来：还在「刚回来」那几分钟里不算
	l.nodeDown = map[string]bool{}
	l.away["node-2"], l.podsDown["node-2"] = true, true
	l.expect(l.step(4))
	l.expectRow(network, model.ToneWarn, model.PlatformNetworkNodeAway)
	// 几分钟之后还不通：是它的 Pod 网络坏了
	l.away = map[string]bool{}
	l.expect(l.step(1), fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
}

// 除了 Agent 自己那台全不通：坏的是 Agent 那台；不先说成别的几台、下一轮再改口
func TestNetwork_AgentNodeIsolated(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3", "node-4")
	l.podsDown["node-2"] = true
	l.step(1)
	l.podsDown["node-3"], l.podsDown["node-4"] = true, true
	l.expect(l.step(2)) // node-2 已经三轮，另外两台才两轮
	l.expect(l.step(1), fault(node("node-1"), aiops.PlatformNodeIsolated, high))
	if r := l.expectRow(network, model.ToneCrit, model.PlatformNetworkIsolated); r.Subject != node("node-1") {
		t.Errorf("%+v", r)
	}
}

// 只有两台节点：分不出是哪一边，说从这边连不上那边
func TestNetwork_TwoNodes(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.podsDown["node-2"] = true
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
}

// 连 Agent 自己那台上的都连不上：多半是新的网络策略，说不知道，不开
func TestNetwork_BlockedEverywhere(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	for _, n := range l.nodes {
		l.podsDown[n] = true
	}
	l.expect(l.step(6))
	l.expectRow(network, model.ToneUnknown, model.PlatformNetworkBlocked)
}

// 只有一台节点：不适用
func TestNetwork_SingleNode(t *testing.T) {
	l := newLab(t, "node-1", "node-1")
	l.expect(l.step(3))
	l.expectRow(network, model.ToneUnknown, model.PlatformNetworkSingleNode)
}

// 不知道的几种分开说，都不开事件
func TestNetwork_UnknownNode(t *testing.T) {
	for skip, code := range map[string]string{
		cluster.PlatformSkipNoTarget:       model.PlatformNetworkNoTarget,
		cluster.PlatformSkipNeverConnected: model.PlatformNetworkNeverConnected,
		cluster.PlatformSkipOneNamespace:   model.PlatformNetworkOneNamespace,
		cluster.PlatformSkipOneWorkload:    model.PlatformNetworkOneWorkload,
	} {
		l := newLab(t, "node-1", "node-1", "node-2", "node-3")
		snap := l.snapshot()
		snap.Platform.Nodes[1] = cluster.NodeReach{Node: "node-2", NodeKnown: true, NodeOK: true, Skip: skip}
		l.expect(l.tracker.Observe("c", snap, nil, l.now))
		if r := l.expectRow(network, model.ToneUnknown, code); r.Text.Params["node"] != "node-2" {
			t.Errorf("%+v", r)
		}
	}
}

// kubelet 端口从来连不上的集群：按 K8s 里就绪的算，照样判
func TestNetwork_KubeletPortBlocked(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.podsDown["node-2"] = true
	l.step(2)
	l.now = l.now.Add(30 * time.Second)
	snap := l.snapshot()
	for i := range snap.Platform.Nodes {
		snap.Platform.Nodes[i].NodeKnown, snap.Platform.Nodes[i].NodeOK = false, false
	}
	got := l.tracker.Observe("c", snap, nil, l.now)
	l.expect(got, fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
	if got[0].Detail != "从 node-1 连不上 node-2 上的 Pod（试了 3 个，连着 3 轮一个都不通），节点本身在 K8s 里是就绪的" {
		t.Error(got[0].Detail)
	}
}

// 旧版 Agent 不带这一段、刚启动、检查卡住很久：都说不知道、为什么，不写正常，也不开
func TestChecksUnusable(t *testing.T) {
	for name, c := range map[string]struct {
		edit func(*cluster.ClusterSnapshot)
		code string
	}{
		"旧版 Agent": {func(s *cluster.ClusterSnapshot) { s.Platform = nil }, model.PlatformUnknownOldAgent},
		"刚启动":      {func(s *cluster.ClusterSnapshot) { s.Platform = &cluster.PlatformChecks{StartedAt: s.FetchedAt} }, model.PlatformUnknownStarting},
		"检查卡住":     {func(s *cluster.ClusterSnapshot) { s.FetchedAt = s.Platform.CheckedAt.Add(7 * time.Minute) }, model.PlatformUnknownStale},
	} {
		l := newLab(t, "node-1", "node-1", "node-2", "node-3")
		snap := l.snapshot()
		c.edit(snap)
		if got := l.tracker.Observe("c", snap, nil, l.now); len(got) != 0 {
			t.Errorf("%s：开了 %+v", name, got)
		}
		for _, key := range []string{network, model.PlatformRowEtcd, model.PlatformRowDNS} {
			l.expectRow(key, model.ToneUnknown, c.code)
		}
		if v := l.tracker.View("c"); v.Tone != model.ToneUnknown {
			t.Errorf("%s：整块写成了 %s", name, v.Tone)
		}
	}
	if v := NewTracker().View("c"); v.Tone != model.ToneUnknown || len(v.Rows) != 4 || v.Rows[0].Text.Code != model.PlatformUnknownNoSnapshot {
		t.Errorf("没有快照时：%+v", v)
	}
}

// 出事之后查不到了（Agent 重启）：先留着上一次的、标明不是新证据；十分钟还查不到就放手。查到通了马上没有
func TestHeldWhileUnknown(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.podsDown["node-2"] = true
	l.step(3)
	blind := func(after time.Duration) []aiops.PlatformFault {
		l.now = l.now.Add(after)
		snap := l.snapshot()
		snap.Platform = nil
		return l.tracker.Observe("c", snap, nil, l.now)
	}
	got := blind(5 * time.Minute)
	l.expect(got, fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
	if !got[0].Held {
		t.Error("没标成接着用上一次的")
	}
	l.expect(blind(6 * time.Minute))
}

// Agent 停了、很久没有新快照：最后一次正常不等于现在正常，四行都写不知道
func TestView_NoNewSnapshots(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.step(2)
	l.now = l.now.Add(12 * time.Minute)
	v := l.tracker.View("c")
	if v.Tone != model.ToneUnknown || len(v.Rows) != 4 || v.FromNode != "node-1" {
		t.Errorf("%+v", v)
	}
	for _, r := range v.Rows {
		if r.Text.Code != model.PlatformUnknownStale || r.Text.Params["minutes"] != 12 {
			t.Errorf("%+v", r)
		}
	}
}

// 出事之后 Agent 重启、从头数轮数：前两轮不当成好了，起点也不往后挪
func TestNetwork_AgentRestartsWhileBroken(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.podsDown["node-2"] = true
	first := l.step(3)[0].Since
	l.streak = map[string]int{}
	for range 2 {
		if got := l.step(1); len(got) != 1 || !got[0].Held {
			t.Fatalf("从头数的头两轮：%+v", got)
		}
	}
	got := l.step(1)
	l.expect(got, fault(node("node-2"), aiops.PlatformPodsUnreachable, high))
	if got[0].Held || !got[0].Since.Equal(first) {
		t.Errorf("%+v，起点应为 %v", got[0], first)
	}
}

// 出事期间 Agent 重启、从头数轮数，也没有「以前答过」了：etcd 与 DNS 的头两轮不当成好了，起点不往后挪；
// DNS 全断的数到三轮照样还是出事（主控记得它以前答过），不变成「从来没答过」
func TestLayers_AgentRestartsWhileBroken(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.step(1)
	l.silence(l.etcd, "node-1")
	l.silence(l.dns, dnsTargets()...)
	first := map[string]time.Time{}
	for _, f := range l.step(3) {
		first[f.SubjectKey] = f.Since
	}
	l.streak = map[string]int{}
	for _, k := range dnsTargets() {
		l.dns[k] = timeout
	}
	l.etcd["node-1"] = timeout
	for i := range 4 {
		got := l.step(1)
		l.expect(got, fault(node("node-1"), aiops.PlatformAPIUnreachable, high), fault(coredns, aiops.PlatformDNSAll, critical))
		for _, f := range got {
			if f.Held != (i < 2) || !f.Since.Equal(first[f.SubjectKey]) {
				t.Errorf("重启后第 %d 轮：%+v", i+1, f)
			}
		}
	}
}

// 主控也没见它答过的：还是「从来没答过」，不算出事
func TestLayers_NeverAnsweredStaysUnknown(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	for _, k := range dnsTargets() {
		l.dns[k] = timeout
	}
	l.expect(l.step(8))
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformDNSNeverAnswered)
}
