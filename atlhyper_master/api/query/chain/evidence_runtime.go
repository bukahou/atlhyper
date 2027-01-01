package chain

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// runtimeRows 运行时这一环列哪几项、用什么单位（按这个顺序；没有的项不列）
var runtimeRows = []struct{ metric, code, unit string }{
	{apm.RuntimeGoroutines, phrases.CodeKVGoroutines, "count"},
	{apm.RuntimeHeapBytes, phrases.CodeKVHeap, "bytes"},
	{apm.RuntimePoolUsed, phrases.CodeKVPoolUsed, "count"},
	{apm.RuntimePoolMax, phrases.CodeKVPoolMax, "count"},
	{apm.RuntimePoolPending, phrases.CodeKVPoolPending, "count"},
}

// peakOf 一项指标在这段时间里的最高值：连接池按池分序列，同一时刻各池相加后再取最高
func peakOf(data *apm.RuntimeData, metric string) (float64, bool) {
	sum := map[time.Time]float64{}
	for _, s := range data.Series {
		if s.Metric != metric {
			continue
		}
		for _, p := range s.Points {
			if strings.HasPrefix(metric, "db.pool.") {
				sum[p.At] += p.Value
			} else if v, ok := sum[p.At]; !ok || p.Value > v {
				sum[p.At] = p.Value
			}
		}
	}
	peak, found := 0.0, false
	for _, v := range sum {
		if !found || v > peak {
			peak, found = v, true
		}
	}
	return peak, found
}

// RuntimeSection 运行时一环：协程、堆、连接池在用 / 上限 / 排队这段时间的最高值，回收停顿 P99（有哪项给哪项）。
// 在用到上限标红、有请求排队标黄
func RuntimeSection(data *apm.RuntimeData, err error) model.EvidenceSection {
	sec := kv(phrases.CodeEvidenceRuntimePeak)
	if err != nil {
		return withItem(asList(sec), model.ToneWarn, phrases.CodeEvidenceQueryFailed, nil)
	}
	if data == nil {
		return withItem(asList(sec), model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}
	poolMax, hasMax := peakOf(data, apm.RuntimePoolMax)
	for _, r := range runtimeRows {
		v, ok := peakOf(data, r.metric)
		if !ok {
			continue
		}
		tone := model.ToneOK
		switch {
		case r.metric == apm.RuntimePoolUsed && hasMax && poolMax > 0 && v >= poolMax:
			tone = model.ToneCrit
		case r.metric == apm.RuntimePoolPending && v > 0:
			tone = model.ToneWarn
		}
		sec.Rows = append(sec.Rows, numRow(r.code, nil, v, r.unit, tone))
	}
	for _, q := range data.Quantiles {
		if q.Metric == apm.RuntimeGCPause && (q.Count > 0 || q.P99 > 0) {
			sec.Rows = append(sec.Rows, numRow(phrases.CodeKVGCPauseP99, nil, q.P99, "ms", model.ToneOK))
			break
		}
	}
	if len(sec.Rows) == 0 {
		return withItem(asList(sec), model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}
	return sec
}

// incidentProfileTop 「这起事件抓的剖析」列几处停得最多的
const incidentProfileTop = 3

// IncidentProfileSection 服务 / 运行时一环：这起事件为它抓的剖析（结论与停得最多的几处）。函数名属内容级，要 profiles.read；
// p 为 nil 且没有错误 = 过了保留期已删
func IncidentProfileSection(p *model.Profile, err error, allowed bool) model.EvidenceSection {
	if !allowed {
		return locked(model.EvidenceKindList, phrases.CodeEvidenceProfileForIncident, model.EvidencePermProfiles)
	}
	sec := list(phrases.CodeEvidenceProfileForIncident)
	switch {
	case err != nil:
		return withItem(sec, model.ToneWarn, phrases.CodeEvidenceQueryFailed, nil)
	case p == nil:
		return withItem(sec, model.ToneOK, phrases.CodeEvidenceNoData, nil)
	}
	item := model.EvidenceItem{Tone: model.ToneWarn, Text: model.NewPhrase(phrases.CodeEvidenceProfile, map[string]any{"profileKind": p.Kind, "at": p.CapturedAt})}
	if p.Note != nil {
		note := model.NewPhrase(p.Note.Code, p.Note.Params)
		item.Sub = &note
	}
	sec.Items = append(sec.Items, item)
	for i, t := range p.Top {
		if i >= incidentProfileTop {
			break
		}
		sec = withItem(sec, model.ToneOK, phrases.CodeEvidenceProfileStack, map[string]any{"where": t.Label.Raw, "count": t.Value})
	}
	return sec
}

// ProfileSection 运行时一环：这个服务最近一次剖析（哪种、什么时候、那一句结论）。函数名属内容级，要 profiles.read
func ProfileSection(p *model.ProfileSummary, err error, allowed bool) model.EvidenceSection {
	if !allowed {
		return locked(model.EvidenceKindList, phrases.CodeEvidenceProfileLatest, model.EvidencePermProfiles)
	}
	sec := list(phrases.CodeEvidenceProfileLatest)
	switch {
	case err != nil:
		return withItem(sec, model.ToneWarn, phrases.CodeEvidenceQueryFailed, nil)
	case p == nil:
		return withItem(sec, model.ToneOK, phrases.CodeEvidenceProfileNone, nil)
	}
	item := model.EvidenceItem{Tone: model.ToneOK, Text: model.NewPhrase(phrases.CodeEvidenceProfile, map[string]any{"profileKind": p.Kind, "at": p.CapturedAt})}
	if p.Note != nil {
		note := model.NewPhrase(p.Note.Code, p.Note.Params)
		item.Sub = &note
	}
	sec.Items = append(sec.Items, item)
	return sec
}
