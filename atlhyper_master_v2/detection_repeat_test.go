package atlhyper_master_v2

import "time"

// 坏一阵好一阵、一天坏几次

// downFor 这个应用从现在起断 lasts 这么久，修好之后还没到下一次之前算好着
func (p *detectionPlay) downFor(name string, lasts time.Duration) {
	from := time.Now()
	if n := len(p.fine); n > 0 {
		p.fine[n-1].to = from
	}
	until := from.Add(lasts)
	p.w.app(name).everyPod(func(before podLife) podLife { return blinks(from, lasts, time.Hour, until, before) })
	p.live(lasts)
	p.healed = until
	p.fine = append(p.fine, flowSpan{from: until, to: until.Add(48 * time.Hour)})
}

var repeatScenes = []detectionScenario{
	{
		name: "只有一个副本的服务坏一分钟好一分钟，持续一小时", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 10 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			p.healed = p.broke.Add(time.Hour)
			p.w.app("cart").everyPod(func(before podLife) podLife { return blinks(p.broke, time.Minute, time.Minute, p.healed, before) })
			p.live(time.Hour)
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "同一个服务一天断三次，每次五分钟", group: groupFault, long: true, usual: shortUsual,
		world: func(w *sceneWorld) { w.keep("catalog", "cart") },
		// 每次一条出事、一条恢复是能接受的上限；隔了四个小时，算同一起或另开都行
		want: detectionAnswer{on: onApp("shop", "cart"), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 6, recovers: true, mayRepeat: true},
		play: func(p *detectionPlay) {
			for n := range 3 {
				p.downFor("cart", 5*time.Minute)
				p.live(20 * time.Minute)
				if n < 2 {
					p.coarse(4*time.Hour - 25*time.Minute)
				}
			}
			p.steady(20 * time.Minute)
		},
	},
	{
		name: "每天凌晨同一时刻从外面断两分钟，没设维护时段", group: groupFault, long: true, usual: shortUsual, startHour: 3, // 像路由器自己重启
		world: func(w *sceneWorld) { w.keep("catalog", "cart") },
		// 头一天该记下、可以告诉人；第二天同一时刻又来，不该再当成新的事告诉一遍
		want: detectionAnswer{on: onApp("shop", "cart"), within: 5 * time.Minute, notices: 2, recovers: true, mayRepeat: true},
		play: func(p *detectionPlay) {
			for day := range 2 {
				from := time.Now()
				p.w.cutOff, p.w.app("cart").rate = during(from, 2*time.Minute, 0, 1), during(from, 2*time.Minute, 1, 0)
				if day > 0 {
					p.fine[day-1].to = from
				}
				p.healed = from.Add(2 * time.Minute)
				p.fine = append(p.fine, flowSpan{from: p.healed, to: from.Add(48 * time.Hour)})
				p.live(30 * time.Minute)
				if day == 0 {
					p.coarse(24*time.Hour - 30*time.Minute)
				}
			}
		},
	},
}
