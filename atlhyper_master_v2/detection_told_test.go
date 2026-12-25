package atlhyper_master_v2

import "time"

// 由别人替它说的几种：替它说的那一条说的时候，它还没坏成现在这样，就该自己说

// addCoupon 只有一个副本、谁也不调用它、它也不调用谁的小服务
func (w *sceneWorld) addCoupon(rps float64) {
	w.add(&sceneApp{ns: "promo", name: "coupon", want: 1, rps: rps, swing: 0.6, medianMs: 20})
	w.moveTo("coupon", "node-3")
}

// crashesFrom 这个应用从 at 起反复崩，换了 Pod 也一样
func (p *detectionPlay) crashesFrom(name string, at time.Time) {
	crash := func(before podLife) podLife { return dies(at, 30*time.Second, 15*time.Second, "Error", before) }
	p.w.app(name).everyPod(crash)
}

// diskThenCrash 节点磁盘压力开着、Pod 都赶到了别的节点；after 之后原来在上面的一个服务自己坏了（与节点无关），再放五小时
func diskThenCrash(name string, after time.Duration) detectionScenario {
	return detectionScenario{
		name: name, group: groupTogether, usual: shortUsual,
		world: func(w *sceneWorld) { w.addCoupon(1.5) },
		want: detectionAnswer{on: []string{"_cluster/node/node-3"}, also: append(onApps("shop", "catalog", "orders", "checkout", "cart"), "ops/deployment/report"),
			within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 6,
			second: &secondFault{on: onApp("promo", "coupon"), says: "coupon", within: 5 * time.Minute, toldWithin: 15 * time.Minute}},
		play: func(p *detectionPlay) {
			p.w.node("node-3").fullDisk = true
			p.second = p.broke.Add(after)
			for p.w.pressOut("node-3", time.Now()) { // 上面的 Pod 一个个赶到别的节点，原来的对象留着
				p.live(40 * time.Second)
			}
			p.live(time.Until(p.second))
			p.crashesFrom("coupon", p.second)
			p.live(20 * time.Minute)
			p.steady(5 * time.Hour)
		},
	}
}

var toldScenes = []detectionScenario{
	diskThenCrash("节点磁盘压力开着一小时，搬走的一个服务自己反复崩", time.Hour),
	diskThenCrash("节点磁盘压力开着十七分钟，搬走的一个服务自己反复崩", 17*time.Minute),
	diskThenCrash("节点刚有磁盘压力，搬走的一个服务自己反复崩", 5*time.Minute),
}
