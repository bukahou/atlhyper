package atlhyper_master_v2

import (
	"math"
	"slices"
	"time"
)

// 随机情形里排的几件事：抽哪一种、坏在谁身上、坏多少多久

const (
	faultUnready  = "就绪探测不过"
	faultCrash    = "反复崩溃"
	faultRelease  = "新版本起不来"
	faultNewApp   = "新建的起不来"
	faultNode     = "节点失联"
	faultDisk     = "节点磁盘压力"
	faultFails    = "请求失败"
	faultSlow     = "变慢"
	faultDrop     = "请求少了"
	faultLogs     = "错误日志突增"
	faultOneSlow  = "一个副本慢"
	faultBlink    = "坏一阵好一阵"
	faultOutside  = "从外面打不开"
	faultLeak     = "内存漏到上限"
	faultCron     = "定时任务失败"
	faultTogether = "一次发布带坏几个"

	gapQueries   = "遥测查不了"
	gapCollector = "采集器停了"
	gapAgent     = "Agent 断开"

	calmRelease = "发布"
	calmScale   = "扩缩容"
	calmSurge   = "流量涨落"
	calmHalf    = "发布后请求少了一截"
	calmNode    = "节点维护"
	calmCache   = "发布后缓存是空的"
	calmNewApp  = "新服务上线"
	calmPull    = "拉镜像失败一次"
	calmMaster  = "主控重启"
)

// weighted 各种事抽到的份量
type weighted struct {
	kind   string
	weight int
}

var (
	faultKinds = []weighted{{faultUnready, 5}, {faultCrash, 5}, {faultRelease, 4}, {faultNewApp, 1}, {faultNode, 3}, {faultDisk, 1}, {faultFails, 7}, {faultSlow, 6}, {faultDrop, 5}, {faultLogs, 2},
		{faultOneSlow, 2}, {faultBlink, 2}, {faultOutside, 2}, {faultLeak, 1}, {faultCron, 2}, {faultTogether, 3}}
	calmKinds = []weighted{{calmRelease, 6}, {calmScale, 4}, {calmSurge, 5}, {calmHalf, 2}, {calmNode, 3}, {calmCache, 2}, {calmNewApp, 1}, {calmPull, 1}, {calmMaster, 2}, {gapAgent, 1}}
	gapKinds  = []weighted{{gapQueries, 1}, {gapCollector, 1}, {gapAgent, 1}}
)

func drawKind(d draw, kinds []weighted) string {
	total := 0
	for _, k := range kinds {
		total += k.weight
	}
	n := d.IntN(total)
	for _, k := range kinds {
		if n -= k.weight; n < 0 {
			return k.kind
		}
	}
	return kinds[0].kind
}

func (e randomEvent) is(kinds ...string) bool { return slices.Contains(kinds, e.kind) }

// fault 是故障（该有人去处理的）；gap 数据断着的（不是业务故障）；其余是正常的变化
func (e randomEvent) fault() bool {
	return slices.ContainsFunc(faultKinds, func(k weighted) bool { return k.kind == e.kind }) || e.is(faultOpSlow, faultOpFails, faultQuota, faultLeakOn, faultRollback, faultAccepted) || e.is(claimFaults...)
}

func (e randomEvent) gap() bool {
	return e.is(gapQueries, gapCollector, gapAgent, calmMaster, gapWrites)
}

func (e randomEvent) onNode() bool { return e.is(faultNode, faultDisk, calmNode) }

// ends 从平时放完起什么时候结束；一直没好的到最后
func (e randomEvent) ends(plan *randomPlan) time.Duration {
	if e.lasts == 0 {
		return plan.lasts
	}
	return e.at + e.lasts
}

// clashes 两件事不能排在一起：同一个对象上前后要隔开；都是节点的、都是断数据的一次只来一件
func (e randomEvent) clashes(other randomEvent, plan *randomPlan) bool {
	mine, theirs := append(slices.Clone(e.also), e.target), append(slices.Clone(other.also), other.target)
	shared := e.target != "" && slices.ContainsFunc(mine, func(name string) bool { return slices.Contains(theirs, name) })
	shared = shared || e.kind == other.kind && e.target == other.target
	if !shared && !(e.onNode() && other.onNode()) && !(e.gap() && other.gap()) {
		return false
	}
	return e.at-10*time.Minute < other.ends(plan)+30*time.Minute && other.at-10*time.Minute < e.ends(plan)+30*time.Minute
}

// drawEvents 排 3–8 件事；五个种子里有一个只有正常的变化
func (plan *randomPlan) drawEvents(d draw) {
	onlyCalm := d.chance(0.2)
	for want, tries := 3+d.IntN(6), 0; len(plan.events) < want && tries < 60; tries++ {
		kinds := calmKinds
		switch roll := d.Float64(); {
		case onlyCalm || roll < 0.38:
		case roll < 0.47:
			kinds = gapKinds
		default:
			kinds = faultKinds
		}
		e := randomEvent{kind: drawKind(d, kinds)}
		e.at = time.Duration(d.between(float64(5*time.Minute), float64(plan.lasts-100*time.Minute)))
		if n := len(plan.events); n > 0 && d.chance(0.4) { // 与前一件前后脚
			e.at = plan.events[n-1].at + time.Duration(d.between(float64(-15*time.Minute), float64(15*time.Minute)))
		}
		e.at = max(e.at, 5*time.Minute).Truncate(10 * time.Second)
		if !plan.fillIn(d, &e) || slices.ContainsFunc(plan.events, func(o randomEvent) bool { return e.clashes(o, plan) }) {
			continue
		}
		plan.events = append(plan.events, e)
	}
	slices.SortStableFunc(plan.events, func(a, b randomEvent) int { return int(a.at/time.Second - b.at/time.Second) })
}

// fillIn 坏在谁身上、多少、多久；这个集群里放不了的返回 false
func (plan *randomPlan) fillIn(d draw, e *randomEvent) bool {
	a := pick(d, plan.apps)
	for range 2 { // 有人用的服务多抽几次：请求太少的谁也看不出好坏
		if plan.load(a.name) < 0.2 {
			a = pick(d, plan.apps)
		}
	}
	e.target = a.name
	e.lasts = d.lasting(3*time.Minute, 3*time.Hour)
	if e.fault() && d.chance(0.12) { // 断一下就好的
		e.lasts = d.lasting(20*time.Second, 3*time.Minute)
	}
	if e.fault() && d.chance(0.12) {
		e.lasts = 0
	}
	switch e.kind {
	case faultUnready, faultCrash:
		if e.pods = a.want; d.chance(0.4) {
			e.pods = 1 + d.IntN(a.want)
		}
		if e.kind == faultCrash {
			e.lives, e.reason = d.lasting(3*time.Second, 10*time.Minute), pick(d, []string{"OOMKilled", "Error"})
			e.rests = min(a.startup, e.lives/2).Truncate(time.Second) // 起来多久之后就绪；这里只借用这个字段
		}
	case faultRelease:
		e.reason = pick(d, []string{"拉不到镜像", "一直没就绪", "起来就退出"})
	case faultNewApp:
		e.target, e.reason = "newcomer", pick(d, []string{"拉不到镜像", "一直没就绪", "起来就退出"})
	case faultNode, faultDisk, calmNode:
		e.target = randomNode(d.IntN(plan.nodes))
		if e.kind == calmNode {
			e.lasts = d.lasting(4*time.Minute, 15*time.Minute)
		}
	case faultFails:
		if e.amount = d.spread(0.01, 0.2); d.chance(0.5) {
			e.amount = d.between(0.2, 1)
		}
		e.ramp = plan.ramp(d, e)
	case faultSlow:
		if e.amount = d.between(1.3, 3); d.chance(0.5) {
			e.amount = d.spread(3, 10)
		}
		e.ramp = plan.ramp(d, e)
	case faultDrop:
		if e.amount = 0; d.chance(0.4) {
			e.amount = d.between(0.02, 0.4)
		}
		e.ramp = plan.ramp(d, e)
	case faultLogs:
		e.amount, e.ramp = d.spread(0.1, 5), plan.ramp(d, e)
	case faultOneSlow:
		if a.want < 2 {
			return false
		}
		e.amount = d.spread(2, 10)
	case faultBlink:
		e.lives, e.rests = d.lasting(20*time.Second, 4*time.Minute), d.lasting(20*time.Second, 10*time.Minute)
	case faultOutside:
		if e.target = ""; !slices.ContainsFunc(plan.apps, func(a randomApp) bool { return a.host != "" }) {
			return false
		}
	case faultLeak:
		e.lasts = d.lasting(time.Hour, 5*time.Hour)
	case faultCron:
		if len(plan.crons) == 0 {
			return false
		}
		c := plan.crons[0]
		next := func(at time.Duration) time.Duration { // 下一次几点跑，从平时放完起算
			every := float64(c.every)
			opened := plan.opens + shortUsual.Hours()
			hour := (math.Floor((opened+at.Hours())/every) + 1) * every
			return time.Duration((hour - opened) * float64(time.Hour)).Round(time.Second)
		}
		e.target, e.at = c.name, next(e.at)+c.takes
		e.lasts = time.Duration(c.every) * time.Hour
	case faultTogether:
		names := []string{}
		for _, a := range plan.apps {
			if !a.stateful && !a.recreate {
				names = append(names, a.name)
			}
		}
		if len(names) < 2 {
			return false
		}
		d.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
		names = names[:min(2+d.IntN(2), len(names))]
		slices.Sort(names)
		e.target, e.also = names[0], names[1:]
		if d.chance(0.5) {
			e.amount = d.spread(0.05, 1)
		} else {
			e.lives, e.reason = d.lasting(5*time.Second, 5*time.Minute), "Error"
		}
	case gapQueries, gapCollector:
		e.target, e.lasts = "", d.lasting(3*time.Minute, time.Hour)
	case gapAgent:
		e.target, e.lasts = "", d.lasting(30*time.Second, time.Hour)
	case calmRelease, calmPull:
		e.lasts = releaseTakes(a)
	case calmCache:
		if a.recreate {
			return false
		}
		e.amount, e.lasts = d.between(1.5, 3), d.lasting(2*time.Minute, 8*time.Minute)
		e.easing = e.lasts
	case calmScale:
		to := 1 + d.IntN(6)
		if e.pods = to; to == a.want {
			return false
		}
		e.lasts = d.lasting(10*time.Minute, 3*time.Hour)
	case calmSurge:
		if a.direct == 0 || a.office {
			return false
		}
		if d.chance(0.3) {
			e.target = "" // 整站一起涨
		}
		e.amount, e.slows = d.between(1.5, 4), d.between(1, 1.3)
		e.ramp = d.lasting(5*time.Minute, time.Hour)
		e.easing, e.lasts = e.ramp, 2*e.ramp+d.lasting(10*time.Minute, 2*time.Hour)
	case calmHalf:
		if a.direct == 0 {
			return false
		}
		e.amount, e.lasts = d.between(0.4, 0.7), plan.lasts-e.at
	case calmNewApp:
		e.target, e.amount, e.lasts = "newcomer", d.spread(0.1, 20), plan.lasts-e.at
	case calmMaster:
		e.target, e.lasts = "", d.lasting(30*time.Second, 3*time.Minute)
	}
	if e.lasts > 0 && e.ends(plan) > plan.lasts-65*time.Minute && !e.is(calmHalf, calmNewApp) { // 修好之后要留一个多小时看它恢复
		if !e.fault() {
			return false
		}
		e.lasts = 0
	}
	if e.lasts > 0 && e.fault() && e.ramp > 0 && d.chance(0.4) {
		e.easing = min(e.lasts/4, 20*time.Minute)
	}
	return true
}

// ramp 一半是突然坏的，一半慢慢坏（最多用掉这件事一半的时间）
func (plan *randomPlan) ramp(d draw, e *randomEvent) time.Duration {
	if d.chance(0.5) {
		return 0
	}
	return min(d.lasting(2*time.Minute, time.Hour), (e.ends(plan)-e.at)/2)
}

// releaseTakes 换完全部副本大约要多久
func releaseTakes(a randomApp) time.Duration {
	return time.Duration(a.want)*(a.startup+30*time.Second) + time.Minute
}

func randomNode(i int) string { return "node-" + string(rune('1'+i)) }
