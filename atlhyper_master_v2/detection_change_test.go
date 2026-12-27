package atlhyper_master_v2

import "time"

// 数字变了、但不是故障的情形：与 detection_decline_test.go 里的一对一地像

// between 每天 [from, to) 点之间
func between(now time.Time, from, to float64) bool {
	hour := float64(now.Hour()) + float64(now.Minute())/60
	return hour >= from && hour < to
}

var changeScenes = []detectionScenario{
	{
		name: "促销：请求量一小时涨到三倍，延迟涨三成", group: groupNormal, usual: shortUsual,
		play: func(p *detectionPlay) {
			for _, a := range p.w.apps {
				a.rate, a.slower = climbs(p.broke, time.Hour, 1, 3), climbs(p.broke, time.Hour, 1, 1.3)
			}
			p.steady(90 * time.Minute)
		},
	},
	{
		name: "每晚十点的批处理让延迟翻倍半小时", group: groupNormal, startHour: 20 + 2.0/3, usual: 25*time.Hour + 15*time.Minute, // 平时里已经有过一个晚上
		world: func(w *sceneWorld) {
			w.keep("catalog", "orders")
			w.app("catalog").slower = func(now time.Time) float64 {
				if between(now, 22, 22.5) {
					return 2
				}
				return 1
			}
		},
		play: func(p *detectionPlay) { p.steady(75 * time.Minute) },
	},
	{
		name: "发布后缓存是空的：延迟三倍，八分钟里落回来", group: groupNormal, usual: shortUsual,
		play: func(p *detectionPlay) {
			a := p.w.app("catalog")
			a.release(p.broke, nil)
			a.slower = climbs(p.broke.Add(30*time.Second), 8*time.Minute, 3, 1)
			back := a.slower
			a.slower = func(now time.Time) float64 {
				if now.Before(p.broke.Add(30 * time.Second)) {
					return 1
				}
				return back(now)
			}
			p.live(15 * time.Minute)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "只坏一次：两分钟里三成请求失败，自己好了", group: groupNormal, usual: shortUsual,
		want: detectionAnswer{also: append(onApp("shop", "checkout"), callersOfCheckout...)}, // 记下来可以，不该告诉人
		play: func(p *detectionPlay) {
			p.w.app("checkout").fails = during(p.broke, 2*time.Minute, 0.002, 0.3)
			p.live(10 * time.Minute)
			p.steady(40 * time.Minute)
		},
	},
	{
		name: "只坏一次：四分钟里六成请求失败，自己好了", group: groupNormal, usual: shortUsual,
		want: detectionAnswer{also: append(onApp("shop", "checkout"), callersOfCheckout...), notices: 2}, // 六成请求失败是「高」：开起来就告诉人，好了再说一声
		play: func(p *detectionPlay) {
			p.w.app("checkout").fails = during(p.broke, 4*time.Minute, 0.002, 0.6)
			p.live(12 * time.Minute)
			p.steady(40 * time.Minute)
		},
	},
	{
		name: "新版本上线后请求量少了一半，从此就这么多", group: groupNormal, usual: shortUsual,
		play: func(p *detectionPlay) {
			a := p.w.app("catalog")
			a.release(p.broke, nil)
			a.rate = steps(p.broke.Add(2*time.Minute), 1, 0.5)
			p.steady(75 * time.Minute)
		},
	},
	{
		name: "只有白天有人用的内部工具到了晚上没有请求", group: groupNormal, startHour: 18.25, usual: 25 * time.Hour, // 平时里已经有过一个晚上
		world: func(w *sceneWorld) {
			w.keep("catalog", "orders")
			w.add(&sceneApp{ns: "ops", name: "console", want: 1, rps: 2, medianMs: 40, rate: func(now time.Time) float64 {
				hour := float64(now.Hour()) + float64(now.Minute())/60
				return min(max(min(hour-8, 20-hour)*2, 0), 1) // 早上八点起半小时里来齐，晚上八点前半小时里走完
			}})
		},
		play: func(p *detectionPlay) { p.steady(90 * time.Minute) },
	},
	{
		name: "请求从一个服务切到它的新版本服务", group: groupNormal, usual: shortUsual,
		world: func(w *sceneWorld) {
			w.add(&sceneApp{ns: "shop", name: "catalog-next", want: 3, rps: 6, swing: 0.6, medianMs: 25, rate: func(time.Time) float64 { return 0.05 }})
		},
		play: func(p *detectionPlay) { // 十分钟里从 5% 切到全部
			p.w.app("catalog").rate, p.w.app("catalog-next").rate = climbs(p.broke, 10*time.Minute, 1, 0), climbs(p.broke, 10*time.Minute, 0.05, 1)
			p.steady(70 * time.Minute)
		},
	},
}
