package atlhyper_master_v2

import (
	"time"
)

// arrange 一件事拆成到点要做的几步；请求、失败、耗时这些照时刻算的在 drive 里
func (r *randomPlay) arrange(e *liveEvent) {
	w := r.worldOf(e)
	app := r.find(e.target)
	begin := func(do func()) { r.at(e.from, do) }
	end := func(do func()) {
		if !e.to.IsZero() {
			r.at(e.to, do)
		}
	}
	// 发布一个新版本把坏的换掉
	fixed := func(names ...string) func() {
		return func() {
			for _, name := range names {
				a := r.find(name)
				if a == nil {
					continue
				}
				a.release(e.to, nil)
				for _, p := range a.pods { // StatefulSet 卡在起不来的那个上时，发了好的版本也不会换它，得人去删
					if a.stateful && !w.serving(p, e.to) {
						p.leaving = e.to
					}
				}
			}
		}
	}
	switch e.kind {
	case faultUnready, faultCrash, faultBlink, faultLeak, faultOneSlow, faultRelease, calmRelease, calmPull, calmCache, calmHalf, calmScale:
		if app == nil { // 缩小的时候去掉了
			return
		}
	}
	switch e.kind {
	case faultUnready:
		begin(func() { r.spoil(app, e.pods, func(_ int, p *scenePod) podLife { return losesReady(e.from, p.life) }) })
		end(func() { app.replaceAll(e.to) })
	case faultCrash:
		begin(func() {
			r.spoil(app, e.pods, func(i int, p *scenePod) podLife {
				return dies(e.from.Add(time.Duration(i)*7*time.Second), e.lives, e.rests, e.reason, p.life)
			})
		})
		end(func() { app.replaceAll(e.to) })
	case faultBlink:
		until := e.to
		if until.IsZero() {
			until = r.truth.broke.Add(48 * time.Hour)
		}
		begin(func() {
			r.spoil(app, len(app.pods), func(_ int, p *scenePod) podLife { return blinks(e.from, e.lives, e.rests, until, p.life) })
		})
	case faultRelease:
		begin(func() { app.release(e.from, badPod(e.reason, app.startup)) })
		end(fixed(e.target))
	case faultTogether:
		names := append([]string{e.target}, e.also...)
		begin(func() {
			var newPod func(time.Time) podLife
			if e.lives > 0 {
				newPod = func(created time.Time) podLife {
					return dies(created.Add(30*time.Second+e.lives), e.lives, min(20*time.Second, e.lives/2), e.reason, startsIn(created, 20*time.Second))
				}
			}
			w.sync("stack", secondCommit, e.from, newPod, r.present(names)...)
		})
		end(fixed(names...))
	case faultNewApp:
		begin(func() {
			w.create(&sceneApp{ns: "shop", name: e.target, want: 1, newPod: badPod(e.reason, 20*time.Second)}, e.from)
		})
		end(func() {
			a := w.app(e.target)
			a.release(e.to, nil)
			a.pods[0].leaving = e.to
		})
	case calmNewApp:
		begin(func() {
			a := w.create(&sceneApp{ns: "shop", name: e.target, want: 2, rps: e.amount, swing: 0.5, medianMs: 45}, e.from)
			a.rate = climbs(e.from.Add(2*time.Minute), 20*time.Minute, 0, 1)
		})
	case faultNode:
		n := w.node(e.target)
		begin(func() { n.lostAt = e.from })
		end(func() { n.lostAt, n.readySince = time.Time{}, e.to })
	case faultDisk:
		n := w.node(e.target)
		begin(func() { n.fullDisk = true })
		for i := range 10 { // 四十秒赶走一个
			r.at(e.from.Add(time.Duration(i)*40*time.Second), func() {
				if n.fullDisk {
					w.pressOut(e.target, time.Now())
				}
			})
		}
		end(func() { n.fullDisk = false })
	case calmNode: // 封锁 → 赶走 Pod → 关机 → 回来 → 解封
		n := w.node(e.target)
		off := e.from.Add(e.to.Sub(e.from) / 3)
		begin(func() { n.cordoned = true })
		r.at(e.from.Add(30*time.Second), func() { w.drain(e.target, time.Now()) })
		r.at(off, func() { n.lostAt = off })
		end(func() { n.lostAt, n.readySince = time.Time{}, e.to })
		r.at(e.to.Add(time.Minute), func() { n.cordoned = false })
	case faultOutside:
		w.cutOff = e.level
	case gapQueries:
		begin(func() { w.setGap(true, false) })
		end(func() { w.setGap(false, false) })
	case gapCollector:
		begin(func() { w.setGap(false, true) })
		end(func() { w.setGap(false, false) })
	case gapAgent:
		begin(func() {
			r.c.silent, w.awayFrom, w.awayTo = true, e.from, e.to
			w.setOffline(true)
		})
		end(func() {
			r.c.silent, r.c.run, r.c.seq, w.justStarted = false, r.c.run+"+", 0, true
			w.setOffline(false)
		})
	case calmMaster:
		begin(func() { r.masterDown(e.lasts) })
	case calmRelease, calmCache, calmHalf:
		begin(func() { app.release(e.from, nil) })
	case calmPull:
		begin(func() { app.release(e.from, pullsSecondTime) })
	case calmScale:
		before := app.want
		begin(func() { app.want = e.pods })
		end(func() { app.want = before })
	default:
		r.arrangeMore(e, app)
	}
}

// find 现在集群里的这个工作负载；没有为 nil
func (r *randomPlay) find(name string) *sceneApp {
	for w := r.w; w != nil; w = w.twin {
		for _, a := range w.apps {
			if a.name == name {
				return a
			}
		}
	}
	return nil
}

func (r *randomPlay) present(names []string) (found []string) {
	for _, name := range names {
		if r.find(name) != nil {
			found = append(found, name)
		}
	}
	return found
}

// spoil 现在的头 n 个副本从此换一种过法
func (r *randomPlay) spoil(a *sceneApp, n int, change func(i int, p *scenePod) podLife) {
	for i, p := range a.pods {
		if i < n && p.leaving.IsZero() {
			p.life = change(i, p)
		}
	}
}

// badPod 新版本的 Pod 怎么起不来
func badPod(reason string, startup time.Duration) func(created time.Time) podLife {
	return func(created time.Time) podLife {
		switch reason {
		case "拉不到镜像":
			return neverPulls(created)
		case "起来就退出":
			return dies(created.Add(8*time.Second), 5*time.Second, 0, "Error", startsIn(created, time.Hour))
		}
		return losesReady(created.Add(5*time.Second), startsIn(created, startup+24*time.Hour))
	}
}
