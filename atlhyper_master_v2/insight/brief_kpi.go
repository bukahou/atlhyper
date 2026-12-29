package insight

import (
	"slices"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/slo"
)

const (
	kpiMinutes = 60
	// kpiMinPoints 最近 1 小时至少有这么多分钟有数才说得出「多在多少」
	kpiMinPoints = 10
	// kpiSlack 高出、低出那段范围这么多倍以内算差不多
	kpiSlack = 1.2
	// kpiQuietRPS 每秒请求数都在这以下时本来就接近 0，不比
	kpiQuietRPS = 0.1
	// kpiPulledFactor 最慢的入口比全站高这么多倍，算是它拉高的
	kpiPulledFactor = 1.5
)

// calmKPIs 四个数：对外请求、失败的请求、对外的 P95、节点最高用量
func calmKPIs(sig *model.OverviewSignals, nodes []model.NodeMetricsView, usual *model.BriefRange) []model.BriefKPI {
	return []model.BriefKPI{rpsKPI(sig), failedKPI(sig), p95KPI(sig, usual), nodeKPI(nodes)}
}

func emptyKPI(key, unit string) model.BriefKPI {
	return model.BriefKPI{Key: key, Unit: unit, Tone: model.ToneOK, Note: model.NewPhrase(CodeKPINoData, nil)}
}

func rpsKPI(sig *model.OverviewSignals) model.BriefKPI {
	k := emptyKPI("rps", "rps")
	if k.Value = lastOf(sig.RPS); k.Value == nil {
		return k
	}
	low, high, ok := hourRange(sig.RPS)
	switch {
	case !ok:
		k.Note = model.NewPhrase(CodeKPITooShort, nil)
	case near(*k.Value, low, high) || max(*k.Value, high) < kpiQuietRPS:
		k.Note = model.NewPhrase(CodeKPISame, nil)
	default:
		k.Note = model.NewPhrase(CodeKPIHourRPS, map[string]any{"low": low, "high": high})
	}
	return k
}

// failedKPI 只写几个里失败几个：失败率高不高由事件与「值得看一眼」说
func failedKPI(sig *model.OverviewSignals) model.BriefKPI {
	k := emptyKPI("failed", "count")
	if sig.Failed != nil {
		v := float64(*sig.Failed)
		k.Value = &v
		k.Note = model.NewPhrase(CodeKPIFailedOf, map[string]any{"minutes": int(slo.IngressRecentWindow.Minutes()), "count": sig.Requests})
	}
	return k
}

func p95KPI(sig *model.OverviewSignals, usual *model.BriefRange) model.BriefKPI {
	k := emptyKPI("p95", "ms")
	if k.Value = lastOf(sig.P95Ms); k.Value == nil {
		return k
	}
	if usual == nil {
		k.Note = model.NewPhrase(CodeKPITooShort, nil)
		return k
	}
	params := map[string]any{"lowMs": usual.LowMs, "highMs": usual.HighMs}
	k.Note = model.NewPhrase(CodeKPIHourMs, params)
	if *k.Value > usual.HighMs*kpiSlack && !sig.P95Estimated {
		k.Tone = model.ToneWarn
		if len(sig.Ingresses) > 1 && sig.Ingresses[0].P95Ms > *k.Value*kpiPulledFactor {
			params["service"] = sig.Ingresses[0].Name
			k.Note = model.NewPhrase(CodeKPIPulledBy, params)
		}
	}
	return k
}

// nodeKPI 各节点的内存与主磁盘里用得最多的一处；吃不吃紧与节点表同一个判断
func nodeKPI(nodes []model.NodeMetricsView) model.BriefKPI {
	k := emptyKPI("node", "percent")
	for i := range nodes {
		n := &nodes[i]
		usage := map[string]float64{"memory": n.Memory.UsagePct}
		if d := n.PrimaryDiskIndex; d != nil && *d < len(n.Disks) {
			usage["disk"] = n.Disks[*d].UsagePct
		}
		for _, of := range []string{"memory", "disk"} {
			v, ok := usage[of]
			if !ok || v <= 0 || k.Value != nil && v <= *k.Value {
				continue
			}
			k.Value, k.Of, k.Tone = &v, of, model.ToneOK
			k.Note = model.NewPhrase(CodeKPINodeOK, map[string]any{"node": n.NodeName})
			if n.Status.Tone == model.ToneWarn || n.Status.Tone == model.ToneCrit {
				k.Tone = n.Status.Tone
				k.Note = model.NewPhrase(CodeKPINodeTight, map[string]any{"node": n.NodeName})
			}
		}
	}
	return k
}

// hourRange 最近 1 小时多在多少：去掉最低、最高各一成；点太少时 ok 为 false
func hourRange(series []*float64) (low, high float64, ok bool) {
	points := make([]float64, 0, len(series))
	for _, v := range series {
		if v != nil {
			points = append(points, *v)
		}
	}
	if len(points) < kpiMinPoints {
		return 0, 0, false
	}
	slices.Sort(points)
	cut := len(points) / 10
	return points[cut], points[len(points)-1-cut], true
}

func near(v, low, high float64) bool { return v >= low/kpiSlack && v <= high*kpiSlack }

// lastOf 最后一个有数的点
func lastOf(series []*float64) *float64 {
	for i := len(series) - 1; i >= 0; i-- {
		if series[i] != nil {
			v := *series[i]
			return &v
		}
	}
	return nil
}
