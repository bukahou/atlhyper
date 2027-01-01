package sustained

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// accepted.go 人把一段变差认作了新的平时：那一段接着看（自己回没回到原来、被它带差的那些还要靠它说明），但不再报；
// 比认下的还差很多的另起一段（episode.beyond），照样报。那一段也被认下的，再往上叠一层

const (
	// AcceptedTimes 错误率、错误日志到了认下的水平的这么多倍，才算又差了（与延迟一样）。
	// 和平时比要五倍，是因为平时常常接近零；认下的水平不会
	AcceptedTimes = LatencyTimes
	// acceptedMinMore 认下的错误率已经很高时，至少还要再高这么多（0–1）
	acceptedMinMore = 0.1
)

// acceptedLevel 认下的水平
type acceptedLevel struct {
	id    int64
	at    time.Time
	value float64 // 单位同 aiops.WorseThanUsual.Now
	p99   float64 // 延迟：那时候的 P99（毫秒）
}

// AcceptedErrorLine 错误率（0–1）平时就有 high 时，到多少算又差了
func AcceptedErrorLine(high float64) float64 {
	return min(AcceptedTimes*high, max((1+high)/2, high+acceptedMinMore))
}

// kindOfService 一个服务的一种；operation 只说它的一个接口（slow_operation.go），空 = 整个服务
type kindOfService struct {
	key       string
	kind      Kind
	operation string
}

// span 一段时间
type span struct{ from, to time.Time }

// covers 这个整点小时有一部分在这一段里
func (s span) covers(hour time.Time) bool {
	return hour.Before(s.to) && hour.Add(time.Hour).After(s.from)
}

// Ended 认下的一项自己不算数了
type Ended struct {
	ID     int64
	Reason string // aiops.NewUsualReturned / NewUsualExpired
	At     time.Time
}

// open 没被认下的那一段：最里面的一层；没有为 nil
func (e *episode) open() *episode {
	for e != nil && e.accepted != nil {
		e = e.beyond
	}
	return e
}

// top 认下的最高的那一层；没认过为 nil
func (e *episode) top() (level *acceptedLevel) {
	for ; e != nil && e.accepted != nil; e = e.beyond {
		level = e.accepted
	}
	return level
}

// level 一个服务的一种认下的水平；没认过为 nil
func (c *clusterTrack) level(serviceKey string, kind Kind) *acceptedLevel {
	if tr := c.tracks[serviceKey]; tr != nil {
		return tr.kinds[kind].top()
	}
	return nil
}

// acceptedP99 人认下的延迟里最高的 P99（整个服务的与各接口的都算）；没认过为 0
func (c *clusterTrack) acceptedP99(serviceKey string) (p99 float64) {
	if level := c.level(serviceKey, KindLatency); level != nil {
		p99 = level.p99
	}
	if tr := c.tracks[serviceKey]; tr != nil {
		for _, op := range tr.slow {
			if level := op.episode.top(); level != nil {
				p99 = max(p99, level.p99)
			}
		}
	}
	return p99
}

// put 把这一段接到最里面的空位上；已经有没认下的一段时不动
func (e *episode) put(slot **episode) {
	for *slot != nil && (*slot).accepted != nil {
		slot = &(*slot).beyond
	}
	if *slot == nil {
		*slot = e
	}
}

// each 逐段走一遍（含一层层叠着的）
func (t *track) each(fn func(e *episode)) {
	for _, e := range t.kinds {
		for ; e != nil; e = e.beyond {
			fn(e)
		}
	}
	for _, op := range t.slow {
		for e := op.episode; e != nil; e = e.beyond {
			fn(e)
		}
	}
}

// follow 一个服务的一种走一步
func (c *clusterTrack) follow(tr *track, kind Kind, e *episode, now recentTraffic, r Round) *episode {
	return c.layers(kindOfService{key: tr.key, kind: kind}, e, nil, r.At,
		func(e *episode, above *acceptedLevel) verdict { return c.judgeKind(tr, kind, e, above, now, r) },
		func(e *episode) bool {
			return kind == KindRequests && e.accepted.value == 0 && tr.requestedSince(e.accepted.at)
		})
}

// layers 一段变差与人认下的各层走一步。judge 判一层：above 是人认下的水平（在它上面另看的那一段），nil = 和平时比；
// back 另说一段是不是已经回到了原来，nil = 只看它自己好没好
func (c *clusterTrack) layers(of kindOfService, e *episode, above *acceptedLevel, now time.Time, judge func(e *episode, above *acceptedLevel) verdict, back func(e *episode) bool) *episode {
	if e != nil && e.accepted != nil && now.Sub(e.accepted.at) >= aiops.NewUsualLasts {
		c.ended = append(c.ended, Ended{ID: e.accepted.id, Reason: aiops.NewUsualExpired, At: now})
		c.forgetExplained()
		return c.layers(of, e.beyond, above, now, judge, back)
	}
	next := e.step(judge(e, above), now)
	if e == nil || e.accepted == nil {
		return next
	}
	if next == nil || back != nil && back(e) {
		c.returned(of, e, now)
		return nil
	}
	next.beyond = c.layers(of, e.beyond, e.accepted, now, judge, back)
	return next
}

// judgeKind 一个服务的一种这一刻怎么样；above 见 layers
func (c *clusterTrack) judgeKind(tr *track, kind Kind, e *episode, above *acceptedLevel, now recentTraffic, r Round) verdict {
	u := c.usualOf(kindOfService{key: tr.key, kind: kind}, e, r.At)
	var v verdict
	switch kind {
	case KindErrors:
		v = tr.judgeErrors(u, now, above)
	case KindLatency:
		v = tr.judgeLatency(u, now, above)
		if above == nil && v.ok {
			tr.pace = pace{v.line, v.grown}
		}
	case KindLogs:
		v = tr.judgeLogs(u, now, r.At, above)
	case KindRequests:
		v = tr.judgeRequests(u, now, r.At, &c.arrival, above)
		if above == nil {
			tr.noteLoss(v, r.At)
			if tr.canTell = v.ok && !v.idle; tr.canTell {
				c.judged++
			}
		}
		if v.worse && e == nil && c.lossExplained(tr, v, r) {
			v = verdict{}
		}
	}
	if v.worse && (kind == KindErrors || kind == KindLatency) {
		c.blameMix(tr, kind, e, &v, r.At)
	}
	if kind == KindLogs {
		tr.mixLogs = 0
		if v.worse {
			tr.mixLogs = c.logsByMix(tr, u, e, now, r.At)
			if t := tr.logs - tr.mixLogs; tr.mixLogs > 0 && t < v.line {
				v.worse, v.near, v.byMix = false, true, true
			}
		}
	}
	c.byMinutes(tr, watchKey(kind.Metric()), e, &v, r.At)
	if e != nil && v.worse && !v.easing { // 请求少的，每分钟的数一时说不清好没好，前后几份合计看得出在好转的也算
		v.easing = v.bad != nil && tr.ring.easing(v.bad) || kind == KindLogs && tr.logsLately.Easing()
	}
	if e != nil && v.ok && !v.byMix && v.usual.Operation == nil {
		v.usual.Operation = c.stillBlamed(tr, kind, e.last.usual.Operation)
	}
	return v
}

// requestedSince at 之后来过请求
func (t *track) requestedSince(at time.Time) bool {
	last := t.ring[len(t.ring)-1]
	if last.latest > 0 {
		return last.latest > at.UnixNano()
	}
	return last.n > 0 && last.at.Sub(at) > readingKeep/4 // 旧版 Agent 不带最新一个请求的时刻：等认之前的都出了窗口
}

// returned 自己回到了原来的水平：认下的（连同叠在上面的）都不算数了，差着的那一段也不当平时
func (c *clusterTrack) returned(of kindOfService, e *episode, now time.Time) {
	c.bad[of] = append(c.bad[of], span{e.since, now})
	for ; e != nil && e.accepted != nil; e = e.beyond {
		c.ended = append(c.ended, Ended{ID: e.accepted.id, Reason: aiops.NewUsualReturned, At: now})
	}
}

// forgetExplained 认下的到期、不再看着它了：当初说是它带的那些也一起放下，按现在的平时重新看（前几天已经都是新的水平）
func (c *clusterTrack) forgetExplained() {
	for _, tr := range c.tracks {
		for kind, e := range tr.kinds {
			if e != nil && e.explained && e.accepted == nil {
				tr.kinds[kind] = nil
			}
		}
		for _, op := range tr.slow {
			if e := op.episode; e != nil && e.explained && e.accepted == nil {
				op.episode = nil
			}
		}
	}
}
