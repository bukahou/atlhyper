package atlhyper_master_v2

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// randomPlay 正在放的一个种子
type randomPlay struct {
	*detectionPlay
	plan   *randomPlan
	events []*liveEvent
	truth  *randomTruth
	steps  []randomStep
	places map[string]*sceneDependency // 外面的几处
}

// liveEvent 一件事与它真的从什么时候到什么时候；to 零 = 到最后都没好
type liveEvent struct {
	randomEvent
	from, to time.Time
}

// randomStep 到这一刻要动一下集群
type randomStep struct {
	at time.Time
	do func()
}

// level 这件事此刻坏到几成：0 = 没有，1 = 到头
func (e *liveEvent) level(now time.Time) float64 {
	if now.Before(e.from) || !e.to.IsZero() && !now.Before(e.to) {
		return 0
	}
	level := 1.0
	if e.ramp > 0 {
		level = min(now.Sub(e.from).Seconds()/e.ramp.Seconds(), 1)
	}
	if e.easing > 0 && !e.to.IsZero() {
		level = min(level, e.to.Sub(now).Seconds()/e.easing.Seconds())
	}
	return level
}

// playRandom 放一个剧本，返回真相与平台做了什么
func playRandom(t *testing.T, plan *randomPlan) (truth *randomTruth, lines []flowLine) {
	r := &randomPlay{plan: plan}
	sc := detectionScenario{name: fmt.Sprintf("随机 %d", plan.seed), usual: shortUsual, startHour: plan.opens,
		world: func(w *sceneWorld) { r.build(w) },
		play: func(p *detectionPlay) {
			r.detectionPlay = p
			r.play()
			p.mu.Lock()
			defer p.mu.Unlock()
			lines = slices.Clone(p.lines)
		}}
	if sc.startHour == 0 {
		sc.startHour = 24 * 7 // 0 会被当成没写
	}
	playDetection(t, sc)
	return r.truth, lines
}

// build 照剧本搭集群；放事件的时刻从平时放完算起，这时就定得下来
func (r *randomPlay) build(w *sceneWorld) {
	broke := time.Now().Add(shortUsual)
	for _, e := range r.plan.events {
		live := &liveEvent{randomEvent: e, from: broke.Add(e.at)}
		if e.lasts > 0 {
			live.to = live.from.Add(e.lasts)
		}
		r.events = append(r.events, live)
	}
	w.nodes, w.apps, w.conditions = nil, nil, true
	for i := range r.plan.nodes {
		w.nodes = append(w.nodes, &sceneNode{name: randomNode(i), readySince: w.born})
	}
	east := w
	r.buildMore(w)
	r.buildClaims(w)
	for i := range r.plan.apps {
		a := &r.plan.apps[i]
		if w = east; a.west {
			w = east.twin
		}
		app := &sceneApp{daemon: a.daemon, ns: a.ns, name: a.name, want: a.want, stateful: a.stateful && !a.daemon, recreate: a.recreate, startup: a.startup, host: a.host, waits: a.waits, calls: map[string]float64{},
			rps: r.plan.load(a.name), swing: a.swing, medianMs: a.medianMs, spread: a.spread, failing: a.failing}
		if a.failing == 0 {
			app.failing = -1
		}
		for _, c := range a.calls {
			if r.plan.app(c.to) != nil {
				app.calls[c.to] = c.share
			}
		}
		if a.stateful {
			w.addInPlace(app)
		} else {
			w.add(app)
		}
		r.drive(w, app, a)
		r.driveMore(app, a)
		r.driveClaims(w, app, a)
	}
	w = east
	for _, c := range r.plan.crons {
		w.crons = append(w.crons, &sceneCron{ns: "ops", name: c.name, schedule: "0 */" + string(rune('0'+c.every)) + " * * *"})
		r.runCron(w, c, broke)
	}
	if slices.ContainsFunc(r.events, func(e *liveEvent) bool { return e.is(faultTogether) }) {
		var names []string
		for _, a := range r.plan.apps {
			if !a.stateful && !a.recreate {
				names = append(names, a.name)
			}
		}
		w.sync("stack", firstCommit, w.born, nil, names...)
	}
	r.truth = &randomTruth{plan: r.plan, events: r.events, broke: broke, apps: map[string][]truthSample{}}
}

// drive 各服务的请求、失败、耗时、日志都是时刻的函数：平时的样子加上落在它身上的几件事
func (r *randomPlay) drive(w *sceneWorld, app *sceneApp, a *randomApp) {
	on := func(kind string) []*liveEvent {
		return slices.DeleteFunc(slices.Clone(r.events), func(e *liveEvent) bool {
			return e.kind != kind || e.target != "" && e.target != a.name && !slices.Contains(e.also, a.name)
		})
	}
	sum := func(events []*liveEvent, now time.Time, scale float64) (total float64) {
		for _, e := range events {
			total += e.amount * scale * e.level(now)
		}
		return total
	}
	fails, slow, drops, logs, surges, halves, cold, one, together, outside := on(faultFails), on(faultSlow), on(faultDrop), on(faultLogs), on(calmSurge), on(calmHalf), on(calmCache), on(faultOneSlow), on(faultTogether), on(faultOutside)
	usualFailing := max(app.failing, 0)
	app.fails = func(now time.Time) float64 {
		bad := usualFailing + sum(fails, now, 1)
		if len(together) > 0 && together[0].lives == 0 {
			bad += sum(together, now, 1)
		}
		return min(bad, 1)
	}
	app.slower = func(now time.Time) float64 {
		times := 1.0
		if a.batch.on(now) {
			times = a.batch.slower
		}
		for _, e := range slices.Concat(slow, cold) {
			times *= 1 + (e.amount-1)*e.level(now)
		}
		for _, e := range surges {
			times *= 1 + (e.slows-1)*e.level(now)
		}
		return times
	}
	if len(one) > 0 {
		app.oneSlow = func(now time.Time) float64 { return 1 + (one[0].amount-1)*one[0].level(now) }
	}
	app.logErrors = func(now time.Time) float64 { return a.chatty + sum(logs, now, 1) }
	total := max(app.rps, 1e-9)
	app.rate = func(now time.Time) float64 { return r.incoming(w, a, now, surges, halves, outside, drops) / total }
	for _, e := range on(faultLeak) {
		full := e.from.Add(e.lasts)
		app.usage = func(now time.Time) float64 {
			return 180 + 332*min(max(now.Sub(e.from).Seconds()/e.lasts.Seconds(), 0), 1)
		}
		if e.lasts == 0 {
			continue
		}
		r.at(full, func() {
			for i, pod := range app.pods {
				pod.life = diesOnce(full.Add(time.Duration(i)*10*time.Second), 25*time.Second, "OOMKilled", pod.life)
			}
			app.usage = func(time.Time) float64 { return 180 }
		})
	}
}

// incoming 此刻每秒该来几个请求（没算一天的起伏）：直接收到的，加上上游还在调过来的
func (r *randomPlay) incoming(w *sceneWorld, a *randomApp, now time.Time, surges, halves, outside, drops []*liveEvent) float64 {
	direct := a.direct * a.clock(now)
	for _, e := range slices.Concat(surges, halves) {
		direct *= 1 + (e.amount-1)*e.level(now)
	}
	for _, e := range outside {
		if a.host != "" {
			direct *= 1 - e.level(now)
		}
	}
	for i := range w.apps { // 上游来的：上游收到多少、接得住几成
		up := w.apps[i]
		share := up.calls[a.name]
		if share == 0 {
			continue
		}
		reached := 1.0
		if !now.Before(w.opened) { // 开场之前的那几天一直好着
			if alive, blackhole := w.capacity(up, now); alive == 0 {
				reached = 0
			} else {
				reached = 1 - blackhole
			}
		}
		direct += share * up.rps * up.rate.at(now, 1) * reached
	}
	for _, e := range drops {
		direct *= 1 - (1-e.amount)*e.level(now)
	}
	return direct
}

func (r *randomPlay) at(when time.Time, do func()) {
	r.steps = append(r.steps, randomStep{when, do})
}

// runCron 定时任务一次次地跑：开场之前的三次，与放的过程里的
func (r *randomPlay) runCron(w *sceneWorld, c randomCron, broke time.Time) {
	cron := w.crons[len(w.crons)-1]
	every := time.Duration(c.every) * time.Hour
	first := time.Now().Truncate(every)
	for at := first.Add(-2 * every); at.Before(broke.Add(r.plan.lasts)); at = at.Add(every) {
		run := sceneRun{start: at, finish: at.Add(c.takes)}
		run.failed = slices.ContainsFunc(r.events, func(e *liveEvent) bool { return e.is(faultCron) && e.from.Sub(run.finish).Abs() < time.Minute })
		if at.Before(broke) {
			cron.runs = append(cron.runs, run)
			continue
		}
		r.at(at, func() { cron.runs = append(cron.runs, run) })
	}
}

// play 按时刻一步步放：有动静的前后 10 秒一份快照，别的时候 30 秒一份
func (r *randomPlay) play() {
	for _, e := range r.events {
		r.arrange(e)
		r.lookAround(e)
	}
	slices.SortStableFunc(r.steps, func(a, b randomStep) int { return a.at.Compare(b.at) })
	end := r.broke.Add(r.plan.lasts)
	busyUntil, busy := time.Time{}, 12*time.Minute
	if r.plan.theme != "" { // Agent 默认就是十秒一份：看出请求少了、告诉人要一刻多钟，这一段都照真的放
		busy = 25 * time.Minute
	}
	for now := time.Now(); now.Before(end); now = time.Now() {
		for len(r.steps) > 0 && !r.steps[0].at.After(now) {
			do := r.steps[0].do
			r.steps, busyUntil = r.steps[1:], now.Add(busy)
			do()
		}
		now = time.Now() // 主控重启会占掉一段
		step := r.plan.quiet
		if r.flapping(now) || now.Before(busyUntil) || len(r.steps) > 0 && r.steps[0].at.Sub(now) < time.Minute {
			step = liveStep
		}
		if now.Equal(now.Truncate(liveStep)) {
			r.killFull(now)
			r.roundOrBeat(now, step)
			r.lookAtReleases(now)
			if r.c.silent { // Agent 断开时集群照常在变，只是没人报
				r.w.attach(&cluster.ClusterSnapshot{}, now)
			}
			for w := r.w; w != nil; w = w.twin {
				r.truth.sample(w, now)
			}
		}
		time.Sleep(time.Until(time.Now().Truncate(step).Add(step)))
	}
	r.truth.ended = time.Now()
}

// flapping 正有一件一会儿好一会儿坏的：快照隔得久了会正好都踩在好的、或都踩在坏的那几秒上
func (r *randomPlay) flapping(now time.Time) bool {
	return slices.ContainsFunc(r.events, func(e *liveEvent) bool {
		return e.is(faultBlink, faultCrash) && !now.Before(e.from) && now.Before(e.until(r.truth))
	})
}
