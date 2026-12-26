package atlhyper_master_v2

import (
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
)

// 20001 号起的剧本：平台把几处说成一件、说发布之后变没变差、说源头是哪一处，说得对不对（怎么判在 detection_claims_judge_test.go）。
// 从头到尾十秒一份快照。前两万个的抽法与随机数的次序不动

const lastMoreSeed = 20000

const (
	themeApart   = "不相干的几件赶在一起"
	themeDepends = "数据库与外部地址"
	themeShips   = "每次发布之后"
	themeBlind   = "监控自己看不见了"
)

var claimThemes = []string{themeApart, themeShips, themeDepends, themeBlind, themeApart, themeShips}

const (
	faultSpread    = "一个原因弄坏几处"
	faultDepSlow   = "被调的那一处变慢"
	faultDepFails  = "被调的那一处报错"
	faultOwnQuery  = "只有自己的查询变慢"
	faultMoreCalls = "一个请求多调了好几倍"
	faultPool      = "等连接池"
	faultNewWorse  = "新版本变差"
	faultNewSilent = "新版本接不到请求"

	calmDepSlow = "被调的那一处慢了一点"
	calmPart    = "分批换版，新版是好的"

	gapNode    = "一台节点的 Agent 没了"
	gapStation = "Station 重启"
	gapWrites  = "库写不进去"
	gapDrops   = "采集器丢数据"
)

var claimFaults = []string{faultSpread, faultDepSlow, faultDepFails, faultOwnQuery, faultMoreCalls, faultPool, faultNewWorse, faultNewSilent}

// claimSetup 整个剧本的
type claimSetup struct {
	deps []randomDep
	lag  time.Duration
	// offNode 时钟不对的那台节点，差 offBy
	offNode string
	offBy   time.Duration
}

// randomDep 集群外面的一处：数据库或一个地址
type randomDep struct{ key, system, name, host, address string }

func (d randomDep) title() string {
	if d.system == "" {
		return d.host
	}
	return strings.TrimSuffix(d.system+":"+d.name, ":")
}

func (s claimSetup) words() string {
	text := ""
	for _, d := range s.deps {
		text += fmt.Sprintf("  外面的 %s：%s %s\n", d.key, d.title(), d.address)
	}
	if s.lag > 0 {
		text += fmt.Sprintf("  链路晚 %s 才查得到\n", spanText(s.lag))
	}
	if s.offNode != "" {
		text += fmt.Sprintf("  %s 的时钟快 %.1f 分钟\n", s.offNode, s.offBy.Minutes())
	}
	return text
}

type randomUse struct {
	dep, address string
	per, ms      float64
}

// claimTraits 一个服务的：用哪几处；jitter 平时耗时就上下晃多少
type claimTraits struct {
	uses   []randomUse
	jitter float64
}

func (t claimTraits) words() (text string) {
	for _, u := range t.uses {
		text += fmt.Sprintf(" 用 %s×%.2g 每次 %.2gms %s", u.dep, u.per, u.ms, u.address)
	}
	if t.jitter > 0 {
		text += fmt.Sprintf(" 平时就晃 ±%.0f%%", t.jitter*100)
	}
	return text
}

// claimDetails 一件事的
type claimDetails struct {
	dep string // 是哪一处的事
	// offsets 一个原因弄坏的各处比第一处晚多久坏；lags 各处比最后一处早多久好
	offsets, lags []time.Duration
	// hold 换到几个新的就停一停，停 holds 这么久
	hold  int
	holds time.Duration
	// fix 新版本变差的怎么收场：空 = 发一版好的；退回；下一版修好（那一版另排）
	fix string
}

func (e claimDetails) words() (parts []string) {
	if e.dep != "" {
		parts = append(parts, e.dep)
	}
	for i, off := range e.offsets {
		parts = append(parts, fmt.Sprintf("第 %d 处晚 %s 坏、早 %s 好", i+1, spanText(off), spanText(e.lags[i])))
	}
	if e.fix != "" {
		parts = append(parts, e.fix)
	}
	if e.hold > 0 {
		parts = append(parts, fmt.Sprintf("换了 %d 个停 %s", e.hold, spanText(e.holds)))
	}
	return parts
}

func newClaimPlan(seed uint64) *randomPlan {
	d := draw{rand.New(rand.NewPCG(seed, 184))}
	plan := &randomPlan{seed: seed, quiet: liveStep, opens: math.Floor(d.between(0, 7*24)*60) / 60, nodes: 3 + d.IntN(4), lasts: 5 * time.Hour}
	plan.theme = claimThemes[(seed-lastMoreSeed-1)%uint64(len(claimThemes))]
	map[string]func(draw){themeApart: plan.drawApart, themeDepends: plan.drawDepends, themeShips: plan.drawShips, themeBlind: plan.drawBlind}[plan.theme](d)
	slices.SortStableFunc(plan.events, func(a, b randomEvent) int { return int(a.at/time.Second - b.at/time.Second) })
	last := time.Duration(0)
	for _, e := range plan.events {
		if !e.is(faultBlink) {
			last = max(last, e.at+e.lasts)
		}
	}
	plan.lasts = min(last+95*time.Minute, 9*time.Hour).Truncate(10 * time.Second)
	return plan
}

// drawBusy 抽服务，每个都有人用；太慢的不要
func (plan *randomPlan) drawBusy(d draw, n int, least float64) {
	plan.drawApps(d, n)
	for i := range plan.apps {
		a := &plan.apps[i]
		a.medianMs, a.office, a.batch = min(a.medianMs, 300), false, nil
		if plan.load(a.name) < least {
			a.direct += d.spread(least, 20*least)
		}
	}
}

// strangers 互不调用的几个，随便排；related 时不管调不调用
func (plan *randomPlan) strangers(d draw, n int, related bool) (found []*randomApp) {
	for _, i := range d.Perm(len(plan.apps)) {
		a := &plan.apps[i]
		line := append(append(plan.callers(a.name), plan.callees(a.name)...), a.name)
		if len(found) < n && (related || !slices.ContainsFunc(found, func(b *randomApp) bool { return slices.Contains(line, b.name) })) {
			found = append(found, a)
		}
	}
	return found
}

// trouble 这个服务自己的一件事
func (plan *randomPlan) trouble(d draw, a *randomApp, at, lasts time.Duration) randomEvent {
	kinds := []weighted{{faultUnready, 4}, {faultCrash, 3}, {faultFails, 4}, {faultSlow, 4}, {faultDrop, 1}, {faultRelease, 2}}
	if a.stateful || a.recreate {
		kinds = kinds[:4]
	}
	e := randomEvent{kind: drawKind(d, kinds), target: a.name, at: at.Truncate(10 * time.Second), lasts: lasts.Truncate(10 * time.Second), pods: a.want}
	slight := d.chance(0.25)
	switch e.kind {
	case faultUnready, faultCrash:
		if slight {
			e.pods = max(a.want/2, 1)
		}
		if e.kind == faultCrash {
			e.lives, e.reason = d.lasting(5*time.Second, 2*time.Minute), pick(d, []string{"OOMKilled", "Error"})
			e.rests = min(a.startup, e.lives/2).Truncate(time.Second)
		}
	case faultFails:
		e.pods, e.amount = 0, d.spread(0.12, 1)
		if slight {
			e.amount = d.between(0.04, 0.08)
		}
	case faultSlow:
		e.pods, e.amount = 0, d.spread(3, 12)
		if slight {
			e.amount = d.between(1.6, 2.4)
		}
	case faultDrop:
		e.pods, e.amount = 0, pick(d, []float64{0, 0.2})
	case faultRelease:
		e.pods, e.reason = 0, pick(d, []string{"拉不到镜像", "一直没就绪", "起来就退出"})
	}
	return e
}

func (plan *randomPlan) drawApart(d draw) {
	plan.drawBusy(d, 8+d.IntN(4), 0.5)
	at := d.lasting(12*time.Minute, 40*time.Minute)
	for i, bursts := 0, 1+d.IntN(2); i < bursts; i++ {
		first := len(plan.events)
		plan.drawBurst(d, at)
		for _, e := range plan.events[first:] {
			at = max(at, e.at+e.lasts)
		}
		at += d.lasting(100*time.Minute, 150*time.Minute)
	}
	if d.chance(0.2) { // 有一个老毛病：一直坏一阵好一阵
		for _, a := range plan.strangers(d, len(plan.apps), true) {
			if !slices.ContainsFunc(plan.events, func(e randomEvent) bool { return e.target == a.name || slices.Contains(e.also, a.name) }) {
				plan.events = append(plan.events, randomEvent{kind: faultBlink, target: a.name, at: 5 * time.Minute, lives: d.lasting(40*time.Second, 3*time.Minute), rests: d.lasting(8*time.Minute, 25*time.Minute)})
				break
			}
		}
	}
}

func (plan *randomPlan) drawBurst(d draw, at time.Duration) {
	near := func() time.Duration { return at + time.Duration(d.between(0, float64(110*time.Second))) }
	long := func() time.Duration { return d.lasting(12*time.Minute, 50*time.Minute) }
	shape := d.IntN(10)
	if shape < 4 { // 各有各的原因
		for _, a := range plan.strangers(d, 2+d.IntN(3), d.chance(0.25)) {
			plan.events = append(plan.events, plan.trouble(d, a, near(), long()))
		}
		return
	}
	apps := plan.strangers(d, 6, false)
	if len(apps) < 4 {
		apps = plan.strangers(d, 6, true)
	}
	n, wide := min(3+d.IntN(3), len(apps)-1), 80*time.Second
	if shape >= 8 { // 只有两处，或前后差上好几分钟
		if d.chance(0.4) {
			n = 2
		} else {
			wide = d.lasting(3*time.Minute, 5*time.Minute)
		}
	}
	one := randomEvent{kind: faultSpread, target: apps[0].name, at: at.Truncate(10 * time.Second), lasts: long().Truncate(10 * time.Second)}
	for i, a := range apps[:n] {
		if i > 0 {
			one.also = append(one.also, a.name)
		}
		off := time.Duration(float64(wide) * float64(i) / float64(max(n-1, 1))).Truncate(time.Second)
		one.offsets, one.lags = append(one.offsets, off), append(one.lags, time.Duration(d.between(0, float64(min(one.lasts/4, 6*time.Minute)))).Truncate(time.Second))
	}
	plan.events = append(plan.events, one)
	member, other := apps[d.IntN(n)], apps[n]
	own := func(from, lasts time.Duration) randomEvent {
		e := randomEvent{kind: faultUnready, target: member.name, at: from.Truncate(10 * time.Second), lasts: lasts.Truncate(10 * time.Second), pods: member.want}
		if d.chance(0.5) {
			e.kind, e.lives, e.reason = faultCrash, d.lasting(5*time.Second, 90*time.Second), "Error"
		}
		return e
	}
	switch {
	case shape < 6: // 旁边又来一件不相干的
		plan.events = append(plan.events, plan.trouble(d, other, near(), long()))
	case shape == 6: // 里面一个另有原因，没跟着好
		plan.events = append(plan.events, own(one.at+wide+10*time.Second, one.lasts+d.lasting(15*time.Minute, 60*time.Minute)))
	case shape == 7: // 好了之后，里面一个因为别的又坏
		plan.events = append(plan.events, own(one.at+one.lasts+d.lasting(3*time.Minute, 30*time.Minute), long()))
	}
}
