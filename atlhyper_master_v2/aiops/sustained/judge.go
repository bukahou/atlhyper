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
	// share 差的程度（错误率、慢请求占几成、日志是线的几倍、少了几成）：与最差的时候比有没有在好转
	share float64
	// badPerSecond 现在每秒攒下几个坏的；enough 从变差起攒了这么多够不够
	badPerSecond float64
	enough       func(sinceWorse float64) bool
	hold         time.Duration
	// since 知道确切从什么时候开始的（请求归零：最后一个请求）；不知道为零
	since time.Time
	// extra 现在比平时多了多少（错误率 0–1；平均耗时毫秒）：看是不是被调用的服务带的
	extra float64
	times float64 // 是线的几倍：定风险分
	usual aiops.WorseThanUsual
}

// track 一个服务
type track struct {
	key    string // 服务键
	entity string // 落在哪个实体上（多数就是服务键）
	ring   ring
	// logs 最近 5 分钟的错误日志条数；logsAt 什么时候读的
	logs   float64
	logsAt time.Time
	kinds  [kindCount]*episode
}

// recentTraffic 现在的请求：看 5 分钟还是 15 分钟、每秒几个
type recentTraffic struct {
	few       bool // 请求少：看 15 分钟的
	n         float64
	seconds   float64
	perSecond float64
}

func (t *track) traffic() recentTraffic {
	last := t.ring[len(t.ring)-1]
	out := recentTraffic{n: last.n, seconds: apm.SnapshotWindow.Seconds(), few: last.n < minRecent*float64(apm.SnapshotWindow/recentSpan)}
	if !out.few {
		out.n, out.seconds = t.ring.recent(countOf), recentSpan.Seconds()
	}
	out.perSecond = out.n / out.seconds
	return out
}

// amount 这一段里的合计（与 traffic 看同样长）
func (t *track) amount(now recentTraffic, value func(reading) float64) float64 {
	if now.few {
		return value(t.ring[len(t.ring)-1])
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

func percentOf(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return ptr(*v * 100)
}

// judgeHold 一般要持续多久、倍数要不要加倍
func judgeHold(l level, few bool) (hold time.Duration, times float64) {
	switch {
	case l.days == 0:
		return HoldUnknown, unknownTimes
	case few:
		return HoldFew, 1
	}
	return Hold - crossedLate, 1
}

// judgeErrors 错误率
func (t *track) judgeErrors(u *usual, now recentTraffic) verdict {
	peak := u.highest((*hourOf).errorRate, enoughRequests)
	high, known := peak.line()
	if !known || now.few && now.n < minWindow || now.n < 1 {
		return verdict{}
	}
	hold, times := judgeHold(peak, now.few)
	failed := t.amount(now, errorsOf)
	rate, line := failed/now.n, max(MinErrorPercent/100.0, ErrorTimes*times*high)
	if peak.days > 0 && !now.few && rate >= ManyErrorsPercent/100.0 && t.ring.stillFailing(now.perSecond*ManyErrorsPercent/100) {
		hold = HoldMany
	}
	grown := growth(u, now.perSecond)
	most := u.mostInHour(func(h *hourOf) float64 { return float64(h.stats.Errors) })
	return verdict{ok: true, worse: rate >= line, near: rate <= max(MinErrorPercent/200.0, 2*high), share: rate, badPerSecond: failed / now.seconds, hold: hold,
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*most*grown) }, extra: max(rate-high, 0), times: rate / line,
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPercent, Now: ptr(rate * 100), SameTime: percentOf(peak.sameTime), Earlier: percentOf(peak.earlier), Days: peak.days}}
}

// judgeLatency 延迟：比「平时 P95 的几倍」还慢的请求占到 5%，就是 P95 到了那么多倍
func (t *track) judgeLatency(u *usual, now recentTraffic) verdict {
	peak := u.highest(func(h *hourOf) float64 { return h.p95 }, enoughRequests)
	high, known := peak.line()
	if !known || high <= 0 || now.few && now.n < minWindow || now.n < 1 {
		return verdict{}
	}
	hold, times := judgeHold(peak, now.few)
	grown := growth(u, now.perSecond)
	factor := LatencyTimes
	if now.few {
		factor = fewTimes
	}
	line := max(factor*times*math.Sqrt(grown)*high, high+MinSlowerMs)
	share := func(ms float64) float64 {
		return t.amount(now, func(r reading) float64 { return r.slower(ms) }) / now.n
	}
	slow, last := share(line), t.ring[len(t.ring)-1]
	return verdict{ok: true, worse: slow >= slowShare, near: share(max(1.2*math.Sqrt(grown)*high, high+MinSlowerMs/2)) <= slowShare, share: slow, badPerSecond: slow * now.n / now.seconds, hold: hold,
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*grown*u.slowerInHour(line)) }, times: last.p95 / line,
		extra: max(t.amountOfTime(now)-peak.peak.meanMs(), 0),
		usual: aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: ptr(last.p95), SameTime: peak.sameTime, Earlier: peak.earlier, Days: peak.days}}
}

// amountOfTime 现在平均一个请求多少毫秒
func (t *track) amountOfTime(now recentTraffic) float64 {
	if now.few {
		return t.ring[len(t.ring)-1].meanMs
	}
	return t.ring.recent(totalMs) / now.n
}

// judgeLogs 错误日志条数（快照里就是最近 5 分钟的）
func (t *track) judgeLogs(u *usual, now recentTraffic, at time.Time) verdict {
	perWindow := func(h *hourOf) float64 { return h.logs / float64(time.Hour/recentSpan) }
	peak := u.highest(perWindow, func(h *hourOf) bool { return h.logsRead })
	high, known := peak.line()
	if !known || !t.logsAt.Equal(at) {
		return verdict{}
	}
	hold, times := judgeHold(peak, false)
	grown := growth(u, now.perSecond)
	line := max(MinErrorLogs, LogTimes*times*high*grown)
	most := u.mostInHour(func(h *hourOf) float64 { return h.logs })
	return verdict{ok: true, worse: t.logs >= line, near: t.logs <= max(MinErrorLogs/2, 2*high*grown), share: t.logs, badPerSecond: t.logs / recentSpan.Seconds(), hold: hold,
		enough: func(sum float64) bool { return sum >= max(minBad, moreThanHour*most*grown) }, times: t.logs / line,
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPer5Min, Now: ptr(t.logs), SameTime: peak.sameTime, Earlier: peak.earlier, Days: peak.days}}
}

// judgeRequests 请求少了：归零，或只剩不到两成。arriving 是链路数据从什么时候起一直在来，不在来的时候不判。平时按低的算（quietest、before 里低的那个）；前几天不够多时不判
func (t *track) judgeRequests(u *usual, now recentTraffic, at, arriving time.Time) verdict {
	sameTime, days, known := u.quietest()
	before, seen := u.before()
	if !known || !seen || arriving.IsZero() {
		return verdict{}
	}
	low := min(sameTime, before)
	v := verdict{ok: true, hold: Hold, enough: func(float64) bool { return true },
		usual: aiops.WorseThanUsual{Unit: aiops.UsualPerMinute, Now: ptr(now.perSecond * 60), SameTime: ptr(sameTime * 60), Earlier: ptr(before * 60), Days: days}}
	if low*float64(time.Hour/time.Second) < minExpected || !u.even() { // 这时候平时也没什么人用，或一直是忽多忽少的
		v.near = true
		return v
	}
	last := time.Time{}
	for _, r := range t.ring {
		if r.latest > 0 {
			last = time.Unix(0, r.latest).UTC()
		}
	}
	if none := at.Sub(later(last, arriving)); !last.IsZero() && low*none.Seconds() >= minExpected {
		wait := noGapWait
		if gap, ok := t.ring.longestGap(last); ok {
			wait = max(NoRequestFor, gapTimes*gap)
		}
		if none >= wait {
			v.worse, v.share, v.times, v.hold, v.since, v.usual.Now = true, 1, 3, 0, last, ptr(0)
			return v
		}
	}
	if at.Sub(arriving) < apm.SnapshotWindow {
		return verdict{} // 数据刚回来，合计里还缺一段
	}
	left := now.perSecond / low
	if few := t.ring.recent(countOf); now.few {
		left = few / recentSpan.Seconds() / low
	}
	v.share, v.times, v.near = 1-left, 1+(1-left), left >= 0.5
	v.worse = left <= RequestsLeftPercent/100.0 && low*recentSpan.Seconds() >= minExpectedLeft
	if v.worse {
		v.usual.Now = ptr(left * low * 60)
	}
	return v
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
