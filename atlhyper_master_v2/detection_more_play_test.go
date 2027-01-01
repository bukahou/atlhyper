package atlhyper_master_v2

import (
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// 10001 号起的剧本怎么放：搭集群、各服务随时刻变的样子、到点了动哪里

// sceneLanguage 情形里的通知用哪种语言写
func sceneLanguage() wording.Language {
	if *randomLanguage == "" {
		return wording.Default
	}
	return wording.Language(*randomLanguage)
}

// buildMore 另一个集群、快照走的路、链路采几成
func (r *randomPlay) buildMore(w *sceneWorld) {
	w.road = r.roadOf()
	if r.plan.theme == "" {
		return
	}
	if r.plan.west > 0 {
		west := newSceneWorld(r.plan.seed + 1<<32)
		west.nodes, west.apps, west.conditions = nil, nil, true
		for i := range r.plan.west {
			west.nodes = append(west.nodes, &sceneNode{name: randomNode(r.plan.nodes + i), readySince: west.born})
		}
		w.twin = west
	}
	if r.plan.sampled > 0 {
		w.sampled = func(time.Time) float64 { return r.plan.sampled }
	}
	for _, e := range r.events {
		if e.is(calmSampling) {
			w.sampled = steps(e.from, 1, e.amount)
		}
	}
}

// driveMore 分接口的、内存、认作新的平时的那件事
func (r *randomPlay) driveMore(app *sceneApp, a *randomApp) {
	if len(a.ops) > 0 {
		r.driveMix(app, a)
	}
	if r.plan.theme == themeMemory {
		r.driveMemory(app, a)
	}
	for _, e := range r.events {
		if !e.is(faultAccepted) || e.target != a.name {
			continue
		}
		slower, fails := app.slower, app.fails
		if e.reason == "变慢" {
			app.slower = func(now time.Time) float64 { return slower.at(now, 1) * (1 + (e.amount-1)*e.acceptedLevel(now)) }
			continue
		}
		app.fails = func(now time.Time) float64 { return min(fails.at(now, 0)+e.amount*e.acceptedLevel(now), 1) }
	}
}

// arrangeMore 10001 号起才有的几种事，到点了动哪里
func (r *randomPlay) arrangeMore(e *liveEvent, app *sceneApp) {
	if app == nil && e.is(faultQuota, calmZero, calmRollback, faultRollback, calmLimit, faultLeakOn) {
		return
	}
	switch e.kind {
	case calmWindow:
		r.at(e.from, func() { r.maintain(e.target, e.lasts) })
	case faultQuota: // 旧 Pod 没了，新的一个都建不出来
		r.at(e.from, func() { app.replaceAll(e.from); app.overQuota = true })
		r.at(e.to, func() { app.overQuota = false })
	case calmZero:
		before := app.want
		r.at(e.from, func() { app.want = 0 })
		r.at(e.to, func() { app.want = before })
	case calmRollback, faultRollback:
		r.at(e.from, func() {
			var newPod func(time.Time) podLife
			if e.is(faultRollback) {
				newPod = badPod(e.reason, app.startup)
			}
			app.release(e.from, newPod)
		})
		r.at(e.to, func() { app.rollback(e.to) })
	case calmLimit:
		r.at(e.from, func() {
			app.release(e.from, nil)
			if app.limits == nil {
				app.limits = map[int]string{}
			}
			for i := range 20 { // 之后再发布也是新的上限
				app.limits[app.rev+i] = "1Gi"
			}
		})
	case faultLeakOn:
		r.at(e.to, func() { app.release(e.to, nil); app.replaceAll(e.to) })
	case faultAccepted:
		r.at(e.from.Add(25*time.Hour), func() { r.acceptAsUsual(e) })
	case calmFlicker:
		for at := e.from; at.Before(e.to); at = at.Add(e.lives + e.rests) {
			r.at(at, func() { r.w.setGap(true, false) })
			r.at(at.Add(e.lives), func() { r.w.setGap(false, false) })
		}
	default:
		r.arrangeClaims(e, app)
	}
}

// roundOrBeat 送一轮快照；放好几天的剧本没动静时一分钟一份，中间只有心跳
func (r *randomPlay) roundOrBeat(now time.Time, step time.Duration) {
	if r.plan.lasts < 24*time.Hour || step == liveStep || now.Equal(now.Truncate(coarseStep)) {
		r.round()
		return
	}
	for _, c := range r.clusters {
		r.must(r.proc.ProcessHeartbeat(c.id, "v1.0.0"))
	}
	r.settle()
}
