package atlhyper_master_v2

import (
	"math"
	"slices"
	"time"
)

// 20001 号起的另外三类：数据库与外部地址、每次发布之后、监控自己看不见了

func (plan *randomPlan) drawDepends(d draw) {
	plan.drawBusy(d, 6+d.IntN(4), 0.5)
	plan.deps = []randomDep{{key: "主库", system: "mysql", name: "orders", address: "db.data.svc"}, {key: "另一套同名的库", system: "mysql", name: "orders", address: "db.staging.svc"},
		{key: "缓存", system: "redis", address: "redis.data.svc"}, {key: "支付", host: "pay.example.net"}}
	if d.chance(0.2) {
		plan.deps[0].address = "" // 应用没报
	}
	for i := range plan.apps {
		a := &plan.apps[i]
		a.waits = d.chance(0.5)
		for j, p := range []float64{0.45, 0.25, 0.3, 0.2} {
			if j == 1 && len(a.uses) > 0 || !d.chance(p) {
				continue
			}
			u := randomUse{dep: plan.deps[j].key, per: float64(1 + d.IntN(3)), ms: d.spread(2, 12)}
			if j == 0 && plan.deps[0].address != "" && d.chance(0.3) {
				u.address = pick(d, []string{"db.data", "db.data.svc.cluster.local", "db.data.svc:3306"})
			}
			a.uses = append(a.uses, u)
			a.medianMs = max(a.medianMs, u.per*u.ms+10)
		}
	}
	using := func(dep string) (found []*randomApp) {
		for i := range plan.apps {
			if slices.ContainsFunc(plan.apps[i].uses, func(u randomUse) bool { return u.dep == dep }) {
				found = append(found, &plan.apps[i])
			}
		}
		return found
	}
	at := d.lasting(12*time.Minute, 40*time.Minute)
	for tries, want := 0, 1+d.IntN(3); want > 0 && tries < 20; tries++ {
		dep := pick(d, plan.deps)
		apps := using(dep.key)
		if len(apps) == 0 {
			continue
		}
		want--
		e := randomEvent{kind: drawKind(d, []weighted{{faultDepSlow, 5}, {faultDepFails, 3}, {faultOwnQuery, 3}, {faultMoreCalls, 3}, {faultPool, 2}, {calmDepSlow, 2}}), at: at.Truncate(10 * time.Second), lasts: d.lasting(15*time.Minute, 50*time.Minute), claimDetails: claimDetails{dep: dep.key}}
		e.target = apps[d.IntN(len(apps))].name
		switch e.kind {
		case faultDepSlow, faultDepFails, calmDepSlow:
			e.target = dep.key
			for _, a := range apps {
				e.also = append(e.also, a.name)
			}
			e.amount = map[string]float64{faultDepSlow: d.spread(8, 80), faultDepFails: d.between(0.12, 1), calmDepSlow: d.between(1.3, 2)}[e.kind]
		case faultOwnQuery:
			e.also, e.amount = []string{e.target}, d.spread(8, 80)
		case faultMoreCalls:
			e.also, e.amount = []string{e.target}, d.spread(8, 40)
		case faultPool:
			e.also, e.amount = []string{e.target}, d.spread(150, 2000)
		}
		plan.events = append(plan.events, e)
		if d.chance(0.4) { // 同一刻另一个不相干的也坏了
			for _, a := range plan.strangers(d, len(plan.apps), true) {
				if touched := append(slices.Clone(e.also), e.target); !slices.ContainsFunc(touched, func(name string) bool {
					return name == a.name || slices.Contains(plan.callers(name), a.name) || slices.Contains(plan.callees(name), a.name)
				}) {
					plan.events = append(plan.events, plan.trouble(d, a, e.at+time.Duration(d.between(0, float64(2*time.Minute))), d.lasting(12*time.Minute, 50*time.Minute)))
					break
				}
			}
		}
		at = e.at + e.lasts + d.lasting(100*time.Minute, 130*time.Minute)
	}
}

func (plan *randomPlan) drawShips(d draw) {
	plan.drawBusy(d, 4+d.IntN(3), 0.05)
	for i := range plan.apps {
		if a := &plan.apps[i]; d.chance(0.3) {
			a.jitter = d.between(0.2, 0.6)
		}
		plan.apps[i].medianMs, plan.apps[i].stateful, plan.apps[i].recreate = max(plan.apps[i].medianMs, 25), false, false
	}
	at := d.lasting(12*time.Minute, 30*time.Minute)
	add := func(e randomEvent) { plan.events = append(plan.events, e) }
	used := map[string]bool{}
	for range 4 + d.IntN(4) {
		if at > 6*time.Hour {
			break
		}
		a := &plan.apps[d.IntN(len(plan.apps))]
		e := randomEvent{kind: calmRelease, target: a.name, at: at.Truncate(10 * time.Second), lasts: releaseTakes(*a)}
		worse := func(lasts time.Duration) {
			e.kind, e.lasts, e.reason, e.amount = faultNewWorse, lasts, "变慢", d.spread(1.8, 6)
			if d.chance(0.5) {
				e.reason, e.amount = "报错", d.spread(0.04, 0.6)
			}
		}
		next := d.lasting(45*time.Minute, 80*time.Minute)
		switch how := drawKind(d, []weighted{{"平常", 4}, {"变差", 5}, {"退回", 2}, {"分批", 3}, {"没请求", 1}, {"批处理", 2}, {"构成", 2}, {"断采集", 2}, {"连发", 2}, {"涨", 1}}); how {
		case "变差":
			worse(d.lasting(35*time.Minute, 70*time.Minute))
			next += e.lasts
		case "退回":
			worse(d.lasting(8*time.Minute, 40*time.Minute))
			e.fix, next = "退回", next+e.lasts
		case "分批":
			a.want = max(a.want, 4)
			if e.kind, e.hold, e.holds = calmPart, 1, d.lasting(15*time.Minute, time.Hour); d.chance(0.6) {
				worse(e.holds + releaseTakes(*a) + d.lasting(15*time.Minute, 50*time.Minute))
			} else {
				e.lasts = e.holds + releaseTakes(*a)
			}
			next += e.lasts
		case "没请求":
			e.kind, e.lasts = faultNewSilent, d.lasting(20*time.Minute, 60*time.Minute)
			next += e.lasts
		case "批处理":
			if used[a.name] || a.batch != nil {
				continue
			}
			hour := math.Mod(plan.opens+shortUsual.Hours()+(e.at+time.Duration(d.between(-10, 5)*float64(time.Minute))).Hours(), 24)
			a.batch = &randomBatch{hour: hour, lasts: d.lasting(20*time.Minute, time.Hour), slower: d.between(1.4, 3), busier: pick(d, []float64{1, 1, 2})}
		case "构成":
			if used[a.name] || len(a.ops) > 0 || len(plan.callers(a.name)) > 0 {
				continue
			}
			a.direct = max(a.direct, 0.5)
			a.split(d)
			mix := randomEvent{kind: calmMixSlow, target: a.name, at: (e.at + time.Duration(d.between(0, 8)*float64(time.Minute))).Truncate(10 * time.Second), lasts: d.lasting(30*time.Minute, 90*time.Minute), moreDetails: moreDetails{op: opSlow}}
			mix.amount, mix.slows = d.between(0.1, 0.4), 1
			add(mix)
			next += mix.lasts
		case "断采集":
			if d.chance(0.5) {
				worse(d.lasting(35*time.Minute, 60*time.Minute))
				next += e.lasts
			}
			add(randomEvent{kind: gapCollector, at: (e.at + time.Duration(d.between(1, 14)*float64(time.Minute))).Truncate(10 * time.Second), lasts: d.lasting(2*time.Minute, 8*time.Minute)})
		case "连发":
			bad := d.IntN(8) - 1 // 哪一版是坏的；-1、超过的 = 都是好的
			for i := range 5 + d.IntN(5) {
				one := e
				gap := d.lasting(4*time.Minute, 18*time.Minute).Truncate(10 * time.Second)
				if one.lasts = min(one.lasts, gap); i == bad {
					one.kind, one.reason, one.amount, one.lasts = faultNewWorse, "报错", d.between(0.1, 0.5), gap
					one.fix = "下一版修好"
				}
				add(one)
				e.at += gap
			}
			at = e.at + next
			used[a.name] = true
			continue
		case "涨":
			surge := randomEvent{kind: calmSurge, target: a.name, at: e.at, amount: d.between(1.5, 4), slows: d.between(1, 1.3), ramp: 10 * time.Minute, easing: 10 * time.Minute, lasts: d.lasting(40*time.Minute, 90*time.Minute)}
			add(surge)
			next += surge.lasts
		}
		used[a.name] = true
		add(e)
		at = e.at + next
	}
}

func (plan *randomPlan) drawBlind(d draw) {
	plan.drawBusy(d, 5+d.IntN(4), 0.3)
	switch roll := d.Float64(); {
	case roll < 0.3:
		plan.lag = d.lasting(5*time.Second, 29*time.Second)
	case roll < 0.6:
		plan.offNode, plan.offBy = randomNode(d.IntN(plan.nodes)), time.Duration(1+d.IntN(6))*time.Minute
		if d.chance(0.6) {
			plan.offBy = -plan.offBy
		}
	}
	at := d.lasting(12*time.Minute, 30*time.Minute)
	for range 1 + d.IntN(3) {
		e := randomEvent{kind: drawKind(d, []weighted{{gapNode, 3}, {gapStation, 4}, {gapWrites, 3}, {gapDrops, 3}, {gapAgent, 2}}), at: at.Truncate(10 * time.Second)}
		switch e.kind {
		case gapNode:
			e.target, e.lasts = randomNode(d.IntN(plan.nodes)), d.lasting(20*time.Minute, 2*time.Hour)
		case gapStation:
			e.lasts = d.lasting(15*time.Second, 6*time.Minute)
		case gapWrites:
			e.lasts = d.lasting(4*time.Minute, 40*time.Minute)
		case gapDrops:
			e.amount, e.lasts = d.between(0.2, 0.7), d.lasting(5*time.Minute, 40*time.Minute)
		case gapAgent:
			e.lasts = d.lasting(time.Minute, 40*time.Minute)
		}
		e.lasts = max(e.lasts.Truncate(10*time.Second), 10*time.Second)
		plan.events = append(plan.events, e)
		end := e.at + e.lasts
		if d.chance(0.55) { // 看不见之前、之中、之后，真的也坏了
			a := plan.strangers(d, 1, true)[0]
			t := plan.trouble(d, a, max(e.at+time.Duration(d.between(-20, 15)*float64(time.Minute)), 5*time.Minute), d.lasting(15*time.Minute, 80*time.Minute))
			plan.events = append(plan.events, t)
			end = max(end, t.at+t.lasts)
		}
		at = end + d.lasting(80*time.Minute, 110*time.Minute)
	}
}
