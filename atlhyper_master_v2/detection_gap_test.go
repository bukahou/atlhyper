package atlhyper_master_v2

import "time"

// 数据断了：事件开着时断的，没好就不能写成已恢复

func failingWhile(gap func(p *detectionPlay)) func(p *detectionPlay) {
	return func(p *detectionPlay) {
		p.w.app("checkout").fails = steps(p.broke, 0.002, 0.2)
		p.live(15 * time.Minute)
		gap(p)
		p.steady(20 * time.Minute) // 数据回来了，还在失败
		p.heal()
		p.steady(35 * time.Minute)
	}
}

func queriesFailFor(d time.Duration) func(p *detectionPlay) {
	return func(p *detectionPlay) {
		p.w.setGap(true, false)
		p.steady(d)
		p.w.setGap(false, false)
	}
}

func collectorStopsFor(d time.Duration) func(p *detectionPlay) {
	return func(p *detectionPlay) {
		p.w.setGap(false, true)
		p.steady(d)
		p.w.setGap(false, false)
	}
}

func (w *sceneWorld) setGap(queriesFail, collectorStopped bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.queriesFail, w.collectorStopped = queriesFail, collectorStopped
}

func onlyCart(w *sceneWorld) { w.keep("cart", "catalog") }

// blindAtWindowEnd 维护时段里从外面打不开，时段结束前后读不到数据；healed：读不到的时候已经好了
func blindAtWindowEnd(healed bool) func(p *detectionPlay) {
	return func(p *detectionPlay) {
		p.maintain("shop", 20*time.Minute)
		p.live(time.Minute)
		p.w.cutOff = steps(time.Now(), 0, 1)
		p.live(10 * time.Minute)
		p.w.setGap(true, false)
		p.steady(20 * time.Minute)
		if healed {
			p.healed, p.w.cutOff = time.Now(), nil
		}
		p.steady(20 * time.Minute)
		p.w.setGap(false, false)
		p.steady(20 * time.Minute)
		if !healed {
			p.healed, p.w.cutOff = time.Now(), nil
		}
		p.steady(40 * time.Minute)
	}
}

var gapScenes = []detectionScenario{
	{
		name: "事件开着时遥测查不了，四十分钟", group: groupDataGap,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 4, recovers: true},
		play: failingWhile(queriesFailFor(40 * time.Minute)),
	},
	{
		name: "事件开着时采集器停了四十分钟", group: groupDataGap,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 4, recovers: true},
		play: failingWhile(collectorStopsFor(40 * time.Minute)),
	},
	{
		name: "请求归零的事件开着时遥测查不了，三个小时", group: groupDataGap,
		// 五个多小时，中间有一条重复提醒
		world: func(w *sceneWorld) { w.addCoupon(4) },
		want:  detectionAnswer{on: onApp("promo", "coupon"), within: 12 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 5, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("coupon").rate = steps(p.broke, 1, 0)
			p.live(30 * time.Minute)
			queriesFailFor(3 * time.Hour)(p)
			p.steady(90 * time.Minute) // 数据回来了，还是一个请求都没有
			p.heal()
			p.steady(60 * time.Minute)
		},
	},
	{
		name: "请求很少的服务慢五倍，中间采集器停了四十分钟", group: groupDataGap,
		world: func(w *sceneWorld) { w.addCoupon(0.25) },
		want:  detectionAnswer{on: onApp("promo", "coupon"), within: 40 * time.Minute, tell: true, toldWithin: 45 * time.Minute, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("coupon").slower = steps(p.broke, 1, 5)
			p.live(60 * time.Minute)
			collectorStopsFor(40 * time.Minute)(p)
			p.steady(60 * time.Minute)
			p.heal()
			p.steady(90 * time.Minute)
		},
	},
	{
		name: "事件开着时 Agent 失联半小时", group: groupDataGap, // 失联与回来各一条
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 5, recovers: true},
		play: failingWhile(func(p *detectionPlay) { p.agentGone(30 * time.Minute) }),
	},
	{
		name: "维护时段到点了读不到数据，数据回来还没好", group: groupDataGap, usual: shortUsual, // 不知道、还没好、好了，与监控数据断了、又有了
		world: onlyCart,
		want:  detectionAnswer{on: onApp("shop", "cart"), within: 40 * time.Minute, tell: true, toldWithin: 40 * time.Minute, notices: 5, recovers: true},
		play:  blindAtWindowEnd(false),
	},
	{
		name: "维护时段到点了读不到数据，数据回来已经好了", group: groupDataGap, usual: shortUsual,
		world: onlyCart,
		want:  detectionAnswer{on: onApp("shop", "cart"), within: 40 * time.Minute, tell: true, toldWithin: 40 * time.Minute, notices: 4, recovers: true},
		play:  blindAtWindowEnd(true),
	},
	// 平时断的：断了、恢复了各告诉人一条，不开事件
	{
		name: "平时遥测查不了，四十分钟", group: groupDataGap, want: detectionAnswer{tell: true, toldWithin: 12 * time.Minute, notices: 2},
		play: func(p *detectionPlay) {
			queriesFailFor(40 * time.Minute)(p)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "平时采集器停了四十分钟", group: groupDataGap, want: detectionAnswer{tell: true, toldWithin: 12 * time.Minute, notices: 2},
		play: func(p *detectionPlay) {
			collectorStopsFor(40 * time.Minute)(p)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "采集器停了六分钟又好了", group: groupDataGap,
		play: func(p *detectionPlay) {
			collectorStopsFor(6 * time.Minute)(p)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "没有请求的小集群放一天", group: groupDataGap, // 没有请求不是没有数据：节点指标一直有
		world: func(w *sceneWorld) {
			for _, a := range w.apps {
				a.rps = 0
			}
		},
		play: func(p *detectionPlay) { p.coarse(24 * time.Hour) },
	},
}
