package platformcheck

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

// reachBook 节点之间：各工作负载连上过没有（先学后判）、各节点连着几轮不通
type reachBook struct {
	tried map[string]*tryState  // 工作负载的端口
	nodes map[string]*nodeState // 节点
}

type nodeState struct {
	kubeletSeen bool // kubelet 端口连上过
	streak      int
	since       time.Time
	lastOK      time.Time
}

func newReachBook() *reachBook {
	return &reachBook{tried: map[string]*tryState{}, nodes: map[string]*nodeState{}}
}

func (b *reachBook) stateOf(workload string) *tryState {
	if b.tried[workload] == nil {
		b.tried[workload] = &tryState{}
	}
	return b.tried[workload]
}

func nodeKey(node string) string { return "node\x00" + node }

// observe 按这一轮的结果更新，返回各节点的情况
func (b *reachBook) observe(in *inputs, picks map[string][]podTarget, got attempts, at time.Time) []cluster.NodeReach {
	b.forget(in)
	// 先记下这一轮连上的：同一个工作负载在一台上连上了，就能给它在别台上的那几个当依据
	okOn := map[string]map[string]bool{} // 命名空间 → 哪几台节点上有连得上的
	for node, targets := range picks {
		for _, t := range targets {
			if a, done := got[t.address]; done && a.OK {
				st := b.stateOf(t.workload)
				st.connectedAt, st.misses = at, 0
				if okOn[t.namespace] == nil {
					okOn[t.namespace] = map[string]bool{}
				}
				okOn[t.namespace][node] = true
			}
		}
	}
	out := make([]cluster.NodeReach, 0, len(in.nodes))
	for _, n := range in.nodes {
		out = append(out, b.observeNode(n.name, picks[n.name], got, okOn, at))
	}
	return out
}

func (b *reachBook) observeNode(node string, targets []podTarget, got attempts, okOn map[string]map[string]bool, at time.Time) cluster.NodeReach {
	st := b.nodes[node]
	if st == nil {
		st = &nodeState{}
		b.nodes[node] = st
	}
	r := cluster.NodeReach{Node: node}
	if a, done := got[nodeKey(node)]; done && a.OK {
		r.NodeOK, st.kubeletSeen = true, true
	}
	r.NodeKnown = st.kubeletSeen

	var counted, failed []podTarget
	for _, t := range targets {
		a, done := got[t.address]
		if !done {
			continue
		}
		try := b.stateOf(t.workload)
		if !try.connected() {
			try.misses++
			continue
		}
		counted = append(counted, t)
		if a.OK {
			r.PodsOK++
		} else {
			failed = append(failed, t)
		}
	}
	r.PodsTried = len(counted)
	switch {
	case len(targets) == 0:
		r.Skip = cluster.PlatformSkipNoTarget
	case len(counted) == 0:
		r.Skip = cluster.PlatformSkipNeverConnected
	case r.PodsOK == 0 && !credible(node, failed, okOn):
		r.PodsTried, r.Skip = 0, cluster.PlatformSkipOneNamespace
	}
	b.noteOdd(counted, got, r.PodsOK > 0)
	st.count(&r, at)
	return r
}

// credible 一个都连不上时能不能算到节点头上：连不上的分在两个以上命名空间，
// 或同一个命名空间在别的节点上有连得上的。都不是时可能只是这个命名空间新加了网络策略
func credible(node string, failed []podTarget, okOn map[string]map[string]bool) bool {
	namespaces := map[string]bool{}
	for _, t := range failed {
		namespaces[t.namespace] = true
		for other := range okOn[t.namespace] {
			if other != node {
				return true
			}
		}
	}
	return len(namespaces) >= 2
}

// noteOdd 同一台节点上别的连得上、只有它连不上，连着几轮：不是节点的事，之后不再拿它当依据，换别的
func (b *reachBook) noteOdd(counted []podTarget, got attempts, nodeFine bool) {
	for _, t := range counted {
		st := b.stateOf(t.workload)
		if !nodeFine || got[t.address].OK {
			st.oddRounds = 0
			continue
		}
		if st.oddRounds++; st.oddRounds >= cluster.PlatformBadRounds {
			*st = tryState{triedAt: st.triedAt, misses: giveUpAfter}
		}
	}
}

// count 数连着几轮不通。节点本身就不通的那几轮不算（那是整台的事）；不知道的一轮不加也不清
func (st *nodeState) count(r *cluster.NodeReach, at time.Time) {
	switch {
	case r.PodsOK > 0:
		st.streak, st.since, st.lastOK = 0, time.Time{}, at
	case r.NodeKnown && !r.NodeOK:
		st.streak, st.since = 0, time.Time{}
	case r.PodsTried > 0:
		if st.streak == 0 {
			st.since = at
		}
		st.streak++
	}
	r.FailStreak, r.FailingSince, r.LastOKAt = st.streak, timeOrNil(st.since), timeOrNil(st.lastOK)
}

// forget 已经不在的节点与工作负载不再记着
func (b *reachBook) forget(in *inputs) {
	nodes, workloads := map[string]bool{}, map[string]bool{}
	for _, n := range in.nodes {
		nodes[n.name] = true
	}
	for _, list := range in.pods {
		for _, t := range list {
			workloads[t.workload] = true
		}
	}
	for name := range b.nodes {
		if !nodes[name] {
			delete(b.nodes, name)
		}
	}
	for w := range b.tried {
		if !workloads[w] {
			delete(b.tried, w)
		}
	}
}

func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
