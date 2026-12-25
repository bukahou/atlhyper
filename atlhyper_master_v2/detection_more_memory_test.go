package atlhyper_master_v2

import (
	"fmt"
	"math"
	"time"
)

// 内存：缓存涨到接近上限就停住的、回收的锯齿、白天涨夜里落的，与真的一直漏的（各副本快慢不一）混着放

const (
	faultLeakOn = "内存一直漏"
	calmLimit   = "改大内存上限"
)

const (
	memoryCache = "缓存涨到头就停"
	memorySaw   = "回收的锯齿"
	memoryDaily = "白天涨夜里落"
	memoryFlat  = "平的"
)

// randomMemory 一个服务的内存平时怎么走：都是占上限的比例
type randomMemory struct {
	shape     string
	low, high float64
	// takes 涨到头大约要多久（缓存：涨到六成三）；锯齿：隔多久回收一次
	takes time.Duration
}

func (m *randomMemory) words() string {
	if m == nil {
		return ""
	}
	return fmt.Sprintf(" 内存%s %.0f%%–%.0f%% %s", m.shape, m.low*100, m.high*100, spanText(m.takes))
}

func (m *randomMemory) at(up time.Duration, now time.Time) float64 {
	switch m.shape {
	case memoryCache:
		return m.low + (m.high-m.low)*(1-math.Exp(-up.Seconds()/m.takes.Seconds()))
	case memorySaw:
		return m.low + (m.high-m.low)*math.Mod(up.Seconds()/m.takes.Seconds(), 1)
	case memoryDaily:
		return (m.low+m.high)/2 + (m.high-m.low)/2*math.Cos(2*math.Pi*(float64(now.Hour())+float64(now.Minute())/60-15)/24)
	}
	return m.low
}

func drawMemoryShape(d draw) *randomMemory {
	m := &randomMemory{shape: drawKind(d, []weighted{{memoryCache, 5}, {memorySaw, 3}, {memoryDaily, 1}, {memoryFlat, 1}}), low: d.between(0.2, 0.5)}
	m.high, m.takes = d.between(0.65, 0.95), d.lasting(30*time.Minute, 5*time.Hour)
	if m.shape == memorySaw {
		m.takes = d.lasting(10*time.Minute, 7*time.Hour)
	}
	return m
}

func (plan *randomPlan) drawMemory(d draw) {
	plan.lasts = time.Duration(14+d.IntN(5)) * time.Hour
	long := d.chance(0.2)
	if long { // 够它见过几天
		plan.lasts = time.Duration(76+d.IntN(12)) * time.Hour
	}
	plan.apps = plan.apps[:min(len(plan.apps), 6)]
	plan.dropMissing()
	for i := range plan.apps {
		plan.apps[i].memory = drawMemoryShape(d)
	}
	for range 1 + d.IntN(3) { // 发布之后缓存从头涨
		a := pick(d, plan.apps)
		e := randomEvent{kind: calmRelease, target: a.name, lasts: releaseTakes(a)}
		if d.chance(0.25) {
			e.kind = calmLimit
		}
		e.at = time.Duration(d.between(float64(10*time.Minute), float64(plan.lasts/2))).Truncate(10 * time.Second)
		plan.put(e)
	}
	if d.chance(0.4) {
		return
	}
	for range 1 + d.IntN(2) {
		a := pick(d, plan.apps)
		e := randomEvent{kind: faultLeakOn, target: a.name, amount: d.between(0.2, 0.5)}
		e.fills = d.lasting(3*time.Hour, min(plan.lasts-2*time.Hour, 40*time.Hour))
		e.at = time.Duration(d.between(float64(10*time.Minute), float64(max(plan.lasts-e.fills-100*time.Minute, 11*time.Minute)))).Truncate(10 * time.Second)
		e.lasts = e.fills + d.lasting(5*time.Minute, 40*time.Minute) // 到了上限，被终止一次之后才修好
		if d.chance(0.4) {
			e.lasts = time.Duration(d.between(0.85, 0.97) * float64(e.fills)) // 人先看到、先换掉了
		}
		if e.ends(plan) <= plan.lasts-65*time.Minute {
			plan.put(e)
		}
	}
}

// dropMissing 去掉几个服务之后，指着它们的调用也去掉
func (plan *randomPlan) dropMissing() {
	for i := range plan.apps {
		kept := []randomCall{}
		for _, c := range plan.apps[i].calls {
			if plan.app(c.to) != nil {
				kept = append(kept, c)
			}
		}
		plan.apps[i].calls = kept
	}
}

// driveMemory 各容器的内存：平时的样子；漏的那一段从开始漏（或起来）的那一刻起匀着涨，第几个副本快慢不一
func (r *randomPlay) driveMemory(app *sceneApp, a *randomApp) {
	var leaks []*liveEvent
	for _, e := range r.events {
		if e.is(faultLeakOn) && e.target == a.name {
			leaks = append(leaks, e)
		}
	}
	shape := a.memory
	if shape == nil {
		shape = &randomMemory{shape: memoryFlat, low: 0.3}
	}
	app.stretches = true
	app.memory = func(p *scenePod, up time.Duration, now time.Time) float64 {
		usual := shape.at(up, now)
		for _, e := range leaks {
			if e.level(now) == 0 {
				continue
			}
			leaking := min(up, now.Sub(e.from))
			over := float64(e.fills) * (1 + 0.12*float64(int(p.name[len(p.name)-1]-'0')%4))
			full := app.limitTimes(p) // 上限改大了的，照样漏满
			return min(full*(e.amount+(1-e.amount)*float64(leaking)/over)+0.01*math.Mod(leaking.Minutes(), 7)/7, full)
		}
		return usual
	}
}

// killFull 内存到了上限的容器被系统终止，过半分钟又起来，从头涨
func (r *randomPlay) killFull(now time.Time) {
	for _, a := range r.w.apps {
		if a.memory == nil {
			continue
		}
		for _, p := range a.pods {
			face := p.life(now)
			since := maxTime(p.created, face.lastAt)
			if face.state != "running" || a.memory(p, now.Sub(since), now) < a.limitTimes(p) {
				continue
			}
			p.life = diesAgain(now, 25*time.Second, p.life, face.restarts+1)
			if r.truth.killed == nil {
				r.truth.killed = map[string][]time.Time{}
			}
			r.truth.killed[a.name] = append(r.truth.killed[a.name], now)
		}
	}
}

// limitTimes 这个 Pod 的内存上限是 512Mi 的几倍
func (a *sceneApp) limitTimes(p *scenePod) float64 {
	if a.limits[p.rev] == "1Gi" && a.stretches {
		return 2
	}
	return 1
}

// diesAgain 在 at 因内存到上限被终止，这是第 count 次
func diesAgain(at time.Time, down time.Duration, before podLife, count int32) podLife {
	once := diesOnce(at, down, "OOMKilled", before)
	return func(now time.Time) podFace {
		face := once(now)
		if !now.Before(at) {
			face.restarts = count
		}
		return face
	}
}
