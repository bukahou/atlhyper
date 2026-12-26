package onecause

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// same_minute.go 本来互不相干的几处，是不是同一刻一起坏的

// sameMinuteWith 与 core 这几处（已经是一件）同一刻坏起的，凑够 MinPlaces 处时一起给出；凑不够为 nil。
// core 已经是「同一分钟一起坏的」时，后来才看出来的照样收进来
func sameMinuteWith(core, places []*place, around Around, now time.Time) []*place {
	formed := false
	for _, p := range core {
		id, _ := p.group(model.CoGroupKindTogether)
		formed = formed || id != ""
	}
	from := core[0].from
	if p := core[0]; p.settled() || !formed && (!p.counts() || now.Sub(from) > formsWithin) {
		return nil
	}
	near := func(p *place) bool {
		if formed {
			return p.from.Sub(from).Abs() <= SameMinute
		}
		return !p.from.Before(from) && p.from.Sub(from) <= SameMinute
	}
	whole, counted, entries := slices.Clone(core), 0, false
	count := func(p *place) {
		switch {
		case !p.onlyEntries():
			counted++
		case !entries: // 入口走的是同一条路，几个一起打不开只算一处
			counted, entries = counted+1, true
		}
	}
	for _, p := range core {
		count(p)
	}
	var followers []*place
	for _, p := range places {
		if slices.Contains(core, p) || p.settled() || p.any(func(inc *Incident) bool { return inc.Vague }) {
			continue
		}
		switch {
		case near(p) && p.counts():
			whole = append(whole, p)
			count(p)
		case near(p), p.onlyLogs() && !p.from.Before(from) && p.from.Sub(from) <= logsLate:
			followers = append(followers, p)
		}
	}
	if !formed && (counted < MinPlaces || nodeTrouble(places, from) || around.NodeMoved(from.Add(-nodeBefore), from.Add(nodeAfter))) {
		return nil
	}
	own := ownReleases(append(slices.Clone(whole), followers...), around)
	odd := func(p *place) bool { // 有自己的原因的、平时就常常坏的
		return (!formed && len(core) == 1 || !slices.Contains(core, p)) && (own[p] || p.often(around))
	}
	if odd(core[0]) {
		return nil
	}
	whole = slices.DeleteFunc(whole, odd)
	counted, entries = 0, false
	for _, p := range whole {
		count(p)
	}
	if !formed && counted < MinPlaces {
		return nil
	}
	return append(whole, slices.DeleteFunc(followers, odd)...)
}

// often 它平时就常常坏。入口打不开、全集群的错误日志是跟着来的，不问
func (p *place) often(around Around) bool {
	return slices.ContainsFunc(p.tops, func(inc *Incident) bool { return !inc.Unreachable && !inc.Logs && around.Often(*inc) })
}

// ownReleases 这几处里哪些是自己刚发布过的。同一个命名空间里 releasedTogether 之内一起发布了 MinPlaces 个以上的是同一次操作
// （一条命令装了一整套），不算各有各的原因
func ownReleases(places []*place, around Around) map[*place]bool {
	type release struct {
		p         *place
		namespace string
		at        time.Time
	}
	var all []release
	for _, p := range places {
		for _, inc := range p.tops {
			if at := around.ReleasedAt(*inc); !inc.Unreachable && !inc.Logs && !at.IsZero() {
				namespace, _, _ := strings.Cut(inc.Object, "/")
				all = append(all, release{p, namespace, at})
				break
			}
		}
	}
	own := map[*place]bool{}
	for _, r := range all {
		alike := 0
		for _, other := range all {
			if other.namespace == r.namespace && other.at.Sub(r.at).Abs() <= releasedTogether {
				alike++
			}
		}
		own[r.p] = alike < MinPlaces
	}
	return own
}

// nodeTrouble 前后不久有节点出事或在维护（计划内的也算）
func nodeTrouble(places []*place, from time.Time) bool {
	return slices.ContainsFunc(places, func(p *place) bool {
		return p.any(func(inc *Incident) bool {
			return inc.Node && !inc.StartedAt.Before(from.Add(-nodeBefore)) && !inc.StartedAt.After(from.Add(nodeAfter))
		})
	})
}
