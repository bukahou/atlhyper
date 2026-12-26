package atlhyper_master_v2

import "time"

// 一个服务分成几个接口：平时就慢、平时就失败多的接口多了，各接口照旧，不是变差；真的有一个接口自己变慢的照样要报

// mixedApp 登录平时就慢、占百分之二，回调平时失败两成、占百分之二，其余的都快
func mixedApp(w *sceneWorld) *sceneApp {
	a := w.app("cart")
	a.rps = 8
	a.ops = []sceneOp{{name: "GET /items", share: 0.6, medianMs: 30, spread: 0.5, failing: 0.001}, {name: "GET /items/{id}", share: 0.3, medianMs: 40, spread: 0.5, failing: 0.001},
		{name: "GET /search", share: 0.06, medianMs: 50, spread: 0.5, failing: 0.001}, {name: opSlow, share: 0.02, medianMs: 900, spread: 0.35, failing: 0.002}, {name: opFlaky, share: 0.02, medianMs: 30, spread: 0.5, failing: 0.2}}
	a.failing = 0.005
	return a
}

// opOf 第几个接口：平时占多少，到了那一刻份量、快慢各变成几倍
func opOf(name string, more, slower float64) func(p *detectionPlay) {
	return func(p *detectionPlay) {
		a := p.w.app("cart")
		for i := range a.ops {
			if a.ops[i].name == name {
				a.ops[i].more, a.ops[i].slower = steps(time.Now(), 1, more), steps(time.Now(), 1, slower)
			}
		}
	}
}

func mixScene(name, group string, want detectionAnswer, changes ...func(p *detectionPlay)) detectionScenario {
	return detectionScenario{name: name, group: group, usual: shortUsual, world: func(w *sceneWorld) { mixedApp(w) }, want: want,
		play: func(p *detectionPlay) {
			for _, change := range changes {
				change(p)
			}
			p.live(time.Hour)
			p.heal()
			for i := range p.w.app("cart").ops {
				p.w.app("cart").ops[i].more, p.w.app("cart").ops[i].slower = nil, nil
			}
			p.steady(75 * time.Minute)
		}}
}

var slowerInterface = detectionAnswer{on: onApp("shop", "cart"), within: 15 * time.Minute, tell: true, toldWithin: 25 * time.Minute, notices: 3, recovers: true}

var mixScenes = []detectionScenario{
	mixScene("平时就慢的接口多了，各接口照旧", groupNormal, detectionAnswer{}, opOf(opSlow, 30, 1)),
	mixScene("平时就失败多的接口多了，各接口照旧", groupNormal, detectionAnswer{}, opOf(opFlaky, 30, 1)),
	mixScene("占百分之六的接口自己慢了八倍", groupFault, slowerInterface, opOf("GET /search", 1, 8)),
	mixScene("慢的接口多了，同时占三成的接口慢了三十倍", groupFault, slowerInterface, opOf(opSlow, 5, 1), opOf("GET /items/{id}", 1, 30)),
}

// 链路改成只采两成：几个服务的请求数一起掉，入口数到的没少。只说一条，不逐个开
var samplingScenes = []detectionScenario{
	{
		name: "链路改成只采两成，请求照常", group: groupNormal, usual: shortUsual, want: detectionAnswer{notices: 1},
		play: func(p *detectionPlay) {
			p.w.sampled = steps(p.broke, 1, 0.2)
			p.live(time.Hour)
			p.steady(6 * time.Hour)
		},
	},
	{
		name: "链路只采两成的时候，一个服务真的没了请求", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "orders"), within: 3*time.Hour + 20*time.Minute, tell: true, toldWithin: 3*time.Hour + 30*time.Minute, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			p.w.sampled = steps(p.broke, 1, 0.2)
			p.steady(3 * time.Hour)
			p.w.app("orders").rate = steps(time.Now(), 1, 0)
			p.live(time.Hour)
			p.w.app("orders").rate = nil
			p.healed = time.Now()
			p.steady(40 * time.Minute)
		},
	},
}
