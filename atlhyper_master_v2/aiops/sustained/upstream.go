package sustained

import (
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// upstream.go 请求少了是不是有原因：调用它的那些服务、对外入口自己就少了请求或出了问题，刚发布过，挪到了别的服务

const (
	// callsMemory 一个请求平均调用几次，按最近大约这么久的平均记：出事之后这个数会跟着变，要用出事之前的
	callsMemory = time.Hour
	// silentCalls 上游按平时该来这么多个请求、却一个都没有，就算它一个都没有了（不用等十五分钟的合计走完）；
	// 至少 silentFor：Agent 半分钟查一次，各服务送链路也不是同一刻，差几秒说明不了什么
	silentCalls = 10
	silentFor   = 30 * time.Second
	// storedWithin 一个请求从发生到写进库不超过这么久：应用的 SDK 攒 5 秒，采集器再攒 15 秒
	storedWithin = 30 * time.Second
	// arrivesWithin 从发生到查得到：再加上 Agent 半分钟才查一次
	arrivesWithin = storedWithin + 30*time.Second
)

// loss 一个服务请求少了的这一段
type loss struct {
	from, lately time.Time // 从什么时候起、最近一次还少着
	released     bool      // 刚发布过之后少了一部分：从此就这么多，过多久都不算
	explained    time.Time // 最近一次看出是上游带的
	none         bool      // 一个请求都没有
	// left、expected 还剩平时的几成、平时 5 分钟该来几个（sampling.go）
	left, expected float64
}

// noteLoss 记下请求少了没有；不少了满 Hold 才忘
func (t *track) noteLoss(v verdict, now time.Time) {
	switch {
	case v.worse && t.loss == nil:
		from := now
		if !v.since.IsZero() {
			from = v.since
		}
		t.loss = &loss{from: from, lately: now}
	case v.worse:
		t.loss.lately = now
	case v.ok && t.loss != nil && now.Sub(t.loss.lately) >= Hold:
		t.loss = nil
	}
	if v.worse {
		t.loss.none, t.loss.left, t.loss.expected = v.none, v.left, v.expected
	}
}

// lossExplained 请求少了是有原因的，不是这个服务出了问题：它自己的 Pod 都没就绪（另有事件）、它跑着的机器没有声音了（另有事件）、人把它停掉了、少掉的有一半以上是上游带的、
// 挪到了别的服务、刚发布过之后只少了一部分
func (c *clusterTrack) lossExplained(tr *track, v verdict, r Round) bool {
	if r.Around.NoneReady(tr.entity) {
		return true
	}
	if r.Around.Stopped(tr.entity) || r.Around.OnQuietMachine != nil && r.Around.OnQuietMachine(tr.entity) {
		if tr.loss != nil {
			tr.loss.explained = r.At // 再开起来、机器又有声音之后，请求慢慢回来
		}
		return true
	}
	if tr.loss != nil && !v.none && (tr.loss.released || r.Around.NewPods(tr.entity, r.At.Add(-Hold-releasedBefore), r.At)) {
		tr.loss.released = true
		return true
	}
	if c.bySampling(tr) {
		return true
	}
	if c.fromUpstream(tr, r) {
		if tr.loss != nil {
			tr.loss.explained = r.At
		}
		return true
	}
	// 上游刚好：它的请求回来了，再到这里还要一会儿
	return tr.loss != nil && r.At.Sub(tr.loss.explained) < NoRequestFor || c.moved(tr, r.At)
}

// fromUpstream 少掉的请求有一半以上是上游带的。各上游按平时占多少算：占得少的，自己出了事也说明不了什么。
// 上游的请求少了几成，它带的就少几成 —— 再往上哪一层断了，它的请求都跟着少，不用一层层去找
func (c *clusterTrack) fromUpstream(tr *track, r Round) bool {
	before := r.At
	if tr.loss != nil {
		before = tr.loss.from
	}
	usually, _ := c.hours.usualAt(tr.key, r.At, before).before()
	allDay := c.hours.allDay(tr.key, r.At, before)
	lost, services, entry := 0.0, 0.0, false
	for _, call := range r.Around.Calls {
		if call.To != tr.entity || call.From == tr.entity {
			continue
		}
		gone := 0.0
		if r.Around.Troubled(call.From) || r.Around.NoneReady(call.From) {
			gone = 1
		}
		if aiops.ExtractEntityType(call.From) == "ingress" {
			entry = entry || gone > 0
			continue
		}
		key, caller := call.From, c.byEntity(call.From)
		if caller != nil {
			key = caller.key
		}
		its, _ := c.hours.usualAt(key, r.At, before).before()
		per := c.callsPer[[2]string{call.From, call.To}]
		share := 0.0
		if usually > 0 && allDay > 0 { // 各服务一天里忙的时候不同：这个时候占多少、一天里占多少，取大的
			share = min(max(its*per/usually, c.hours.allDay(key, r.At, before)*per/allDay), 1)
		}
		if caller != nil {
			gone = max(gone, caller.missing(its, c.newest))
		} else if its > 0 { // 一小时没有请求，已经不跟着看了
			gone = 1
		}
		if share <= 0 { // 平时来多少不知道：出了事就算
			if gone < 1 {
				continue
			}
			share = 1
		}
		services += share
		lost += share * gone
	}
	if entry { // 算不到哪个服务头上的，是从对外入口来的
		lost += max(1-services, 0)
	}
	left := 0.0
	if usually > 0 {
		left = min(tr.ratePerSecond()/usually, 1)
	}
	if tr.missing(usually, c.newest) == 1 {
		left = 0
	}
	return lost > 0 && lost >= explainsHalf*(1-left)
}

// allDay before 之前的一整天里每秒平均几个请求（读得到的那几个小时）；一个小时都读不到为 0
func (s *hourStore) allDay(key string, now, before time.Time) float64 {
	count, hours := 0.0, 0.0
	for back := 1; back <= 24; back++ {
		if t := s.table(before.UTC().Truncate(time.Hour).Add(-time.Duration(back)*time.Hour), now); t != nil {
			hours++
			if h := t[key]; h != nil {
				count += float64(h.stats.Count)
			}
		}
	}
	if hours == 0 {
		return 0
	}
	return count / hours / 3600
}

// missing 现在的请求比平时（每秒 usually 个）少了几成；newest 各服务里最新一个请求的时刻。
// 一个都没有是拿同一份读数里别的服务比：读数半分钟才换一次，拿现在比，请求多的到了下一次之前都像是停了。
// 都没有新请求时，读数自己的时刻减去 arrivesWithin 之前的都该看得到了
func (t *track) missing(usually float64, newest time.Time) float64 {
	if usually <= 0 || len(t.ring) == 0 {
		return 0
	}
	last, ok := t.ring[len(t.ring)-1].lastRequest()
	if !ok {
		return 1
	}
	if quiet := later(newest, t.ring[len(t.ring)-1].at.Add(-arrivesWithin)).Sub(last) - t.lateBy(t.ring[len(t.ring)-1].at); quiet >= silentFor && usually*quiet.Seconds() >= silentCalls {
		return 1
	}
	return max(1-t.ratePerSecond()/usually, 0)
}

// noteCalls 记下平时一个请求调用几次；两头有一头正出着事、少着请求的不记
func (c *clusterTrack) noteCalls(r Round) {
	calls, weight := r.Around.Calls, min(r.At.Sub(c.callsNoted).Seconds()/callsMemory.Seconds(), 1)
	c.callsNoted = r.At
	bad := map[string]bool{}
	for _, tr := range c.tracks {
		bad[tr.entity] = bad[tr.entity] || tr.loss != nil
	}
	for _, call := range calls {
		pair := [2]string{call.From, call.To}
		if call.PerRequest <= 0 || bad[call.From] || bad[call.To] || r.Around.Troubled(call.From) || r.Around.NoneReady(call.From) {
			continue
		}
		if had, ok := c.callsPer[pair]; ok {
			c.callsPer[pair] = had + (call.PerRequest-had)*weight
		} else {
			c.callsPer[pair] = call.PerRequest
		}
	}
	if len(c.callsPer) > 2*len(calls)+silentCalls { // 早就没有这层调用的不再记
		maps.DeleteFunc(c.callsPer, func(pair [2]string, _ float64) bool {
			return !slices.ContainsFunc(calls, func(call Call) bool { return call.From == pair[0] && call.To == pair[1] })
		})
	}
}
