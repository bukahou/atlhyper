package insight

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// 四个数下面那句的门槛：最近 5 分钟比 1 小时平均高 / 低多少算变了；P95 被哪个入口拉高
const (
	kpiRecentMinutes = 5
	kpiChangePct     = 20.0
	kpiPulledFactor  = 1.5
	errorWarnPct     = 1.0
	errorCritPct     = 5.0
)

// briefKPIs 请求量、错误率、P95 延迟、风险分
func briefKPIs(sig *model.OverviewSignals, risk *aiops.ClusterRisk) []model.BriefKPI {
	rps := seriesKPI("rps", "rps", sig.RPS)
	errRate := seriesKPI("error_rate", "percent", sig.ErrorPct)
	if errRate.Value != nil {
		switch {
		case *errRate.Value >= errorCritPct:
			errRate.Tone = model.ToneCrit
		case *errRate.Value >= errorWarnPct:
			errRate.Tone = model.ToneWarn
		}
	}
	p95 := seriesKPI("p95", "ms", sig.P95Ms)
	if p95.Value != nil && len(sig.Ingresses) > 1 && sig.Ingresses[0].P95Ms > *p95.Value*kpiPulledFactor {
		p95.Note = model.NewPhrase(CodeKPIPulledBy, map[string]any{"service": sig.Ingresses[0].Name})
		p95.Tone = model.ToneWarn
	}
	return []model.BriefKPI{rps, errRate, p95, riskKPI(risk)}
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
	change := (*recent - *all) / *all * 100
	switch {
	case change >= kpiChangePct:
		return model.NewPhrase(CodeKPIUp, map[string]any{"pct": math.Round(change)})
	case change <= -kpiChangePct:
		return model.NewPhrase(CodeKPIDown, map[string]any{"pct": math.Round(-change)})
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
func riskKPI(risk *aiops.ClusterRisk) model.BriefKPI {
	if risk == nil {
		return model.BriefKPI{Key: "risk", Unit: "score", Tone: model.ToneOK, Series: []*float64{}, Note: model.NewPhrase(CodeKPINoData, nil)}
	}
	series := riskSeries(risk.Series)
	v := risk.Risk
	k := model.BriefKPI{Key: "risk", Unit: "score", Tone: model.ToneOK, Value: &v, Series: series, Note: trendNote(series)}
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

// riskSeries 风险分历史排成最近 60 分钟、每分钟一格（以最后一点为止），缺的为 nil
func riskSeries(points []aiops.RiskPoint) []*float64 {
	if len(points) == 0 {
		return []*float64{}
	}
	last := points[len(points)-1].At.UTC().Truncate(time.Minute)
	out := make([]*float64, 60)
	for _, p := range points {
		i := 59 - int(last.Sub(p.At.UTC().Truncate(time.Minute))/time.Minute)
		if i >= 0 && i < 60 {
			v := p.Score
			out[i] = &v
		}
	}
	return out
}
