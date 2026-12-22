package insight

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/slo"
)

// 四个数下面那句的门槛：最近 5 分钟比 1 小时平均高 / 低多少算变了；P95 被哪个入口拉高
const (
	kpiMinutes       = 60
	kpiRecentMinutes = 5
	kpiChangePct     = 20.0
	// kpiRiskChangePoints 风险分（0–100）按分数差说：最近 5 分钟比 1 小时平均差这么多分才算变了
	kpiRiskChangePoints = 5.0
	kpiPulledFactor     = 1.5
	errorWarnPct        = 1.0
	errorCritPct        = 5.0
)

// kpiGrid 四条曲线共用的时间轴：有入口数据时用它的分钟，否则是到现在为止的 60 分钟
func kpiGrid(sig *model.OverviewSignals, now time.Time) []time.Time {
	if len(sig.Minutes) > 0 {
		return sig.Minutes
	}
	end := now.UTC().Truncate(time.Minute)
	grid := make([]time.Time, kpiMinutes)
	for i := range grid {
		grid[i] = end.Add(-time.Duration(kpiMinutes-1-i) * time.Minute)
	}
	return grid
}

// briefKPIs 请求量、错误率、P95 延迟、风险分；曲线都排在 grid 上。
// 数按什么时间算：入口的三个数是 Agent 按最近 slo.IngressRecentWindow 算的（截到最后一分钟的末尾），风险分是现在的读数
func briefKPIs(sig *model.OverviewSignals, risk *aiops.ClusterRisk, grid []time.Time, now time.Time) []model.BriefKPI {
	pad := func(s []*float64) []*float64 {
		if len(s) == len(grid) {
			return s
		}
		return make([]*float64, len(grid))
	}
	rps := seriesKPI("rps", "rps", pad(sig.RPS))
	errRate := seriesKPI("error_rate", "percent", pad(sig.ErrorPct))
	if errRate.Value != nil {
		switch {
		case *errRate.Value >= errorCritPct:
			errRate.Tone = model.ToneCrit
		case *errRate.Value >= errorWarnPct:
			errRate.Tone = model.ToneWarn
		}
	}
	p95 := seriesKPI("p95", "ms", pad(sig.P95Ms))
	if p95.Value != nil && len(sig.Ingresses) > 1 && sig.Ingresses[0].P95Ms > *p95.Value*kpiPulledFactor {
		p95.Note = model.NewPhrase(CodeKPIPulledBy, map[string]any{"service": sig.Ingresses[0].Name})
		p95.Tone = model.ToneWarn
	}
	if n := len(grid); n > 0 {
		end := grid[n-1].Add(time.Minute) // 每格是一分钟的开始
		recent := model.WindowBetween(end.Add(-slo.IngressRecentWindow), end)
		rps.ValueWindow, errRate.ValueWindow, p95.ValueWindow = recent, recent, recent
	}
	riskK := riskKPI(risk, grid)
	riskK.ValueWindow = model.WindowBetween(now, now)
	return []model.BriefKPI{rps, errRate, p95, riskK}
}

// seriesKPI 值取最后一个有数的点；那句话比较最近 5 分钟与 1 小时平均
func seriesKPI(key, unit string, series []*float64) model.BriefKPI {
	k := model.BriefKPI{Key: key, Unit: unit, Tone: model.ToneOK, Series: series, Note: model.NewPhrase(CodeKPINoData, nil)}
	if k.Series == nil {
		k.Series = []*float64{}
	}
	for i := len(series) - 1; i >= 0; i-- {
		if series[i] != nil {
			v := *series[i]
			k.Value = &v
			break
		}
	}
	if k.Value != nil {
		k.Note = trendNote(series)
	}
	return k
}

func trendNote(series []*float64) model.Phrase {
	all, recent := mean(series), mean(series[max(0, len(series)-kpiRecentMinutes):])
	if all == nil || recent == nil || *all == 0 {
		return model.NewPhrase(CodeKPISteady, nil)
	}
	if *recent == 0 {
		return model.NewPhrase(CodeKPIZeroNow, map[string]any{"minutes": kpiRecentMinutes})
	}
	change := (*recent - *all) / *all * 100
	switch {
	case change >= kpiChangePct:
		return model.NewPhrase(CodeKPIUp, map[string]any{"pct": math.Round(change)})
	case change <= -kpiChangePct:
		return model.NewPhrase(CodeKPIDown, map[string]any{"pct": math.Round(-change)})
	}
	return model.NewPhrase(CodeKPISteady, nil)
}

// riskTrendNote 风险分是有上下限的分数：按分数差说，不按百分比（接近 0 时百分比没有意义）
func riskTrendNote(series []*float64) model.Phrase {
	all, recent := mean(series), mean(series[max(0, len(series)-kpiRecentMinutes):])
	if all == nil || recent == nil {
		return model.NewPhrase(CodeKPISteady, nil)
	}
	diff := *recent - *all
	switch {
	case diff >= kpiRiskChangePoints:
		return model.NewPhrase(CodeKPIRiskUp, map[string]any{"points": math.Round(diff)})
	case diff <= -kpiRiskChangePoints:
		return model.NewPhrase(CodeKPIRiskDown, map[string]any{"points": math.Round(-diff)})
	}
	return model.NewPhrase(CodeKPISteady, nil)
}

func mean(series []*float64) *float64 {
	sum, n := 0.0, 0
	for _, v := range series {
		if v != nil {
			sum += *v
			n++
		}
	}
	if n == 0 {
		return nil
	}
	m := sum / float64(n)
	return &m
}

// riskKPI 风险分：值是当前的集群风险分，曲线是记下来的历史；颜色按引擎给的等级；那句点名风险最高的实体
func riskKPI(risk *aiops.ClusterRisk, grid []time.Time) model.BriefKPI {
	if risk == nil {
		return model.BriefKPI{Key: "risk", Unit: "score", Tone: model.ToneOK, Series: make([]*float64, len(grid)), Note: model.NewPhrase(CodeKPINoData, nil)}
	}
	series := riskSeries(risk.Series, grid)
	v := risk.Risk
	k := model.BriefKPI{Key: "risk", Unit: "score", Tone: model.ToneOK, Value: &v, Series: series, Note: riskTrendNote(series)}
	switch risk.Level {
	case "critical":
		k.Tone = model.ToneCrit
	case "warning":
		k.Tone = model.ToneWarn
	}
	if len(risk.TopEntities) > 0 && risk.TopEntities[0].RFinal > 0 && k.Tone != model.ToneOK {
		k.Note = model.NewPhrase(CodeKPIRiskTop, map[string]any{"name": risk.TopEntities[0].Name})
	}
	return k
}

// riskSeries 风险分历史排到 grid 上（按分钟对齐），缺的为 nil
func riskSeries(points []aiops.RiskPoint, grid []time.Time) []*float64 {
	at := make(map[time.Time]int, len(grid))
	for i, m := range grid {
		at[m] = i
	}
	out := make([]*float64, len(grid))
	for _, p := range points {
		if i, ok := at[p.At.UTC().Truncate(time.Minute)]; ok {
			v := p.Score
			out[i] = &v
		}
	}
	return out
}
