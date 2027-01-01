package platformhealth

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// reachState 从 Agent 那台看一台节点
type reachState int

const (
	reachUnknown reachState = iota // 没有能当依据的
	reachOK
	reachFailing // 节点本身没有不通，上面的 Pod 连不上
	reachCut     // 整台连不上（以前连上过），而 K8s 说它就绪
	reachAway    // 不就绪或刚回来：现有的「节点不就绪」管
)

// reachOf 一台节点这一轮的样子
func reachOf(r round, n cluster.NodeReach) reachState {
	switch {
	case r.nodeAway(n.Node):
		return reachAway
	case n.NodeKnown && !n.NodeOK:
		return reachCut
	case n.PodsTried == 0:
		return reachUnknown
	case n.PodsOK > 0:
		return reachOK
	case !n.NodeKnown && r.nodesStale:
		return reachUnknown // 节点列表是上几轮的，kubelet 端口又从来连不上：说不出节点本身是好的
	}
	return reachFailing
}

// counted 不通的一台有没有数到轮数、从什么时候开始、数到第几轮
func counted(n cluster.NodeReach, st reachState, now time.Time) (rounds int, since time.Time) {
	if st == reachCut {
		return n.NodeFailStreak, sinceOr(n.NodeFailingSince, now)
	}
	return n.FailStreak, sinceOr(n.FailingSince, now)
}

// outlook 从 Agent 那台往外的路这一轮怎么样。所有检查都从那一台出去，路本身不通时，
// 哪一项「没答」都说明不了对方：etcd 与 DNS 下结论之前先看这里
type outlook struct {
	from   string
	states map[string]reachState
	// broken 已经判成出事的节点（Pod 连不上）；isolated 判成了 Agent 那台和别人之间不通
	broken   map[string]bool
	isolated bool
	// unsure 节点之间那一项整项说不清（自己被挡住、没有能对照的、认不出自己在哪台）；counting 别的全不通、还没都数到轮数
	unsure, counting bool
	// podsOn 上面有 Pod 连得上的节点；hostsOn 节点本身连得上的（kubelet 端口、API server 答了）
	podsOn, hostsOn map[string]bool
}

func newOutlook(r round) outlook {
	o := outlook{from: r.checks.FromNode, states: map[string]reachState{}, broken: map[string]bool{}, podsOn: map[string]bool{}, hostsOn: map[string]bool{}}
	for _, n := range r.checks.Nodes {
		o.states[n.Node] = reachOf(r, n)
		if n.PodsOK > 0 {
			o.podsOn[n.Node] = true
		}
		if n.NodeOK {
			o.hostsOn[n.Node] = true
		}
	}
	for _, c := range r.checks.Etcd {
		if answered(c) {
			o.hostsOn[c.Node] = true
		}
	}
	for _, c := range r.checks.DNS {
		if c.Kind == cluster.EndpointDNSPod && answered(c) {
			o.podsOn[c.Node] = true
		}
	}
	return o
}

// answered 对方答了（不论答得好不好、快不快、让不让问）：路是通的
func answered(c cluster.EndpointCheck) bool {
	switch c.ErrorType {
	case cluster.EndpointErrorTimeout, cluster.EndpointErrorRefused, cluster.EndpointErrorUnreachable, cluster.EndpointErrorOther:
		return false
	}
	return true
}

// reaches 有没有别的证据说 Agent 到这台节点的路是通的。节点之间那一项整项说不清时一律没有；别的全不通、还在数时，
// 只有 Agent 自己那台上的算。其余看：那台上别的连得上；
// 或别处（不算 Agent 自己那台：同一台上连得上说明不了往外）有连得上的。
// Agent 认不出自己在哪台时，要两台以上连得上才算 —— 只有一台时可能就是它自己
func (o outlook) reaches(node string, on ...map[string]bool) bool {
	if o.unsure || (o.counting && node != o.from) {
		return false
	}
	seen := map[string]bool{}
	for _, set := range on {
		for n := range set {
			seen[n] = true
		}
	}
	if seen[node] || (node != "" && node == o.from && len(seen) > 0) {
		return true
	}
	delete(seen, o.from)
	if o.from == "" {
		return len(seen) >= 2
	}
	return len(seen) >= 1
}

// beyondBreak 在断口的另一边：Agent 那台和别人之间不通时，别的节点上的都是
func (o outlook) beyondBreak(node string) bool { return o.isolated && node != o.from }

// blame 在断口另一边、或在出事的节点上的，算到哪台头上
func (o outlook) blame(node string) string {
	if o.isolated {
		return o.from
	}
	return node
}

// pathRow 没答、但 Agent 往外的路本来就不通：分不清是不是它的事。已经判成 Agent 那台的事时指向那台
func (o outlook) pathRow(key string) model.PlatformRow {
	row := unknownRow(key, model.NewPhrase(model.PlatformUnknownPath, nil))
	if o.isolated {
		row.Subject = nodeSubject(o.from)
	}
	return row
}
