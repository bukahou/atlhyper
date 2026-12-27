package sustained

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// mix.go 一个服务的请求分在几个接口上。平时就慢、平时就失败多的接口突然多来一些，整个服务的 P95、错误率跟着高，
// 每个接口却都和平时一样：不是变差。过了线的，拿各接口平时的样子去掉「真的比自己平时差」的那些请求，看剩下的还过不过线

const (
	// usualSlack 比自己平时慢（失败多）不到两成的不算：忙的时候本来就慢一点
	usualSlack = 1.2
	// mixCovers 知道的接口至少占服务请求的这么多才重算：快照里只带请求最多的 apm.MaxListOperations 个接口
	mixCovers = 0.9
	// fewBlamed 坏的里头八成以上是接口平时就有的，不算它们变差
	fewBlamed = 0.2
)

// operation 一个接口：现在（最近 15 分钟）与平时
type operation struct {
	name string
	now  reading
	// usual 平时那几个小时合起来；没见过的为 nil
	usual *usualOperation
}

// usualOperation 一个接口平时那几个小时合起来的
type usualOperation struct {
	requests, failed float64
	latency          apm.LatencyCounts
}

// slowerShare 平时有几成比 ms 毫秒慢
func (u *usualOperation) slowerShare(ms float64) float64 {
	return u.latency.CountAbove(ms) / u.requests
}

// mixture 一个服务现在由哪些接口组成
type mixture struct {
	n          float64 // 服务最近 15 分钟的请求数
	operations []operation
}

// blame 坏的（慢的、失败的）里头，有多少是接口真的比自己平时差带来的
type blame struct {
	all, real float64 // 占服务请求的几成
	worst     *operation
}

// byMix 是请求换了一批接口，不是变差：真的变差的自己到不了 share，而去掉它们剩下的照样到得了，或者它们只占坏的里头一小部分
func (b blame) byMix(share float64) bool {
	return b.real < share && (b.all-b.real >= share || b.real < fewBlamed*b.all)
}

// blameFor bad 数一个接口现在坏了几个，usual 是它平时坏几成
func (m *mixture) blameFor(bad func(*operation) float64, usual func(*usualOperation) float64) blame {
	var out blame
	most := 0.0
	for i := range m.operations {
		op := &m.operations[i]
		count, share, noise := bad(op), 0.0, 0.0
		if op.usual != nil { // 平时的比例是数出来的，现在的也有碰巧：两边各算两倍标准差
			share = min(usual(op.usual), 1)
			noise = 2 * op.now.n * math.Sqrt(share*(1-share)*(1/op.now.n+1/op.usual.requests))
		}
		real := max(count-op.now.n*share-noise, 0)
		out.all, out.real = out.all+count, out.real+real
		if real > most {
			most, out.worst = real, op
		}
	}
	out.all, out.real = out.all/m.n, out.real/m.n
	return out
}

func (m *mixture) slower(ms float64) blame {
	return m.blameFor(func(op *operation) float64 { return op.now.slower(ms) }, func(u *usualOperation) float64 { return u.slowerShare(ms / usualSlack) })
}

func (m *mixture) failing() blame {
	return m.blameFor(func(op *operation) float64 { return op.now.errs }, func(u *usualOperation) float64 { return usualSlack * u.failed / u.requests })
}

// failingShare 各接口照平时的样子失败，现在这批请求该失败几成
func (m *mixture) failingShare() (share float64) {
	for _, op := range m.operations {
		if op.usual != nil {
			share += op.now.n / m.n * op.usual.failed / op.usual.requests
		}
	}
	return share
}

// p99 各接口照平时的样子，现在这批请求的 P99 该是多少毫秒
func (m *mixture) p99() float64 {
	above := func(ms float64) (share float64) {
		for _, op := range m.operations {
			if op.usual != nil {
				share += op.now.n / m.n * op.usual.slowerShare(ms)
			}
		}
		return share
	}
	low, high := 0.0, float64(time.Hour/time.Millisecond)
	for range 40 {
		if mid := (low + high) / 2; above(mid) > 0.01 {
			low = mid
		} else {
			high = mid
		}
	}
	return low
}

// mixAt 同 mixOf，按服务键；没在看着这个服务时为 nil
func (c *clusterTrack) mixAt(key string, now, before time.Time) *mixture {
	if tr := c.tracks[key]; tr != nil {
		return c.mixOf(tr, now, before)
	}
	return nil
}

// mixOf 这个服务现在的组成；接口的数不全、平时的还没读完时为 nil。before 之后的几个小时不当平时
func (c *clusterTrack) mixOf(tr *track, now, before time.Time, bad ...span) *mixture {
	if len(tr.ring) == 0 || tr.ring[len(tr.ring)-1].n == 0 || len(c.operations[tr.key]) == 0 {
		return nil
	}
	usual := c.usualOperations(tr, now, before, bad)
	if usual == nil {
		return nil
	}
	return mixtureOf(tr.ring[len(tr.ring)-1].n, c.operations[tr.key], usual)
}

// mixtureOf 服务的 n 个请求由哪些接口组成；接口的数不全时为 nil
func mixtureOf(n float64, rows []*apm.OperationStats, usual map[string]*usualOperation) *mixture {
	m, covered := &mixture{n: n}, 0.0
	for _, row := range rows {
		one := reading{n: float64(row.SpanCount), errs: float64(row.ErrorCount), meanMs: row.AvgDurationMs, p50: row.P50Ms, p95: row.P95Ms, p99: row.P99Ms}
		if one.n == 0 {
			continue
		}
		covered += one.n
		m.operations = append(m.operations, operation{name: row.OperationName, now: one, usual: usual[row.OperationName]})
	}
	if covered < mixCovers*m.n {
		return nil
	}
	return m
}

// noteOperations 这一份快照里各服务的各接口
func (c *clusterTrack) noteOperations(otel *cluster.OTelSnapshot) {
	c.operations = map[string][]*apm.OperationStats{}
	for i := range otel.APMOperations {
		row := &otel.APMOperations[i]
		key := aiops.ServiceKey(row.Namespace, row.ServiceName, row.Environment)
		c.operations[key] = append(c.operations[key], row)
	}
}

// usualMix 一个服务各接口平时的样子，与它是哪几个小时合起来的（不当平时的几段按信号不同，取的小时也就不同）
type usualMix struct {
	hours      []time.Time
	operations map[string]*usualOperation
}

// mixesKept 一个服务最多记几份：错误率、延迟、错误日志各一份，换到下一个小时时多一份
const mixesKept = 4

// usualOperations 各接口平时那几个小时合起来：取的小时与 usualAt 一样。还没读完时为 nil
func (c *clusterTrack) usualOperations(tr *track, now, before time.Time, bad []span) map[string]*usualOperation {
	hours := hoursLike(now, before, bad)
	for _, m := range tr.mixes {
		if slices.Equal(m.hours, hours) {
			return m.operations
		}
	}
	out, waiting := c.hours.usualOperations(tr.key, hours, now, minHour)
	if waiting || out == nil {
		return nil
	}
	tr.mixes = append(tr.mixes, usualMix{hours: hours, operations: out})
	tr.mixes = tr.mixes[max(len(tr.mixes)-mixesKept, 0):]
	return out
}

// usualOperations 一个服务各接口在这几个小时里合起来的样子；不到 least 个请求的接口说不出平时什么样，不在里面。
// 一个小时都没存着时为 nil；waiting = 这一份快照的读数用完了，下一份再问
func (s *hourStore) usualOperations(key string, hours []time.Time, now time.Time, least float64) (out map[string]*usualOperation, waiting bool) {
	out = map[string]*usualOperation{}
	read := false
	for _, hour := range hours {
		rows, known, wait := s.operationsAt(hour, key, now)
		if wait {
			return nil, true
		}
		read = read || known
		for i := range rows {
			row := &rows[i]
			one := out[row.Operation]
			if one == nil {
				one = &usualOperation{}
				out[row.Operation] = one
			}
			if one.latency.Add(row.Latency, row.MinNs, row.MaxNs) != nil {
				continue // 读不了的不算进平时
			}
			one.requests, one.failed = one.requests+float64(row.Count), one.failed+float64(row.Errors)
		}
	}
	if !read {
		return nil, false
	}
	for name, one := range out {
		if one.requests < least {
			delete(out, name)
		}
	}
	return out, false
}

// hoursLike 平时看哪几个整点小时：前几天同一时刻前后各放宽一小时，与 before 之前的几个小时（取法同 usualAt）
func hoursLike(now, before time.Time, bad []span) (hours []time.Time) {
	add := func(h time.Time) {
		if !h.Add(time.Hour).After(before) && !slices.ContainsFunc(bad, func(s span) bool { return s.covers(h) }) {
			hours = append(hours, h)
		}
	}
	for day := 1; day <= CompareDays; day++ {
		for around := -1; around <= 1; around++ {
			add(now.UTC().Truncate(time.Hour).Add(time.Duration(around-24*day) * time.Hour))
		}
	}
	for back := 1; back <= earlierHours; back++ {
		add(before.UTC().Truncate(time.Hour).Add(-time.Duration(back) * time.Hour))
	}
	return hours
}

// blameMix 过了线的，看是不是只因为请求换了一批接口；不是的，记下主要是哪个接口
func (c *clusterTrack) blameMix(tr *track, kind Kind, e *episode, v *verdict, now time.Time) {
	before := now
	if e != nil {
		before = e.since
	}
	m := c.mixOf(tr, now, before, c.bad[kindOfService{tr.key, kind}]...)
	if m == nil {
		return
	}
	b, share := m.slower(v.line), slowShare
	if kind == KindErrors {
		b, share = m.failing(), v.line
	}
	if b.byMix(share) {
		v.worse, v.near, v.byMix = false, true, true
		return
	}
	if b.worst != nil {
		v.usual.Operation = b.worst.describe(kind, m.n)
	}
}

func (op *operation) describe(kind Kind, n float64) *aiops.WorseOperation {
	out := &aiops.WorseOperation{Name: op.name, SharePercent: 100 * op.now.n / n, Now: op.now.p95}
	if kind == KindErrors {
		out.Now = 100 * op.now.errs / op.now.n
	}
	if op.usual != nil {
		usual := op.usual.latency.QuantileMs(0.95)
		if kind == KindErrors {
			usual = 100 * op.usual.failed / op.usual.requests
		}
		out.Usual = &usual
	}
	return out
}

// logsByMix 最近 5 分钟的错误日志里，有几条是各接口照平时的样子失败带来的：这样的失败有几个，乘上平时一次失败写几条
func (c *clusterTrack) logsByMix(tr *track, u *usual, e *episode, now recentTraffic, at time.Time) float64 {
	before := at
	if e != nil {
		before = e.since
	}
	m := c.mixOf(tr, at, before, c.bad[kindOfService{tr.key, KindLogs}]...)
	if m == nil {
		return 0
	}
	b, logs, failed := m.failing(), 0.0, 0.0
	for _, day := range append(slices.Clone(u.sameTime), u.earlier) {
		for _, h := range day {
			if h != nil && h.logsRead {
				logs, failed = logs+h.logs, failed+float64(h.stats.Errors)
			}
		}
	}
	if b.all == 0 || failed == 0 {
		return 0
	}
	recent := tr.amount(now, errorsOf) / now.seconds * recentSpan.Seconds()
	return recent * (1 - b.real/b.all) * logs / failed
}
