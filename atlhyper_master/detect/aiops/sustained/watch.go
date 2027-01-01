package sustained

import (
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/spell"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

// watch.go 判成了异常的，按每分钟的数看：真的从哪一分钟坏起，现在还坏不坏，好了的从哪一分钟起好的

const (
	// JoinedWithin 中间好了不到这么久的，算同一次（与风险回落要保持的时间一样）
	JoinedWithin = 5 * time.Minute
	// watchBack 开始看的时候往前找多久
	watchBack = 90 * time.Minute
	mostlyBad = 0.2
)

// measure 一分钟里数什么、平时与坏着的时候各是几成
type measure struct {
	kind      Kind
	good, bad float64
	overMs    float64 // 延迟：比它慢的
	perSecond float64 // 请求少了：平时每秒该来几个；错误日志：每秒几条，good、bad 是它的几倍
}

func (m measure) weigh(one minute) float64 {
	n := float64(one.Count)
	switch m.kind {
	case KindErrors:
		return spell.Share(n, float64(one.Errors), m.good, m.bad)
	case KindRequests:
		return spell.Fewer(n, m.perSecond*one.to.Sub(one.from).Seconds(), m.bad)
	case KindLogs:
		return spell.More(n, m.perSecond*one.to.Sub(one.from).Seconds(), m.bad)
	}
	var sum apm.MinutesTotal
	sum.Add(one.MinuteStats)
	return spell.Share(n, min(sum.SlowerThan(m.overMs), n), m.good, m.bad)
}

// between 坏着的时候至少算几成：平时与现在之间靠近平时的那一头，不低于 least，又要与平时分得开。
// 坏得越厉害取得越高，请求少的好了几分钟就看得出；取到两成为止，剩下百分之几还在坏的照样看得出没好
func between(good, now, least float64) float64 {
	return min(max(min(good+(now-good)/4, mostlyBad), least, 2.5*good), 0.9)
}

func errorMeasure(usual, now float64) measure {
	good := max(usual, 0.002)
	return measure{kind: KindErrors, good: min(good, 0.3), bad: between(min(good, 0.3), now, MinErrorPercent/100.0)}
}

// slowMeasure usual、now 平时与现在比 overMs 慢的占几成
func slowMeasure(overMs, usual, now float64) measure {
	good := min(max(usual, 0.005), 0.3)
	return measure{kind: KindLatency, overMs: overMs, good: good, bad: between(good, now, slowShare/2)}
}

// slowestMeasure P99 过了固定的线：百分之一以上的请求比它慢
func slowestMeasure(usual, now float64) measure {
	good := min(max(usual, 0.001), 0.3)
	return measure{kind: KindLatency, overMs: apm.HighP99LatencyMs, good: good, bad: between(good, now, 0.01)}
}

// moreLogsMeasure 平时、现在每秒几条错误日志；平时一条都没有的按五分钟一条算
func moreLogsMeasure(usual, now float64) measure {
	good := max(usual, 1/recentSpan.Seconds())
	return measure{kind: KindLogs, perSecond: good, good: 1, bad: max((good+(now-good)/4)/good, 2.5)}
}

func fewerMeasure(perSecond float64) measure {
	return measure{kind: KindRequests, perSecond: perSecond, good: 1, bad: aboutHalf}
}

// Look 一种异常按每分钟的数看是什么样
type Look struct {
	// From 真的从哪一刻坏起；To 最近一次坏到哪一刻（还坏着的为看到的最后一刻）
	From, To time.Time
	// Going 现在还坏着；Settled 已经好了，而且肯定
	Going, Settled bool
}

// lookOf 最近的那一次：中间好了不到 JoinedWithin 的接着算。一段都没有时 ok 为假
func lookOf(s spell.Spells) (l Look, ok bool) {
	if len(s.Bad) == 0 {
		return Look{Settled: s.Settled()}, false
	}
	i := len(s.Bad) - 1
	l = Look{From: s.Bad[i].From, To: s.Bad[i].To, Going: s.Going, Settled: s.Settled()}
	for ; i > 0 && s.Bad[i].From.Sub(s.Bad[i-1].To) < JoinedWithin; i-- {
		l.From = s.Bad[i-1].From
	}
	return l, true
}

// watch 看着的一种
type watch struct {
	measure
	since  time.Time // 从什么时候的数看起
	lately time.Time // 最近一次判成异常
	look   Look
}

// watchKey 一个服务的一种：持续变差的四种，与过了固定的线的
type watchKey string

func metricWatch(metric string) watchKey {
	switch {
	case aiops.IsServiceErrorMetric(metric):
		return "errors"
	case metric == aiops.MetricAPMHighP99Latency:
		return "slowest"
	}
	return ""
}

func (c *clusterTrack) watching(t *track, key watchKey, m measure, now time.Time) *watch {
	w := t.watches[key]
	if w == nil {
		w = &watch{measure: m, since: now.Add(-watchBack)}
		look, ok := lookOf(c.spells(t, m, w.since))
		if !ok {
			return nil
		}
		w.look = look
		if t.watches == nil {
			t.watches = map[watchKey]*watch{}
		}
		t.watches[key] = w
	}
	w.lately = now
	return w
}

// review 各种又来了一份数：重看一遍；好了满 forgetAfter、又没再判成异常的不再看
func (t *track) review(c *clusterTrack, r Round) {
	now := r.At
	for key, w := range t.watches {
		if stale := r.ServicesStale; stale && w.kind != KindLogs || r.LogsStale && w.kind == KindLogs {
			continue
		}
		if now.Sub(w.lately) >= forgetAfter && now.Sub(w.look.To) >= forgetAfter {
			delete(t.watches, key)
			continue
		}
		look, ok := lookOf(c.spells(t, w.measure, w.since))
		if !ok { // 坏的那一阵太短，或已经在看得到的几分钟之外：起止照旧，只是现在好了
			look.From, look.To = w.look.From, w.look.To
		}
		w.look = look
	}
}

// Flagged 这个服务的 metric 这一轮判成了异常（value 是当时的值：错误率 0–1，耗时毫秒）：按每分钟的数看着它。
// 旧版 Agent 不带每分钟的数、别的指标时什么都不做
func (t *Tracker) Flagged(clusterID, serviceKey, metric string, value float64, now time.Time) {
	key := metricWatch(metric)
	if t == nil || t.reader == nil || key == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil || c.tracks[serviceKey] == nil || len(c.tracks[serviceKey].minutes) == 0 {
		return
	}
	tr := c.tracks[serviceKey]
	if w := tr.watches[key]; w != nil {
		w.lately = now
		return
	}
	u := c.hours.usualAt(serviceKey, now, now)
	if key == "errors" {
		usual, _ := u.typical(func(h *hourOf) (float64, bool) { return h.errorRate(), h.stats.Count >= minHour })
		if level := c.level(serviceKey, KindErrors); level != nil {
			usual = max(usual, level.value/100)
		}
		c.watching(tr, key, errorMeasure(usual, max(value, tr.minutes.worstShare(now, errorsOf))), now)
		return
	}
	usual, _ := u.typical(func(h *hourOf) (float64, bool) {
		return h.slower(apm.HighP99LatencyMs) / float64(max(h.stats.Count, 1)), h.stats.Count >= minHour
	})
	now5s := tr.minutes.worstShare(now, func(r reading) float64 { return r.slower(apm.HighP99LatencyMs) })
	c.watching(tr, key, slowestMeasure(usual, now5s), now)
}

// LookAt 这个服务的 metric 按每分钟的数看是什么样；没在看着、旧版 Agent 时 ok 为假
func (t *Tracker) LookAt(clusterID, serviceKey, metric string) (l Look, ok bool) {
	if t == nil {
		return l, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil || c.tracks[serviceKey] == nil {
		return l, false
	}
	w := c.tracks[serviceKey].watches[metricWatch(metric)]
	if w == nil {
		return l, false
	}
	return w.look, true
}

// BadSpan 落在这个实体上的各服务，最近一次真的从哪一刻坏到哪一刻（几种一起坏的取最早与最晚）；看不出来时 ok 为假
func (t *Tracker) BadSpan(clusterID, entity string) (l Look, ok bool) {
	if t == nil {
		return l, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil {
		return l, false
	}
	l.Settled = true
	add := func(one Look) {
		if l.From.IsZero() || one.From.Before(l.From) {
			l.From = one.From
		}
		l.To, l.Going, l.Settled, ok = later(l.To, one.To), l.Going || one.Going, l.Settled && one.Settled, true
	}
	for _, tr := range c.tracks {
		if tr.entity != entity {
			continue
		}
		for _, w := range tr.watches {
			add(w.look)
		}
		for _, op := range tr.slow {
			if one, said := op.look(op.at); said {
				add(one)
			}
		}
	}
	return l, ok
}

// byMinutes 持续变差的一种：有每分钟的数时，从哪一分钟坏起、现在还坏不坏、从那以后坏了几个都按它
func (c *clusterTrack) byMinutes(tr *track, key watchKey, e *episode, v *verdict, now time.Time) {
	if !v.ok || v.measure == nil || e == nil && !v.worse {
		return
	}
	line, _ := c.lineOf(tr, v.measure.kind)
	if len(*line) == 0 {
		return
	}
	var w *watch
	if v.worse {
		w = c.watching(tr, key, *v.measure, now)
	} else {
		w = tr.watches[key]
	}
	if w == nil {
		return
	}
	look := w.look
	v.look = &look
	if v.measure.kind == KindErrors {
		if share, ok := tr.failingShare(look, now); ok {
			v.failing = ptr(share * 100)
		}
	}
	if e == nil { // 已经好了的不从头开始算
		v.worse, v.since = v.worse && look.Going, look.From
	}
	v.easing = !look.Going
	switch {
	case look.Settled:
		v.near = true
	case look.Going && !tr.traffic().few: // 坏得不重的，碰巧几分钟没坏不等于好了；请求少的看整个窗口，够长了照旧算
		v.near = false
	}
	if v.counted != nil {
		since, sum := look.From, 0.0
		if e != nil {
			since = e.since
		}
		count, need := v.counted(since, now)
		for _, one := range line.since(since) {
			sum += count(minuteLine{one}.reading(now))
		}
		v.badSum, v.enough = &sum, func(sum float64) bool { return sum >= max(minBad, need*v.grown) }
	}
}
