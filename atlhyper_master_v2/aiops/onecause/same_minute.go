package onecause

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// same_minute.go 本来互不相干的几处，是不是同一刻一起坏的

// sameMinuteWith 与 core 这几处（已经是一件）同一刻坏起的，凑够 MinPlaces 处时一起给出；凑不够为 nil。
// core 已经是「同一分钟一起坏的」时，后来才看出来的照样收进来
func sameMinuteWith(core, places []*place, around Around, now time.Time) []*place {
	formed := slices.ContainsFunc(core, func(p *place) bool { return p.stillWhole() })
	from := core[0].from
	if p := core[0]; p.settled() || !formed && (!p.counts() || now.Sub(from) > formsWithin) {
		return nil
	}
	near := func(p *place) bool {
		if formed || len(core) > 1 {
			return p.from.Sub(from).Abs() <= SameMinute
		}
		return !p.from.Before(from) && p.from.Sub(from) <= SameMinute
	}
	whole, wide := slices.Clone(core), widely(core, places)
	var followers []*place
	for _, p := range places {
		if slices.Contains(core, p) || p.settled() || p.any(func(inc *Incident) bool { return inc.Vague }) {
			continue
		}
		switch {
		case near(p) && p.counts():
			whole = append(whole, p)
		case near(p), p.onlyLogs() && !p.from.Before(from) && p.from.Sub(from) <= logsLate:
			followers = append(followers, p)
		}
	}
	explained := selfExplained(whole, formed)
	enough := func() bool {
		counted, entries := 0, false
		if len(core) > 1 { // 已经知道是同一个原因（共同的入口、共同的数据库），只算一处；牵连这么多的两件碰巧在同一刻，比两处单独的少见得多
			counted = 1
		}
		for _, p := range whole {
			switch {
			case len(core) > 1 && slices.Contains(core, p), explained(p):
			case !p.onlyEntries():
				counted++
			case !entries: // 入口走的是同一条路，几个一起打不开只算一处
				counted, entries = counted+1, true
			}
		}
		return formed || counted >= MinPlaces || wide >= 2
	}
	if !enough() || !formed && (nodeTrouble(places, from) || around.NodeMoved(from.Add(-nodeBefore), from.Add(nodeAfter))) {
		return nil
	}
	own := ownReleases(append(slices.Clone(whole), followers...), around)
	odd := func(p *place) bool { // 有自己的原因的、平时就常常坏的
		return (!formed && len(core) == 1 || !slices.Contains(core, p)) && (explained(p) || own[p] || p.often(around))
	}
	if odd(core[0]) {
		return nil
	}
	if whole = slices.DeleteFunc(whole, odd); !enough() {
		return nil
	}
	return append(whole, slices.DeleteFunc(followers, odd)...)
}

// selfExplained 哪几处自己说得清为什么坏（内存到了上限、镜像拉不下来……）：不拿来凑数，也不合进来。
// 同一样原因有 MinPlaces 处以上的除外：一起拉不到镜像多半是同一件事；已经合成的一件里都是这样的，后来的同一样照收
func selfExplained(whole []*place, formed bool) func(*place) bool {
	alike := map[aiops.Trouble]int{}
	for _, p := range whole {
		alike[p.ownReason()]++
	}
	return func(p *place) bool {
		reason := p.ownReason()
		return reason != "" && alike[reason] < MinPlaces && !(formed && whole[0].ownReason() == reason)
	}
}

// widely 同一刻牵连了好几处的有几件：core 自己、一起打不开的一片入口、被同一处拖坏的几起。各件之间互不重叠
func widely(core, places []*place) int {
	if len(core) < 2 {
		return 0
	}
	from, wide := core[0].from, 1
	near := func(p *place) bool {
		return !slices.Contains(core, p) && !p.settled() && p.from.Sub(from).Abs() <= SameMinute
	}
	entries, blamed := 0, map[string]int{}
	for _, p := range places {
		if !near(p) {
			continue
		}
		if p.onlyEntries() {
			entries += len(p.tops)
		} else if b := p.blamed(); b != "" {
			blamed[b]++
		}
	}
	if entries >= MinPlaces {
		wide++
	}
	for _, n := range blamed {
		if n >= 2 {
			wide++
		}
	}
	return wide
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
