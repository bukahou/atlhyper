package atlhyper_master_v2

import (
	"slices"
	"time"
)

// 几样运维动作赶在一起：维护时段、逐台腾空节点、扩容、DaemonSet 更新、配额用完；与两个集群同时出事

const (
	calmWindow = "维护时段"
	faultQuota = "配额用完"
)

// moreEastNames / moreWestNames 前一万个用的那十二个之外的名字
var (
	moreDaemonNames = []string{"quince", "rowan"}
	moreWestNames   = []string{"maple", "nutmeg", "olive", "poplar", "sorrel"}
)

func (plan *randomPlan) drawOps(d draw) {
	for i := range 1 + d.IntN(2) {
		plan.apps = append(plan.apps, randomApp{ns: "ops", name: moreDaemonNames[i], want: plan.nodes, stateful: true, startup: d.lasting(5*time.Second, 2*time.Minute), medianMs: 10, spread: 0.3,
			moreTraits: moreTraits{daemon: true}})
	}
	if d.chance(0.75) { // 逐台腾空：封锁、赶走 Pod、关机、回来、解封，再下一台
		at := time.Duration(d.between(float64(10*time.Minute), float64(90*time.Minute))).Truncate(10 * time.Second)
		for i := range min(1+d.IntN(3), plan.nodes-1) {
			e := randomEvent{kind: calmNode, target: randomNode(i), at: at, lasts: d.lasting(4*time.Minute, 12*time.Minute)}
			plan.events = append(plan.events, e)
			at = (e.at + e.lasts + d.lasting(90*time.Second, 15*time.Minute)).Truncate(10 * time.Second)
		}
	}
	// 同时在扩容、发布、流量涨落：与腾空的时间挨着
	near := func(e *randomEvent) {
		if len(plan.events) > 0 && d.chance(0.6) {
			e.at = max(pick(d, plan.events).at+time.Duration(d.between(float64(-10*time.Minute), float64(20*time.Minute))), 5*time.Minute).Truncate(10 * time.Second)
		}
	}
	for tries, want := 0, 2+d.IntN(3); want > 0 && tries < 40; tries++ {
		e := randomEvent{kind: drawKind(d, []weighted{{calmScale, 4}, {calmSurge, 2}, {calmRelease, 4}, {calmPull, 1}}), at: time.Duration(d.between(float64(5*time.Minute), float64(plan.lasts-100*time.Minute))).Truncate(10 * time.Second)}
		near(&e)
		if plan.fillIn(d, &e) && !(plan.app(e.target) != nil && plan.app(e.target).daemon && !e.is(calmRelease)) && plan.put(e) {
			want--
		}
	}
	window := randomEvent{}
	if d.chance(0.6) {
		window = randomEvent{kind: calmWindow, target: pick(d, append(slices.Clone(randomSpaces), "", ""))}
		window.at, window.lasts = plan.window(d, 40*time.Minute, 2*time.Hour)
		plan.events = append(plan.events, window)
	}
	if d.chance(0.35) {
		return
	}
	for tries, want := 0, 1+d.IntN(2); want > 0 && tries < 40; tries++ {
		e := randomEvent{kind: drawKind(d, []weighted{{faultUnready, 3}, {faultCrash, 3}, {faultRelease, 2}, {faultQuota, 4}, {faultFails, 2}}), at: time.Duration(d.between(float64(5*time.Minute), float64(plan.lasts-100*time.Minute))).Truncate(10 * time.Second)}
		if window.kind != "" && d.chance(0.6) { // 时段里出的：有的在时段里就好了，有的到点了还坏着
			e.at = window.at + time.Duration(d.between(float64(time.Minute), 0.8*float64(window.lasts))).Truncate(10*time.Second)
		}
		if e.is(faultQuota) {
			a := pick(d, plan.apps)
			if a.stateful {
				continue
			}
			e.target, e.lasts = a.name, d.lasting(10*time.Minute, 2*time.Hour)
			if e.ends(plan) > plan.lasts-65*time.Minute {
				continue
			}
		} else if !plan.fillIn(d, &e) {
			continue
		}
		if plan.put(e) {
			want--
		}
	}
}

// drawTwo 另一个集群也有几个服务，两边前后脚各出一件事
func (plan *randomPlan) drawTwo(d draw) {
	plan.west = 2
	other := &randomPlan{}
	other.drawApps(d, 3+d.IntN(3))
	rename := map[string]string{}
	for i, a := range other.apps {
		rename[a.name] = moreWestNames[i]
	}
	for _, a := range other.apps {
		a.name, a.west = rename[a.name], true
		if a.host != "" {
			a.host = a.name + ".example.com"
		}
		for i := range a.calls {
			a.calls[i].to = rename[a.calls[i].to]
		}
		plan.apps = append(plan.apps, a)
	}
	kinds := []weighted{{faultUnready, 4}, {faultCrash, 4}, {faultFails, 4}, {faultSlow, 2}, {faultNode, 2}, {faultRelease, 2}}
	at := time.Duration(d.between(float64(20*time.Minute), float64(plan.lasts/2))).Truncate(10 * time.Second)
	for _, west := range []bool{false, true} {
		for range 40 {
			e := randomEvent{kind: drawKind(d, kinds), at: at}
			if west {
				e.at += time.Duration(d.between(0, float64(8*time.Minute))).Truncate(10 * time.Second)
			}
			if !plan.fillIn(d, &e) || e.lasts > 0 && e.lasts < 10*time.Minute || !e.is(faultNode) && plan.app(e.target).west != west {
				continue
			}
			if e.is(faultNode) && west {
				e.target = randomNode(plan.nodes + d.IntN(plan.west))
			}
			plan.events = append(plan.events, e)
			break
		}
	}
	plan.some(d, d.IntN(3), []weighted{{calmRelease, 3}, {calmScale, 2}, {calmSurge, 2}}, func(e randomEvent) bool { return e.target != "" })
}

// worldOf 这件事在哪个集群
func (r *randomPlay) worldOf(e *liveEvent) *sceneWorld {
	if r.w == nil || r.w.twin == nil {
		return r.w
	}
	west := slices.ContainsFunc(r.w.twin.nodes, func(n *sceneNode) bool { return n.name == e.target })
	if a := r.plan.app(e.target); west || a != nil && a.west {
		return r.w.twin
	}
	return r.w
}

// drain 腾空这一台（DaemonSet 的不赶，见 sceneWorld.drain）
func (e *liveEvent) covers(t *randomTruth, name string, at time.Time) bool {
	if !e.is(calmWindow) || at.Before(e.from) || !at.Before(e.until(t)) {
		return false
	}
	a := t.plan.app(name)
	return e.target == "" || a != nil && a.ns == e.target
}
