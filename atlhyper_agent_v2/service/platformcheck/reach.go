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
	// nodeStreak 节点本身连着几轮连不上（以前连上过）
	nodeStreak int
	nodeSince  time.Time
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
	ok := connectedOn{namespaces: map[string]map[string]bool{}, workloads: map[string]map[string]bool{}}
	for node, targets := range picks {
		for _, t := range targets {
			if a, done := got[t.address]; done && a.OK {
				st := b.stateOf(t.workload)
				st.connectedAt, st.misses = at, 0
				ok.note(t, node)
			}
		}
	}
	out := make([]cluster.NodeReach, 0, len(in.nodes))
	for _, n := range in.nodes {
		out = append(out, b.observeNode(n.name, picks[n.name], got, ok, at))
	}
	return out
}

func (b *reachBook) observeNode(node string, targets []podTarget, got attempts, ok connectedOn, at time.Time) cluster.NodeReach {
	st := b.nodes[node]
	if st == nil {
		st = &nodeState{}
		b.nodes[node] = st
	}
	r := cluster.NodeReach{Node: node}
	if a, done := got[nodeKey(node)]; done {
		st.countNode(a.OK, at)
		r.NodeOK = a.OK
	}
	r.NodeKnown, r.NodeFailStreak, r.NodeFailingSince = st.kubeletSeen, st.nodeStreak, timeOrNil(st.nodeSince)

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
	case r.PodsOK == 0:
		if r.Skip = ok.doubt(node, failed); r.Skip != "" {
			r.PodsTried = 0
		}
	}
	b.noteOdd(counted, got, r.PodsOK > 0)
	st.count(&r, at)
	return r
}

// connectedOn 这一轮哪些命名空间、哪些工作负载在哪几台节点上有连得上的
type connectedOn struct {
	namespaces, workloads map[string]map[string]bool
}

func (c connectedOn) note(t podTarget, node string) {
	for key, set := range map[string]map[string]map[string]bool{t.namespace: c.namespaces, t.workload: c.workloads} {
		if set[key] == nil {
			set[key] = map[string]bool{}
		}
		set[key][node] = true
	}
}

func elsewhere(nodes map[string]bool, node string) bool {
	return len(nodes) > 1 || (len(nodes) == 1 && !nodes[node])
}

// doubt 一个都连不上时能不能算到节点头上；不能时给出为什么说不准，能时为空串。
//   - 连不上的里有一个，它的同一个工作负载在别的节点上连得上：策略按标签选 Pod，各个副本一样，是这台节点的事
//   - 否则至少要两个工作负载一起不通（只有一个时可能是它自己、或只对它的策略），
//     而且它们分在两个以上命名空间、或同一个命名空间在别的节点上有连得上的（否则可能是整个命名空间的策略）
func (c connectedOn) doubt(node string, failed []podTarget) string {
	namespaces, workloads, namespaceFine := map[string]bool{}, map[string]bool{}, false
	for _, t := range failed {
		if elsewhere(c.workloads[t.workload], node) {
			return ""
		}
		namespaces[t.namespace], workloads[t.workload] = true, true
		namespaceFine = namespaceFine || elsewhere(c.namespaces[t.namespace], node)
	}
	switch {
	case len(workloads) < 2:
		return cluster.PlatformSkipOneWorkload
	case len(namespaces) < 2 && !namespaceFine:
		return cluster.PlatformSkipOneNamespace
	}
	return ""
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

// countNode 数节点本身连着几轮连不上；从没连上过的不数（端口本来就不让连）
func (st *nodeState) countNode(ok bool, at time.Time) {
	switch {
	case ok:
		st.kubeletSeen, st.nodeStreak, st.nodeSince = true, 0, time.Time{}
	case st.kubeletSeen:
		if st.nodeStreak == 0 {
			st.nodeSince = at
		}
		st.nodeStreak++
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
