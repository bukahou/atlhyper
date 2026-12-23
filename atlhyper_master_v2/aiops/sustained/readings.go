package sustained

import (
	"math"
	"time"

	"AtlHyper/model_v3/apm"
)

// 快照里一个服务只有「最近 15 分钟」的合计。坏一分钟，这个合计要坏满十五分钟，直接拿它判会把已经好了的当成一直没好。
// 能相加的（请求数、失败数、耗时合计、比某条线慢的个数）可以从前后几份合计里减出最近 5 分钟：
//
//	最近 5 分钟 = 现在的合计 − 5 分钟前的合计 + 这 5 分钟里移出窗口的（= 15 分钟前那时候的「最近 5 分钟」）
//
// 最后一项照同一条式子往回推，推到一小时前按窗口的三分之一算

const (
	recentSpan  = 5 * time.Minute
	readingKeep = 66 * time.Minute
	// readingEvery Agent 的统计 30 秒刷新一次：两份之间没变、又不到这么久的是同一份
	readingEvery = 30 * time.Second
	// readingGap 前后两份隔得超过它，中间的不能当成慢慢变过去的
	readingGap = 2 * time.Minute
)

// reading 一份 15 分钟的合计
type reading struct {
	at                    time.Time
	n, errs               float64
	meanMs, p50, p95, p99 float64
	latest                int64 // 最新一个请求的时刻（Unix 纳秒）；没有请求、旧版 Agent 不带时为 0
}

func readingOf(row *apm.APMService, at time.Time) reading {
	if row == nil {
		return reading{at: at}
	}
	return reading{at: at, n: float64(row.SpanCount), errs: float64(row.ErrorCount), meanMs: row.AvgDurationMs, p50: row.P50Ms, p95: row.P95Ms, p99: row.P99Ms, latest: row.LatestSpanUnixNano}
}

func (r reading) same(o reading) bool {
	r.at = o.at
	return r == o
}

// 正态分布里 P95、P99 离中位数几个标准差：分位数之间按对数正态连起来
const (
	z95 = 1.6449
	z99 = 2.3263
)

// slower 这一份合计里比 line 毫秒慢的有几个：由 P50 / P95 / P99 推，点与点之间按对数正态连
func (r reading) slower(line float64) float64 {
	if r.n == 0 || r.p95 <= 0 || line <= 0 {
		return 0
	}
	const least = 0.01 // 毫秒：分位数是 0 的当它
	l50, l95, l99, l := math.Log(max(r.p50, least)), math.Log(max(r.p95, least)), math.Log(max(r.p99, least)), math.Log(line)
	z := 0.0
	between := func(x, y, zx, zy float64) float64 { // x、y 两点连线上 l 处是几个标准差；两点一样高时在上面就是没有
		if y-x < 1e-6 {
			if l > y {
				return 6
			}
			return zx
		}
		return zx + (l-x)/(y-x)*(zy-zx)
	}
	if l <= l95 {
		z = between(l50, l95, 0, z95)
	} else {
		z = between(l95, l99, z95, z99)
	}
	return r.n * 0.5 * math.Erfc(z/math.Sqrt2)
}

// ring 一个服务最近一小时的各份合计，从早到晚
type ring []reading

// push 收下一份；与上一份是同一次查询的不重复收，返回收没收
func (r *ring) push(next reading) bool {
	old := *r
	if n := len(old); n > 0 {
		last := old[n-1]
		if !next.at.After(last.at) || (next.same(last) && next.at.Sub(last.at) < readingEvery) {
			return false
		}
	}
	keep := 0
	for keep < len(old) && next.at.Sub(old[keep].at) > readingKeep {
		keep++
	}
	*r = append(old[keep:], next)
	return true
}

// at 那一刻的合计（前后两份之间按比例）；那时候没有、或前后隔得太久时 ok 为假
func (r ring) at(t time.Time, value func(reading) float64) (float64, bool) {
	for i := len(r) - 1; i >= 0; i-- {
		if r[i].at.After(t) {
			continue
		}
		here := value(r[i])
		if r[i].at.Equal(t) || i == len(r)-1 {
			return here, t.Sub(r[i].at) <= readingGap
		}
		next, gap := r[i+1], r[i+1].at.Sub(r[i].at)
		if gap > readingGap {
			return 0, false
		}
		return here + (value(next)-here)*float64(t.Sub(r[i].at))/float64(gap), true
	}
	return 0, false
}

// recent 最近 5 分钟的合计（value 取要合计的那一项）
func (r ring) recent(value func(reading) float64) float64 {
	if len(r) == 0 {
		return 0
	}
	const share = float64(recentSpan) / float64(apm.SnapshotWindow)
	t := r[len(r)-1].at
	whole, _ := r.at(t, value)
	sum, end := 0.0, t.Add(-time.Hour)
	for ; t.After(end); t = t.Add(-apm.SnapshotWindow) {
		now, ok := r.at(t, value)
		if !ok { // 更早的没有了：移出窗口的那一段按最早那一份的三分之一算
			return min(max(sum+value(r[0])*share, 0), whole)
		}
		before, ok := r.at(t.Add(-recentSpan), value)
		if !ok {
			return min(max(sum+now*share, 0), whole)
		}
		sum += now - before
	}
	if last, ok := r.at(t, value); ok {
		sum += last * share
	} else {
		sum += value(r[0]) * share
	}
	return min(max(sum, 0), whole)
}

// stillFailing 最近一分半里每秒还至少来这么多个失败：窗口里只会因为新的进来而变多，多出来的都是新的
func (r ring) stillFailing(perSecond float64) bool {
	const lately = 90 * time.Second
	last := r[len(r)-1]
	before, ok := r.at(last.at.Add(-lately), errorsOf)
	return ok && last.errs-before >= perSecond*lately.Seconds()
}

func countOf(r reading) float64  { return r.n }
func errorsOf(r reading) float64 { return r.errs }
func totalMs(r reading) float64  { return r.n * r.meanMs }

// longestGap 到 until 为止，最久隔多长没有新请求（扣掉统计本身 30 秒才刷新一次）；看得不够久、说不准时 ok 为假
func (r ring) longestGap(until time.Time) (gap time.Duration, ok bool) {
	if len(r) == 0 || until.Sub(r[0].at) < gapKnown {
		return 0, false
	}
	for _, one := range r {
		if one.at.After(until) {
			break
		}
		if one.latest > 0 {
			gap = max(gap, one.at.Sub(time.Unix(0, one.latest))-readingEvery)
		}
	}
	return gap, true
}
