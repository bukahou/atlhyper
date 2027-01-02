package sustained

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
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
	// usual 平时那几个小时合起来；请求太少、说不出平时什么样的为 nil
	usual *usualOperation
	// rarely 平时很少用、只来过几次的（rare.go）；没见过、或 usual 有了的为 nil
	rarely *usualOperation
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
	// rest 比自己平时差了的那几个接口里，坏的（连它们平时就有的）最多占服务请求的几成
	rest  float64
	worst *operation
}

// byMix 是请求换了一批接口，不是变差：真的变差的自己到不了 share，而去掉它们剩下的照样到得了，或者它们只占坏的里头一小部分
func (b blame) byMix(share float64) bool {
	return b.real < share && (b.all-b.real >= share || b.real < fewBlamed*b.all)
}

// tooFewLeft 照旧的那些接口自己就到得了 share，去掉它们之后剩下坏的在 n 个请求里不到 least 个：碰巧坏的一两个，说不上哪个接口变差了
func (b blame) tooFewLeft(share, n, least float64) bool {
	return b.all-b.real >= share && b.rest*n < least
}

// blameFor bad 数一个接口现在坏了几个，most 最多可能几个，as 是拿它平时的哪一份来比（nil = 没有可比的，坏的全算它变差），usual 是平时坏几成
func (m *mixture) blameFor(bad, most func(*operation) float64, as func(*operation) *usualOperation, usual func(*usualOperation) float64) blame {
	var out blame
	worst := 0.0
	for i := range m.operations {
		op := &m.operations[i]
		count, share, noise := bad(op), 0.0, 0.0
		if was := as(op); was != nil { // 平时的比例是数出来的，现在的也有碰巧：两边各算两倍标准差
			share = min(usual(was), 1)
			noise = 2 * op.now.n * math.Sqrt(share*(1-share)*(1/op.now.n+1/was.requests))
		}
		real := max(count-op.now.n*share-noise, 0)
		out.all, out.real = out.all+count, out.real+real
		if real > 0 {
			out.rest += most(op)
		}
		if real > worst {
			worst, out.worst = real, op
		}
	}
	out.all, out.real, out.rest = out.all/m.n, out.real/m.n, out.rest/m.n
	return out
}

func (m *mixture) slower(ms float64) blame {
	return m.blameFor(func(op *operation) float64 { return op.now.slower(ms) }, func(op *operation) float64 { return op.now.slowerAtMost(ms) }, (*operation).usualSpeed, func(u *usualOperation) float64 { return u.slowerShare(ms / usualSlack) })
}

func (m *mixture) failing() blame {
	failed := func(op *operation) float64 { return op.now.errs }
	return m.blameFor(failed, failed, func(op *operation) *usualOperation { return op.usual }, func(u *usualOperation) float64 { return usualSlack * u.failed / u.requests })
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
	usual, _ := c.usualOperations(tr, hoursLike(now, before, bad), now)
	if usual == nil {
		return nil
	}
	return mixtureOf(tr.ring[len(tr.ring)-1].n, c.operations[tr.key], usual, minHour)
}

// mixtureOf 服务的 n 个请求由哪些接口组成；接口的数不全时为 nil。平时不到 least 个请求的接口算很少用
func mixtureOf(n float64, rows []*apm.OperationStats, usual map[string]*usualOperation, least float64) *mixture {
	m, covered := &mixture{n: n}, 0.0
	for _, row := range rows {
		one := operationReading(row)
		if one.n == 0 {
			continue
		}
		covered += one.n
		op := operation{name: row.OperationName, now: one}
		op.remember(usual[row.OperationName], least)
		m.operations = append(m.operations, op)
	}
	if covered < mixCovers*m.n {
		return nil
	}
	return m
}

func operationReading(row *apm.OperationStats) reading {
	return reading{n: float64(row.SpanCount), errs: float64(row.ErrorCount), weight: row.Weight, meanMs: row.AvgDurationMs, p50: row.P50Ms, p95: row.P95Ms, p99: row.P99Ms}
}

// noteOperations 这一份快照里各服务的各接口；at 是这一份快照的时刻（站点自己的）。
// 沿用着很久以前的一份时不收：拿出事之前的占比说现在，会点错接口，或把换了一批接口当成变差
func (c *clusterTrack) noteOperations(otel *cluster.OTelSnapshot, at time.Time) {
	c.operations = map[string][]*apm.OperationStats{}
	if otel.Outdated(cluster.OTelSignalAPMOperations, at) {
		return
	}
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

// mixesKept 一个服务最多记几份：错误率、延迟、错误日志各一份，前两样往前多看的各一份，换到下一个小时时多一份
const mixesKept = 6

// usualOperations 各接口在这几个小时里合起来（平时取 hoursLike，与 usualAt 一样）。没存着时为 nil；waiting = 还没读完
func (c *clusterTrack) usualOperations(tr *track, hours []time.Time, now time.Time) (out map[string]*usualOperation, waiting bool) {
	for _, m := range tr.mixes {
		if slices.Equal(m.hours, hours) {
			return m.operations, false
		}
	}
	if out, waiting = c.hours.usualOperations(tr.key, hours, now); out == nil {
		return nil, waiting
	}
	tr.mixes = append(tr.mixes, usualMix{hours: hours, operations: out})
	tr.mixes = tr.mixes[max(len(tr.mixes)-mixesKept, 0):]
	return out, false
}

// blameMix 过了线的，看是不是只因为请求换了一批接口；不是的，记下主要是哪个接口
func (c *clusterTrack) blameMix(tr *track, kind Kind, e *episode, v *verdict, now time.Time) {
	before := now
	if e != nil {
		before = e.since
	}
	bad := c.bad[kindOfService{key: tr.key, kind: kind}]
	m := c.mixOf(tr, now, before, bad...)
	if m == nil || !c.lookFurther(m, tr, now, before, bad) {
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

// stillBlamed 上一次说得出主要是哪个接口、这一次没过线所以没有重算的：还是它，数换成现在的
func (c *clusterTrack) stillBlamed(tr *track, kind Kind, was *aiops.WorseOperation) *aiops.WorseOperation {
	if was == nil {
		return nil
	}
	n := tr.ring[len(tr.ring)-1].n
	for _, row := range c.operations[tr.key] {
		if row.OperationName != was.Name || row.SpanCount == 0 || n == 0 {
			continue
		}
		op := operation{name: was.Name, now: operationReading(row)}
		now := op.describe(kind, n)
		now.Usual, now.Seldom = was.Usual, was.Seldom
		return now
	}
	return was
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
	} else if op.rarely != nil {
		out.Seldom = int(op.rarely.requests)
	}
	return out
}

// logsByMix 最近 5 分钟的错误日志里，有几条是各接口照平时的样子失败带来的：这样的失败有几个，乘上平时一次失败写几条
func (c *clusterTrack) logsByMix(tr *track, u *usual, e *episode, now recentTraffic, at time.Time) float64 {
	before := at
	if e != nil {
		before = e.since
	}
	m := c.mixOf(tr, at, before, c.bad[kindOfService{key: tr.key, kind: KindLogs}]...)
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
