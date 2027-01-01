package sustained

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/machine"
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
	// NoneReady 背后的 Pod 一个就绪的都没有；没有 Pod 的，只有工作负载要几个副本、却一个都建不出来的算
	NoneReady func(entity string) bool
	// Stopped 人把它停掉了：背后的工作负载期望数是 0，或已经删掉
	Stopped func(entity string) bool
	// OnQuietMachine 跑在外面的机器上，而那台机器没有声音了：请求没了是机器的事，机器另有自己的事件
	OnQuietMachine func(entity string) bool
	// Troubled 这个对象上已经有进行中的事件
	Troubled func(entity string) bool
	// NewPods 背后的 Pod 是不是在这段时间里新建的（刚发布过）
	NewPods func(entity string, from, to time.Time) bool
}

const (
	// startedTogether 被调用的那个晚这么久以内开始变差，仍可能是源头（请求少的看得慢）
	startedTogether = 5 * time.Minute
	// startedLongBefore 被调用的早坏了这么久以上：那时候调用方好好的，现在变差是它自己的事
	startedLongBefore = 15 * time.Minute
	// worsenedTimes 早坏着的，在调用方变差前后又差了这么多倍，仍可能是它带的（一点点变慢的，各层过线的时候差得远）
	worsenedTimes = 1.5
	// explainsHalf 被调用的多出来的，占到调用方多出来的这么多，就算它带的
	explainsHalf = 0.5
	// explainsAfter 被调用的好了之后这么久以内，调用方还没完全回来仍算它带的（各看各的窗口，晚几分钟）
	explainsAfter = 10 * time.Minute
	// arriving 链路还在往里来：别的服务最近这么久内有新请求；没有别的服务时看指标
	arriving = 2 * time.Minute
	// pauseFor 链路断了又来，断得不到这么久的：没有请求了多久只是停表，不从头数；更久的，数据回来之后重新数
	pauseFor = 10 * time.Minute
	// releasedBefore 变少之前这么久里换过 Pod 的，只少了一部分不算（上线之后从此就这么多）
	releasedBefore = 30 * time.Minute
	// movedTimes 别的服务的请求到了它自己平时的几倍才算接了过去
	movedTimes = 1.5
)

// watchArriving 记下链路数据从什么时候起一直在往里来：断过（采集器停了、库查不了）的，请求没了要从数据回来之后重新数。
// 看的是任何一个服务刚有新请求；这一小时里只有一个服务有请求时，看指标还在不在来。
// 外面的机器上的服务走的是另一条路，说明不了集群里的还在不在来，不看
func (c *clusterTrack) watchArriving(r Round) {
	if r.OTel == nil || r.ServicesStale {
		c.arrivingSince = time.Time{}
		return
	}
	busy, fresh := 0, false
	for _, tr := range c.tracks {
		if ns, _, _ := aiops.SplitEntityKey(tr.key); tr.ring.empty() || machine.IsOutside(ns) {
			continue
		}
		busy++
		last, ok := tr.ring[len(tr.ring)-1].lastRequest()
		fresh = fresh || ok && r.At.Sub(last) <= arriving
	}
	if busy <= 1 {
		fresh = r.OTel.Freshness != nil && r.At.Sub(r.OTel.Freshness.MetricsAt.Add(r.Shift)) <= arriving
	}
	if !fresh {
		c.arrivingSince = time.Time{}
		return
	}
	if c.arrivingSince.IsZero() {
		c.arrivingSince = r.At
		if gap := r.At.Sub(c.arrivedAt); gap <= pauseFor {
			c.pauses = append(c.pauses, span{c.arrivedAt, r.At})
		} else {
			c.countingSince, c.pauses = r.At, nil
		}
	}
	c.arrivedAt = r.At
	c.pauses = slices.DeleteFunc(c.pauses, func(p span) bool { return r.At.Sub(p.to) > readingKeep })
}

// arrival 链路数据来得怎么样：没有请求了多久，扣掉数据断着的那几段
type arrival struct {
	arrivingSince time.Time // 从什么时候起一直在往里来；现在没在来为零
	countingSince time.Time // 从什么时候起可以数没有请求了多久：中间断得不久的不重新数
	arrivedAt     time.Time // 最近一次在来的时刻
	pauses        []span    // 断过的几段
}

// quietSince 从 last 起到 now，数据在来的时候一共多久
func (a *arrival) quietSince(last, now time.Time) time.Duration {
	from := later(last, a.countingSince)
	quiet := now.Sub(from)
	for _, p := range a.pauses {
		if p.to.After(from) {
			quiet -= p.to.Sub(later(p.from, from))
		}
	}
	return quiet
}

// moved 少掉的请求有一半以上出现在同一个命名空间里别的服务上（切到了新版本的服务）
func (c *clusterTrack) moved(tr *track, now time.Time) bool {
	id, _ := aiops.ParseServiceKey(tr.key)
	usually, _ := c.usualOf(kindOfService{key: tr.key, kind: KindRequests}, tr.kinds[KindRequests], now).before()
	lost, gained := usually-tr.ratePerSecond(), 0.0
	for _, key := range slices.Sorted(maps.Keys(c.tracks)) { // 小数按同样的次序加
		other := c.tracks[key]
		if oid, _ := aiops.ParseServiceKey(key); key == tr.key || oid.Namespace != id.Namespace || len(other.ring) == 0 {
			continue
		}
		busiest, rate := c.usualOf(kindOfService{key: key, kind: KindRequests}, nil, now).busiest(), other.traffic().total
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
		for kind, outer := range tr.kinds {
			e := outer.open()
			if e == nil {
				continue
			}
			// 比认下的还差的那一段，只看被调用的是不是也又差了：认下的那些老早就在，说明不了新的
			below := func(callee *track, kind Kind) *episode { return callee.kinds[kind] }
			if e != outer {
				below = func(callee *track, kind Kind) *episode { return callee.kinds[kind].open() }
			}
			switch Kind(kind) {
			case KindErrors:
				e.explained = c.fromCallee(tr, e, KindErrors, r, below)
			case KindLatency:
				// 被调用的只有一个接口慢，那个接口看满了时间才算它带的：它要等得更久，不能为了等它晚说调用方；已经说过的也不收回
				e.explained = c.fromCallee(tr, e, KindLatency, r, below) || !e.told && c.fromCallee(tr, e, KindLatency, r, slowOperationOf)
			case KindLogs:
				e.explained = c.loggingCallee(tr, e, r, below)
			case KindRequests:
				// 说过的不因为后来看出是上游带的就收掉：请求还没回来，收掉会写成已恢复。它会归到上游那一起下面
				e.explained = !e.told && c.lossExplained(tr, e.last, r) || c.moved(tr, r.At)
				if !e.told && e.accepted == nil && c.bySampling(tr) { // 放下它：过一两个小时，只采到的这么多就是它的平时
					tr.kinds[kind] = nil
				}
			}
		}
		for _, op := range tr.slowOperations() {
			if e := op.episode.open(); e != nil { // 说过的不收回：收掉会写成已恢复
				e.explained = !e.told && c.fromCallee(tr, e, KindLatency, r, slowSomewhere)
			}
		}
	}
}

// slowOperationOf 被调用的服务里看满了时间的那个慢接口；没有为 nil
func slowOperationOf(callee *track, _ Kind) *episode {
	_, e := callee.slowest(func(e *episode) bool { return e.confirmed && !e.quiet })
	return e
}

// slowSomewhere 被调用的服务慢了：整个都慢的那一段，没有的话是慢得最多的那个接口
func slowSomewhere(callee *track, _ Kind) *episode {
	if e := callee.kinds[KindLatency].open(); e != nil {
		return e
	}
	_, e := callee.slowest(func(*episode) bool { return true })
	return e
}

// explains 被调用方的这一段（below，可以为 nil）是不是与调用方的 e 同一回事：没有比它晚开始多久，现在还差着或刚好不久
func (below *episode) explains(e *episode, now time.Time) bool {
	return below != nil && !below.since.After(e.since.Add(startedTogether)) && (!below.quiet || now.Sub(below.near) < explainsAfter)
}

// brokenAlready 被调用方早就坏着、之后也没再变差：那时候 e 好好的，现在变差是它自己的事。
// 只用在错误率与延迟上：错误日志按条数看，请求多了自己就过线
func (below *episode) brokenAlready(e *episode) bool {
	before := e.begun().Add(-startedLongBefore)
	return below.begun().Before(before) && !below.worsenedSince(before)
}

func (c *clusterTrack) fromCallee(tr *track, e *episode, kind Kind, r Round, belowOf func(*track, Kind) *episode) bool {
	sum, long := 0.0, false
	defer func() { e.ownFault = long && sum == 0 }() // 还有别的刚坏的被调用方掺在里面，就不说是它自己坏的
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
		below := belowOf(callee, kind)
		if !below.explains(e, r.At) || !below.last.ok {
			continue
		}
		if below.brokenAlready(e) {
			long = true
			continue
		}
		sum += max(below.last.extra, below.worst) * cmp.Or(call.PerRequest, 1)
	}
	return sum > 0 && sum >= explainsHalf*e.last.extra
}

// loggingCallee 错误日志变多是被调用的服务出了问题（失败、变慢、错误日志多了，或 Pod 都没就绪）带的：调用方每次失败也会写一条
func (c *clusterTrack) loggingCallee(tr *track, e *episode, r Round, belowOf func(*track, Kind) *episode) bool {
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
			if below := belowOf(callee, kind); below.explains(e, r.At) {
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
