package atlhyper_master_v2

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 工作负载的其他几种坏法，与长得像的正常发布、扩容

// maintain 从现在起给一个命名空间设一段维护时段
func (p *detectionPlay) maintain(namespace string, lasts time.Duration) {
	begins, ends := time.Now().UTC(), time.Now().UTC().Add(lasts)
	p.must(p.db.MaintenanceWindows.Create(p.t.Context(), &database.MaintenanceWindow{Name: "升级", ClusterID: p.c.id, Namespace: namespace, Kind: database.MaintenanceOnce,
		StartsAt: &begins, EndsAt: &ends, TimeZone: "UTC", Enabled: true, CreatedBy: "alice"}, 100))
	p.remembered.forget()
}

func neverReady(created time.Time) podLife { return startsIn(created, 24*time.Hour) }

var workloadFaults = []detectionScenario{
	{
		name: "停旧起新的发布，新的一直起不来", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.conditions, w.app("cart").recreate = true, true },
		// 这样发布本来就要断一会儿；过了 K8s 判发布没有进展的十分钟还断着，就是故障
		want: detectionAnswer{on: onApp("shop", "cart"), within: 12 * time.Minute, tell: true, toldWithin: 12 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("cart")
			a.release(p.broke, neverReady)
			p.live(25 * time.Minute)
			a.release(time.Now(), nil)
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "DaemonSet 更新，换到的第一台就起不来", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.addInPlace(&sceneApp{ns: "ops", name: "shipper", daemon: true}) },
		want:  detectionAnswer{on: []string{"ops/daemonset/shipper"}, within: 15 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("shipper")
			a.release(p.broke, func(created time.Time) podLife {
				return dies(created.Add(8*time.Second), 5*time.Second, 0, "Error", neverReady(created))
			})
			p.live(25 * time.Minute)
			a.release(time.Now(), nil)
			p.repair("shipper")
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "节点磁盘快满，开始赶走上面的 Pod", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: []string{"_cluster/node/node-3"}, also: append(append(onApps("shop", "catalog", "cart"), onApp("ops", "report")...), callersOfOrders...), within: 10 * time.Minute, tell: true,
			toldWithin: 10 * time.Minute, notices: 3, recovers: true, whole: true, firstSays: "node-3"},
		play: func(p *detectionPlay) {
			n := p.w.node("node-3")
			n.fullDisk = true
			for p.w.pressOut("node-3", time.Now()) {
				p.live(40 * time.Second)
			}
			p.live(p.broke.Add(25 * time.Minute).Sub(time.Now()))
			n.fullDisk = false
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "三个副本里一个反复崩，另外两个在接请求", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "catalog"), also: callersOfCatalog, within: 5 * time.Minute, tell: true, toldWithin: 10 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			pod := p.w.app("catalog").pods[0]
			pod.life = dies(p.broke, 30*time.Second, 15*time.Second, "Error", pod.life)
			p.live(25 * time.Minute)
			pod.leaving = time.Now()
			p.heal()
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "维护时段里，别的命名空间出了不相干的故障", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("web", "front"), also: append(onApp("shop", "cart"), "_cluster/logs/global"), within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			p.maintain("shop", 40*time.Minute)
			p.live(30 * time.Second)
			p.broke = time.Now()
			p.losesAll("cart", p.broke)
			p.losesAll("front", p.broke)
			p.live(20 * time.Minute)
			p.repair("cart", "front")
			p.steady(35 * time.Minute)
		},
	},
	{
		name: "维护时段到点了，还没好", group: groupFault, usual: shortUsual,
		want: detectionAnswer{on: onApp("shop", "cart"), within: 25 * time.Minute, tell: true, toldWithin: 25 * time.Minute, notices: 3, recovers: true}, // 时段二十分钟，到点之后五分钟
		play: func(p *detectionPlay) {
			p.maintain("shop", 20*time.Minute)
			p.live(time.Minute)
			p.losesAll("cart", time.Now())
			p.live(45 * time.Minute)
			p.repair("cart")
			p.steady(30 * time.Minute)
		},
	},
	{
		name: "备份失败，到第二天那一次才成功", group: groupFault, usual: shortUsual, startHour: 1 + 5.0/60, // 出事在两点零五分
		world: func(w *sceneWorld) {
			w.keep("catalog", "report")
			backup := &sceneCron{ns: "ops", name: "backup", schedule: "0 2 * * *"}
			for days := 3; days >= 1; days-- {
				at := time.Now().Add(55*time.Minute - time.Duration(days)*24*time.Hour)
				backup.runs = append(backup.runs, sceneRun{start: at, finish: at.Add(5 * time.Minute)})
			}
			w.crons = append(w.crons, backup)
		},
		// 要知道，但一天里提醒不超过两次，加恢复一条
		want: detectionAnswer{on: []string{"ops/cronjob/backup"}, within: 5 * time.Minute, tell: true, toldWithin: 20 * time.Minute, notices: 3, recovers: true},
		play: func(p *detectionPlay) {
			next := p.broke.Add(24*time.Hour - 5*time.Minute)
			p.healed = next.Add(5 * time.Minute)
			p.w.crons[0].runs = append(p.w.crons[0].runs, sceneRun{start: p.broke.Add(-5 * time.Minute), finish: p.broke, failed: true}, sceneRun{start: next, finish: p.healed})
			p.live(10 * time.Minute)
			p.coarse(24*time.Hour - 10*time.Minute)
			p.steady(30 * time.Minute)
		},
	},
}

var workloadNormals = []detectionScenario{
	{
		name: "DaemonSet 更新，每台要起两分钟", group: groupNormal, usual: shortUsual,
		world: func(w *sceneWorld) {
			w.addInPlace(&sceneApp{ns: "ops", name: "shipper", daemon: true, startup: 2 * time.Minute})
		},
		play: func(p *detectionPlay) {
			p.w.app("shipper").release(p.broke, nil)
			p.live(25 * time.Minute)
		},
	},
	{
		name: "拉镜像失败一次，第二次就成了", group: groupNormal, usual: shortUsual,
		play: func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, pullsSecondTime)
			p.live(20 * time.Minute)
		},
	},
	{
		name: "扩容，新副本要三分钟才起来", group: groupNormal, usual: shortUsual,
		world: func(w *sceneWorld) { w.conditions, w.app("checkout").startup = true, 3*time.Minute },
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.rate = climbs(p.broke, 5*time.Minute, 1, 2)
			a.want = 5
			p.live(25 * time.Minute)
		},
	},
}

// detectionScenarios 全部情形，按表里的先后
func detectionScenarios() []detectionScenario {
	return slices.Concat(podFaults, workloadFaults, trafficFaults, declineFaults, repeatScenes, restartScenes, normalScenes, workloadNormals, changeScenes, longNormalScenes, gapScenes, togetherScenes, toldScenes, stoppedScenes, tenSecondsScenes, clockScenes, mixScenes, rareScenes, slowOperationScenes, samplingScenes, memoryLeakScenes, memorySteadyScenes, diskScenes, middlewareScenes)
}
