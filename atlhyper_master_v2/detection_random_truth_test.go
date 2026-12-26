package atlhyper_master_v2

import (
	"math"
	"slices"
	"time"
)

// randomTruth 生成器知道的真相：安排了哪几件事，与每一刻各服务真的怎么样
type randomTruth struct {
	plan         *randomPlan
	events       []*liveEvent
	broke, ended time.Time
	apps         map[string][]truthSample
	nodes        map[string][]string // 各台节点上放过谁的 Pod
	moreTruth
	claimTruth
}

// truthSample 一个服务在一个时刻的真相
type truthSample struct {
	at time.Time
	// alive 接得了请求的副本；want 该有几个
	alive, want int
	// failing 请求失败的比例（含它调用的服务害的）；slower 自己比平时慢几倍
	failing, slower float64
	// coming 每秒来几个请求；usual 这时候平时该来几个
	coming, usual float64
	// seen 链路只采了几成：平台只看得到这么多请求
	seen float64
	// newer 接请求的副本里几成是差的那个新版本
	newer float64
}

func (t *randomTruth) sample(w *sceneWorld, now time.Time) {
	if t.nodes == nil {
		t.nodes = map[string][]string{}
	}
	for _, a := range w.apps {
		total, slowerOp, failingOp := a.mixAt(now)
		s := truthSample{at: now, want: a.want, slower: a.slower.at(now, 1) * slowerOp, seen: w.sampled.at(now, 1)}
		w.claimTruth(a, now, &s)
		var blackhole float64
		s.alive, blackhole = w.capacity(a, now)
		level := a.rps * daily(now, a.swing)
		s.coming, s.usual = level*a.rate.at(now, 1)*total, level
		if plan := t.plan.app(a.name); plan != nil {
			s.usual = daily(now, a.swing) * t.plan.usualLoad(a.name, now)
			if plan.batch.on(now) {
				s.slower /= plan.batch.slower
			}
		}
		if s.failing = 1; s.alive > 0 {
			s.failing = min(w.failure(a, now)+blackhole+failingOp, 1)
		}
		t.apps[a.name] = append(t.apps[a.name], s)
		for _, p := range a.pods {
			if !slices.Contains(t.nodes[p.node], a.name) {
				t.nodes[p.node] = append(t.nodes[p.node], a.name)
			}
		}
	}
}

// between 一个服务在 [from, to] 里的真相
func (t *randomTruth) between(app string, from, to time.Time) []truthSample {
	list := t.apps[app]
	lo, _ := slices.BinarySearchFunc(list, from, func(s truthSample, at time.Time) int { return s.at.Compare(at) })
	hi, _ := slices.BinarySearchFunc(list, to, func(s truthSample, at time.Time) int { return s.at.Compare(at) })
	return list[lo:min(max(hi, lo), len(list))]
}

// 各种「明显坏着」的样子
var obviousNow = map[string]func(s truthSample) bool{
	troubleDown.name:    func(s truthSample) bool { return s.alive == 0 && s.want > 0 },
	troubleFailing.name: func(s truthSample) bool { return s.alive > 0 && s.failing >= obviousFailing && s.coming > 0 },
	troubleSlow.name:    func(s truthSample) bool { return s.alive > 0 && s.slower >= obviousSlow && s.coming > 0 },
	troubleSilent.name:  func(s truthSample) bool { return s.alive > 0 && s.coming < 0.0001 && s.usual > 0 },
}

// spell 一段连续明显坏着的时间；few 请求太少，谁也看不出来
type spell struct {
	obviousTrouble
	from, to time.Time
	few      bool
}

// spells 一个服务在 [from, to] 里各种明显坏着的时间，按种类；只留够久的
func (t *randomTruth) spells(app string, from, to time.Time) (found []spell) {
	for _, trouble := range []obviousTrouble{troubleDown, troubleFailing, troubleSlow, troubleSilent} {
		bad := obviousNow[trouble.name]
		if a := t.plan.app(app); trouble.name == troubleSlow.name && a != nil {
			bad = func(s truthSample) bool {
				return obviousNow[trouble.name](s) && a.medianMs*math.Exp(1.645*a.spread)*(s.slower-1) >= slowerByMs
			}
		}
		var since, good, last time.Time // good 坏着的中间什么时候起好了
		requests := 0.0
		finish := func(until time.Time) {
			if !since.IsZero() && until.Sub(since) >= trouble.lasts {
				found = append(found, spell{trouble, since, until, requests < trouble.requests})
			}
			since, good, requests = time.Time{}, time.Time{}, 0
		}
		for _, s := range t.between(app, from, to) {
			switch {
			case bad(s) && since.IsZero():
				since = s.at
			case bad(s):
				good = time.Time{}
			case since.IsZero():
			case good.IsZero():
				good = s.at
			case s.at.Sub(good) >= briefGood:
				finish(good)
			}
			if !since.IsZero() && !last.IsZero() && s.at.Sub(since) <= trouble.lasts {
				rate := s.coming
				if trouble.name == troubleSilent.name {
					rate = s.usual
				}
				requests += rate * s.seen * s.at.Sub(last).Seconds()
			}
			last = s.at
		}
		if good.IsZero() {
			good = last
		}
		finish(good)
	}
	return found
}

// slight 这个服务在 [from, to] 里真的坏过一阵（没安排故障，比如先停再起的发布断了一下）
func (t *randomTruth) slight(app string, from, to time.Time) bool {
	base := 0.0
	if a := t.plan.app(app); a != nil {
		base = a.failing
	}
	var bad time.Duration
	var last time.Time
	for _, s := range t.between(app, from, to) {
		if !last.IsZero() && s.want > 0 && (s.alive == 0 || s.failing >= base+slightFailing) {
			bad += min(s.at.Sub(last), time.Minute)
		}
		last = s.at
	}
	return bad >= slightTroubleLasts
}

// starved 这个服务在 [from, to] 里自己收到的请求少了一大截，或从外面进不来
func (t *randomTruth) starved(app string, from, to time.Time) bool {
	return slices.ContainsFunc(t.between(app, from, to), func(s truthSample) bool { return s.usual > 0 && s.coming < starvedLeft*s.usual })
}

// worst [from, to] 里最坏的失败比例、最慢时的 P95（毫秒）
func (t *randomTruth) worst(app string, from, to time.Time) (failing, p95 float64) {
	a := t.plan.app(app)
	for _, s := range t.between(app, from, to) {
		failing = max(failing, s.failing)
		if a != nil {
			p95 = max(p95, a.medianMs*s.slower*math.Exp(1.645*a.spread))
		}
	}
	return failing, p95
}
