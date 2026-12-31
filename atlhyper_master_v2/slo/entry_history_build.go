// entry_history_build.go 把存着的各格加进各档窗口、各天、最近几天的 6 小时格。

package slo

import (
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/history"
	slomodel "AtlHyper/model_v3/slo"
)

// siteSum 一份合计：个数相加，耗时分布逐桶相加
type siteSum struct {
	requests, errors, client int64
	latency                  slomodel.Histogram
}

func (s *siteSum) add(h *history.SiteHour) {
	s.requests += h.Requests
	s.errors += h.Errors
	s.client += h.ClientErrors
	if h.Latency != nil {
		s.latency.Add(h.Latency.Bounds, h.Latency.Counts)
	}
}

func (s *siteSum) append(o *siteSum) {
	s.requests += o.requests
	s.errors += o.errors
	s.client += o.client
	s.latency.Append(o.latency)
}

// percentiles 分位数（毫秒）；入口没给分布时都是 0
func (s *siteSum) percentiles(qs ...float64) []float64 {
	out := make([]float64, len(qs))
	bounds, counts := s.latency.Merged()
	if len(bounds) == 0 {
		return out
	}
	for i, q := range qs {
		out[i] = slomodel.HistogramPercentile(bounds, counts, q)
	}
	return out
}

// ingress 与 Agent 给的同一个样子；held 是有数的有多久（每秒几个按它平均）。平均延迟没存，不给
func (s *siteSum) ingress(backend, name string, held time.Duration) slomodel.IngressSLO {
	bounds, counts := s.latency.Merged()
	p := s.percentiles(0.50, 0.90, 0.95, 0.99)
	return slomodel.IngressSLO{
		ServiceKey: backend, DisplayName: name,
		RPS:         apm.RoundRPS(float64(s.requests) / held.Seconds()),
		SuccessRate: apm.RoundTo(float64(s.requests-s.errors)/float64(s.requests)*100, 2),
		ErrorRate:   apm.RoundTo(float64(s.errors)/float64(s.requests)*100, 2),
		P50Ms:       p[0], P90Ms: p[1], P95Ms: p[2], P99Ms: p[3],
		StatusCodes: s.statusCodes(), TotalRequests: s.requests, TotalErrors: s.errors,
		LatencyBuckets: (&history.SiteLatency{Bounds: bounds, Counts: counts}).Buckets(),
		LatencyCoarse:  s.latency.Coarse(),
	}
}

// statusCodes 只存了 4xx 与 5xx 各几个，其余的合在一起
func (s *siteSum) statusCodes() (out []slomodel.StatusCodeCount) {
	for _, c := range []slomodel.StatusCodeCount{{Code: slomodel.StatusClassRest, Count: s.requests - s.client - s.errors}, {Code: "4xx", Count: s.client}, {Code: "5xx", Count: s.errors}} {
		if c.Count > 0 {
			out = append(out, c)
		}
	}
	return out
}

func (s *siteSum) point(at int64, backend string, held time.Duration) slomodel.SLOHistoryPoint {
	p := s.percentiles(0.95, 0.99)
	return slomodel.SLOHistoryPoint{
		Timestamp: time.Unix(at, 0).UTC(), ServiceKey: backend,
		Availability: apm.RoundTo(float64(s.requests-s.errors)/float64(s.requests)*100, 4),
		ErrorRate:    apm.RoundTo(float64(s.errors)/float64(s.requests)*100, 4),
		RPS:          apm.RoundRPS(float64(s.requests) / held.Seconds()),
		P95Ms:        p[0], P99Ms: p[1],
		TotalRequests: s.requests, TotalErrors: s.errors, ClientErrors: s.client,
	}
}

// slotSums 按格分的合计，格的开头（Unix 秒）→ 那一格
type slotSums map[int64]*siteSum

func (m slotSums) add(at int64, h *history.SiteHour) {
	if m[at] == nil {
		m[at] = &siteSum{}
	}
	m[at].add(h)
}

// points 有请求的各格，从早到晚；hours 是各格有几个小时有数
func (m slotSums) points(backend string, hours map[int64]int) []slomodel.SLOHistoryPoint {
	out := make([]slomodel.SLOHistoryPoint, 0, len(m))
	for at, sum := range m {
		if sum.requests > 0 {
			out = append(out, sum.point(at, backend, hoursLong(max(hours[at], 1))))
		}
	}
	slices.SortFunc(out, func(a, b slomodel.SLOHistoryPoint) int { return a.Timestamp.Compare(b.Timestamp) })
	return out
}

// entryBuild 正在加的一份
type entryBuild struct {
	sums        *entrySums
	daily, fine slotSums
	windows     map[string]slotSums
}

type entryBuilder struct {
	history     *EntryHistory
	byKey       map[string]*entryBuild
	fineHours   map[int64]int
	windowHours map[string]map[int64]int
}

func (b *entryBuilder) entry(h *history.SiteHour, at int64) *entryBuild {
	key := h.Backend + "\x00" + strings.Join(h.Hosts, "\x00")
	e := b.byKey[key]
	if e == nil {
		e = &entryBuild{sums: &entrySums{backend: h.Backend, hosts: h.Hosts, first: at, windows: map[string]*windowSums{}},
			daily: slotSums{}, fine: slotSums{}, windows: map[string]slotSums{}}
		b.byKey[key] = e
	}
	e.sums.first = min(e.sums.first, at)
	return e
}

func (e *entryBuild) window(w string) *windowSums {
	if e.sums.windows[w] == nil {
		e.sums.windows[w], e.windows[w] = &windowSums{}, slotSums{}
	}
	return e.sums.windows[w]
}

// addDay 按天的只进曲线与最长一档的上一段
func (b *entryBuilder) addDay(c EntryCell) {
	b.history.days[c.At] += c.Hours
	longest := slomodel.LongWindows[len(slomodel.LongWindows)-1]
	b.history.spans[longest].previous += c.Hours
	for i := range c.Sites {
		e := b.entry(&c.Sites[i], c.At)
		e.daily.add(c.At, &c.Sites[i])
		e.window(longest).previous.add(&c.Sites[i])
	}
}

func (b *entryBuilder) addHour(c EntryCell) {
	at := time.Unix(c.At, 0).UTC()
	day, slot := at.Truncate(oneDay).Unix(), at.Truncate(fineStep).Unix()
	fine := !at.Before(b.history.fineFrom())
	b.history.days[day] += c.Hours
	if fine {
		b.fineHours[slot] += c.Hours
	}
	for w, span := range b.history.spans {
		b.countHour(w, span, c, day)
	}
	for i := range c.Sites {
		h := &c.Sites[i]
		e := b.entry(h, c.At)
		e.daily.add(day, h)
		if fine {
			e.fine.add(slot, h)
		}
		for w, span := range b.history.spans {
			switch {
			case !at.Before(span.from):
				e.window(w).current.add(h)
				e.windows[w].add(day, h)
			case b.inPrevious(w, span, at):
				e.window(w).previous.add(h)
			}
		}
	}
}

// inPrevious 这个小时在不在上一段里。最长一档的上一段由按天的合（见 addDay）
func (b *entryBuilder) inPrevious(w string, span *heldSpan, at time.Time) bool {
	return w != slomodel.LongWindows[len(slomodel.LongWindows)-1] && !at.Before(span.from.Add(-slomodel.WindowDuration(w)))
}

func (b *entryBuilder) countHour(w string, span *heldSpan, c EntryCell, day int64) {
	at := time.Unix(c.At, 0)
	switch {
	case !at.Before(span.from):
		if span.hours == 0 || c.At < span.first {
			span.first = c.At
		}
		span.hours, span.last = span.hours+c.Hours, max(span.last, c.At)
		if b.windowHours[w] == nil {
			b.windowHours[w] = map[int64]int{}
		}
		b.windowHours[w][day] += c.Hours
	case b.inPrevious(w, span, at):
		span.previous += c.Hours
	}
}

func (b *entryBuilder) finish() {
	for _, e := range b.byKey {
		e.sums.daily = e.daily.points(e.sums.backend, b.history.days)
		e.sums.fine = e.fine.points(e.sums.backend, b.fineHours)
		for w, slots := range e.windows {
			e.sums.windows[w].points = slots.points(e.sums.backend, b.windowHours[w])
		}
		b.history.entries = append(b.history.entries, e.sums)
	}
	slices.SortFunc(b.history.entries, func(a, c *entrySums) int {
		return strings.Compare(a.backend+"\x00"+strings.Join(a.hosts, "\x00"), c.backend+"\x00"+strings.Join(c.hosts, "\x00"))
	})
}
