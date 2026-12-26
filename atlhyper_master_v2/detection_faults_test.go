package atlhyper_master_v2

import "time"

// 该报的情形。出事的时刻是 play 开始的那一刻

// 被调用的那几个一起坏时，跟着坏的调用方与入口
var (
	// 失败的请求各写一条错误日志：集群的错误日志跟着变多，也算在内
	callersOfCheckout = []string{"web/service/front", "web/deployment/front", "web/ingress/front", "_cluster/logs/global"}
	callersOfOrders   = append([]string{"shop/service/checkout", "shop/deployment/checkout"}, callersOfCheckout...)
)

// onApp 一个应用的几种写法：工作负载、服务、它的入口
func onApp(ns, name string) []string {
	return []string{ns + "/deployment/" + name, ns + "/service/" + name, ns + "/ingress/" + name}
}

var podFaults = []detectionScenario{
	{
		name: "内存超限，反复重启", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			for i, pod := range a.pods {
				pod.life = dies(p.broke.Add(time.Duration(i)*40*time.Second), 90*time.Second, 15*time.Second, "OOMKilled", pod.life)
			}
			p.live(15 * time.Minute)
			a.replaceAll(time.Now())
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "新版本一起来就退出，旧的已经停了", group: groupFault,
		world: func(w *sceneWorld) { w.app("cart").recreate = true },
		want:  detectionAnswer{on: onApp("shop", "cart"), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("cart")
			a.release(p.broke, func(created time.Time) podLife {
				return dies(created.Add(8*time.Second), 5*time.Second, 0, "Error", startsIn(created, time.Hour))
			})
			p.live(15 * time.Minute)
			a.release(time.Now(), nil)
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "新建的工作负载拉不到镜像", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "coupon"), within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.create(&sceneApp{ns: "shop", name: "coupon", want: 1, newPod: neverPulls}, p.broke)
			p.live(15 * time.Minute)
			p.steady(15 * time.Minute)
			a.release(time.Now(), nil)
			a.pods[0].leaving = time.Now()
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "就绪探测一直不过，一个能用的副本都没有", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("orders")
			a.everyPod(func(before podLife) podLife { return losesReady(p.broke, before) })
			p.live(15 * time.Minute)
			a.replaceAll(time.Now())
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "发布卡住，旧副本还在接请求", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "catalog"), within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("catalog")
			a.release(p.broke, func(created time.Time) podLife {
				return losesReady(created.Add(5*time.Second), startsIn(created, time.Hour))
			})
			p.live(15 * time.Minute)
			p.steady(15 * time.Minute)
			a.release(time.Now(), nil)
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "节点失联二十五分钟", group: groupFault,
		want: detectionAnswer{on: []string{"_cluster/node/node-2"}, also: append(append(onApp("shop", "cart"), onApp("shop", "orders")...), append(onApp("shop", "catalog"), callersOfOrders...)...),
			within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			n := p.w.node("node-2")
			n.lostAt = p.broke
			p.live(15 * time.Minute)
			p.steady(10 * time.Minute)
			n.lostAt, n.readySince = time.Time{}, time.Now()
			p.heal()
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "只有一个副本的服务断了三十秒", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 15 * time.Minute, notices: 2, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("cart").everyPod(func(before podLife) podLife { return diesOnce(p.broke, 30*time.Second, "Error", before) })
			p.healed = p.broke.Add(30 * time.Second)
			p.live(15 * time.Minute)
			p.steady(20 * time.Minute)
		},
	},
	{
		name: "新建的 StatefulSet 卷一直绑不上", group: groupFault,
		want: detectionAnswer{on: []string{"ops/statefulset/queue", "ops/service/queue"}, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 2},
		play: func(p *detectionPlay) {
			p.w.create(&sceneApp{ns: "ops", name: "queue", want: 1, stateful: true, newPod: func(created time.Time) podLife { return waitsForVolume(created, 0, 0) }}, p.broke)
			p.live(20 * time.Minute)
			p.steady(25 * time.Minute)
		},
	},
	{
		name: "每晚的备份任务失败", group: groupFault, startHour: 24 + 5.0/6, // 从零点五十放起，出事在两点零五分
		world: func(w *sceneWorld) {
			backup := &sceneCron{ns: "ops", name: "backup", schedule: "0 2 * * *"}
			for days := 3; days >= 1; days-- {
				at := time.Now().Add(70*time.Minute - time.Duration(days)*24*time.Hour) // 前几天的两点
				backup.runs = append(backup.runs, sceneRun{start: at, finish: at.Add(5 * time.Minute)})
			}
			w.crons = append(w.crons, backup)
		},
		// 下一次跑成之前都不算好：备份就是没有
		want: detectionAnswer{on: []string{"ops/cronjob/backup"}, within: 5 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 2},
		play: func(p *detectionPlay) {
			p.w.crons[0].runs = append(p.w.crons[0].runs, sceneRun{start: p.broke.Add(-5 * time.Minute), finish: p.broke, failed: true})
			p.live(15 * time.Minute)
			p.steady(45 * time.Minute)
		},
	},
}

var trafficFaults = []detectionScenario{
	{
		name: "错误率突然升到两成", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("checkout").fails = steps(p.broke, 0.002, 0.2)
			p.live(15 * time.Minute)
			p.heal()
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "错误率从千分之二升到百分之三，停在那里", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 30 * time.Minute, tell: true, toldWithin: 35 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("checkout").fails = steps(p.broke, 0.002, 0.03)
			p.live(10 * time.Minute)
			p.steady(50 * time.Minute)
			p.heal()
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "一小时里错误率慢慢升到百分之八", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 40 * time.Minute, tell: true, toldWithin: 45 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("checkout").fails = climbs(p.broke, time.Hour, 0.002, 0.08)
			p.steady(75 * time.Minute)
			p.heal()
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "延迟突然翻倍，一直不降", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("checkout").slower = steps(p.broke, 1, 2)
			p.live(15 * time.Minute)
			p.steady(30 * time.Minute)
			p.heal()
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "一小时里延迟慢慢变成三倍", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "checkout"), also: callersOfCheckout, within: 75 * time.Minute, tell: true, toldWithin: 80 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("checkout").slower = climbs(p.broke, time.Hour, 1, 3)
			p.steady(90 * time.Minute)
			p.heal()
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "请求量突然归零，Pod 都好着", group: groupFault,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 10 * time.Minute, tell: true, toldWithin: 15 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("cart").rate = steps(p.broke, 1, 0)
			p.live(15 * time.Minute)
			p.steady(30 * time.Minute)
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "错误日志突增，请求没失败", group: groupFault,
		want: detectionAnswer{on: append(onApp("shop", "catalog"), "_cluster/logs/global"), within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("catalog").logErrors = steps(p.broke, 0, 1) // 5 分钟约 300 条，平时 1 条
			p.live(15 * time.Minute)
			p.steady(25 * time.Minute)
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "内存一天里慢慢涨到上限", group: groupFault,
		world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		// 撞上限、被系统终止之前就该知道
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 24 * time.Hour, tell: true, toldWithin: (24*60 + 5) * time.Minute, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			a, full := p.w.app("orders"), p.broke.Add(24*time.Hour)
			p.healed = full.Add(time.Minute)
			a.heap = func(now time.Time) float64 { // 撞上限被终止，重启之后又从头涨
				return 1 + 5*float64(now.Sub(p.broke)%(24*time.Hour))/float64(24*time.Hour)
			}
			for i, pod := range a.pods {
				pod.life = diesOnce(full.Add(time.Duration(i)*10*time.Second), 25*time.Second, "OOMKilled", pod.life)
			}
			p.coarse(24*time.Hour - 5*time.Minute)
			p.live(25 * time.Minute)
			p.steady(15 * time.Minute)
		},
	},
}
