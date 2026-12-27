package atlhyper_master_v2

import "time"

// 好几样一起坏：是一件事的该归成一起、源头指对；不相干的不该混在一起

// losesAll 这个应用现在的 Pod 从 at 起就绪探测都不过
func (p *detectionPlay) losesAll(name string, at time.Time) {
	p.w.app(name).everyPod(func(before podLife) podLife { return losesReady(at, before) })
}

// repair 换掉这几个应用的 Pod，其余回到平时
func (p *detectionPlay) repair(names ...string) {
	for _, name := range names {
		p.w.app(name).replaceAll(time.Now())
	}
	p.heal()
}

// releasedTogether 由同一个 Argo CD 应用管、一起发布的三个
var releasedTogether = []string{"catalog", "orders", "cart"}

func onApps(ns string, names ...string) (keys []string) {
	for _, name := range names {
		keys = append(keys, onApp(ns, name)...)
	}
	return keys
}

func (w *sceneWorld) moveTo(name string, nodes ...string) {
	for i, p := range w.app(name).pods {
		p.node = nodes[i%len(nodes)]
	}
}

var togetherScenes = []detectionScenario{
	{
		name: "最底下的依赖坏了，上面三层跟着坏", group: groupTogether, usual: shortUsual,
		world: func(w *sceneWorld) {
			w.add(&sceneApp{ns: "shop", name: "ledger", want: 2, rps: 3, swing: 0.6, medianMs: 10})
			w.app("orders").calls = map[string]float64{"ledger": 0.95}
		},
		want: detectionAnswer{on: onApp("shop", "ledger"), also: append(onApp("shop", "orders"), callersOfOrders...), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3,
			recovers: true, whole: true, firstSays: "ledger"},
		play: func(p *detectionPlay) {
			p.losesAll("ledger", p.broke)
			p.live(20 * time.Minute)
			p.repair("ledger")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "一次发布带坏三个服务：新版本跑一会儿就退出", group: groupTogether, usual: shortUsual,
		world: func(w *sceneWorld) { w.sync("shop", firstCommit, w.born, nil, releasedTogether...) },
		want: detectionAnswer{on: onApps("shop", releasedTogether...), also: callersOfOrders, within: 6 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 4, recovers: true, // 发布的那一条先说「高」，之后网址打不开、整件变成「严重」各一条，好了一条
			whole: true},
		play: func(p *detectionPlay) {
			p.w.sync("shop", secondCommit, p.broke, func(created time.Time) podLife {
				return dies(created.Add(100*time.Second), 40*time.Second, 15*time.Second, "Error", startsIn(created, 20*time.Second))
			}, releasedTogether...)
			p.live(20 * time.Minute)
			for _, name := range releasedTogether {
				p.w.app(name).release(time.Now(), nil)
			}
			p.repair(releasedTogether...)
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "一次发布之后三个服务都有三成请求失败", group: groupTogether, usual: shortUsual,
		world: func(w *sceneWorld) { w.sync("shop", firstCommit, w.born, nil, releasedTogether...) },
		want: detectionAnswer{on: onApps("shop", releasedTogether...), also: callersOfOrders, within: 6 * time.Minute, tell: true, toldWithin: 11 * time.Minute, notices: 3, recovers: true,
			whole: true},
		play: func(p *detectionPlay) {
			p.w.sync("shop", secondCommit, p.broke, nil, releasedTogether...)
			for _, name := range releasedTogether {
				p.w.app(name).fails = steps(p.broke.Add(time.Minute), 0.002, 0.3)
			}
			p.live(20 * time.Minute)
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
	{
		name: "两件不相干的事同时出", group: groupTogether, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), also: callersOfOrders, within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 5, recovers: true,
			second: &secondFault{on: onApp("shop", "orders"), says: "orders", within: 5 * time.Minute, toldWithin: 5 * time.Minute}},
		play: func(p *detectionPlay) {
			p.losesAll("cart", p.broke)
			p.losesAll("orders", p.broke)
			p.live(20 * time.Minute)
			p.repair("cart", "orders")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "节点失联，同时别的节点上不相干的服务自己坏了", group: groupTogether, usual: shortUsual,
		world: func(w *sceneWorld) { w.moveTo("orders", "node-1", "node-3") },
		want: detectionAnswer{on: []string{"_cluster/node/node-2"}, also: append(onApps("shop", "cart", "catalog"), callersOfOrders...), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute,
			notices: 5, recovers: true, second: &secondFault{on: onApp("shop", "orders"), says: "orders", within: 5 * time.Minute, toldWithin: 5 * time.Minute}},
		play: func(p *detectionPlay) {
			n := p.w.node("node-2")
			n.lostAt = p.broke
			p.losesAll("orders", p.broke)
			p.live(20 * time.Minute)
			n.lostAt, n.readySince = time.Time{}, time.Now()
			p.repair("orders")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "集群的错误日志变多，都是一个服务的故障写的", group: groupTogether, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), also: []string{"_cluster/logs/global"}, within: 6 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 3, recovers: true, whole: true,
			firstSays: "cart"},
		play: func(p *detectionPlay) { // 没有别的服务调用它：错误日志全是它自己写的
			a := p.w.app("cart")
			a.fails, a.logErrors = steps(p.broke, 0.002, 0.3), steps(p.broke, 0, 1)
			p.live(20 * time.Minute)
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
}
