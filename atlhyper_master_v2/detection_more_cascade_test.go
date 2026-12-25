package atlhyper_master_v2

import (
	"math"
	"slices"
	"time"
)

// 一层层拖垮：最底下的先坏，隔 5–40 分钟调用它的也坏成自己的样子（连接池占满、内存撑爆），再上一层……
// 修好的次序与坏的次序不同

func (plan *randomPlan) drawCascade(d draw) {
	plan.lasts = max(plan.lasts, 9*time.Hour)
	levels := min(2+d.IntN(3), len(plan.apps))
	index := d.Perm(len(plan.apps))[:levels]
	slices.Sort(index) // 前面的在上层
	for i := range len(index) - 1 {
		up, down := &plan.apps[index[i]], plan.apps[index[i+1]].name
		if !slices.ContainsFunc(up.calls, func(c randomCall) bool { return c.to == down }) {
			up.calls = append(up.calls, randomCall{to: down, share: math.Round(d.between(0.4, 1.2)*20) / 20})
			slices.SortFunc(up.calls, func(a, b randomCall) int { return int(a.to[0]) - int(b.to[0]) })
		}
	}
	if top := &plan.apps[index[0]]; plan.load(top.name) < 0.5 { // 有人在用的才看得出来
		top.direct = d.spread(0.5, 50)
	}
	at := time.Duration(d.between(float64(15*time.Minute), float64(2*time.Hour)))
	var parts []randomEvent
	for i := levels - 1; i >= 0; i-- { // 从最底下的起
		a := plan.apps[index[i]]
		e := randomEvent{target: a.name, at: at.Truncate(10 * time.Second), moreDetails: moreDetails{chain: 1, first: i == levels-1}}
		switch e.kind = drawKind(d, []weighted{{faultSlow, 3}, {faultFails, 3}, {faultUnready, 2}, {faultCrash, 2}}); e.kind {
		case faultSlow:
			e.amount, e.ramp = d.between(3.5, 10), d.lasting(time.Minute, 15*time.Minute)
		case faultFails:
			e.amount, e.ramp = d.between(0.25, 0.9), d.lasting(time.Minute, 15*time.Minute)
		case faultUnready:
			e.pods = a.want
		case faultCrash:
			e.pods, e.lives, e.reason = a.want, d.lasting(5*time.Second, 2*time.Minute), "OOMKilled"
			e.rests = min(a.startup, e.lives/2).Truncate(time.Second)
		}
		parts = append(parts, e)
		at += d.lasting(5*time.Minute, 40*time.Minute)
	}
	healed := parts[levels-1].at + d.lasting(20*time.Minute, 90*time.Minute)
	for _, i := range d.Perm(levels) { // 修好的次序随便
		parts[i].lasts = (healed - parts[i].at).Truncate(10 * time.Second)
		healed += d.lasting(time.Minute, 30*time.Minute)
	}
	plan.events = append(plan.events, parts...)
	plan.lasts = max(plan.lasts, healed+100*time.Minute)
	plan.some(d, d.IntN(2), []weighted{{calmRelease, 2}, {calmScale, 1}, {calmSurge, 1}}, nil)
}

// chainParts 同一条链上的几件，最底下的在前；不是链上的只有它自己
func (e *liveEvent) chainParts(t *randomTruth) []*liveEvent {
	if e.chain == 0 {
		return []*liveEvent{e}
	}
	var parts []*liveEvent
	for _, o := range t.events {
		if o.chain == e.chain {
			parts = append(parts, o)
		}
	}
	return parts
}
