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
}
