package sustained

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
)

// verdict 一种变差这一刻怎么样
type verdict struct {
	ok          bool // 判得了：请求够数、有平时可比
	worse, near bool // 过了线 / 回到平时附近（两者之间的保持原样）
	idle        bool // 请求数：平时这时候也没什么人用，算作平时附近
	// easing 在好转：最近 5 分钟来的坏的比刚才少得多。要翻前十分钟的读数，只给在变差的算（judge）
	easing bool
	// bad 一份合计里坏的有多少（错误率按个数，延迟按多花的毫秒）；none 一个请求都没有
	bad  func(reading) float64
	none bool
	// badPerSecond 现在每秒攒下几个坏的；enough 从变差起攒了这么多够不够
	badPerSecond float64
	enough       func(sinceWorse float64) bool
	hold         time.Duration
	// late 过线时已经坏了一阵：满 hold 从过线起少等这么久。知道真的从什么时候开始的（since）就不扣
	late time.Duration
	// since 知道确切从什么时候开始的（请求归零：最后一个请求；有每分钟的数的：真的坏起的那一分钟）；不知道为零
	since time.Time
	// measure 按每分钟的数怎么看（watch.go）；nil = 不看。counted 从变差起到现在：一分钟里坏了几个怎么数，一共要攒下多少才够
	measure *measure
	counted func(since, until time.Time) (count func(reading) float64, need float64)
	look    *Look    // 按每分钟的数看到的；没有为 nil
	failing *float64 // 给人看的「现在百分之几的请求失败」（failing_share.go）；nil = 照 usual.Now
	badSum  *float64 // 按每分钟的数，从变差起攒下的
	grown   float64
	// extra 现在比平时多了多少（错误率 0–1；平均耗时毫秒）：看是不是被调用的服务带的
	extra float64
	times float64 // 是线的几倍：定风险分
	// line 过线的那条线（错误率 0–1；延迟毫秒）；byMix 过了线，可是每个接口都和自己平时一样，只是请求换了一批接口
	line  float64
	byMix bool
	// left、expected 请求数：还剩平时的几成、平时 5 分钟该来几个
	left, expected float64
	usual          aiops.WorseThanUsual
}

// track 一个服务
type track struct {
	key    string // 服务键
	entity string // 落在哪个实体上（多数就是服务键）
	ring   ring
	// minutes 每一分钟自己的数；旧版 Agent 没有。watches 判成了异常、按它看着的几种（watch.go）
	minutes, logMinutes minuteLine
	watches             map[watchKey]*watch
	late                lateness // 请求晚多久才到得齐（arriving_late.go）
	// logs 最近 5 分钟的错误日志条数；logsAt 什么时候读的；logsLately 最近这一阵的
	logs       float64
	logsAt     time.Time
	logsLately Amounts
	kinds      [kindCount]*episode
	canTell    bool       // 这一份里说得出请求少没少
	loss       *loss      // 请求少了的这一段；没少为 nil（upstream.go）
	mixes      []usualMix // 各接口平时的样子（mix.go）；没过过线为 nil
	pace       pace       // 整个服务最近一次判得了的快慢
	// slow 比整个服务的线还慢的几个接口，各自和自己平时比（slow_operation.go）；没有为 nil
	slow    map[string]*slowOperation
	mixLogs float64 // 最近 5 分钟的错误日志里，平时就失败多的接口多了带来的那些（过了线时才算）
}

// recentTraffic 现在的请求：看 5 分钟还是 15 分钟、每秒几个
type recentTraffic struct {
	few       bool // 请求少：看 15 分钟的
	n         float64
	seconds   float64
	perSecond float64
	// exact 每分钟的数加出来的合计；没有时为 nil
	exact *reading
}

func (t *track) traffic() recentTraffic {
	last := t.ring[len(t.ring)-1]
	out := recentTraffic{n: last.n, seconds: apm.SnapshotWindow.Seconds(), few: last.n < minRecent*float64(apm.SnapshotWindow/recentSpan)}
	if line, seconds := t.minutes.lately(last.at); len(line) > 0 && !out.few {
		sum := line.reading(last.at)
		out.exact, out.n, out.seconds = &sum, sum.n, seconds
	} else if !out.few {
		out.n, out.seconds = t.ring.recent(countOf), recentSpan.Seconds()
	}
	out.perSecond = out.n / out.seconds
	return out
}

// amount 这一段里的合计（与 traffic 看同样长）
func (t *track) amount(now recentTraffic, value func(reading) float64) float64 {
	switch {
	case now.few:
		return value(t.ring[len(t.ring)-1])
	case now.exact != nil:
		return value(*now.exact)
	}
	return min(t.ring.recent(value), now.n)
}

// growth 请求比平时最忙的时候还多几倍（不到 1 按 1）
func growth(u *usual, perSecond float64) float64 {
	busiest := u.busiest()
	if busiest <= 0 {
		return 1
	}
	return max(perSecond/busiest, 1)
}

func ptr(v float64) *float64 { return &v }

// level 认下的水平；没认过为 nil
func (a *acceptedLevel) level() *float64 {
	if a == nil {
		return nil
	}
	return ptr(a.value)
}

func percentOf(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return ptr(*v * 100)
}

// judgeHold 一般要持续多久、过线时已经坏了多久、倍数要不要加倍
func judgeHold(l level, few bool) (hold, late time.Duration, times float64) {
	switch {
	case l.days == 0:
		return HoldUnknown, 0, unknownTimes
	case few:
		return HoldFew, 0, 1
	}
	return Hold, crossedLate, 1
}

// judgeErrors 错误率。above 是人认下的水平，nil = 和平时比（下面几种同此）
func (t *track) judgeErrors(u *usual, now recentTraffic, above *acceptedLevel) verdict {
	peak := u.highest((*hourOf).errorRate, enoughRequests)
	high, known := peak.line()
	if !known || now.few && now.n < minWindow || now.n < 1 {
		return verdict{}
	}
	hold, late, times := judgeHold(peak, now.few)
	failed := t.amount(now, errorsOf)
	rate, line, near := failed/now.n, max(MinErrorPercent/100.0, ErrorTimes*times*high), max(MinErrorPercent/200.0, 2*high)
	if above != nil {
		high = max(high, above.value/100)
		line = AcceptedErrorLine(high)
		near = (high + line) / 2
	}
	if peak.days > 0 && !now.few && rate >= ManyErrorsPercent/100.0 && t.ring.stillFailing(now.perSecond*ManyErrorsPercent/100) {
		hold, late = HoldMany, 0
	}
	byMinute := errorMeasure(high, max(rate, t.minutes.worstShare(t.ring[len(t.ring)-1].at, errorsOf)))
	grown := growth(u, now.perSecond)
	most := u.mostInHour(func(h *hourOf) float64 { return float64(h.stats.Errors) })
	return verdict{ok: true, grown: grown, worse: rate >= line, near: rate <= near, bad: errorsOf, badPerSecond: failed / now.seconds, hold: hold, late: late, measure: &byMinute, counted: func(time.Time, time.Time) (func(reading) float64, float64) { return errorsOf, moreThanHour * most },
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*most*grown) }, extra: max(rate-high, 0), times: rate / line, line: line,
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: ptr(rate * 100), SameTime: percentOf(peak.sameTime), Earlier: percentOf(peak.earlier), Days: peak.days, Accepted: above.level()}}
}

// judgeLatency 延迟：比「平时 P95 的几倍」还慢的请求占到 5%，就是 P95 到了那么多倍
func (t *track) judgeLatency(u *usual, now recentTraffic, above *acceptedLevel) verdict {
	peak := u.highest(func(h *hourOf) float64 { return h.p95 }, enoughRequests)
	high, known := peak.line()
	if !known || high <= 0 || now.few && now.n < minWindow || now.n < 1 {
		return verdict{}
	}
	hold, late, times := judgeHold(peak, now.few)
	if above != nil {
		high = max(high, above.value)
	}
	grown := growth(u, now.perSecond)
	factor := LatencyTimes
	if now.few {
		factor = fewTimes
	}
	line := max(factor*times*math.Sqrt(grown)*high, high+MinSlowerMs)
	share := func(ms float64) float64 {
		return t.amount(now, func(r reading) float64 { return r.slower(ms) }) / now.n
	}
	slow, last, mean := share(line), t.ring[len(t.ring)-1], peak.peak.meanMs()
	slower := func(r reading) float64 { return r.slower(line) }
	byMinute := slowMeasure(line, peak.peak.slower(line)/float64(peak.peak.stats.Count), max(slow, t.minutes.worstShare(last.at, slower)))
	extra := max(t.amountOfTime(now)-mean, 0)
	worse := slow >= slowShare && extra > 0
	// 有个平时就慢的接口时 P95 与 P99 隔得远，两点之间推出来的个数来回跳：整 15 分钟的 P95 都不到平时最高的了，也算回来
	near := share(max(1.2*math.Sqrt(grown)*high, high+MinSlowerMs/2)) <= slowShare || !worse && last.p95 <= high
	return verdict{ok: true, grown: grown, worse: worse, near: near, bad: overUsual(mean), badPerSecond: slow * now.n / now.seconds, hold: hold, late: late, measure: &byMinute, counted: func(since, until time.Time) (func(reading) float64, float64) { return u.moreSlow(line, since, until) },
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*grown*u.slowerInHour(line)) }, times: last.p95 / line, line: line,
		extra: extra,
		usual: aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: ptr(last.p95), SameTime: peak.sameTime, Earlier: peak.earlier, Days: peak.days, Accepted: above.level()}}
}

// overUsual 一份合计里比平时（平均 mean 毫秒一个）一共多花了多少毫秒。慢请求的个数是由分位数推的，快慢混在一份里时推不准，
// 前后几份相减会差很多；耗时合计能相减
func overUsual(mean float64) func(reading) float64 {
	return func(r reading) float64 { return r.n * (r.meanMs - mean) }
}

// amountOfTime 现在平均一个请求多少毫秒
func (t *track) amountOfTime(now recentTraffic) float64 {
	switch {
	case now.few:
		return t.ring[len(t.ring)-1].meanMs
	case now.exact != nil:
		return now.exact.meanMs
	}
	return t.ring.recent(totalMs) / now.n
}

// judgeLogs 错误日志条数（快照里就是最近 5 分钟的）
func (t *track) judgeLogs(u *usual, now recentTraffic, at time.Time, above *acceptedLevel) verdict {
	perWindow := func(h *hourOf) float64 { return h.logs / float64(time.Hour/recentSpan) }
	peak := u.highest(perWindow, func(h *hourOf) bool { return h.logsRead })
	high, known := peak.line()
	if !known || !t.logsAt.Equal(at) {
		return verdict{}
	}
	hold, late, times := judgeHold(peak, false)
	grown := growth(u, now.perSecond)
	line, near := max(MinErrorLogs, LogTimes*times*high*grown), max(MinErrorLogs/2, 2*high*grown)
	if above != nil {
		high = max(high, above.value)
		line = max(MinErrorLogs, AcceptedTimes*high*grown)
		near = (1 + AcceptedTimes) / 2 * high * grown
	}
	most := u.mostInHour(func(h *hourOf) float64 { return h.logs })
	byMinute := moreLogsMeasure(high/recentSpan.Seconds(), max(t.logs/recentSpan.Seconds(), t.logMinutes.busiest(at)))
	return verdict{ok: true, grown: grown, measure: &byMinute, counted: func(time.Time, time.Time) (func(reading) float64, float64) { return countOf, moreThanHour * most }, worse: t.logs >= line, near: t.logs <= near, badPerSecond: t.logs / recentSpan.Seconds(), hold: hold, late: late,
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*most*grown) }, times: t.logs / line, line: line,
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPer5Min, Now: ptr(t.logs), SameTime: peak.sameTime, Earlier: peak.earlier, Days: peak.days, Accepted: above.level()}}
}

// judgeRequests 请求少了：归零，或只剩不到四成。data 是链路数据来得怎么样，不在来的时候不判。平时按低的算（quietest、before 里低的那个）；前几天不够多时不判
func (t *track) judgeRequests(u *usual, now recentTraffic, at time.Time, data *arrival, above *acceptedLevel) verdict {
	sameTime, days, known := u.quietest()
	before, seen := u.before()
	if !known || !seen || data.arrivingSince.IsZero() {
		return verdict{}
	}
	low := min(sameTime, before)
	if above != nil {
		low = min(low, above.value/60)
	}
	byMinute := fewerMeasure(low)
	v := verdict{ok: true, hold: Hold, late: fewerLate, measure: &byMinute, enough: func(float64) bool { return true },
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPerMinute, Now: ptr(now.perSecond * 60), SameTime: ptr(sameTime * 60), Earlier: ptr(before * 60), Days: days, Accepted: above.level()}}
	if low*float64(time.Hour/time.Second) < minExpected || above == nil && !u.even() { // 这时候平时也没什么人用，或一直是忽多忽少的
		v.near, v.idle = true, true
		return v
	}
	last := time.Time{}
	for _, r := range t.ring {
		if at, ok := r.lastRequest(); ok {
			last = at
		}
	}
	settled := t.settledUpTo(at) // 之后的还没到齐，不拿来判
	if none := data.quietSince(last, settled); !last.IsZero() && low*none.Seconds() >= minExpected {
		wait := noGapWait
		if gap, ok := t.ring.longestGap(last); ok {
			wait = max(NoRequestFor, gapTimes*gap)
		}
		if none >= wait {
			v.worse, v.none, v.times, v.hold, v.since, v.usual.Now = true, true, 3, 0, last, ptr(0)
			return v
		}
	}
	if at.Sub(data.arrivingSince) < apm.SnapshotWindow {
		return verdict{} // 数据刚回来，合计里还缺一段
	}
	left := now.perSecond / low
	if now.few {
		left = t.ring.recent(countOf) / recentSpan.Seconds() / low
	}
	if len(t.minutes) > 0 && (now.few || settled.Before(at)) {
		left = t.settledRate(t.ring[len(t.ring)-1].at) / low
	}
	v.times, v.near = 1+(1-left), left >= 0.5
	expected := low * recentSpan.Seconds()
	if expected < minRecent {
		v.hold = HoldFew
	}
	v.hold += at.Sub(settled) // 看到的是这么久以前的
	got := left * expected
	v.left, v.expected = left, expected
	v.worse = left <= RequestsLeftPercent/100.0 && got+2*math.Sqrt(got) <= aboutHalf*expected && expected >= minExpectedLeft
	if v.worse {
		v.usual.Now = ptr(left * low * 60)
	}
	return v
}
