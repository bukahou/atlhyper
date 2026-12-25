package sustained

import (
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// Round 一份快照里要看的
type Round struct {
	ClusterID string
	At        time.Time
	// Shift 集群自己写的时刻加上它是主控的（两边的时钟不一样时；clockdiff.Shift）
	Shift time.Duration
	OTel  *cluster.OTelSnapshot
	// ServicesStale / LogsStale 这一路是沿用上一份的，或监控数据断着：不收、不判，原来在变差的保持原样
	ServicesStale, LogsStale bool
	// Around 服务之间与 K8s 那一侧的情况
	Around Around
}

// Finding 一个服务的一种持续变差
type Finding struct {
	Service string // 服务键
	Entity  string // 实体键
	Kind    Kind
	Risk    float64
	Since   time.Time
	// Held 这一轮没有新证据：判不了（没有新数据），或在好转（没有新的坏的进来）
	Held   bool
	Usual  aiops.WorseThanUsual
	Reason string // 原因码（aiops.Reason*）
	Detail string
	// ModelDetail 交给模型的：同样的数，写明怎么比的
	ModelDetail string
	P99Ms       float64 // 现在的 P99（毫秒）
}

// Tracker 各集群各服务的变差；只在内存里，主控重启后进行中的由 Resume 放回来
type Tracker struct {
	mu       sync.Mutex
	reader   aiops.ServiceHourReader
	clusters map[string]*clusterTrack
}

type clusterTrack struct {
	hours  *hourStore
	tracks map[string]*track
	// arrivingSince 链路数据从什么时候起一直在往里来；现在没在来为零
	arrivingSince time.Time
	newest        time.Time // 这一份里各服务最新一个请求的时刻
	// usual 没有在变差的服务平时的样子（按哪个整点算的）；没有哪一段不能当平时的，四种共用一份（kind 为 kindCount）
	usual map[kindOfService]*episode
	// over 过了固定的线、过得不像平时的：对象 → 从什么时候起（usually.go）
	over map[string]*overLine
	// callsPer 平时一个请求调用几次：[调用方, 被调用方]（upstream.go）
	callsPer   map[[2]string]float64
	callsNoted time.Time
	resumed    []resumed
	// operations 这一份快照里各服务的各接口（mix.go）
	operations map[string][]*apm.OperationStats
	// accepted 主控重启前人认下的，还没接回服务上；bad 认下之后又自己好了的，差着的那几段：不当平时；
	// ended 自己不算数了、还没取走的（accepted.go）
	accepted []aiops.NewUsual
	bad      map[kindOfService][]span
	ended    []Ended
}

type resumed struct {
	entity string
	kind   Kind
	since  time.Time
}

// NewTracker reader 为 nil 时什么都不判
func NewTracker(reader aiops.ServiceHourReader) *Tracker {
	return &Tracker{reader: reader, clusters: map[string]*clusterTrack{}}
}

func (t *Tracker) cluster(id string) *clusterTrack {
	c := t.clusters[id]
	if c == nil {
		c = &clusterTrack{hours: newHourStore(id, t.reader), tracks: map[string]*track{}, usual: map[kindOfService]*episode{}, over: map[string]*overLine{}, callsPer: map[[2]string]float64{},
			bad: map[kindOfService][]span{}}
		t.clusters[id] = c
	}
	return c
}

// Resume 主控启动时放回还在进行的一起事件里的一种：从 since 起变差、还没好。之后照样和那之前的平时比
func (t *Tracker) Resume(clusterID, entity, metric string, since time.Time) {
	if t == nil || t.reader == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.cluster(clusterID)
	c.resumeOver(entity, metric, since)
	kind, ok := kindOf(metric)
	if !ok {
		return
	}
	c.resumed = append(c.resumed, resumed{entity, kind, since})
}

// Observe 收下一份快照，给出现在在持续变差的
func (t *Tracker) Observe(r Round) []Finding {
	if t == nil || t.reader == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.cluster(r.ClusterID)
	if r.OTel != nil {
		c.collect(r)
	}
	c.watchArriving(r)
	if r.OTel == nil || r.ServicesStale {
		c.hold()
	} else {
		c.judge(r)
	}
	return c.findings()
}

// collect 收下各服务这一份的合计；这一份里没有的服务 = 15 分钟里没有请求
func (c *clusterTrack) collect(r Round) {
	entity := r.Around.EntityOf
	seen := map[string]bool{}
	c.hours.operations.nextRound(r.At)
	if !r.ServicesStale {
		c.noteOperations(r.OTel)
		c.newest = time.Time{}
		for i := range r.OTel.APMServices {
			row := &r.OTel.APMServices[i]
			one := readingOf(row, r.At, r.Shift)
			if at, ok := one.lastRequest(); ok {
				c.newest = later(c.newest, at)
			}
			key := aiops.ServiceKey(row.Namespace, row.Name, row.Environment)
			c.track(key, entity(key)).ring.push(one)
			seen[key] = true
		}
		for key, tr := range c.tracks {
			if !seen[key] && len(tr.ring) > 0 {
				tr.ring.push(reading{at: r.At})
			}
		}
	}
	if !r.LogsStale && r.OTel.LogsSummary != nil && r.OTel.LogsSummary.ServiceErrors != nil {
		names := aiops.ServiceKeyIndexOf(r.OTel)
		for _, tr := range c.tracks {
			tr.logs, tr.logsAt = 0, r.At
		}
		for _, e := range r.OTel.LogsSummary.ServiceErrors {
			key := names.ResolveReported(e.Namespace, e.Service, e.Environment).Key()
			if tr := c.track(key, entity(key)); tr != nil {
				tr.logs, tr.logsAt = float64(e.Count), r.At
			}
		}
		for _, tr := range c.tracks {
			tr.logsLately.Push(r.At, tr.logs)
		}
	}
	c.adopt()
	for key, tr := range c.tracks { // 一小时没有请求、没有错误日志，也没有在变差的：忘掉
		if !tr.active() && tr.loss == nil && tr.logs == 0 && tr.ring.empty() {
			delete(c.tracks, key)
			maps.DeleteFunc(c.usual, func(of kindOfService, _ *episode) bool { return of.key == key })
		}
	}
	c.hours.forget(r.At, c.begun())
	maps.DeleteFunc(c.bad, func(_ kindOfService, spans []span) bool {
		return !slices.ContainsFunc(spans, func(s span) bool { return r.At.Sub(s.to) < (CompareDays+1)*24*time.Hour })
	})
}

func (c *clusterTrack) track(key, entity string) *track {
	tr := c.tracks[key]
	if tr == nil {
		tr = &track{key: key}
		c.tracks[key] = tr
	}
	tr.entity = entity
	return tr
}

// adopt 重启前就在变差的，放回它的服务上；服务已经没有请求了的按实体键建一个
func (c *clusterTrack) adopt() {
	c.adoptAccepted()
	for _, one := range c.resumed {
		var tr *track
		for _, candidate := range c.tracks {
			if candidate.entity == one.entity && (tr == nil || candidate.key < tr.key) {
				tr = candidate
			}
		}
		if tr == nil {
			tr = c.track(one.entity, one.entity)
		}
		tr.put(one.kind, &episode{since: one.since, lastWorse: one.since, confirmed: true, held: true, told: true})
	}
	c.resumed = nil
}

func (t *track) active() bool {
	return slices.ContainsFunc(t.kinds[:], func(e *episode) bool { return e != nil })
}

// empty 看得到的这一小时里一个请求都没有
func (r ring) empty() bool {
	return !slices.ContainsFunc(r, func(one reading) bool { return one.n > 0 })
}

// hold 这一轮判不了：都保持原样
func (c *clusterTrack) hold() {
	for _, tr := range c.tracks {
		tr.each(func(e *episode) { e.held = true })
	}
}

// usualOf 这个服务平时的样子：在变差的只用变差之前的；一个整点算一次
func (c *clusterTrack) usualOf(of kindOfService, e *episode, now time.Time) *usual {
	before, bad := now, c.bad[of]
	if e == nil {
		if len(bad) == 0 {
			of.kind = kindCount
		}
		if e = c.usual[of]; e == nil {
			e = &episode{}
			c.usual[of] = e
		}
	} else {
		before = e.since
	}
	// 上一个小时过去十来分钟才备好：一小时里分四段各算一次，备好了就用得上
	if slot := now.Unix() / 900; e.usual == nil || e.usualFor != slot {
		e.usual, e.usualFor = c.hours.usualAt(of.key, now, before, bad...), slot
	}
	return e.usual
}

// judge 各服务各种判一遍
func (c *clusterTrack) judge(r Round) {
	for _, key := range slices.Sorted(maps.Keys(c.tracks)) { // 请求少了是不是上游带的，要看上游这一轮判出来没有
		tr := c.tracks[key]
		if len(tr.ring) == 0 {
			tr.ring.push(reading{at: r.At}) // 只有日志的
		}
		last := tr.ring[len(tr.ring)-1]
		now := tr.traffic()
		for kind := range kindCount {
			if last.at.Before(r.At) && kind != KindLogs {
				continue // 与上一份是同一次查询的
			}
			tr.kinds[kind] = c.follow(tr, kind, tr.kinds[kind], nil, now, r)
		}
	}
	c.explain(r)
	c.noteCalls(r)
}

// findings 现在要报的，按实体与种类排好
func (c *clusterTrack) findings() []Finding {
	var out []Finding
	for _, tr := range c.tracks {
		for kind, e := range tr.kinds {
			if e = e.open(); e == nil || !e.confirmed || e.quiet || e.explained {
				continue
			}
			e.told = true
			out = append(out, tr.finding(Kind(kind), e))
		}
	}
	slices.SortFunc(out, compareFindings)
	raiseTogether(out)
	return out
}

// finding 一段写成要报的样子
func (t *track) finding(kind Kind, e *episode) Finding {
	f := Finding{Service: t.key, Entity: t.entity, Kind: kind, Since: e.since, Held: e.held || e.easing, Risk: riskFloor, Usual: e.last.usual}
	if len(t.ring) > 0 {
		f.P99Ms = t.ring[len(t.ring)-1].p99
	}
	if e.last.ok {
		f.Risk = min(riskTop, riskFloor+(riskTop-riskFloor)*max(e.last.times-1, 0)/3)
	}
	f.Usual.Unit, f.Usual.Since = unitOfKind[kind], e.since // 重启后还没重新判过的没有数，只说从什么时候起
	if kind == KindErrors && f.Usual.Now != nil && *f.Usual.Now >= ManyErrorsPercent {
		f.Risk = riskHigh
	}
	describe(&f)
	return f
}
