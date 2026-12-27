package sustained

import (
	"slices"
	"time"
)

// rare.go 平时很少用的接口：几个小时才来一两次，说不出它平时的 P95、错误率，可是见过。
// 这次来得多了、快慢和见过的那几次差不多的，是用得多了，不是变慢；没见过的、比见过的最慢一次还慢一倍的照旧算变慢。
// 只用来看快慢：平时只来过一两次、恰好失败过的，不能说它平时就失败

// remember 记下它平时的样子：够 least 个请求的说得出平时，不够的只记着见过
func (op *operation) remember(was *usualOperation, least float64) {
	switch {
	case was == nil || was.requests == 0:
	case was.requests >= least:
		op.usual = was
	default:
		op.rarely = was
	}
}

// usualSpeed 拿它平时的哪一份比快慢：说得出平时的用平时；很少用的，这次的中位数不到见过的最慢一次的 fewTimes 倍才用见过的那几次；都没有为 nil
func (op *operation) usualSpeed() *usualOperation {
	if op.usual == nil && op.rarely != nil && op.now.p50 < fewTimes*op.rarely.latency.QuantileMs(1) {
		return op.rarely
	}
	return op.usual
}

// lookFurther 平时那几个小时里一次都没见过的接口，再往前看满一天：很少用的，那几个小时里可能正好没有。还没读完时为假
func (c *clusterTrack) lookFurther(m *mixture, tr *track, now, before time.Time, bad []span) bool {
	unseen := func(op operation) bool { return op.usual == nil && op.rarely == nil }
	if !slices.ContainsFunc(m.operations, unseen) {
		return true
	}
	seen, waiting := c.usualOperations(tr, lastDay(now, before, bad), now)
	if waiting {
		return false
	}
	for i := range m.operations {
		if op := &m.operations[i]; unseen(*op) {
			op.remember(seen[op.name], minHour)
		}
	}
	return true
}

// lastDay before 之前的一天里，hoursLike 没看的那几个整点小时
func lastDay(now, before time.Time, bad []span) (hours []time.Time) {
	like := hoursLike(now, before, bad)
	for back := earlierHours + 1; back <= 24; back++ {
		h := before.UTC().Truncate(time.Hour).Add(-time.Duration(back) * time.Hour)
		if !slices.Contains(like, h) && !slices.ContainsFunc(bad, func(s span) bool { return s.covers(h) }) {
			hours = append(hours, h)
		}
	}
	return hours
}
