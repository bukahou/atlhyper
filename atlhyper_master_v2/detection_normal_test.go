package atlhyper_master_v2

import (
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// 不该报的情形：集群里天天发生的事

var normalScenes = []detectionScenario{
	{
		name: "正常的滚动更新", group: groupNormal,
		play: func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, nil)
			p.live(20 * time.Minute)
		},
	},
	{
		name: "启动要三分钟的服务滚动更新", group: groupNormal,
		world: func(w *sceneWorld) { w.app("checkout").startup = 3 * time.Minute },
		play: func(p *detectionPlay) {
			p.w.app("checkout").release(p.broke, nil)
			p.live(30 * time.Minute)
		},
	},
	{
		name: "扩容再缩回来", group: groupNormal,
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.rate = climbs(p.broke, 5*time.Minute, 1, 2.2)
			p.live(5 * time.Minute)
			a.want = 5
			p.live(20 * time.Minute)
			a.rate = climbs(time.Now(), 5*time.Minute, 2.2, 1)
			p.live(10 * time.Minute)
			a.want = 2
			p.live(20 * time.Minute)
		},
	},
	{
		name: "节点维护：封锁、赶走 Pod、重启", group: groupNormal,
		play: func(p *detectionPlay) {
			n := p.w.node("node-3")
			n.cordoned = true
			p.live(time.Minute)
			p.w.drain("node-3", time.Now())
			p.live(2 * time.Minute)
			n.lostAt = time.Now()
			p.live(4 * time.Minute)
			n.lostAt, n.readySince = time.Time{}, time.Now()
			p.live(time.Minute)
			n.cordoned = false
			p.live(20 * time.Minute)
		},
	},
	{
		name: "一次性的一分钟抖动", group: groupNormal,
		play: func(p *detectionPlay) {
			a := p.w.app("checkout")
			a.fails, a.slower = during(p.broke, time.Minute, 0.002, 0.3), during(p.broke, time.Minute, 1, 3)
			p.live(20 * time.Minute)
			p.steady(10 * time.Minute)
		},
	},
	{
		name: "新服务第一次上线", group: groupNormal,
		play: func(p *detectionPlay) {
			a := p.w.create(&sceneApp{ns: "shop", name: "search", want: 2, rps: 4, swing: 0.6, medianMs: 45}, p.broke)
			a.rate = climbs(p.broke.Add(2*time.Minute), 20*time.Minute, 0, 1)
			p.live(25 * time.Minute)
			p.steady(50 * time.Minute)
		},
	},
	{
		name: "新建的 StatefulSet 头几秒卷还没绑好", group: groupNormal,
		play: func(p *detectionPlay) {
			p.w.create(&sceneApp{ns: "ops", name: "queue", want: 1, stateful: true, newPod: func(created time.Time) podLife {
				return waitsForVolume(created, 6*time.Second, 15*time.Second)
			}}, p.broke)
			p.live(20 * time.Minute)
		},
	},
	{
		name: "请求很少的服务偶尔失败一个", group: groupNormal,
		world: func(w *sceneWorld) { // 平均两个多小时失败一个
			w.keep("catalog", "orders", "report")
			w.app("report").failing = 0.02
		},
		play: func(p *detectionPlay) { p.steady(8 * time.Hour) },
	},
	{
		name: "Agent 重启一分钟", group: groupNormal,
		play: func(p *detectionPlay) {
			p.agentGone(time.Minute)
			p.live(20 * time.Minute)
		},
	},
	{
		name: "主控重启一分钟", group: groupNormal,
		play: func(p *detectionPlay) {
			p.restart(time.Minute)
			p.planner.Stop()
			p.live(20 * time.Minute)
		},
	},
	{
		name: "维护时段里的中断", group: groupNormal, // 开了只算计划内：不通知
		play: func(p *detectionPlay) {
			begins, ends := p.broke.UTC(), p.broke.UTC().Add(40*time.Minute)
			p.must(p.db.MaintenanceWindows.Create(p.t.Context(), &database.MaintenanceWindow{Name: "升级", ClusterID: p.c.id, Namespace: "shop", Kind: database.MaintenanceOnce,
				StartsAt: &begins, EndsAt: &ends, TimeZone: "UTC", Enabled: true, CreatedBy: "alice"}, 100))
			p.live(2 * time.Minute)
			a := p.w.app("cart")
			a.everyPod(func(before podLife) podLife { return losesReady(time.Now(), before) })
			p.live(15 * time.Minute)
			a.replaceAll(time.Now())
			p.steady(40 * time.Minute)
		},
	},
}

var longNormalScenes = []detectionScenario{
	{
		name: "每天凌晨的批处理把一台机器跑满二十分钟", group: groupNormal, startHour: 25, usual: 24*time.Hour + 50*time.Minute, // 凌晨一点放起，平时里已经跑过一次
		world: func(w *sceneWorld) {
			w.keep("catalog", "orders", "report")
			first := time.Now().Add(time.Hour)
			w.node("node-3").load = func(now time.Time) float64 {
				if since := now.Sub(first); since >= 0 && since%(24*time.Hour) < 20*time.Minute {
					return 87 // 加上夜里平时的，CPU 到 97% 上下
				}
				return 0
			}
		},
		play: func(p *detectionPlay) { p.live(50 * time.Minute) },
	},
	{
		name: "白天忙晚上闲，一周", group: groupNormal,
		world: func(w *sceneWorld) { w.keep("catalog", "orders", "report") },
		play: func(p *detectionPlay) {
			p.notify.Stop() // 这一周只看开不开事件：通知的定时任务停掉，省得空转
			p.coarse(7 * 24 * time.Hour)
		},
	},
}
