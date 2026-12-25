package atlhyper_master_v2

import (
	"flag"
	"strings"
	"time"
)

// randomClock 与 -seeds 一起用：每个种子里集群的时钟都快这么多（负 = 慢）
var randomClock = flag.Duration("clock", 0, "随机情形里集群的时钟比主控快多少，如 -5m20s")

// slowClock 集群的时钟比主控慢这么多：快照里的时刻全部差这么多
func slowClock(d time.Duration) func(w *sceneWorld) {
	return func(w *sceneWorld) { w.road = &sceneRoad{skew: -d} }
}

var clockScenes = []detectionScenario{
	{
		name: "集群时钟慢五分半，错误率升到一成五", group: groupFault, usual: shortUsual, world: slowClock(5*time.Minute + 30*time.Second),
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 8 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("orders").fails = steps(p.broke, 0.002, 0.15)
			p.live(40 * time.Minute)
			p.heal()
			p.live(40 * time.Minute)
		},
	},
	{
		name: "集群时钟慢三分钟，下游一个请求都没有", group: groupFault, usual: shortUsual, world: slowClock(3 * time.Minute),
		want: detectionAnswer{on: onApp("shop", "orders"), within: 8 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("orders").rate = steps(p.broke, 1, 0)
			p.live(40 * time.Minute)
			p.heal()
			p.live(40 * time.Minute)
		},
	},
	{
		name: "集群时钟慢五分半，什么事都没有", group: groupNormal, usual: shortUsual, world: slowClock(5*time.Minute + 30*time.Second),
		play: func(p *detectionPlay) { p.steady(3 * time.Hour) },
	},
}

// besidesClock 发出去的通知，去掉「集群的时钟与主控差多少」该说的那一次：真的差过一分钟、说得对慢还是快、一天之内头一回
func (j *randomJudge) besidesClock() (rest []told) {
	last := time.Time{}
	for _, item := range j.h.told {
		word := map[bool]string{true: "比主控慢", false: "比主控快"}[j.t.plan.skew < 0]
		if j.t.plan.skew.Abs() > time.Minute && strings.Contains(item.title, word) && (last.IsZero() || item.at.Sub(last) >= 24*time.Hour) {
			last = item.at
			continue
		}
		rest = append(rest, item)
	}
	return rest
}
