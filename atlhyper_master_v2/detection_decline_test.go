package atlhyper_master_v2

import "time"

// 变差但没有全坏的情形；长得像、不该报的在 detection_change_test.go

// callersOfCatalog 调用 catalog 的
var callersOfCatalog = callersOfCheckout

// goesOn 坏了之后一直放 lasts 这么久（开头 10 分钟按 10 秒一份），修好，再放半小时
func (p *detectionPlay) goesOn(lasts time.Duration) {
	p.live(10 * time.Minute)
	p.steady(lasts - 10*time.Minute)
	p.heal()
	p.steady(35 * time.Minute)
}

var declineFaults = []detectionScenario{
	{
		name: "发布之后延迟变成两倍，一直不降", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.release(p.broke, nil)
			a.slower = steps(p.broke.Add(time.Minute), 1, 2)
			p.goesOn(45 * time.Minute)
		},
	},
	{
		name: "发布之后错误率从千分之二到百分之二", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "catalog"), also: callersOfCatalog, within: 30 * time.Minute, tell: true, toldWithin: 35 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("catalog")
			a.release(p.broke, nil)
			a.fails = steps(p.broke.Add(time.Minute), 0.002, 0.02)
			p.goesOn(50 * time.Minute)
		},
	},
	{
		name: "三个副本里一个慢五倍", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "catalog"), also: callersOfCatalog, within: 20 * time.Minute, tell: true, toldWithin: 25 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("catalog").oneSlow = steps(p.broke, 1, 5)
			p.goesOn(45 * time.Minute)
		},
	},
	{
		name: "被调用的服务变慢，带慢两层上游", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.app("checkout").waits, w.app("front").waits = true, true },
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true, whole: true,
			firstSays: "orders"},
		play: func(p *detectionPlay) {
			p.w.app("orders").slower = steps(p.broke, 1, 4)
			p.goesOn(45 * time.Minute)
		},
	},
	{
		name: "凌晨低谷里请求量归零，Pod 都好着", group: groupFault, usual: shortUsual, startHour: 2, // 平时这时候五秒一个请求
		world: func(w *sceneWorld) { w.app("cart").rps = 0.5 },
		want:  detectionAnswer{on: onApp("shop", "cart"), within: 20 * time.Minute, tell: true, toldWithin: 25 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("cart").rate = steps(p.broke, 1, 0)
			p.goesOn(45 * time.Minute)
		},
	},
	{
		name: "请求量掉到平时的两成，Pod 都好着", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("cart").rate = steps(p.broke, 1, 0.2)
			p.goesOn(45 * time.Minute)
		},
	},
	{
		name: "数据库连接慢慢占满：先是越来越慢，后来开始报错", group: groupFault, usual: shortUsual,
		// 半小时里慢到六倍；从第十分钟起开始有失败，四十分钟时到百分之四
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 30 * time.Minute, tell: true, toldWithin: 35 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.slower, a.fails = climbs(p.broke, 30*time.Minute, 1, 6), climbs(p.broke.Add(10*time.Minute), 30*time.Minute, 0.002, 0.04)
			p.goesOn(55 * time.Minute)
		},
	},
	{
		name: "容器内存五个小时漏到上限，堆没变", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		// 被系统终止之前就该知道
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 5 * time.Hour, tell: true, toldWithin: 5*time.Hour + 5*time.Minute, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			a, full := p.w.app("orders"), p.broke.Add(5*time.Hour)
			p.healed = full.Add(time.Minute)
			a.usage = func(now time.Time) float64 {
				return 180 + 332*float64(now.Sub(p.broke)%(5*time.Hour))/float64(5*time.Hour)
			} // 上限 512
			for i, pod := range a.pods {
				pod.life = diesOnce(full.Add(time.Duration(i)*10*time.Second), 25*time.Second, "OOMKilled", pod.life)
			}
			p.coarse(5*time.Hour - 5*time.Minute)
			p.live(25 * time.Minute)
			p.steady(15 * time.Minute)
		},
	},
}
