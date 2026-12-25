package atlhyper_master_v2

import (
	"math"
	"time"
)

// 请求的构成会变：慢的、失败多的接口平时只占一点，有一阵突然多了，各接口自己照旧；
// 与真的有一个接口自己变慢、失败的混着放

const (
	calmMixSlow  = "慢的接口多了"
	calmMixFlaky = "平时就失败多的接口多了"
	faultOpSlow  = "一个接口自己变慢"
	faultOpFails = "一个接口自己失败"
)

type randomOp struct {
	name                             string
	share, medianMs, spread, failing float64
}

const (
	opSlow  = "POST /login"
	opFlaky = "POST /webhook"
)

// split 把一个服务的请求分到四五个接口：两三个快的占绝大多数，一个本来就慢的、一个平时就失败多的各占一点
func (a *randomApp) split(d draw) {
	typical := min(a.medianMs, 60)
	a.waits, a.batch = false, nil
	slow := randomOp{name: opSlow, share: d.spread(0.004, 0.04), medianMs: min(typical*d.spread(8, 60), 2500), spread: 0.35, failing: 0.002}
	flaky := randomOp{name: opFlaky, share: d.spread(0.004, 0.03), medianMs: typical * d.between(0.5, 2), spread: 0.5, failing: d.spread(0.05, 0.4)}
	main := 1 - slow.share - flaky.share
	first := d.between(0.4, 0.7)
	a.ops = []randomOp{{"GET /items", main * first, typical, a.spread, a.failing}, {"GET /items/{id}", main * (1 - first), typical * d.between(0.5, 1.5), a.spread, a.failing}, slow, flaky}
	a.medianMs = typical
	usual := 0.0
	for _, op := range a.ops {
		usual += op.share * op.failing
	}
	a.failing = usual
}

func (plan *randomPlan) drawMix(d draw) {
	split := []*randomApp{}
	for range 2 {
		if a := plan.uncalled(d); a != nil && len(a.ops) == 0 {
			if a.direct < 0.5 {
				a.direct = d.spread(0.5, 50)
			}
			a.split(d)
			split = append(split, a)
		}
	}
	onlyCalm := d.chance(0.45)
	for tries, want := 0, 2+d.IntN(3); len(plan.events) < want && tries < 40; tries++ {
		a := pick(d, split)
		kind := drawKind(d, []weighted{{calmMixSlow, 5}, {calmMixFlaky, 3}, {faultOpSlow, 3}, {faultOpFails, 2}, {"别的", 3}})
		if kind == "别的" {
			kinds := []weighted{{calmRelease, 2}, {calmSurge, 2}, {faultSlow, 2}, {faultFails, 1}}
			if onlyCalm {
				kinds = kinds[:2]
			}
			plan.some(d, 1, kinds, nil)
			continue
		}
		e := randomEvent{kind: kind, target: a.name}
		if onlyCalm && e.fault() {
			continue
		}
		e.at, e.lasts = plan.window(d, 25*time.Minute, 3*time.Hour)
		if d.chance(0.6) {
			e.ramp = min(d.lasting(2*time.Minute, 40*time.Minute), e.lasts/2)
		}
		e.easing = e.ramp
		switch kind {
		case calmMixSlow, calmMixFlaky:
			e.op = map[string]string{calmMixSlow: opSlow, calmMixFlaky: opFlaky}[kind]
			e.amount = d.between(0.12, 0.7)       // 占到请求的几成
			e.slows = pick(d, []float64{1, 1, 0}) // 1 = 另外多出来的请求；0 = 总数不变，别的少了
		case faultOpSlow:
			e.op, e.amount = a.ops[d.IntN(2)].name, d.spread(2.5, 12)
		case faultOpFails:
			e.op, e.amount = a.ops[d.IntN(2)].name, d.between(0.3, 1)
		}
		plan.put(e)
	}
}

// driveMix 各接口的份量、快慢、失败是时刻的函数
func (r *randomPlay) driveMix(app *sceneApp, a *randomApp) {
	on := func(op string, kind string) (found []*liveEvent) {
		for _, e := range r.events {
			if e.kind == kind && e.target == a.name && (op == "" || e.op == op) {
				found = append(found, e)
			}
		}
		return found
	}
	shareOf := map[string]float64{}
	for _, op := range a.ops {
		shareOf[op.name] = op.share
	}
	mixes := append(on("", calmMixSlow), on("", calmMixFlaky)...)
	for _, op := range a.ops {
		slow, fails := on(op.name, faultOpSlow), on(op.name, faultOpFails)
		app.ops = append(app.ops, sceneOp{name: op.name, share: op.share, medianMs: op.medianMs, spread: op.spread, failing: op.failing,
			more: func(now time.Time) float64 {
				times := 1.0
				for _, e := range mixes { // 要占到 amount：总数不变时别的跟着少，另外多出来的算进总数
					had := shareOf[e.op]
					want := had + (e.amount-had)*e.level(now)
					switch {
					case e.op == op.name && e.slows > 0:
						times *= want * (1 - had) / (1 - want) / had
					case e.op == op.name:
						times *= want / had
					case e.slows == 0:
						times *= (1 - want) / (1 - had)
					}
				}
				return times
			},
			slower: func(now time.Time) float64 {
				times := 1.0
				for _, e := range slow {
					times *= 1 + (e.amount-1)*e.level(now)
				}
				return times
			},
			fails: func(now time.Time) float64 {
				bad := op.failing
				for _, e := range fails {
					bad += e.amount * e.level(now)
				}
				return math.Min(bad, 1)
			}})
	}
}
