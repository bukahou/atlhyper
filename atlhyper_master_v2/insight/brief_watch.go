package insight

import (
	"cmp"
	"context"
	"math"
	"slices"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/slo"
)

// watchItems 「值得看一眼」最多列几件
const watchItems = 5

// watch 不急但值得看一眼的：发布之后变差了、还没好的服务（与服务清单同一份），再是有异常信号、还没到开事件的对象（风险高的在前），
// 最后是没达标的入口（与 SLO 页同一份，最差的在前）。
// 只用别处已经判好的，这里不另定门槛；没取到的来源写进 Missing，不当成没有
func (b *Briefer) watch(ctx context.Context, clusterID string, in calmInput) model.BriefWatch {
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
	if in.risk == nil {
		out.Missing = append(out.Missing, model.BriefPartRisk)
	} else {
		for _, a := range in.risk.Anomalies {
			it := model.BriefWatchItem{Type: a.EntityType, Namespace: a.Namespace, Name: a.Name}
			if a.EntityType == "ingress" {
				it.Host = in.sig.EntryHosts[slo.ServiceKey(a.Namespace, a.Name)]
			}
			signal := aiops.SignalOther
			if len(a.Signals) > 0 {
				signal = incident.SignalOf(a.Signals[0].Metric)
			}
			list.add(it, model.NewPhrase(CodeWatchAnomaly, map[string]any{"signal": signal}))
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
		if note, ok := sloNote(&domains[i]); ok {
			list.add(model.BriefWatchItem{Type: "ingress", Host: domains[i].Domain}, note)
		}
	}
	out.More += max(0, len(list.items)-watchItems)
	out.Items = append([]model.BriefWatchItem{}, list.items[:min(watchItems, len(list.items))]...)
	return out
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

// sloNote 现在多少、目标多少；可用率还够的说错误预算剩多少。两样都没有时说不出，不列
func sloNote(d *model.DomainSLOResponseV2) (model.Phrase, bool) {
	round2 := func(v float64) float64 { return math.Round(v*100) / 100 }
	if d.Target == nil || d.TargetSummary == nil {
		return model.Phrase{}, false
	}
	span := TargetSpanParam(d.Target.WindowDays)
	if d.TargetSummary.Availability < d.Target.Availability {
		return model.NewPhrase(CodeWatchSLOBelow, map[string]any{"availability": round2(d.TargetSummary.Availability), "target": d.Target.Availability, ParamSpan: span}), true
	}
	if d.ErrorBudgetRemaining == nil {
		return model.Phrase{}, false
	}
	return model.NewPhrase(CodeWatchSLOBudget, map[string]any{"leftPct": *d.ErrorBudgetRemaining, ParamSpan: span}), true
}
