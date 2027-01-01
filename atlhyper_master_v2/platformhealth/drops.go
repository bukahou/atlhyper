package platformhealth

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

const (
	// dropsStaleAfter 查得比这早就不当成现在的（Agent 一分钟查一次，失败时沿用上一次的）
	dropsStaleAfter = 5 * time.Minute
	// maxDropLines 比平时多的最多写几句；maxDropItems 给 AI 看的最多几条
	maxDropLines = 5
	maxDropItems = 20
)

// viewDrops 各节点的网络层丢的包，和平时比。只作证据：⛔ 不判成出事、不进总的状态。没有采集这一项时为 nil
func viewDrops(r round) *model.PlatformDrops {
	if r.snap.OTel == nil || r.snap.OTel.PacketDrops == nil || len(r.snap.OTel.PacketDrops.Nodes) == 0 {
		return nil
	}
	drops := r.snap.OTel.PacketDrops
	if r.agentNow().Sub(drops.CheckedAt) > dropsStaleAfter {
		return dropsWithoutData()
	}
	minutes := drops.WindowSeconds / 60
	out := &model.PlatformDrops{Lines: []model.Phrase{}, Items: []model.PlatformDropItem{}}
	known, learning := map[string]bool{}, false
	for _, n := range drops.Nodes {
		if !n.Known {
			continue
		}
		known[n.Node] = true
		usualKnown := n.UsualWindows >= model.DropUsualMinWindows
		learning = learning || !usualKnown
		for _, reason := range n.Reasons {
			item := model.PlatformDropItem{Node: n.Node, Reason: reason.Reason, Raw: rawDropReasons(reason), Protocols: reason.Protocols, Count: reason.Count}
			if usualKnown {
				item.Usual, item.More = &reason.Usual, moreThanUsual(reason)
			}
			out.Items = append(out.Items, item)
		}
	}
	if len(known) == 0 {
		return dropsWithoutData()
	}
	slices.SortStableFunc(out.Items, func(a, b model.PlatformDropItem) int { return cmp.Compare(dropRank(b), dropRank(a)) })
	for _, item := range out.Items {
		if !item.More || len(out.Lines) == maxDropLines {
			break
		}
		params := map[string]any{"node": item.Node, "reason": knownDropReason(item.Reason), "raw": strings.Join(item.Raw, "、"), "minutes": minutes, "count": item.Count}
		code := model.PlatformDropsNew
		if *item.Usual > 0 {
			code, params["usual"] = model.PlatformDropsMore, *item.Usual
		}
		out.Lines = append(out.Lines, model.NewPhrase(code, params))
	}
	out.Items = out.Items[:min(len(out.Items), maxDropItems)]
	if len(out.Lines) > 0 {
		out.Tone = model.ToneWarn
		return out
	}
	out.Tone = model.ToneUnknown
	switch missing := r.readyWithout(known); {
	case missing != "":
		out.Lines = append(out.Lines, model.NewPhrase(model.PlatformDropsPartial, map[string]any{"node": missing}))
	case learning:
		out.Lines = append(out.Lines, model.NewPhrase(model.PlatformDropsLearning, nil))
	default:
		out.Tone = model.ToneOK
		out.Lines = append(out.Lines, model.NewPhrase(model.PlatformDropsOK, nil))
	}
	return out
}

// moreThanUsual 比平时多：不止几个，也不是平时那几种一直有的
func moreThanUsual(r metrics.DropReason) bool {
	return r.Count >= model.DropNotableMin && r.Count >= model.DropNotableTimes*r.Usual
}

// dropRank 排先后：比平时多的在前、多得越厉害越靠前，其余按个数
func dropRank(item model.PlatformDropItem) float64 {
	if item.More {
		return 1e12 + float64(item.Count)/float64(*item.Usual+1)
	}
	return float64(item.Count)
}

func dropsWithoutData() *model.PlatformDrops {
	return &model.PlatformDrops{Tone: model.ToneUnknown, Lines: []model.Phrase{model.NewPhrase(model.PlatformDropsNoData, nil)}, Items: []model.PlatformDropItem{}}
}
