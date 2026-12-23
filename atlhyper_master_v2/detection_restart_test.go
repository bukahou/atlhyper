package atlhyper_master_v2

import "time"

// 主控与 Agent 自己重启、断开的时候，事件的各个阶段都不该丢、不该重复

// masterDown 主控停这么久再起来
func (p *detectionPlay) masterDown(d time.Duration) {
	p.restart(d)
	p.planner.Stop()
}

var restartScenes = []detectionScenario{
	{
		name: "出事一分钟、还没开事件时主控重启", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 6 * time.Minute, tell: true, toldWithin: 6 * time.Minute, notices: 3, recovers: true}, // 重启占掉一分钟
		play: func(p *detectionPlay) {
			p.losesAll("orders", p.broke)
			p.live(time.Minute)
			p.masterDown(time.Minute)
			p.live(20 * time.Minute)
			p.repair("orders")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "事件开着时主控重启", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.losesAll("orders", p.broke)
			p.live(12 * time.Minute)
			p.masterDown(time.Minute)
			p.live(15 * time.Minute)
			p.repair("orders")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "写成已恢复之后、还在观察时主控重启", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.losesAll("cart", p.broke)
			p.live(15 * time.Minute)
			p.repair("cart")
			p.steady(15 * time.Minute)
			p.masterDown(time.Minute)
			p.live(5 * time.Minute)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "事件开着时 Agent 失联五十分钟又回来", group: groupDataGap, usual: shortUsual, // 接着原来那一起；失联与回来各一条
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 5, recovers: true},
		play: func(p *detectionPlay) {
			p.losesAll("orders", p.broke)
			p.live(15 * time.Minute)
			p.agentGone(50 * time.Minute)
			p.live(10 * time.Minute)
			p.repair("orders")
			p.steady(40 * time.Minute)
		},
	},
}
