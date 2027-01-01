package sustained

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/spell"
	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
)

// minutes.go 新的 Agent 在合计之外多带每一分钟自己的数：主控一份份接起来，留最近两小时。
// 有它时「最近 5 分钟」直接加，不用从前后几份合计里推；从哪一分钟坏起、哪一分钟好了也按它（watch.go）

const minuteKeep = 2 * time.Hour

// minute 一个服务的一分钟；from、to 是主控的钟，to 是数到哪一刻（最近的一分钟还没过完）
type minute struct {
	from, to time.Time
	apm.MinuteStats
}

// minuteLine 从早到晚；没有请求的分钟不在里面
type minuteLine []minute

// take 接上一份：同一分钟留请求多的那一份（晚到的只会加，移出窗口的只会少）。cover 是上一份为止看到了哪一段，
// late 记下早就过完的一分钟又多出来的（arriving_late.go）；nil = 不记
func (l *minuteLine) take(list []apm.MinuteStats, upTo time.Time, shift time.Duration, cover minuteCover, late *lateness) {
	for _, one := range list {
		from := time.Unix(one.Start, 0).Add(shift).UTC()
		m := minute{from: from, to: minTime(from.Add(time.Minute), upTo), MinuteStats: one}
		i, found := slices.BinarySearchFunc(*l, from, func(m minute, at time.Time) int { return m.from.Compare(at) })
		if end := from.Add(time.Minute); late != nil && !from.Before(cover.from) && cover.to.Sub(end) >= storedWithin { // 上一份就该看得到它的全部
			before := int64(0)
			if found {
				before = (*l)[i].Count
			}
			late.note(before, one.Count, upTo.Sub(end), upTo)
		}
		switch {
		case !found:
			*l = slices.Insert(*l, i, m)
		case one.Count >= (*l)[i].Count:
			(*l)[i] = m
		}
	}
	keep := 0
	for keep < len(*l) && upTo.Sub((*l)[keep].to) > minuteKeep {
		keep++
	}
	*l = (*l)[keep:]
}

func minTime(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// since at 之后（含 at 所在的那一分钟）的
func (l minuteLine) since(at time.Time) minuteLine {
	i := 0
	for i < len(l) && !l[i].to.After(at) {
		i++
	}
	return l[i:]
}

// until at 之前就过完的
func (l minuteLine) until(at time.Time) minuteLine {
	i := len(l)
	for i > 0 && l[i-1].to.After(at) {
		i--
	}
	return l[:i]
}

// lately 到 at 为止的最近 5 分钟：头一分钟取整分钟，一共多少秒
func (l minuteLine) lately(at time.Time) (minuteLine, float64) {
	from := at.Add(-recentSpan).Truncate(time.Minute)
	return l.since(from), at.Sub(from).Seconds()
}

// reading 合起来，写成与一份合计同样的几个数
func (l minuteLine) reading(at time.Time) reading {
	var sum apm.MinutesTotal
	for _, m := range l {
		sum.Add(m.MinuteStats)
	}
	return reading{at: at, n: float64(sum.Count), errs: float64(sum.Errors), meanMs: sum.MeanMs(),
		p50: sum.QuantileMs(0.5), p95: sum.QuantileMs(0.95), p99: sum.QuantileMs(0.99), exact: &sum}
}

const (
	// worstOf 坏到几成按最近这么久里最坏的一分钟；fullMinute 一分钟里至少这么多个请求才单独看，不够的几分钟合起来
	worstOf    = recentSpan
	fullMinute = 20
)

// worstShare 最近几分钟里，坏得最多的一分钟（或凑够 fullMinute 个请求的连着几分钟）坏了几成
func (l minuteLine) worstShare(at time.Time, count func(reading) float64) (worst float64) {
	n, bad := 0.0, 0.0
	for _, one := range l.since(at.Add(-worstOf)) {
		r := minuteLine{one}.reading(at)
		if n, bad = n+r.n, bad+count(r); n >= fullMinute {
			worst, n, bad = max(worst, bad/n), 0, 0
		}
	}
	if n > 0 && worst == 0 {
		worst = bad / n
	}
	return worst
}

// busiest 最近几分钟里来得最多的一分钟，每秒几个
func (l minuteLine) busiest(at time.Time) (perSecond float64) {
	for _, one := range l.since(at.Add(-worstOf)) {
		perSecond = max(perSecond, float64(one.Count)/max(one.to.Sub(one.from).Seconds(), 30))
	}
	return perSecond
}

// minuteCover 各服务每分钟的数看到了哪一段：from 之前断过、没有接上，to 是最近一份查到哪一刻（主控的钟）
type minuteCover struct{ from, to time.Time }

// extend 又来了一份，里面是到 upTo 为止、window 这么长的
func (c *minuteCover) extend(upTo time.Time, window time.Duration) {
	if start := upTo.Add(-window); c.from.IsZero() || start.After(c.to) {
		c.from = start
	}
	c.to = later(c.to, upTo)
}

// minutesOfLogs 每分钟的错误日志条数，写成与请求同样的一条线（个数就是条数）
func minutesOfLogs(list []logmodel.MinuteCount) []apm.MinuteStats {
	out := make([]apm.MinuteStats, len(list))
	for i, m := range list {
		out[i] = apm.MinuteStats{Start: m.Start, Count: m.Count}
	}
	return out
}

// lineOf 这一种看的是哪条线，看到了哪一段
func (c *clusterTrack) lineOf(t *track, kind Kind) (*minuteLine, minuteCover) {
	if kind == KindLogs {
		return &t.logMinutes, c.logCover
	}
	return &t.minutes, c.minuteCover
}

// spells 按每分钟的数看坏着的各段；从 from 起
func (c *clusterTrack) spells(t *track, m measure, from time.Time) spell.Spells {
	all, cover := c.lineOf(t, m.kind)
	from = later(from, cover.from)
	if m.kind == KindRequests {
		cover.to = t.settledUpTo(cover.to)
	}
	var out []spell.Minute
	line := all.since(from)
	if m.kind == KindErrors || m.kind == KindLatency {
		for _, one := range line {
			out = append(out, spell.Minute{From: one.from, To: one.to, Weight: m.weigh(one)})
		}
		return spell.Split(out)
	}
	// 请求、错误日志：一个都没有的分钟也算数
	at := from.Truncate(time.Minute)
	if len(line) > 0 { // 各分钟从哪一秒起跟着数据走（两边的钟差得不是整分钟）
		at = line[0].from.Add(-line[0].from.Sub(from).Truncate(time.Minute))
	}
	for ; at.Before(cover.to); at = at.Add(time.Minute) {
		one := minute{from: at, to: minTime(at.Add(time.Minute), cover.to)}
		if len(line) > 0 && !line[0].from.After(at) {
			one, line = line[0], line[1:]
		}
		out = append(out, spell.Minute{From: one.from, To: one.to, Weight: m.weigh(one)})
	}
	return spell.Split(out)
}
