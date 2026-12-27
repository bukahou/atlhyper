package atlhyper_master_v2

import (
	"slices"
	"time"
)

// 数据本身不好：两边时钟差几分钟、快照迟到、遥测断断续续、链路只采一成。同时照样有真的故障与正常的变化

const (
	calmLate     = "快照迟到"
	calmFlicker  = "遥测断断续续"
	calmSampling = "链路采样从全采改成只采一部分"
	calmNoMemory = "metrics-server 时有时无"
)

// rough 数据断断续续、迟到的一段：故障照样要报，只是容许晚一点
func (e randomEvent) rough() bool {
	return e.is(calmLate, calmFlicker, calmNoMemory, gapStation, gapDrops)
}

func (plan *randomPlan) drawData(d draw) {
	switch d.IntN(6) {
	case 0, 1:
		plan.skew = time.Duration(d.between(1.5, 6) * float64(time.Minute)).Truncate(time.Second)
		if d.chance(0.5) {
			plan.skew = -plan.skew
		}
	case 2:
		plan.sampled = d.between(0.05, 0.2)
	case 3:
		e := randomEvent{kind: calmSampling, amount: d.between(0.05, 0.3), at: time.Duration(d.between(float64(15*time.Minute), float64(plan.lasts/2))).Truncate(10 * time.Second)}
		e.lasts = plan.lasts - e.at
		plan.events = append(plan.events, e)
	case 4:
		e := randomEvent{kind: calmLate, amount: d.between(1, 5)} // 迟到几分钟
		e.at, e.lasts = plan.window(d, 20*time.Minute, 3*time.Hour)
		plan.events = append(plan.events, e)
	case 5:
		e := randomEvent{kind: pick(d, []string{calmFlicker, calmFlicker, calmNoMemory}), lives: d.lasting(40*time.Second, 6*time.Minute), rests: d.lasting(90*time.Second, 12*time.Minute)}
		e.at, e.lasts = plan.window(d, 40*time.Minute, 4*time.Hour)
		plan.events = append(plan.events, e)
	}
	if d.chance(0.65) {
		plan.some(d, 1+d.IntN(3), []weighted{{faultUnready, 4}, {faultCrash, 4}, {faultFails, 5}, {faultSlow, 4}, {faultDrop, 3}, {faultNode, 1}, {faultRelease, 2}}, nil)
	}
	plan.some(d, 1+d.IntN(2), []weighted{{calmRelease, 3}, {calmScale, 2}, {calmSurge, 2}, {calmNode, 1}}, nil)
}

// roadOf 这个剧本里快照走的路
func (r *randomPlay) roadOf() *sceneRoad {
	road := &sceneRoad{skew: r.plan.skew}
	for _, e := range r.events {
		switch {
		case e.is(calmLate):
			road.late = func(now time.Time) time.Duration {
				return time.Duration(e.amount * e.level(now) * float64(time.Minute))
			}
		case e.is(calmNoMemory):
			road.noMemory = e.away
		}
	}
	return road
}

// away 断断续续的那一段里，此刻正断着
func (e *liveEvent) away(now time.Time) bool {
	return e.level(now) > 0 && now.Sub(e.from)%(e.lives+e.rests) < e.lives
}

// roughAt 这一段时间里数据断断续续、迟到过
func (t *randomTruth) roughAt(from, to time.Time) bool {
	return slices.ContainsFunc(t.events, func(e *liveEvent) bool { return e.rough() && e.from.Before(to) && e.until(t).After(from) })
}
