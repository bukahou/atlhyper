package chain

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// nicCoverSlack 数据比时间轴起点晚这么久以内算盖住了
const nicCoverSlack = 10 * time.Minute

// nicSection 一台节点的物理网卡在时间轴里断过没有；dropped 为真 = 断过。
// 断过的一块一条；没断过、没有数据（或盖不住这一段）各有说法。没在用的网卡（没连上、也没断过）不看
func nicSection(snap *cluster.ClusterSnapshot, node string, window model.ChainWindow) (sec model.EvidenceSection, dropped bool) {
	sec = list(phrases.CodeEvidenceNIC)
	sec.Title.Params["node"] = node
	from, errFrom := time.Parse(time.RFC3339, window.From)
	to, errTo := time.Parse(time.RFC3339, window.To)
	if errFrom != nil || errTo != nil {
		return withItem(sec, model.ToneOK, phrases.CodeEvidenceNICUnknown, nil), false
	}
	covered, uncovered := 0, 0
	for _, n := range nodeNetworks(snap, node) {
		if !metrics.PhysicalNIC(n.Interface) {
			continue
		}
		if drops := n.Carrier.DropsWithin(from, to.Add(time.Minute)); len(drops) > 0 {
			times := 0
			for _, d := range drops {
				times += d.Times
			}
			code := phrases.CodeEvidenceNICDropped
			if n.Carrier.DownSince != nil {
				code = phrases.CodeEvidenceNICDown
			}
			sec = withItem(sec, model.ToneWarn, code, map[string]any{"nic": n.Interface, "count": times, "lastAt": drops[len(drops)-1].Time().UTC().Format(time.RFC3339)})
			continue
		}
		switch {
		case n.Carrier != nil && !n.Up: // 没在用
		case n.Carrier != nil && !n.Carrier.From.After(from.Add(nicCoverSlack)):
			covered++
		default:
			uncovered++
		}
	}
	switch {
	case len(sec.Items) > 0:
		return sec, true
	case covered > 0 && uncovered == 0:
		return withItem(sec, model.ToneOK, phrases.CodeEvidenceNICOK, nil), false
	}
	return withItem(sec, model.ToneOK, phrases.CodeEvidenceNICUnknown, nil), false
}

func nodeNetworks(snap *cluster.ClusterSnapshot, node string) []metrics.NodeNetwork {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	for i := range snap.OTel.MetricsNodes {
		if snap.OTel.MetricsNodes[i].NodeName == node {
			return snap.OTel.MetricsNodes[i].Networks
		}
	}
	return nil
}
