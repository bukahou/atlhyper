package atlhyper_master_v2

import (
	"flag"
	"slices"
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

// besidesClock 发出去的通知，去掉监控数据本身该说的那一次：集群的时钟真的差过一分钟、说得对慢还是快；链路真的改成了只采一部分。
// 一台节点的时钟真的差着：说得对是哪台、慢还是快的那一条同此。各自一天之内只算头一回
func (j *randomJudge) besidesClock() (rest []told) {
	last := map[string]time.Time{}
	expected := func(word string, at time.Time) bool {
		if was, ok := last[word]; ok && at.Sub(was) < 24*time.Hour {
			return false
		}
		last[word] = at
		return true
	}
	skewed := map[bool]string{true: "比主控慢", false: "比主控快"}[j.t.plan.skew < 0]
	offNode, offWay := j.t.plan.offNode, map[bool]string{true: "比别的机器慢", false: "比别的机器快"}[j.t.plan.offBy < 0]
	for _, item := range j.h.told {
		switch {
		case offNode != "" && j.t.plan.offBy.Abs() >= time.Minute && strings.Contains(item.title, "节点 "+offNode) && strings.Contains(item.title, offWay) && expected(offNode, item.at):
		case (strings.Contains(item.title, "监控断了") || strings.Contains(item.title, "又收到这台的读数")) && slices.ContainsFunc(j.t.events, func(e *liveEvent) bool {
			return e.is(gapNode) && strings.Contains(item.title, "节点 "+e.target+" ·") && item.at.After(e.from.Add(10*time.Minute)) && item.at.Before(e.until(j.t).Add(5*time.Minute))
		}): // 一台节点的 Agent 真的没了，说得对是哪台
		case j.t.plan.skew.Abs() > time.Minute && strings.Contains(item.title, skewed) && expected(skewed, item.at):
		case (strings.Contains(item.title, "链路数据只剩") || strings.Contains(item.title, "几个服务的请求一起少了")) && slices.ContainsFunc(j.t.events, func(e *liveEvent) bool { return e.is(calmSampling) && item.at.After(e.from) }) && expected("采样", item.at):
		default:
			rest = append(rest, item)
		}
	}
	return rest
}
