package sustained

import (
	"math"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
)

// slow_operation.go 一个接口和它自己平时比。占不到二十分之一请求的接口慢得再厉害，整个服务的 P95 也不动，judge.go 那几种都看不见。
// 每个接口照「请求少的服务」那一套判：最近 15 分钟至少 OperationRequests 个请求、P95 到自己平时的 OperationTimes 倍、满 OperationHold。
//
// 与整个服务的那一段各走各的：整个服务也变慢时只说整个服务（findings.go），它什么时候算、什么时候好都不受这里影响

const (
	OperationTimes    = fewTimes
	OperationRequests = minWindow
	OperationHold     = HoldFew
)

// operationForgets 平时就慢、跟着看的接口，这么久没有慢过整个服务的线就不再跟着看
const operationForgets = 2 * time.Hour

// pace 整个服务这一刻的快慢：过了哪条线算慢、请求比平时最忙的时候多几倍
type pace struct{ line, grown float64 }

// slowOperation 跟着看的一个接口
type slowOperation struct {
	name   string
	lately time.Time // 最近一次慢过整个服务的线
	at     time.Time // 看过的最近一份
	latest reading   // 最近一次有变化的那一份
	ring   ring      // 从变慢起的各份合计
	// slowest 从变慢起，一刻钟里平均一个最多多少毫秒
	slowest float64
	usualOfOperation
	episode *episode  // 没在变慢为 nil
	ended   time.Time // 推出来是从哪一刻好的；还慢着为零
}

// followOperations 一个服务的各接口走一步。只看慢过整个服务的线的，与已经在变慢的
func (c *clusterTrack) followOperations(tr *track, r Round) {
	rows := map[string]reading{}
	for _, row := range c.operations[tr.key] {
		one := operationReading(row)
		one.at = r.At
		rows[row.OperationName] = one
		if one.n < OperationRequests || tr.pace.line <= 0 || one.p95 < tr.pace.line {
			continue
		}
		if tr.slow == nil {
			tr.slow = map[string]*slowOperation{}
		}
		if tr.slow[row.OperationName] == nil {
			tr.slow[row.OperationName] = &slowOperation{name: row.OperationName, at: r.At}
		}
		tr.slow[row.OperationName].lately = r.At
	}
	for _, op := range tr.slowOperations() {
		one, seen := rows[op.name]
		if !one.same(op.latest) {
			op.latest = one
		}
		if !seen || r.At.Sub(op.latest.at) > readingGap { // 一刻钟的合计好几份都一字不差：各接口的这一路没查到，沿用着上一份
			one = reading{at: r.At}
		}
		if op.episode != nil && !op.episode.confirmed && r.At.Sub(op.at) > readingGap { // 中间断过：断之前的那几分钟说明不了现在，重新等满
			op.episode = nil
		}
		op.at = r.At
		if op.episode == nil {
			op.ring, op.slowest = nil, 0
		}
		op.ring.push(one)
		op.episode = c.layers(kindOfService{tr.key, KindLatency, op.name}, op.episode, nil, r.At,
			func(e *episode, above *acceptedLevel) verdict { return c.judgeOperation(tr, op, e, above, one) }, nil)
		op.noteEnd(r.At)
		if op.episode == nil && r.At.Sub(op.lately) > operationForgets {
			delete(tr.slow, op.name)
		}
	}
}

// slowOperations 跟着看的几个接口，按名字排好
func (t *track) slowOperations() []*slowOperation {
	out := make([]*slowOperation, 0, len(t.slow))
	for _, op := range t.slow {
		out = append(out, op)
	}
	slices.SortFunc(out, func(a, b *slowOperation) int { return strings.Compare(a.name, b.name) })
	return out
}

// judgeOperation 一个接口最近 15 分钟的 P95 与自己平时比。前几天这个时候没有它的（新接口、刚装上）不判
func (c *clusterTrack) judgeOperation(tr *track, op *slowOperation, e *episode, above *acceptedLevel, now reading) verdict {
	u := c.usualSpeed(tr, op, e, now.at)
	if u == nil || now.n < OperationRequests {
		return verdict{}
	}
	peak := u.highest(func(h *hourOf) float64 { return h.p95 }, enoughRequests)
	high, known := peak.line()
	if !known || peak.days == 0 || high <= 0 {
		return verdict{}
	}
	if above != nil {
		high = max(high, above.value)
	}
	grown := math.Sqrt(max(tr.pace.grown, 1))
	line := max(OperationTimes*grown*high, high+MinSlowerMs)
	slow, mean := now.slower(line)/now.n, peak.peak.meanMs()
	v := verdict{ok: true, line: line, times: now.p95 / line, hold: OperationHold, badPerSecond: slow * now.n / apm.SnapshotWindow.Seconds()}
	v.extra = max(now.meanMs-mean, 0) * now.n / tr.ring[len(tr.ring)-1].n
	// 快慢分成两拨的（没命中缓存的慢十几倍），慢的多一两个百分点 P95 就从快的那一拨跳到慢的那一拨：这么慢的平时有多少，也要多出一倍
	v.worse = now.p95 >= line && v.extra > 0 && u.slowerShare(now.p95) <= slowShare/OperationTimes
	if v.worse {
		op.slowest = max(op.slowest, now.meanMs)
	}
	v.near = now.p95 <= max(usualSlack*grown*high, high+MinSlowerMs/2) || op.ring.backTo(peak.peak, op.slowest)
	v.easing = op.ring.easing(overUsual(mean))
	v.enough = func(sum float64) bool { return sum >= max(minBad, moreThanHour*grown*grown*u.slowerInHour(line)) }
	if e == nil { // 过线时这一刻钟里已经有几成是慢的：大约就是从那么久以前开始的
		v.since = now.at.Add(-time.Duration(slow * float64(apm.SnapshotWindow))).Truncate(time.Second)
	} else { // 从看出来起等满，不从推出来的开始算
		v.hold += e.seen.Sub(e.since)
	}
	share := 100 * now.n / tr.ring[len(tr.ring)-1].n
	v.usual = aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: ptr(now.p95), SameTime: peak.sameTime, Earlier: peak.earlier, Days: peak.days, Accepted: above.level(), OnlyOperation: true,
		Operation: &aiops.WorseOperation{Name: op.name, SharePercent: share, Now: now.p95, Usual: ptr(high)}}
	return v
}

// backTo 最近 5 分钟来的平均一个多少毫秒，已经回到平时（usual 那一小时的样子）附近：离平时比离慢一倍、离这一次最慢的时候（slowest）都近，而且不是碰巧
func (r ring) backTo(usual *hourOf, slowest float64) bool {
	n := r.recent(countOf)
	if n < minBad {
		return false
	}
	mean := usual.meanMs()
	spread := max((usual.p95-mean)/z95, (usual.p99-mean)/z99) // 标准差大约这么多；快慢分成两拨的只有 P99 看得出
	return r.recent(totalMs)/n+2*spread/math.Sqrt(n) <= (mean+min(OperationTimes*mean, slowest))/2
}

// noteEnd 刚回到平时附近时，推出是从哪一刻好的：那一刻钟的合计里多花的时间还剩几成，坏的就已经移出去几成
func (op *slowOperation) noteEnd(now time.Time) {
	e := op.episode.open()
	switch {
	case e == nil || e.near.IsZero():
		op.ended = time.Time{}
	case op.ended.IsZero() && e.worst > 0:
		gone := 1 - min(e.last.extra/e.worst, 1)
		op.ended = later(e.since, now.Add(-time.Duration(gone*float64(apm.SnapshotWindow))).Truncate(time.Second))
	case op.ended.IsZero(): // 重启之后还没看到过它最慢的时候：最近五分钟都是好的
		op.ended = later(e.since, now.Add(-recentSpan))
	}
}

// look 说出去的那个慢接口从哪一刻慢到哪一刻；没说过它的 ok 为假
func (op *slowOperation) look(now time.Time) (l Look, ok bool) {
	e := op.episode.open()
	if e == nil || !e.told {
		return l, false
	}
	l = Look{From: e.begun(), To: now, Going: op.ended.IsZero(), Settled: e.quiet}
	if !l.Going {
		l.To = op.ended
	}
	return l, true
}

// slowest 比自己平时慢了、满了时间、还没好的接口里拖累最多的一个；没有为 nil
func (t *track) slowest(open func(e *episode) bool) (worst *slowOperation, at *episode) {
	for _, op := range t.slowOperations() {
		if e := op.episode.open(); e != nil && open(e) && (at == nil || e.last.extra > at.last.extra) {
			worst, at = op, e
		}
	}
	return worst, at
}
