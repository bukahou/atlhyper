package platformhealth

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// badNode 这一轮不通的一台
type badNode struct {
	cluster.NodeReach
	state  reachState
	rounds int
	since  time.Time
}

func (b badNode) confirmed() bool { return b.rounds >= cluster.PlatformBadRounds }

// judgeNetwork 节点之间。先看不通的是谁，再看有没有连得上的能证明 Agent 自己没有问题：
//   - 哪台上的 Pod 都连不上 → 分不清（多半是新的网络策略），说不知道
//   - 别的（至少两台）全不通、Agent 自己那台上的连得上 → 是 Agent 那台和别人之间不通；还没都到轮数时先等，
//     免得先说成某一台、下一轮又改口
//   - 别的有通的、一台上的 Pod 连着几轮不通 → 是那一台。整台连不上的交给「节点不就绪」，不另开
//   - Agent 认不出自己在哪台、又只剩一台通 → 分不清是谁的事
func judgeNetwork(r round, o *outlook) verdict {
	// 这一轮下不了结论的：没查到的，与不通但还没到轮数的（Agent 刚重启、从头数）
	v := verdict{unknownNodes: map[string]bool{}}
	var bad []badNode
	fine, fineElsewhere, badElsewhere := 0, 0, 0
	for _, n := range r.checks.Nodes {
		st := o.states[n.Node]
		if st == reachOK {
			fine++
			if n.Node != o.from {
				fineElsewhere++
			}
			continue
		}
		v.unknownNodes[n.Node] = true
		if st == reachFailing || st == reachCut {
			b := badNode{NodeReach: n, state: st}
			b.rounds, b.since = counted(n, st, r.now)
			bad = append(bad, b)
			if n.Node != o.from {
				badElsewhere++
			}
		}
	}
	unclear := func(code string, params map[string]any) verdict {
		o.unsure = true
		v.unknown, v.row = true, unknownRow(model.PlatformRowNodeNetwork, model.NewPhrase(code, params))
		return v
	}
	switch {
	case len(bad) == 0:
	case fine == 0 && (o.from == "" || o.states[o.from] == reachFailing):
		return unclear(model.PlatformNetworkBlocked, map[string]any{"from": o.from})
	case fine == 0:
		return unclear(model.PlatformNetworkUnclear, map[string]any{"from": o.from})
	case o.from == "" && fine == 1 && len(bad) >= 2:
		return unclear(model.PlatformNetworkUnknownSelf, map[string]any{"node": onlyNode(o.states, reachOK)})
	case o.from != "" && fineElsewhere == 0 && badElsewhere >= 2:
		return judgeIsolated(r, o, v, bad)
	}
	for _, b := range bad {
		if b.state == reachFailing && b.confirmed() {
			o.broken[b.Node] = true
			v.faults = append(v.faults, brokenFault(o.from, b))
		}
	}
	v.row = networkRow(r, o, bad, v.faults)
	return v
}

// judgeIsolated 别的每一台都不通、Agent 自己那台上的连得上：都数到轮数才算
func judgeIsolated(r round, o *outlook, v verdict, bad []badNode) verdict {
	for _, b := range bad {
		if !b.confirmed() {
			o.counting = true
			v.unknown, v.row = true, pendingRow(o.from, bad)
			return v
		}
	}
	o.isolated = true
	v.faults = []aiops.PlatformFault{isolatedFault(o.from, bad, r.now)}
	v.row = rowOf(model.PlatformRowNodeNetwork, model.ToneCrit, model.PlatformNetworkIsolated, map[string]any{"from": o.from})
	v.row.Subject = nodeSubject(o.from)
	return v
}

func onlyNode(states map[string]reachState, want reachState) string {
	for node, st := range states {
		if st == want {
			return node
		}
	}
	return ""
}

func brokenFault(from string, b badNode) aiops.PlatformFault {
	return aiops.PlatformFault{SubjectKey: nodeSubject(b.Node), Node: b.Node, Metric: aiops.MetricPodNetwork, Reason: aiops.PlatformPodsUnreachable,
		Since: b.since, Risk: model.PlatformRiskHigh,
		Detail: fmt.Sprintf("从 %s 连不上 %s 上的 Pod（试了 %d 个，连着 %d 轮一个都不通），节点本身%s", seenFrom(from), b.Node, b.PodsTried, b.rounds, nodeItself(b.NodeReach))}
}

func isolatedFault(from string, bad []badNode, now time.Time) aiops.PlatformFault {
	since, cut := now, 0
	for _, b := range bad {
		if b.since.Before(since) {
			since = b.since
		}
		if b.state == reachCut {
			cut++
		}
	}
	what := "台上的 Pod，"
	if cut == len(bad) {
		what = "台，节点与上面的 Pod "
	}
	return aiops.PlatformFault{SubjectKey: nodeSubject(from), Node: from, Metric: aiops.MetricPodNetwork, Reason: aiops.PlatformNodeIsolated,
		Since: since, Risk: model.PlatformRiskHigh,
		Detail: fmt.Sprintf("%s 和其他节点之间不通：从它这里（Station 在这台上）连另外 %d %s连着 %d 轮一个都不通", from, len(bad), what, cluster.PlatformBadRounds)}
}

func seenFrom(from string) string {
	if from == "" {
		return "Station"
	}
	return from
}

func nodeItself(n cluster.NodeReach) string {
	if n.NodeKnown {
		return "是通的"
	}
	return "在 K8s 里是就绪的"
}

// pendingRow 连不上、还没到算出事的轮数：写轮数最多的那台
func pendingRow(from string, bad []badNode) model.PlatformRow {
	worst := bad[0]
	for _, b := range bad[1:] {
		if b.rounds > worst.rounds {
			worst = b
		}
	}
	return rowOf(model.PlatformRowNodeNetwork, model.ToneWarn, model.PlatformNetworkPending,
		map[string]any{"node": worst.Node, "from": from, "rounds": worst.rounds, "need": cluster.PlatformBadRounds})
}

// networkRow 页面上的一行：出事的 → 还在看的 → 整台不通的 → 不就绪的 → 不知道的 → 都正常
func networkRow(r round, o *outlook, bad []badNode, faults []aiops.PlatformFault) model.PlatformRow {
	c := r.checks
	if len(faults) > 0 {
		row := rowOf(model.PlatformRowNodeNetwork, model.ToneCrit, model.PlatformNetworkBroken, map[string]any{"node": faults[0].Node, "from": c.FromNode})
		if len(faults) > 1 {
			row.Text.Code, row.Text.Params["count"] = model.PlatformNetworkBrokenMore, len(faults)
		}
		row.Subject = faults[0].SubjectKey
		return row
	}
	var failing []badNode
	for _, b := range bad {
		if b.state == reachFailing {
			failing = append(failing, b)
		}
	}
	if len(failing) > 0 {
		return pendingRow(c.FromNode, failing)
	}
	fine := 0
	var away, unknown *cluster.NodeReach
	for i, n := range c.Nodes {
		switch st := o.states[n.Node]; {
		case st == reachOK:
			fine++
		case st == reachAway && away == nil:
			away = &c.Nodes[i]
		case st == reachUnknown && n.Node != c.FromNode && unknown == nil:
			unknown = &c.Nodes[i]
		}
	}
	switch {
	case len(bad) > 0:
		row := rowOf(model.PlatformRowNodeNetwork, model.ToneWarn, model.PlatformNetworkNodeUnreachable, map[string]any{"node": bad[0].Node, "from": c.FromNode})
		row.Subject = nodeSubject(bad[0].Node)
		return row
	case away != nil:
		row := rowOf(model.PlatformRowNodeNetwork, model.ToneWarn, model.PlatformNetworkNodeAway, map[string]any{"node": away.Node})
		row.Subject = nodeSubject(away.Node)
		return row
	case len(c.Nodes) <= 1:
		return rowOf(model.PlatformRowNodeNetwork, model.ToneUnknown, model.PlatformNetworkSingleNode, nil)
	case unknown != nil:
		return unknownNodeRow(c, *unknown)
	}
	return rowOf(model.PlatformRowNodeNetwork, model.ToneOK, model.PlatformNetworkOK, map[string]any{"nodes": fine, "from": c.FromNode})
}

func unknownNodeRow(c *cluster.PlatformChecks, n cluster.NodeReach) model.PlatformRow {
	params := map[string]any{"node": n.Node}
	code := model.PlatformNetworkNoTarget
	switch n.Skip {
	case cluster.PlatformSkipNeverConnected:
		code, params["since"] = model.PlatformNetworkNeverConnected, c.StartedAt.UTC().Format(time.RFC3339)
	case cluster.PlatformSkipOneNamespace:
		code = model.PlatformNetworkOneNamespace
	case cluster.PlatformSkipOneWorkload:
		code = model.PlatformNetworkOneWorkload
	}
	return rowOf(model.PlatformRowNodeNetwork, model.ToneUnknown, code, params)
}
