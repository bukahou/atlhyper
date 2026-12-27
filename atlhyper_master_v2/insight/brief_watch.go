package insight

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/slo"
)

// watchItems 「值得看一眼」最多列几件
const watchItems = 5

// watchMemory 其中内存贴着上限的最多列几个，其余只写一共几个（容量页都有）
const watchMemory = 2

// watch 不急但值得看一眼的：发布之后变差了、还没好的服务（与服务清单同一份），再是内存一直贴着上限的容器（与容量页同一份），
// 再是有异常信号、还没到开事件的对象（风险高的在前），
// 最后是没达标的入口（与 SLO 页同一份，最差的在前）。
// 只用别处已经判好的，这里不另定门槛；没取到的来源写进 Missing，不当成没有
func (b *Briefer) watch(ctx context.Context, clusterID string, in calmInput, now time.Time) model.BriefWatch {
	list := watchList{at: map[string]int{}}
	out := model.BriefWatch{Missing: []string{}}
	if in.services == nil {
		out.Missing = append(out.Missing, model.BriefPartServices)
	}
	for _, r := range worseReleases(in.services) {
		for _, note := range releasePhrases(r.Release, watchReleaseWords) {
			list.add(model.BriefWatchItem{Type: "service", Namespace: r.Namespace, Name: r.Name}, note)
		}
	}
	near := b.src.MemoryNearLimit(clusterID)
	for i := range near[:min(watchMemory, len(near))] {
		it := model.BriefWatchItem{Type: near[i].Type, Namespace: near[i].Namespace, Name: near[i].Name}
		list.add(it, memoryNote(&near[i], now))
		if i == watchMemory-1 && len(near) > watchMemory {
			list.add(it, model.NewPhrase(CodeWatchMemoryMore, map[string]any{"count": len(near)}))
		}
	}
	if in.risk == nil {
		out.Missing = append(out.Missing, model.BriefPartRisk)
	} else {
		for _, a := range in.risk.Anomalies {
			it := model.BriefWatchItem{Type: a.EntityType, Namespace: a.Namespace, Name: a.Name}
			if a.EntityType == "ingress" {
				it.Host = in.sig.EntryHosts[slo.ServiceKey(a.Namespace, a.Name)]
			}
			list.add(it, anomalyNote(a.Signals))
		}
		out.More = max(0, in.risk.AnomalyCount-len(in.risk.Anomalies))
	}
	domains, err := b.belowTarget(ctx, clusterID, in.slo)
	if err != nil {
		briefLog.Warn("没达标的入口没取到，值得看一眼里标出来", "cluster", clusterID, "err", err)
	}
	if err != nil || in.slo == nil {
		out.Missing = append(out.Missing, model.BriefPartSLO)
	}
	for i := range domains {
		for _, note := range sloNotes(&domains[i]) {
			list.add(model.BriefWatchItem{Type: "ingress", Host: domains[i].Domain}, note)
		}
	}
	out.More += max(0, len(list.items)-watchItems)
	out.Items = append([]model.BriefWatchItem{}, list.items[:min(watchItems, len(list.items))]...)
	return out
}

// anomalyNote 哪一项和平时不太一样（分数最高的那一项）。运行时的几项写出是哪一项、多少：「运行时异常」看不出该看什么
func anomalyNote(signals []aiops.RiskSignal) model.Phrase {
	if len(signals) == 0 {
		return model.NewPhrase(CodeWatchAnomaly, map[string]any{"signal": aiops.SignalOther})
	}
	count := func(v float64) int { return int(math.Round(v)) }
	switch top := signals[0]; top.Metric {
	case aiops.MetricRuntimeGoroutines:
		return model.NewPhrase(CodeWatchGoroutines, map[string]any{"now": count(top.Value), "usual": count(top.Normal)})
	case aiops.MetricRuntimeHeapBytes:
		return model.NewPhrase(CodeWatchHeap, map[string]any{"nowBytes": top.Value, "usualBytes": top.Normal})
	case aiops.MetricDBPoolSaturated:
		return model.NewPhrase(CodeWatchPool, map[string]any{"count": count(top.Value)})
	default:
		return model.NewPhrase(CodeWatchAnomaly, map[string]any{"signal": incident.SignalOf(top.Metric)})
	}
}

// memoryNote 哪个容器、贴着多久了、上限多少、还差多少、还在不在涨
func memoryNote(m *aiops.MemoryNearLimit, now time.Time) model.Phrase {
	code := CodeWatchMemoryNear
	if m.Rising {
		code = CodeWatchMemoryRising
	}
	hours := now.Sub(m.Since).Truncate(time.Hour)
	return model.NewPhrase(code, map[string]any{"container": m.Container, "usedPct": math.Floor(m.UsedPct), "forSeconds": int(hours / time.Second), "limitBytes": m.LimitBytes, "leftBytes": m.LeftBytes})
}

// watchList 按先后收，同一个对象合成一条
type watchList struct {
	items []model.BriefWatchItem
	at    map[string]int
}

func (l *watchList) add(it model.BriefWatchItem, note model.Phrase) {
	key := it.Host
	if key == "" {
		key = it.Type + "/" + it.Namespace + "/" + it.Name
	}
	i, seen := l.at[key]
	if !seen {
		i = len(l.items)
		l.at[key] = i
		l.items = append(l.items, it)
	}
	l.items[i].Notes = append(l.items[i].Notes, note)
}

// belowTarget 没达标的入口，最差的在前（与 worstDomain 同一个先后）；汇总说都达标时不取
func (b *Briefer) belowTarget(ctx context.Context, clusterID string, sum *model.SLOSummary) ([]model.DomainSLOResponseV2, error) {
	if sum == nil || sum.Passing >= sum.Judged {
		return nil, nil
	}
	resp, err := b.src.GetSLODomains(ctx, clusterID, slo.DefaultWindow)
	if err != nil {
		return nil, err
	}
	rank := map[string]int{"critical": 0, "warning": 1}
	left := func(d model.DomainSLOResponseV2) float64 {
		if d.ErrorBudgetRemaining == nil {
			return math.Inf(1)
		}
		return *d.ErrorBudgetRemaining
	}
	bad := []model.DomainSLOResponseV2{}
	for _, d := range resp.Domains {
		if _, ok := rank[d.Status]; ok {
			bad = append(bad, d)
		}
	}
	slices.SortStableFunc(bad, func(a, b model.DomainSLOResponseV2) int {
		return cmp.Or(rank[a.Status]-rank[b.Status], cmp.Compare(left(a), left(b)))
	})
	return bad, nil
}

// sloNotes 哪一样没达标就说哪一样，现在多少、目标多少；没有目标、目标窗口里没有数的说不出，不列
func sloNotes(d *model.DomainSLOResponseV2) (notes []model.Phrase) {
	if d.Target == nil || d.TargetSummary == nil {
		return nil
	}
	span, now, target := TargetSpanParam(d.Target.WindowDays), d.TargetSummary, d.Target
	switch {
	case now.Availability < target.Availability:
		notes = append(notes, model.NewPhrase(CodeWatchSLOBelow, map[string]any{"availability": math.Round(now.Availability*100) / 100, "target": target.Availability, ParamSpan: span}))
	case d.Status == string(model_v3.HealthStatusCritical): // 按失败的次数判的：四舍五入后和目标一样
		notes = append(notes, model.NewPhrase(CodeWatchSLOBudget, map[string]any{ParamSpan: span}))
	}
	if target.P95Latency > 0 && now.P95Latency > target.P95Latency {
		notes = append(notes, model.NewPhrase(CodeWatchSLOSlow, map[string]any{"p95Ms": now.P95Latency, "targetMs": target.P95Latency, "overMs": now.P95Latency - target.P95Latency, ParamSpan: span}))
	}
	return notes
}
