package sustained

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// Call 一条「谁来调用谁」：服务之间的调用，或入口转发到服务
type Call struct {
	From, To string // 实体键
	// PerRequest From 的一个请求平均调用几次；不知道为 0
	PerRequest float64
}

// Around 服务周围的情况：谁调用谁、背后的 Pod、别处已经在进行的事件
type Around struct {
	// EntityOf 服务键落在哪个实体上
	EntityOf func(serviceKey string) string
	// Calls 调用关系，最近没调用的也在
	Calls []Call
	// NoneReady 背后的 Pod 一个就绪的都没有（没有 Pod 的不算）
	NoneReady func(entity string) bool
	// Troubled 这个对象上已经有进行中的事件
	Troubled func(entity string) bool
	// NewPods 背后的 Pod 是不是在这段时间里新建的（刚发布过）
	NewPods func(entity string, from, to time.Time) bool
}

const (
	// startedTogether 被调用的那个晚这么久以内开始变差，仍可能是源头（请求少的看得慢）
	startedTogether = 5 * time.Minute
	// explainsHalf 被调用的多出来的，占到调用方多出来的这么多，就算它带的
	explainsHalf = 0.5
	// explainsAfter 被调用的好了之后这么久以内，调用方还没完全回来仍算它带的（各看各的窗口，晚几分钟）
	explainsAfter = 10 * time.Minute
	// arriving 链路还在往里来：别的服务最近这么久内有新请求；没有别的服务时看指标
	arriving = 2 * time.Minute
	// releasedBefore 变少之前这么久里换过 Pod 的，只少了一部分不算（上线之后从此就这么多）
	releasedBefore = 30 * time.Minute
	// movedTimes 别的服务的请求到了它自己平时的几倍才算接了过去
	movedTimes = 1.5
)

// watchArriving 记下链路数据从什么时候起一直在往里来：断过（采集器停了、库查不了）的，请求没了要从数据回来之后重新数。
// 看的是任何一个服务刚有新请求；这一小时里只有一个服务有请求时，看指标还在不在来
func (c *clusterTrack) watchArriving(r Round) {
	if r.OTel == nil || r.ServicesStale {
		c.arrivingSince = time.Time{}
		return
	}
	busy, fresh := 0, false
	for _, tr := range c.tracks {
		if tr.ring.empty() {
			continue
		}
		busy++
		last := tr.ring[len(tr.ring)-1]
		fresh = fresh || last.latest > 0 && r.At.Sub(time.Unix(0, last.latest)) <= arriving
	}
	if busy <= 1 {
		fresh = r.OTel.Freshness != nil && r.At.Sub(r.OTel.Freshness.MetricsAt) <= arriving
	}
	switch {
	case !fresh:
		c.arrivingSince = time.Time{}
	case c.arrivingSince.IsZero():
		c.arrivingSince = r.At
	}
}

// lossExplained 请求少了是有原因的，不是这个服务出了问题：它自己的 Pod 都没就绪（另有事件）、来调用它的那一头出了问题或也少了、
// 挪到了别的服务、刚发布过之后只少了一部分
func (c *clusterTrack) lossExplained(tr *track, v verdict, r Round) bool {
	a := r.Around
	if a.NoneReady(tr.entity) {
		return true
	}
	if !v.none && a.NewPods(tr.entity, r.At.Add(-Hold-releasedBefore), r.At) {
		return true
	}
	for _, call := range a.Calls {
		if call.To != tr.entity || call.From == tr.entity {
			continue
		}
		if a.Troubled(call.From) || a.NoneReady(call.From) {
			return true
		}
		if caller := c.byEntity(call.From); caller != nil && caller.kinds[KindRequests] != nil && !caller.kinds[KindRequests].quiet {
			return true
		}
	}
	return c.moved(tr, r.At)
}

// moved 少掉的请求有一半以上出现在同一个命名空间里别的服务上（切到了新版本的服务）
func (c *clusterTrack) moved(tr *track, now time.Time) bool {
	id, _ := aiops.ParseServiceKey(tr.key)
	usually, _ := c.usualOf(tr.key, tr.kinds[KindRequests], now).before()
	lost, gained := usually-tr.traffic().perSecond, 0.0
	for _, key := range slices.Sorted(maps.Keys(c.tracks)) { // 小数按同样的次序加
		other := c.tracks[key]
		if oid, _ := aiops.ParseServiceKey(key); key == tr.key || oid.Namespace != id.Namespace || len(other.ring) == 0 {
			continue
		}
		busiest, rate := c.usualOf(key, nil, now).busiest(), other.traffic().perSecond
		if rate >= movedTimes*busiest {
			gained += rate - busiest
		}
	}
	return lost > 0 && gained >= explainsHalf*lost
}

func (c *clusterTrack) byEntity(entity string) *track {
	var found *track
	for _, tr := range c.tracks {
		if tr.entity == entity && (found == nil || tr.key < found.key) {
			found = tr
		}
	}
	return found
}

// explain 变差是被调用的服务带的：只报最底下那个。被调用的多出来的（毫秒、失败）乘上一个请求调用几次，
// 占到它多出来的一半以上才算；被调用的那个已经一个就绪的 Pod 都没有时也算
func (c *clusterTrack) explain(r Round) {
	for _, tr := range c.tracks {
		for kind, e := range tr.kinds {
			if e == nil {
				continue
			}
			switch Kind(kind) {
			case KindErrors, KindLatency:
				e.explained = c.fromCallee(tr, e, Kind(kind), r)
			case KindLogs:
				e.explained = c.loggingCallee(tr, e, r)
			case KindRequests:
				e.explained = r.Around.NoneReady(tr.entity) || c.lossExplained(tr, e.last, r)
			}
		}
	}
}

// explains 被调用方的这一段（below，可以为 nil）是不是与调用方的 e 同一回事：没有比它晚开始多久，现在还差着或刚好不久
func (below *episode) explains(e *episode, now time.Time) bool {
	return below != nil && !below.since.After(e.since.Add(startedTogether)) && (!below.quiet || now.Sub(below.near) < explainsAfter)
}

func (c *clusterTrack) fromCallee(tr *track, e *episode, kind Kind, r Round) bool {
	sum := 0.0
	for _, call := range r.Around.Calls {
		if call.From != tr.entity || call.To == tr.entity {
			continue
		}
		if r.Around.NoneReady(call.To) && call.PerRequest > 0 {
			return true
		}
		callee := c.byEntity(call.To)
		if callee == nil {
			continue
		}
		below := callee.kinds[kind]
		if !below.explains(e, r.At) || !below.last.ok {
			continue
		}
		sum += max(below.last.extra, below.worst) * cmp.Or(call.PerRequest, 1)
	}
	return sum > 0 && sum >= explainsHalf*e.last.extra
}

// loggingCallee 错误日志变多是被调用的服务出了问题（失败、变慢、错误日志多了，或 Pod 都没就绪）带的：调用方每次失败也会写一条
func (c *clusterTrack) loggingCallee(tr *track, e *episode, r Round) bool {
	for _, call := range r.Around.Calls {
		if call.From != tr.entity || call.To == tr.entity {
			continue
		}
		if r.Around.NoneReady(call.To) {
			return true
		}
		callee := c.byEntity(call.To)
		if callee == nil {
			continue
		}
		for _, kind := range []Kind{KindErrors, KindLatency, KindLogs} {
			if below := callee.kinds[kind]; below.explains(e, r.At) {
				return true
			}
		}
	}
	return false
}

func compareFindings(a, b Finding) int {
	return cmp.Or(cmp.Compare(a.Entity, b.Entity), cmp.Compare(a.Kind, b.Kind))
}

// raiseTogether 同一个服务同时有两种（错误率、延迟、请求少了）：都到 riskHigh
func raiseTogether(list []Finding) {
	for i := range list {
		others := slices.ContainsFunc(list, func(o Finding) bool {
			return o.Entity == list[i].Entity && o.Kind != list[i].Kind && o.Kind != KindLogs
		})
		if others && list[i].Kind != KindLogs {
			list[i].Risk = riskHigh
		}
	}
}
