package atlhyper_master_v2

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 每次发布之后说的有没有变差，与真相比。真相：发布前五分钟、换完三分钟之后到半小时（或后一版）为止，这个服务自己失败几成、慢几倍

const (
	// 新版本真的差成这样才要求说；差一点的不判
	shipFails, shipSlower = 0.02, 1.5
	// shipKnown 半小时里不到这么多个请求的，本来就多半认不出（知道的代价），漏了不算
	shipKnown = 402
	// shipSaid 最晚多久该说出来
	shipSaid = 36 * time.Minute
)

// shipTruth 一次发布的真相
type shipTruth struct {
	slower, moreFails float64 // 换完之后比发布前慢几倍、多失败几成
	share, whole      float64 // 差的那个版本最多占几成；到说出来为止平均占几成
	requests          float64
	failsNow, p95Now  float64 // 到说出来为止最坏的失败比例、P95
	replaced          time.Duration
	blurred           bool // 前后有别的事搅着，分不清
	why               string
}

func (j *randomJudge) shipTruthOf(one *saidRelease) (out shipTruth) {
	until := one.at.Add(30 * time.Minute)
	out.replaced = 30 * time.Minute
	for _, o := range j.t.releases {
		if o.app == one.app && o.at.After(one.at.Add(30*time.Second)) && o.at.Before(until) {
			until, out.replaced = o.at, o.at.Sub(one.at)
		}
	}
	mean := func(from, to time.Time) (fails, slower float64) {
		list := j.t.between(one.app, from, to)
		for _, s := range list {
			fails, slower = fails+s.failing, slower+s.slower
		}
		n := math.Max(float64(len(list)), 1)
		return fails / n, slower / n
	}
	settled := one.at.Add(5 * time.Minute)
	fails0, slower0 := mean(one.at.Add(-5*time.Minute), one.at)
	fails1, slower1 := mean(settled, until)
	out.slower, out.moreFails = slower1/math.Max(slower0, 0.01), fails1-fails0
	said := until
	if i := slices.IndexFunc(one.said, func(w releaseWord) bool { return len(w.outcome.Worse) > 0 }); i >= 0 {
		said = minTime(said, one.said[i].at)
	}
	out.failsNow, out.p95Now = j.t.worst(one.app, one.at, said)
	last, before, n := one.at, 0.0, 0.0
	for _, s := range j.t.between(one.app, one.at.Add(-time.Minute), one.at) {
		before = s.newer // 上一版就差的，不是这一版带来的
	}
	for _, s := range j.t.between(one.app, one.at, until) {
		out.requests += s.coming * s.seen * s.at.Sub(last).Seconds()
		last = s.at
		out.share = max(out.share, s.newer-before)
		if s.at.Before(said) {
			out.whole, n = out.whole+s.newer, n+1
		}
	}
	out.whole /= math.Max(n, 1)
	why := []string{}
	for _, e := range j.t.events {
		touches := slices.Contains(e.reach(j.t), one.app) || e.target == one.app
		if !touches && !e.gap() || e.from.After(until) || e.until(j.t).Before(one.at.Add(-10*time.Minute)) {
			continue
		}
		switch {
		case e.gap(), e.is(calmMixSlow, calmSurge, faultNewWorse, faultNewSilent, calmPart, calmRelease) && e.target == one.app:
			why = append(why, e.kind)
		case e.fault() && e.target != one.app:
			out.blurred = true
		}
	}
	if a := j.t.plan.app(one.app); a != nil {
		for at := one.at; at.Before(until); at = at.Add(time.Minute) {
			if a.batch.on(at) {
				why = append(why, "赶上每天的批处理")
				break
			}
		}
		if a.jitter > 0 {
			why = append(why, "平时就晃")
		}
	}
	slices.Sort(why)
	for _, w := range slices.Compact(why) {
		out.why += w + " "
	}
	return out
}

func (j *randomJudge) judgeReleases() {
	for _, one := range j.t.releases {
		if one.at.Before(j.t.broke) || j.t.ended.Sub(one.at) < shipSaid || len(one.said) == 0 {
			continue
		}
		truth := j.shipTruthOf(one)
		if truth.blurred {
			j.v.tally("发布：前后有别的事，不判")
			continue
		}
		worse := truth.share >= 0.05 && (truth.moreFails >= shipFails || truth.slower >= shipSlower || truth.share < opMatters)
		fine := truth.share < 0.05
		i := slices.IndexFunc(one.said, func(w releaseWord) bool {
			return slices.Contains([]string{model.ReleaseStillWorse, model.ReleaseRecovered, model.ReleaseReplacedWorse, model.ReleaseUnclear}, w.outcome.State)
		})
		last := one.said[len(one.said)-1]
		note := func(kind, format string, args ...any) { j.wrong(kind, one.app, one.at, format, args...) }
		says := func() string {
			text := ""
			for _, w := range one.said {
				text += spanText(w.at.Sub(one.at)) + " " + w.text + "｜"
			}
			return text
		}
		facts := func() string {
			return truth.why + "；真相：慢 " + ratioText(truth.slower) + " 倍、多失败 " + ratioText(truth.moreFails*100) + "%、" + ratioText(truth.requests) + " 个请求"
		}
		silent := j.t.silentShip(one)
		switch {
		case silent && i < 0:
			j.v.tally("发布：新版接不到请求")
			note(wrongShipQuiet, "%s；%s", says(), facts())
		case worse:
			j.v.tally("发布：真的变差")
			switch {
			case i >= 0 && one.said[i].at.Sub(one.at) <= shipSaid:
				j.judgeShipFigures(one, one.said[i], truth)
			case truth.replaced < 15*time.Minute:
				j.v.tally("发布：真的变差，没到看得出就又发了")
			case truth.requests < shipKnown:
				j.v.tally("发布：真的变差，请求少没说")
			default:
				note(wrongExcused, "%s；%s", says(), facts())
			}
		case fine:
			j.v.tally("发布：没变差")
			if i >= 0 {
				note(wrongAccused, "%s；%s", says(), facts())
			}
		default:
			j.v.tally("发布：说不清变没变差，最后写 " + last.outcome.State)
		}
	}
}

func ratioText(v float64) string { return trimFloat(math.Round(v*100) / 100) }

// silentShip 这一版换完之后一个请求都没有
func (t *randomTruth) silentShip(one *saidRelease) bool {
	return slices.ContainsFunc(t.events, func(e *liveEvent) bool {
		return e.is(faultNewSilent) && e.target == one.app && e.from.Sub(one.at).Abs() < time.Minute
	})
}

// judgeShipFigures 写的「从多少到多少」差出一倍以上
func (j *randomJudge) judgeShipFigures(one *saidRelease, w releaseWord, truth shipTruth) {
	a := j.t.plan.app(one.app)
	for _, m := range w.outcome.Worse {
		switch {
		case m.Metric == "errorPct" && (m.After/100 > truth.failsNow*1.2+0.01):
			j.wrong(wrongFigures, one.app, one.at, "错误率写到 %.3g%%，真的最多 %.3g%%：%s", m.After, truth.failsNow*100, w.text)
		case m.Metric == "p95Ms" && len(a.ops) == 0 && truth.whole >= 0.8 && (m.After > truth.p95Now*2 || m.After*3 < truth.p95Now):
			j.wrong(wrongFigures, one.app, one.at, "P95 写到 %.3g，真的 %.3g：%s", m.After, truth.p95Now, w.text)
		}
	}
}
