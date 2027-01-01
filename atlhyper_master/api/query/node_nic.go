package query

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// nicUrgency 一台节点几块网卡时取最要紧的一种：断着 > 断过 > 不知道 > 没断过；没连上的（没在用）最后
var nicUrgency = map[model.NICState]int{
	model.NICDown: 4, model.NICDropped: 3, model.NICUnknown: 2, model.NICSteady: 1, model.NICUnlinked: 0,
}

var nicTone = map[model.NICState]model.Tone{
	model.NICDown: model.ToneWarn, model.NICDropped: model.ToneWarn, model.NICUnknown: model.ToneUnknown, model.NICSteady: model.ToneOK, model.NICUnlinked: model.ToneOK,
}

// nodeNICView 节点的物理网卡最近断过没有；一块物理网卡都没采到时为不知道
func nodeNICView(nm *metrics.NodeMetrics) model.NodeNICView {
	out := model.NodeNICView{State: model.NICUnknown, NICs: []model.NICView{}}
	for i := range nm.Networks {
		n := &nm.Networks[i]
		if !metrics.PhysicalNIC(n.Interface) {
			continue
		}
		v := model.NICView{Name: n.Interface, State: nicState(n)}
		if c := n.Carrier; c != nil {
			v.Drops, v.CountedFrom = c.Drops, c.PartialFrom(nm.Timestamp)
			if last := c.LastDrop(); last != nil {
				at := last.Time()
				v.LastDropAt = &at
				if last.Loose() {
					before := last.At
					v.LastDropBefore = &before
				}
			}
			out.WindowHours = max(out.WindowHours, int(c.WindowSeconds/3600))
		}
		out.Drops += v.Drops
		if len(out.NICs) == 0 || nicUrgency[v.State] > nicUrgency[out.State] {
			out.State = v.State
		}
		out.NICs = append(out.NICs, v)
	}
	slices.SortStableFunc(out.NICs, func(a, b model.NICView) int {
		unlinked := func(v model.NICView) int {
			if v.State == model.NICUnlinked {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(unlinked(a), unlinked(b)), cmp.Compare(a.Name, b.Name))
	})
	out.Tone = nicTone[out.State]
	return out
}

func nicState(n *metrics.NodeNetwork) model.NICState {
	switch {
	case n.Carrier == nil:
		return model.NICUnknown
	case n.Carrier.DownSince != nil:
		return model.NICDown
	case n.Carrier.Drops > 0:
		return model.NICDropped
	case !n.Up:
		return model.NICUnlinked
	}
	return model.NICSteady
}
