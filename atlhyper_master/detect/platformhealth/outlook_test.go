package platformhealth

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// silence 某几条以前答过、现在等到时限都没答
func (l *lab) silence(set map[string]cluster.EndpointCheck, names ...string) {
	for _, n := range names {
		set[n] = answeredBefore(timeout)
	}
}

func dnsTargets() []string { return []string{"coredns-node-1", "coredns-node-2", "service"} }

// Agent 自己被挡住（给它加了限制出站的网络策略）：连自己那台上的 Pod 都连不上，DNS 也问不到。
// 分不清是不是 DNS 的事，不说「集群 DNS 全都不答」；策略去掉就正常
func TestOutlook_AgentBlocked(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.step(5)
	for _, n := range l.nodes {
		l.podsDown[n] = true
	}
	l.silence(l.dns, dnsTargets()...)
	l.expect(l.step(6))
	l.expectRow(network, model.ToneUnknown, model.PlatformNetworkBlocked)
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformUnknownPath)
	l.podsDown, l.dns = map[string]bool{}, map[string]cluster.EndpointCheck{}
	l.expect(l.step(1))
}

// 别的节点全不通、但还没都数到三轮，DNS 与 API server 已经数到三轮：先等，不抢在前面说
func TestOutlook_NetworkStillCounting(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3", "node-4")
	l.podsDown["node-1"], l.podsDown["node-4"] = true, true
	l.silence(l.dns, dnsTargets()...)
	l.silence(l.etcd, "node-1", "node-2")
	l.step(1)
	l.podsDown["node-2"] = true
	l.expect(l.step(2))
	l.expectRow(network, model.ToneWarn, model.PlatformNetworkPending)
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformUnknownPath)
	l.expectRow(etcdRow, model.ToneUnknown, model.PlatformUnknownPath)
	got := l.step(1)
	if got[0].Reason != aiops.PlatformDNSOnBadNode && got[0].SubjectKey != node("node-3") {
		t.Errorf("%+v", got)
	}
	for _, f := range got {
		if f.SubjectKey != node("node-3") {
			t.Errorf("都数到之后只该说 Agent 那台：%+v", f)
		}
	}
}

// Agent 那台整台和别人断开（别的节点连 kubelet 端口都连不上）：说的是 Agent 那台，
// 连不上的 API server 与 DNS 只作它的证据，不各开一起
func TestOutlook_AgentNodeCutOff(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.step(5)
	l.nodeDown["node-1"], l.nodeDown["node-2"] = true, true
	l.silence(l.etcd, "node-1", "node-2")
	l.silence(l.dns, dnsTargets()...)
	l.expect(l.step(2))
	l.expectRow(network, model.ToneWarn, model.PlatformNetworkPending)
	got := l.step(1)
	l.expect(got, fault(node("node-3"), aiops.PlatformDNSOnBadNode, model.PlatformRiskEvidence),
		fault(node("node-3"), aiops.PlatformAPIBeyondBreak, model.PlatformRiskEvidence), fault(node("node-3"), aiops.PlatformNodeIsolated, high))
	if want := "node-3 和其他节点之间不通：从它这里（Station 在这台上）连另外 2 台，节点与上面的 Pod 连着 3 轮一个都不通"; got[2].Detail != want {
		t.Error(got[2].Detail)
	}
	if r := l.expectRow(network, model.ToneCrit, model.PlatformNetworkIsolated); r.Subject != node("node-3") {
		t.Errorf("%+v", r)
	}
	for _, key := range []string{etcdRow, dnsRow} {
		if r := l.expectRow(key, model.ToneUnknown, model.PlatformUnknownPath); r.Subject != node("node-3") {
			t.Errorf("%s 那一行说的是 %q", key, r.Subject)
		}
	}
}

// 只有一台整台连不上、别的通：不是 Agent 那台的事，照旧交给「节点不就绪」
func TestOutlook_OneNodeCutOff(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.nodeDown["node-2"] = true
	l.silence(l.dns, "coredns-node-2")
	l.expect(l.step(6))
	l.expectRow(network, model.ToneWarn, model.PlatformNetworkNodeUnreachable)
	l.expectRow(dnsRow, model.ToneWarn, model.PlatformDNSOnBadNode)
}

// Agent 自己那台上没有能对照的 Pod，别的全不通：分不清是它和别人之间不通还是策略不让它连
func TestOutlook_NothingToCompareWith(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.podsDown["node-1"], l.podsDown["node-2"] = true, true
	l.silence(l.dns, dnsTargets()...)
	l.noTargets["node-3"] = true
	l.expect(l.step(6))
	if r := l.expectRow(network, model.ToneUnknown, model.PlatformNetworkUnclear); r.Text.Params["from"] != "node-3" {
		t.Errorf("%+v", r)
	}
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformUnknownPath)
}

// Agent 认不出自己在哪台：只剩一台通时分不清是谁的事；还有两台以上通时照样判得出是哪台
func TestOutlook_AgentDoesNotKnowItsNode(t *testing.T) {
	l := newLab(t, "", "node-1", "node-2", "node-3", "node-4")
	l.podsDown["node-1"], l.podsDown["node-2"] = true, true
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformPodsUnreachable, high), fault(node("node-2"), aiops.PlatformPodsUnreachable, high))

	l = newLab(t, "", "node-1", "node-2", "node-3", "node-4")
	l.podsDown["node-1"], l.podsDown["node-2"], l.podsDown["node-4"] = true, true, true
	l.silence(l.dns, dnsTargets()...)
	l.silence(l.etcd, "node-1", "node-2")
	l.step(3)
	l.expect(l.step(3))
	if r := l.expectRow(network, model.ToneUnknown, model.PlatformNetworkUnknownSelf); r.Text.Params["node"] != "node-3" {
		t.Errorf("%+v", r)
	}
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformUnknownPath)

	// 一台都不通
	l.podsDown["node-3"] = true
	l.expect(l.step(3))
	l.expectRow(network, model.ToneUnknown, model.PlatformNetworkBlocked)
}

// 两台节点、Agent 自己被挡住：不说成两台的 Pod 网络都断了
func TestOutlook_TwoNodesBlocked(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.podsDown["node-1"], l.podsDown["node-2"] = true, true
	l.expect(l.step(5))
	l.expectRow(network, model.ToneUnknown, model.PlatformNetworkBlocked)
}

// 明确答了「不正常」的、答得慢的，路就是通的：Agent 往外的路再不清楚也照样算
func TestOutlook_AnsweredIsNotAPathProblem(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	for _, n := range l.nodes {
		l.podsDown[n] = true
	}
	l.etcd["node-1"] = cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer}
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformEtcdFailed, high))
}

// 节点列表是上几轮的（etcd 出事时采不到），kubelet 端口又从来连不上：说不出那台「节点本身是好的」，不下结论
func TestOutlook_StaleNodeListAndNoKubelet(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.podsDown["node-1"] = true
	for range 4 {
		l.now = l.now.Add(cluster.PlatformCheckInterval)
		snap := l.snapshot()
		snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindNodes, LastSuccessAt: l.now}}
		for i := range snap.Platform.Nodes {
			snap.Platform.Nodes[i].NodeKnown, snap.Platform.Nodes[i].NodeOK = false, false
		}
		l.expect(l.tracker.Observe("c", snap, nil, l.now))
	}
}

// Agent 那台和别人之间不通，它自己那台上的 DNS 又真的不答：只说那一个，断口另一边的看不到，不说「全都答不上来」
func TestOutlook_LocalDNSDownWhileCutOff(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.podsDown["node-2"], l.podsDown["node-3"] = true, true
	l.silence(l.dns, dnsTargets()...)
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformDNSOnBadNode, model.PlatformRiskEvidence), fault(node("node-1"), aiops.PlatformNodeIsolated, high),
		fault(coredns, aiops.PlatformDNSOnePod, model.PlatformRiskMedium))
}
