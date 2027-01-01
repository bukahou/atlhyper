package chain

import (
	"cmp"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

const (
	// nicNear 开始前后多久之内网口断过的算同一时刻
	nicNear = 5 * time.Minute
	// nicOnsetEarlier 有的一环比事件的开始时刻早：按最早的一环往前看，最多早这么多
	nicOnsetEarlier = 30 * time.Minute
	// nicNodesNamed 断过的节点不超过这么多台时各写一句；再多多半是交换机，只写几台
	nicNodesNamed = 2
)

// NICDropRows 变更记录里这一段的「节点的网卡断开过」；读不到为空
type NICDropRows func(from, to time.Time) []model.ChangeItem

// nodeNICDrops 一台节点的几块网口合起来
type nodeNICDrops struct {
	node  string
	times int
	at    time.Time // 最早的一次
	down  bool      // 断开之后还没连回来
}

func (n *nodeNICDrops) add(times int, at time.Time) {
	if n.times == 0 || at.Before(n.at) {
		n.at = at
	}
	n.times += times
}

// WithNICDropsNear 事件开始前后几分钟里有节点（不论是不是事件里的）的网口断过：写进第一屏的归纳。只说同一时刻有这件事，不判断是不是它引起的，不动源头。
// 快照盖得住这一段的节点按快照数（变更记录里反复断开的攒十分钟才记一条，当时还不全）；盖不住的、已经不在的按变更记录
func WithNICDropsNear(c *model.IncidentChain, detail *aiops.IncidentDetail, snap *cluster.ClusterSnapshot, rows NICDropRows) {
	from, to := earliestOnset(c, detail.StartedAt).Add(-nicNear), detail.StartedAt.Add(nicNear)
	var found []nodeNICDrops
	covered := map[string]bool{}
	if snap != nil && snap.OTel != nil {
		for i := range snap.OTel.MetricsNodes {
			drops, ok := nicDropsOf(&snap.OTel.MetricsNodes[i], from, to)
			if covered[drops.node] = ok; ok && drops.times > 0 {
				found = append(found, drops)
			}
		}
	}
	if rows != nil {
		found = append(found, recordedNICDrops(rows(from, to), covered)...)
	}
	slices.SortFunc(found, func(a, b nodeNICDrops) int { return cmp.Or(a.at.Compare(b.at), cmp.Compare(a.node, b.node)) })
	c.Brief.Nearby = append(c.Brief.Nearby, nicPhrases(found)...)
}

// earliestOnset 事件自己的各环里最早开始出问题的时刻，不晚于事件的开始
func earliestOnset(c *model.IncidentChain, startedAt time.Time) time.Time {
	earliest := startedAt
	for i := range c.Lanes {
		l := &c.Lanes[i]
		if l.Linked != nil || l.OnsetIndex == nil || *l.OnsetIndex >= len(c.Timestamps) {
			continue
		}
		if at, err := time.Parse(time.RFC3339, c.Timestamps[*l.OnsetIndex]); err == nil && at.Before(earliest) {
			earliest = at
		}
	}
	if limit := startedAt.Add(-nicOnsetEarlier); earliest.Before(limit) {
		return limit
	}
	return earliest
}

// nicDropsOf 一台节点的物理网口这一段里断过几次；数据盖不住这一段的 ok = false
func nicDropsOf(node *metrics.NodeMetrics, from, to time.Time) (drops nodeNICDrops, ok bool) {
	drops.node = node.NodeName
	for _, n := range node.Networks {
		if n.Carrier == nil || !metrics.PhysicalNIC(n.Interface) {
			continue
		}
		if n.Carrier.From.After(from) {
			return drops, false
		}
		ok = true
		for _, d := range n.Carrier.DropsWithin(from, to) {
			drops.add(d.Times, d.Time().UTC())
			drops.down = drops.down || n.Carrier.DownSince != nil && n.Carrier.DownSince.Equal(d.At)
		}
	}
	return drops, ok
}

func recordedNICDrops(rows []model.ChangeItem, covered map[string]bool) []nodeNICDrops {
	var out []nodeNICDrops
	for _, row := range rows {
		var d struct {
			Times int `json:"times"`
		}
		at, err := time.Parse(time.RFC3339, row.At)
		if err != nil || covered[row.Entity.Name] || json.Unmarshal(row.Detail, &d) != nil || d.Times <= 0 {
			continue
		}
		i := slices.IndexFunc(out, func(n nodeNICDrops) bool { return n.node == row.Entity.Name })
		if i < 0 {
			out, i = append(out, nodeNICDrops{node: row.Entity.Name}), len(out)
		}
		out[i].add(d.Times, at.UTC())
	}
	return out
}

func nicPhrases(found []nodeNICDrops) []model.Phrase {
	at := func(t time.Time) string { return t.Format(time.RFC3339) }
	if len(found) > nicNodesNamed {
		return []model.Phrase{model.NewPhrase(phrases.CodeIncidentNICDroppedNodes, map[string]any{"count": len(found), "at": at(found[0].at)})}
	}
	var out []model.Phrase
	for _, n := range found {
		if n.down {
			out = append(out, model.NewPhrase(phrases.CodeIncidentNICDown, map[string]any{"node": n.node, "at": at(n.at)}))
			continue
		}
		out = append(out, model.NewPhrase(phrases.CodeIncidentNICDropped, map[string]any{"node": n.node, "count": n.times, "at": at(n.at)}))
	}
	return out
}
