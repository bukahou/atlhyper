// Package blame 一个服务变慢、失败，多出来的是不是都花在同一个数据库、集群外面的地址上。
//
// 只归因，不开事件：那一处慢了、可是没有哪个调用方受影响的，不用告诉人。
// 用的是快照里现成的每分钟的数（Station 那两条查询多带的列），记在内存里，不另查库
package blame

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	keepFor = 100 * time.Minute // 每分钟的数留多久
	// beforeSpan 出事之前拿多久当平时；至少要有 usualCalls 次
	beforeSpan = 40 * time.Minute
	usualCalls = 20
	// afterSpan 出事之后最多看多久（之后好了又坏的不掺进来）；至少要有 worseCalls 次
	afterSpan  = 30 * time.Minute
	worseCalls = 8
	// mostly 多出来的有这么多花在它身上，才算它带的
	mostly = 0.5
	// slowerTimes、slowerMs 调它一次比平时慢这么多倍，并且一个请求因此多花这么多毫秒
	slowerTimes = 1.5
	slowerMs    = 10.0
	// failingShare 它的失败至少到这么多，并且是平时的三倍以上；onlyFailing 自己没有请求可比的（已经接不了请求），它要失败到这么多
	failingShare = 0.05
	onlyFailing  = 0.5
	// settles 最近这么久的数还没到齐
	settles = time.Minute
	// steadyTimes 别的调用方调它没有慢到这么多倍、也没有多失败：是这一个自己的查询慢，不是它慢
	steadyTimes = 1.3
)

// cell 一分钟
type cell struct {
	count, errors int64
	sumMs         float64
}

type series map[int64]cell

// target 一处数据库、外部地址
type target struct{ kind, name string }

// clusterCalls 一个集群的
type clusterCalls struct {
	services map[string]series            // 服务键 → 它收到的请求
	calls    map[string]map[target]series // 服务键 → 它调的每一处
}

// Tracker 各集群最近一个多小时各服务的请求与它们调数据库、外部地址的（并发安全）
type Tracker struct {
	mu       sync.Mutex
	clusters map[string]*clusterCalls
}

// NewTracker 创建一个空的 Tracker
func NewTracker() *Tracker { return &Tracker{clusters: map[string]*clusterCalls{}} }

// Observe 收下一份快照。旧版 Station 不带每分钟的数时什么都不记，也就从不归因
func (t *Tracker) Observe(clusterID string, otel *cluster.OTelSnapshot) {
	if t == nil || otel == nil || otel.APMTopology == nil || len(otel.APMTopology.CallMinutes) == 0 {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		c = &clusterCalls{services: map[string]series{}, calls: map[string]map[target]series{}}
		t.clusters[clusterID] = c
	}
	calling := map[string]bool{}
	fresh := map[string]map[target]bool{} // 几组写法指向同一处的（端口不同）加在一起
	for i := range otel.APMTopology.CallMinutes {
		m := &otel.APMTopology.CallMinutes[i]
		key, to := aiops.ServiceKey(m.Namespace, m.Service, m.Environment), targetOf(&m.ClientCallKey)
		calling[key] = true
		if c.calls[key] == nil {
			c.calls[key], fresh[key] = map[target]series{}, map[target]bool{}
		} else if fresh[key] == nil {
			fresh[key] = map[target]bool{}
		}
		s := c.calls[key][to]
		if s == nil {
			s = series{}
			c.calls[key][to] = s
		}
		if !fresh[key][to] {
			fresh[key][to] = true
			for _, one := range m.List() {
				delete(s, one.Start) // 同一分钟后来查到的更全，整格换掉
			}
		}
		for _, one := range m.List() {
			had := s[one.Start]
			s[one.Start] = cell{had.count + one.Count, had.errors + one.Errors, had.sumMs + one.SumMs}
		}
	}
	newest := int64(0)
	for i := range otel.APMServices {
		svc := &otel.APMServices[i]
		key := aiops.ServiceKey(svc.Namespace, svc.Name, svc.Environment)
		if !calling[key] || len(svc.Minutes) == 0 {
			continue
		}
		s := c.services[key]
		if s == nil {
			s = series{}
			c.services[key] = s
		}
		for _, m := range svc.Minutes {
			s[m.Start], newest = cell{m.Count, m.Errors, float64(m.SumNs) / 1e6}, max(newest, m.Start)
		}
	}
	c.forget(newest - int64(keepFor/time.Second))
}

func (c *clusterCalls) forget(before int64) {
	old := func(start int64, _ cell) bool { return start < before }
	for key, s := range c.services {
		if maps.DeleteFunc(s, old); len(s) == 0 {
			delete(c.services, key)
		}
	}
	for key, targets := range c.calls {
		for to, s := range targets {
			if maps.DeleteFunc(s, old); len(s) == 0 {
				delete(targets, to)
			}
		}
		if len(targets) == 0 {
			delete(c.calls, key)
		}
	}
}

func targetOf(k *apm.ClientCallKey) target {
	if k.DBSystem != "" {
		return target{aiops.SharedDatabase, k.DBSystem + ":" + k.DBName}
	}
	return target{aiops.SharedExternal, k.PeerHost}
}

// sum [from, to) 里的合计
func (s series) sum(from, to time.Time) (out cell) {
	for start, one := range s {
		if at := time.Unix(start, 0); !at.Before(from) && at.Before(to) {
			out.count, out.errors, out.sumMs = out.count+one.count, out.errors+one.errors, out.sumMs+one.sumMs
		}
	}
	return out
}

func (c cell) meanMs() float64  { return c.sumMs / math.Max(float64(c.count), 1) }
func (c cell) failing() float64 { return float64(c.errors) / math.Max(float64(c.count), 1) }

// span 出事前后各一段
type span struct{ usualFrom, usualTo, from, to time.Time }

func spanOf(since, now time.Time) span {
	since = since.Truncate(time.Minute)
	from := since.Add(time.Minute) // 出事的那一分钟一半好一半坏，两边都不算
	return span{usualFrom: since.Add(-beforeSpan), usualTo: since.Add(-time.Minute), from: from, to: earlier(now.Add(-settles), from.Add(afterSpan))}
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// change 一处在出事前后
type change struct {
	usual, worse cell
}

func (s span) of(one series) change {
	return change{one.sum(s.usualFrom, s.usualTo), one.sum(s.from, s.to)}
}

func (c change) known() bool { return c.usual.count >= usualCalls && c.worse.count >= worseCalls }

func (c change) slower() bool { return c.worse.meanMs() >= slowerTimes*c.usual.meanMs() }

func (c change) fails() bool {
	return c.worse.failing() >= failingShare && c.worse.failing() >= 3*c.usual.failing()
}

// Of 这几个服务（同一个对象的）从 since 起变坏，大半是哪一处带的；看不出、不是为 nil。
// since 用集群的钟；alone 说的是它已经接不了请求，只能看它调的那一处失败没有
func (t *Tracker) Of(clusterID string, services []string, since, now time.Time, alone bool) *aiops.DependencyBlame {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return nil
	}
	s := spanOf(since, now)
	var best *aiops.DependencyBlame
	var most float64
	for _, key := range services {
		own := s.of(c.services[key])
		for _, to := range slices.SortedFunc(maps.Keys(c.calls[key]), func(a, b target) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.name, b.name)) }) {
			dep := s.of(c.calls[key][to])
			if !dep.known() {
				continue
			}
			failing, share := judge(own, dep, alone)
			if share < mostly || share <= most {
				continue
			}
			callers, worse := c.others(key, to, s, failing)
			if callers > 1 && worse <= 1 && !failing {
				continue // 别的调用方调它照旧：慢的是这一个自己的查询
			}
			most = share
			best = &aiops.DependencyBlame{Kind: to.kind, Name: to.name, Failing: failing, Since: since, NowMs: round(dep.worse.meanMs()), UsualMs: round(dep.usual.meanMs()),
				NowErrorPct: round(dep.worse.failing() * 100), UsualErrorPct: round(dep.usual.failing() * 100), Callers: callers, Worse: worse}
			if !alone {
				best.SharePct = int(math.Round(math.Min(share, 1) * 100))
			}
		}
	}
	return best
}

// judge 多出来的有几成是它带的，与它是在出错还是变慢
func judge(own, dep change, alone bool) (failing bool, share float64) {
	if alone || !own.known() {
		if dep.worse.failing() >= onlyFailing && dep.fails() {
			return true, 1
		}
		return false, 0
	}
	perRequest := func(c cell, requests cell, of float64) float64 { return of / math.Max(float64(requests.count), 1) }
	if extra := own.worse.failing() - own.usual.failing(); extra >= failingShare/2 && dep.fails() {
		more := perRequest(dep.worse, own.worse, float64(dep.worse.errors)) - perRequest(dep.usual, own.usual, float64(dep.usual.errors))
		if more >= mostly*extra {
			return true, more / extra
		}
	}
	if extra := own.worse.meanMs() - own.usual.meanMs(); extra > 0 && dep.slower() {
		more := perRequest(dep.worse, own.worse, dep.worse.sumMs) - perRequest(dep.usual, own.usual, dep.usual.sumMs)
		if more >= slowerMs {
			return false, more / extra
		}
	}
	return false, 0
}

// others 看得到几个服务在调它、其中几个这时候也变慢（或失败）了；都含 self
func (c *clusterCalls) others(self string, to target, s span, failing bool) (callers, worse int) {
	for key, targets := range c.calls {
		one := s.of(targets[to])
		if key != self && !one.known() {
			continue
		}
		callers++
		if key == self || failing && one.fails() || !failing && one.worse.meanMs() >= steadyTimes*one.usual.meanMs() {
			worse++
		}
	}
	return callers, worse
}

func round(v float64) float64 { return math.Round(v*10) / 10 }
