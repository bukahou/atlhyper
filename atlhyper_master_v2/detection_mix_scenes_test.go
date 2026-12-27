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

// opRare 几个小时才来一次的慢接口；opNever 以前没有过的
const opRare, opNever = "POST /login", "GET /export"

// quietApp 用得少的服务：半小时一百来个请求，登录五个小时才来一次、一次半秒，其余 P95 四十几毫秒
func quietApp(w *sceneWorld) *sceneApp {
	a := w.app("cart")
	a.rps = 0.07
	a.ops = []sceneOp{{name: "GET /me", share: 0.6, medianMs: 25, spread: 0.37}, {name: "GET /users/{id}", share: 0.398, medianMs: 25, spread: 0.37},
		{name: opRare, share: 0.001, medianMs: 500, spread: 0.12}, {name: opNever, share: 1e-9, medianMs: 500, spread: 0.12}}
	a.failing = 0
	return a
}

func quietScene(name, group string, want detectionAnswer, changes ...func(p *detectionPlay)) detectionScenario {
	s := mixScene(name, group, want, changes...)
	s.world = func(w *sceneWorld) { quietApp(w) }
	return s
}

// 请求少的只能看最近十五分钟的，要多等一阵
var slowerQuietly = detectionAnswer{on: onApp("shop", "cart"), within: 45 * time.Minute, tell: true, toldWithin: 55 * time.Minute, notices: 3, recovers: true}

// 第一个照着一次真的：登录五小时里只来过一次，变成每半小时 5–9 次、每次 400–670 毫秒，其余接口 P95 从 46 到 59 毫秒
var rareScenes = []detectionScenario{
	quietScene("很少用的慢接口多了，快慢照旧", groupNormal, detectionAnswer{}, opOf(opRare, 70, 1), opOf("GET /me", 1, 1.28), opOf("GET /users/{id}", 1, 1.28)),
	quietScene("很少用的慢接口多了，它自己也慢了四倍", groupFault, slowerQuietly, opOf(opRare, 150, 4)),
	quietScene("很少用的慢接口多了，别的接口慢了八倍", groupFault, slowerQuietly, opOf(opRare, 70, 1), opOf("GET /me", 1, 8)),
	quietScene("以前没有过的慢接口，占一成多", groupFault, slowerQuietly, opOf(opNever, 0.15/1e-9, 1)),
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
