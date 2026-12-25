package atlhyper_master_v2

import (
	"slices"
	"time"
)

// 人把服务停掉、删掉：没有请求是应该的。期望数不是 0 而一个 Pod 都建不出来的是故障

func stoppedScene(name string, stop func(w *sceneWorld), lasts time.Duration) detectionScenario {
	return detectionScenario{
		name: name, group: groupNormal, world: func(w *sceneWorld) { w.addCoupon(4) },
		play: func(p *detectionPlay) {
			stop(p.w)
			p.live(30 * time.Minute)
			p.coarse(lasts)
		},
	}
}

var stoppedScenes = []detectionScenario{
	{
		name: "人把有域名的服务缩到 0，两小时后开回来", group: groupNormal, usual: shortUsual,
		play: func(p *detectionPlay) {
			cart := p.w.app("cart")
			cart.want = 0
			p.live(2 * time.Hour)
			cart.want = 1
			p.live(30 * time.Minute)
		},
	},
	{
		name: "人把有域名的服务缩到 0，开回来之后起不来", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 70 * time.Minute, tell: true, toldWithin: 75 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			cart := p.w.app("cart")
			cart.want = 0
			p.live(time.Hour)
			cart.newPod = neverReady
			cart.want = 1
			p.live(30 * time.Minute)
			cart.replaceAll(time.Now())
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
	stoppedScene("人把一直有请求的服务缩到 0，放六小时", func(w *sceneWorld) { w.app("coupon").want = 0 }, 6*time.Hour),
	stoppedScene("人把一直有请求的服务删掉，放四小时", func(w *sceneWorld) {
		w.apps = slices.DeleteFunc(w.apps, func(a *sceneApp) bool { return a.name == "coupon" })
	}, 4*time.Hour),
	{
		name: "配额用完，一个 Pod 都建不出来", group: groupFault, world: func(w *sceneWorld) { w.addCoupon(4) },
		want: detectionAnswer{on: onApp("promo", "coupon"), within: 5 * time.Minute, tell: true, toldWithin: 12 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("coupon")
			a.replaceAll(time.Now())
			a.overQuota = true
			p.live(40 * time.Minute)
			a.overQuota = false
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
	{
		// 没接链路的：没有「请求比平时少很多」可看，只能从工作负载认
		name: "配额用完，一个 Pod 都建不出来，没接链路", group: groupFault, usual: shortUsual, world: func(w *sceneWorld) { w.addCoupon(4); w.app("coupon").rps = 0 },
		want: detectionAnswer{on: []string{"promo/deployment/coupon"}, within: 5 * time.Minute, tell: true, toldWithin: 6 * time.Minute, notices: 2, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("coupon")
			a.replaceAll(time.Now())
			a.overQuota = true
			p.live(30 * time.Minute)
			a.overQuota = false
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "先停旧的再起新的，两分钟一个 Pod 都没有", group: groupNormal, usual: shortUsual, world: func(w *sceneWorld) { w.addCoupon(4); w.app("coupon").rps = 0 },
		play: func(p *detectionPlay) {
			a := p.w.app("coupon")
			a.replaceAll(time.Now())
			a.overQuota = true
			p.live(2 * time.Minute)
			a.overQuota = false
			p.live(30 * time.Minute)
		},
	},
}
