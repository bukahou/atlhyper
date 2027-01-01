package insight

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/slo"
)

const (
	// kpiMinPoints 最近 1 小时至少有这么多分钟有数才说得出「多在多少」
	kpiMinPoints = 10
	// kpiSlack 高出、低出那段范围这么多倍以内算差不多
	kpiSlack = 1.2
	// kpiQuietRPS 每秒请求数都在这以下时本来就接近 0，不比
	kpiQuietRPS = 0.1
	// kpiPulledFactor 最慢的入口比全站高这么多倍，算是它拉高的
	kpiPulledFactor = 1.5
)

// calmKPIs 三个数：对外请求、失败的请求、对外的 P95
func calmKPIs(sig *model.OverviewSignals) []model.BriefKPI {
	return []model.BriefKPI{rpsKPI(sig), failedKPI(sig), p95KPI(sig)}
}

func emptyKPI(key, unit string) model.BriefKPI {
	return model.BriefKPI{Key: key, Unit: unit, Tone: model.ToneOK, Note: model.NewPhrase(phrases.CodeKPINoData, nil)}
}

func rpsKPI(sig *model.OverviewSignals) model.BriefKPI {
	k := emptyKPI("rps", "rps")
	if k.Value = lastOf(sig.RPS); k.Value == nil {
		return k
	}
	low, high, ok := hourRange(sig.RPS)
	switch {
	case !ok:
		k.Note = model.NewPhrase(phrases.CodeKPITooShort, nil)
	case near(*k.Value, low, high) || max(*k.Value, high) < kpiQuietRPS:
		k.Note = model.NewPhrase(phrases.CodeKPISame, nil)
	default:
		k.Note = model.NewPhrase(phrases.CodeKPIHourRPS, map[string]any{"low": low, "high": high})
	}
	return k
}

// failedKPI 只写几个里失败几个：失败率高不高由事件与「值得看一眼」说
func failedKPI(sig *model.OverviewSignals) model.BriefKPI {
	k := emptyKPI("failed", "count")
	if sig.Failed != nil {
		v := float64(*sig.Failed)
		k.Value = &v
		k.Note = model.NewPhrase(phrases.CodeKPIFailedOf, map[string]any{"minutes": int(slo.IngressRecentWindow.Minutes()), "count": sig.Requests})
	}
	return k
}

func p95KPI(sig *model.OverviewSignals) model.BriefKPI {
	k := emptyKPI("p95", "ms")
	if k.Value = lastOf(sig.P95Ms); k.Value == nil {
		return k
	}
	low, high, ok := hourRange(sig.P95Ms)
	if !ok {
		k.Note = model.NewPhrase(phrases.CodeKPITooShort, nil)
		return k
	}
	params := map[string]any{"lowMs": low, "highMs": high}
	k.Note = model.NewPhrase(phrases.CodeKPIHourMs, params)
	if *k.Value > high*kpiSlack && !sig.P95Estimated {
		k.Tone = model.ToneWarn
		if len(sig.Ingresses) > 1 && sig.Ingresses[0].P95Ms > *k.Value*kpiPulledFactor {
			params["service"] = sig.Ingresses[0].Name
			k.Note = model.NewPhrase(phrases.CodeKPIPulledBy, params)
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
