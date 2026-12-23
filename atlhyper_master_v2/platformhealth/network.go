package platformhealth

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// reachState 从 Agent 那台看一台节点
type reachState int

const (
	reachUnknown reachState = iota // 没有能当依据的
	reachOK
	reachFailing // 节点本身没有不通，上面的 Pod 连不上
	reachAway    // 整台不通、不就绪或刚回来：不归这一项管
)

func reachOf(r round, n cluster.NodeReach) reachState {
	switch {
	case r.nodeAway(n.Node), n.NodeKnown && !n.NodeOK:
		return reachAway
	case n.PodsTried == 0:
		return reachUnknown
	case n.PodsOK > 0:
		return reachOK
	}
	return reachFailing
}

// judgeNetwork 节点之间。
//   - 一台连着几轮不通、别的有通的 → 是那一台
//   - 别的（至少两台）全不通、Agent 自己那台上的没有不通 → 是 Agent 那台和别人之间不通
//   - 连自己那台上的都连不上 → 分不清（多半是新的网络策略），说不知道
//   - 都不通、还没都到轮数 → 先等，免得先说成某一台、下一轮又改口
func judgeNetwork(r round) verdict {
	c := r.checks
	states := map[string]reachState{}
	var failing, confirmed []cluster.NodeReach
	remoteOK, remoteJudged, remoteFailing, remoteConfirmed := 0, 0, 0, 0
	for _, n := range c.Nodes {
		st := reachOf(r, n)
		states[n.Node] = st
		remote := n.Node != c.FromNode
		if st == reachOK || st == reachFailing {
			if remote {
				remoteJudged++
			}
		}
		if st == reachOK && remote {
			remoteOK++
		}
		if st != reachFailing {
			continue
		}
		failing = append(failing, n)
		if remote {
			remoteFailing++
		}
		if n.FailStreak >= cluster.PlatformBadRounds {
			confirmed = append(confirmed, n)
			if remote {
				remoteConfirmed++
			}
		}
	}
	// 这一轮下不了结论的：没查到的，与不通但还没到轮数的（Agent 刚重启、从头数）
	v := verdict{unknownNodes: map[string]bool{}}
	for node, st := range states {
		if st != reachOK {
			v.unknownNodes[node] = true
		}
	}
	allRemoteFailing := remoteJudged >= 2 && remoteFailing == remoteJudged
	switch {
	case allRemoteFailing && states[c.FromNode] == reachFailing:
		v.unknown = true
		v.row = rowOf(model.PlatformRowNodeNetwork, model.ToneUnknown, model.PlatformNetworkBlocked, map[string]any{"from": c.FromNode})
		return v
	case allRemoteFailing && c.FromNode != "":
		if remoteConfirmed < remoteFailing {
			v.unknown = true // 还没都到轮数：不下结论，上一轮的先留着
			v.row = pendingRow(c, failing)
			return v
		}
		v.faults = []aiops.PlatformFault{isolatedFault(c, confirmed, r.now)}
		v.row = rowOf(model.PlatformRowNodeNetwork, model.ToneCrit, model.PlatformNetworkIsolated, map[string]any{"from": c.FromNode})
		v.row.Subject = nodeSubject(c.FromNode)
		return v
	}
	for _, n := range confirmed {
		v.faults = append(v.faults, brokenFault(c.FromNode, n, r.now))
	}
	v.row = networkRow(r, states, failing, v.faults)
	return v
}

func brokenFault(from string, n cluster.NodeReach, now time.Time) aiops.PlatformFault {
	return aiops.PlatformFault{SubjectKey: nodeSubject(n.Node), Node: n.Node, Metric: aiops.MetricPodNetwork, Reason: aiops.PlatformPodsUnreachable,
		Since: sinceOr(n.FailingSince, now), Risk: model.PlatformRiskHigh,
		Detail: fmt.Sprintf("从 %s 连不上 %s 上的 Pod（试了 %d 个，连着 %d 轮一个都不通），节点本身%s", seenFrom(from), n.Node, n.PodsTried, n.FailStreak, nodeItself(n))}
}

func isolatedFault(c *cluster.PlatformChecks, confirmed []cluster.NodeReach, now time.Time) aiops.PlatformFault {
	since := now
	for _, n := range confirmed {
		if at := sinceOr(n.FailingSince, now); at.Before(since) {
			since = at
		}
	}
	return aiops.PlatformFault{SubjectKey: nodeSubject(c.FromNode), Node: c.FromNode, Metric: aiops.MetricPodNetwork, Reason: aiops.PlatformNodeIsolated,
		Since: since, Risk: model.PlatformRiskHigh,
		Detail: fmt.Sprintf("%s 和其他节点之间不通：从它这里（Agent 在这台上）连另外 %d 台上的 Pod，连着 %d 轮一个都不通", c.FromNode, len(confirmed), cluster.PlatformBadRounds)}
}

func seenFrom(from string) string {
	if from == "" {
		return "Agent"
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
func pendingRow(c *cluster.PlatformChecks, failing []cluster.NodeReach) model.PlatformRow {
	worst := failing[0]
	for _, n := range failing[1:] {
		if n.FailStreak > worst.FailStreak {
			worst = n
		}
	}
	return rowOf(model.PlatformRowNodeNetwork, model.ToneWarn, model.PlatformNetworkPending,
		map[string]any{"node": worst.Node, "from": c.FromNode, "rounds": worst.FailStreak, "need": cluster.PlatformBadRounds})
}

// networkRow 页面上的一行：出事的 → 还在看的 → 整台不通的 → 不知道的 → 都正常
func networkRow(r round, states map[string]reachState, failing []cluster.NodeReach, faults []aiops.PlatformFault) model.PlatformRow {
	c := r.checks
	if len(faults) > 0 {
		row := rowOf(model.PlatformRowNodeNetwork, model.ToneCrit, model.PlatformNetworkBroken, map[string]any{"node": faults[0].Node, "from": c.FromNode})
		if len(faults) > 1 {
			row.Text.Code, row.Text.Params["count"] = model.PlatformNetworkBrokenMore, len(faults)
		}
		row.Subject = faults[0].SubjectKey
		return row
	}
	if len(failing) > 0 {
		return pendingRow(c, failing)
	}
	fine := 0
	var unknown *cluster.NodeReach
	for i, n := range c.Nodes {
		switch states[n.Node] {
		case reachAway:
			row := rowOf(model.PlatformRowNodeNetwork, model.ToneWarn, model.PlatformNetworkNodeUnreachable, map[string]any{"node": n.Node, "from": c.FromNode})
			if r.nodeAway(n.Node) {
				row.Text = model.NewPhrase(model.PlatformNetworkNodeAway, map[string]any{"node": n.Node})
			}
			row.Subject = nodeSubject(n.Node)
			return row
		case reachOK:
			fine++
		case reachUnknown:
			if n.Node != c.FromNode && unknown == nil {
				unknown = &c.Nodes[i]
			}
		}
	}
	if len(c.Nodes) <= 1 {
		return rowOf(model.PlatformRowNodeNetwork, model.ToneUnknown, model.PlatformNetworkSingleNode, nil)
	}
	if unknown != nil {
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
