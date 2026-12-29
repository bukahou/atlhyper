package platformhealth

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// lab 一个集群的一串快照：每份之间 30 秒，检查结果由 Agent 那边的规则自己数轮数
type lab struct {
	t       *testing.T
	tracker *Tracker
	now     time.Time
	from    string
	nodes   []string
	away    map[string]bool // 不就绪、刚回来的节点
	// 现在的样子：Pod 不通的节点、整台不通的节点、etcd 与 DNS 各自的回答（没写的正常）
	podsDown, nodeDown, noTargets map[string]bool
	etcd, dns                     map[string]cluster.EndpointCheck
	disks                         map[string]float64            // 「节点/盘」→ 写入毫秒
	writes                        map[string]float64            // 「节点/盘」→ 每秒写成几次（没写的 20 次）
	flushes                       map[string]*metrics.DiskFlush // 「节点/盘」→ 刷写；flush 为真时没写的是平时的样子，nil = 没有这个数
	flush                         bool                          // 采集器采了刷写
	noMetrics                     map[string]bool               // 这台的节点指标没来
	metricsAt                     time.Time                     // 非零：节点指标停在这一刻
	drops                         *metrics.PacketDrops          // nil = 没有这一段
	streak                        map[string]int
	since                         map[string]time.Time
	kubelet                       string // 各台的 kubelet 版本
}

func newLab(t *testing.T, from string, nodes ...string) *lab {
	l := &lab{t: t, tracker: NewTracker(), now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), from: from, nodes: nodes, away: map[string]bool{},
		podsDown: map[string]bool{}, nodeDown: map[string]bool{}, noTargets: map[string]bool{}, etcd: map[string]cluster.EndpointCheck{}, dns: map[string]cluster.EndpointCheck{},
		disks: map[string]float64{}, writes: map[string]float64{}, flushes: map[string]*metrics.DiskFlush{}, noMetrics: map[string]bool{}, streak: map[string]int{}, since: map[string]time.Time{}}
	l.tracker.now = func() time.Time { return l.now }
	return l
}

func (l *lab) count(key string, bad bool) (int, *time.Time) {
	if !bad {
		delete(l.streak, key)
		delete(l.since, key)
		return 0, nil
	}
	if l.streak[key] == 0 {
		l.since[key] = l.now
	}
	l.streak[key]++
	at := l.since[key]
	return l.streak[key], &at
}

func (l *lab) snapshot() *cluster.ClusterSnapshot {
	begin := l.now.Add(-time.Hour)
	checks := &cluster.PlatformChecks{CheckedAt: l.now, StartedAt: begin, FromNode: l.from}
	snap := &cluster.ClusterSnapshot{FetchedAt: l.now.Add(5 * time.Second), Platform: checks, OTel: &cluster.OTelSnapshot{PacketDrops: l.drops}}
	endpoint := func(set map[string]cluster.EndpointCheck, name string, base cluster.EndpointCheck) cluster.EndpointCheck {
		c := base
		c.OK, c.LatencyMs, c.LastOKAt = true, 4, &begin
		if custom, ok := set[name]; ok {
			c.OK, c.LatencyMs, c.ErrorType, c.LastOKAt = custom.OK, custom.LatencyMs, custom.ErrorType, custom.LastOKAt
		}
		c.BadStreak, c.BadSince = l.count(base.Kind+name, c.IsBad())
		return c
	}
	for i, n := range l.nodes {
		ready := "True"
		if l.away[n] {
			ready = "False"
		}
		snap.Nodes = append(snap.Nodes, cluster.Node{Summary: cluster.NodeSummary{Name: n, Ready: ready}, Info: cluster.NodeInfo{KubeletVersion: l.kubelet}})
		r := cluster.NodeReach{Node: n, NodeKnown: true, NodeOK: !l.nodeDown[n], PodsTried: 3, PodsOK: 3, LastOKAt: &begin}
		if l.podsDown[n] || l.nodeDown[n] {
			r.PodsOK = 0
		}
		r.FailStreak, r.FailingSince = l.count("reach"+n, l.podsDown[n] && !l.nodeDown[n])
		r.NodeFailStreak, r.NodeFailingSince = l.count("node"+n, l.nodeDown[n])
		if l.noTargets[n] {
			r.PodsTried, r.PodsOK, r.Skip = 0, 0, cluster.PlatformSkipNoTarget
		}
		checks.Nodes = append(checks.Nodes, r)
		if i < 3 {
			checks.Etcd = append(checks.Etcd, endpoint(l.etcd, n, cluster.EndpointCheck{Kind: cluster.EndpointAPIServer, Target: n, Node: n}))
		}
		if i < 2 {
			pod := "coredns-" + n
			checks.DNS = append(checks.DNS, endpoint(l.dns, pod, cluster.EndpointCheck{Kind: cluster.EndpointDNSPod, Namespace: "kube-system", Target: pod, Node: n}))
			snap.Pods = append(snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: "kube-system", Name: pod, NodeName: n, OwnerKind: "ReplicaSet", OwnerName: "coredns-1"}})
		}
		if l.noMetrics[n] {
			continue
		}
		m := metrics.NodeMetrics{NodeName: n, Timestamp: l.now}
		if !l.metricsAt.IsZero() {
			m.Timestamp = l.metricsAt
		}
		for _, d := range []string{"sda", "nvme0n1"} {
			ms, ok := l.disks[n+"/"+d]
			if !ok {
				ms = 0.5
			}
			iops, ok := l.writes[n+"/"+d]
			if !ok {
				iops = 20
			}
			flush, ok := l.flushes[n+"/"+d]
			if !ok && l.flush {
				flush = &metrics.DiskFlush{AwaitMs: 0.4, PerMinute: 600}
			}
			// 同一块盘的两个分区共用一个读数
			for _, part := range []string{"/dev/" + d, "/dev/" + d} {
				m.Disks = append(m.Disks, metrics.NodeDisk{Device: part, WriteIOPS: iops, AwaitWriteMs: ms, Flush: flush})
			}
		}
		snap.OTel.MetricsNodes = append(snap.OTel.MetricsNodes, m)
	}
	checks.DNS = append(checks.DNS, endpoint(l.dns, "service", cluster.EndpointCheck{Kind: cluster.EndpointDNSService, Namespace: "kube-system", Target: "kube-dns"}))
	snap.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "kube-system", Name: "coredns-1", OwnerKind: "Deployment", OwnerName: "coredns"}}}
	return snap
}

// step 走 n 份快照，返回最后一份判出来的
func (l *lab) step(n int) []aiops.PlatformFault {
	var faults []aiops.PlatformFault
	for range n {
		l.now = l.now.Add(30 * time.Second)
		faults = l.tracker.Observe("c", l.snapshot(), l.away, l.now)
	}
	return faults
}

func (l *lab) row(key string) model.PlatformRow {
	l.t.Helper()
	for _, r := range l.tracker.View("c").Rows {
		if r.Key == key {
			return r
		}
	}
	l.t.Fatalf("没有 %s 这一行", key)
	return model.PlatformRow{}
}

// expect 判出来的恰好是这几处（对象、原因码、风险）
func (l *lab) expect(got []aiops.PlatformFault, want ...aiops.PlatformFault) {
	l.t.Helper()
	if len(got) != len(want) {
		l.t.Fatalf("判出 %d 处，应为 %d 处：%+v", len(got), len(want), got)
	}
	for i, w := range want {
		if g := got[i]; g.SubjectKey != w.SubjectKey || g.Reason != w.Reason || g.Risk != w.Risk {
			l.t.Errorf("第 %d 处：%s %s %.1f，应为 %s %s %.1f", i+1, g.SubjectKey, g.Reason, g.Risk, w.SubjectKey, w.Reason, w.Risk)
		}
	}
}

func fault(subject, reason string, risk float64) aiops.PlatformFault {
	return aiops.PlatformFault{SubjectKey: subject, Reason: reason, Risk: risk}
}

func (l *lab) expectRow(key string, tone model.Tone, code string) model.PlatformRow {
	l.t.Helper()
	r := l.row(key)
	if r.Tone != tone || r.Text.Code != code {
		l.t.Errorf("%s 那一行：%s %s %v，应为 %s %s", key, r.Tone, r.Text.Code, r.Text.Params, tone, code)
	}
	return r
}

var timeout = cluster.EndpointCheck{ErrorType: cluster.EndpointErrorTimeout, LatencyMs: 2000}

// answeredBefore 现在不答、以前答过
func answeredBefore(c cluster.EndpointCheck) cluster.EndpointCheck {
	at := time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)
	c.LastOKAt = &at
	return c
}
