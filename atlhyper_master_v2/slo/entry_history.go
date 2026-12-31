// entry_history.go 更长的两档窗口（30 天、90 天）：由存着的各小时、各天合成与 Agent 预先算好的几档同一个样子的数据，
// 达标、错误预算、曲线、覆盖照旧走同一套算法。只算，不读库。

package slo

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"AtlHyper/model_v3/history"
	slomodel "AtlHyper/model_v3/slo"
)

const (
	oneDay = 24 * time.Hour
	// FullSpanSlack 更长的两档差多少以内仍算满：最近一两个小时还没存下，按天说的也不差这一天
	FullSpanSlack = oneDay
	// fineSpan 最近这么久另按 fineStep 分格：看 7 天以内的预算曲线时用
	fineSpan = 8 * oneDay
	fineStep = 6 * time.Hour
)

// EntryCell 存着的一格（一小时或一天）里各后端从入口收到的请求；只放有数的格，Hours 是其中几个小时有数
type EntryCell struct {
	At    int64 // 这一格的开头（Unix 秒）
	Hours int
	Sites []history.SiteHour
}

// EntryHistoryRange 合到 to 为止要读哪一段：[hoursFrom, to) 按小时，[daysFrom, hoursFrom) 按天（90 天那一档的上一段与曲线的开头）
func EntryHistoryRange(to time.Time) (hoursFrom, daysFrom time.Time) {
	longest := slomodel.WindowDuration(slomodel.LongWindows[len(slomodel.LongWindows)-1])
	hoursFrom = to.Add(-longest).UTC().Truncate(oneDay)
	return hoursFrom, hoursFrom.Add(-longest)
}

// EntryHistory 一个集群的入口到 to 为止合出来的；建好之后只读，可以同时用
type EntryHistory struct {
	to      time.Time
	spans   map[string]*heldSpan // 窗口 → 有数的有多久
	days    map[int64]int        // 哪天（0 点 UTC）有几个小时有数
	entries []*entrySums
}

// heldSpan 一档窗口与它的上一段各有几个小时有数，这一档里最早与最晚的那个小时
type heldSpan struct {
	from            time.Time
	hours, previous int
	first, last     int64
}

// entrySums 一个后端、那时候转到它的一组域名
type entrySums struct {
	backend     string
	hosts       []string
	first       int64 // 最早从哪一格起有请求
	windows     map[string]*windowSums
	daily, fine []slomodel.SLOHistoryPoint
}

type windowSums struct {
	current, previous siteSum
	points            []slomodel.SLOHistoryPoint
}

// NewEntryHistory hours 与 days 见 EntryHistoryRange
func NewEntryHistory(to time.Time, hours, days []EntryCell) *EntryHistory {
	h := &EntryHistory{to: to.UTC(), spans: map[string]*heldSpan{}, days: map[int64]int{}}
	for _, w := range slomodel.LongWindows {
		h.spans[w] = &heldSpan{from: h.to.Add(-slomodel.WindowDuration(w))}
	}
	b := entryBuilder{history: h, byKey: map[string]*entryBuild{}, fineHours: map[int64]int{}, windowHours: map[string]map[int64]int{}}
	for _, c := range days {
		b.addDay(c)
	}
	for _, c := range hours {
		b.addHour(c)
	}
	b.finish()
	return h
}

// HasDay 这一天（0 点 UTC）有没有数：装上之前、主控停过又过期了的没有，⛔ 不当成没有请求
func (h *EntryHistory) HasDay(day time.Time) bool { return h.days[day.Unix()] > 0 }

// Entry 一个入口：域名、现在的后端。Elsewhere 是同一个域名列在别的行里的后端（没有路由映射时一个后端一行），不当成换掉的
type Entry struct {
	Host      string
	Backends  []string
	Elsewhere []string
}

// HeldIn 一档窗口里有数的有多久，从哪一刻开始；一个小时都没有时 from 为 nil
func (h *EntryHistory) HeldIn(window string) (held time.Duration, from *time.Time) {
	span := h.spans[window]
	if span == nil || span.hours == 0 {
		return 0, nil
	}
	first := time.Unix(span.first, 0).UTC()
	return hoursLong(span.hours), &first
}

// Window 一个入口看到的一档：现在的后端各一份，见 assign。上一段不够长时不给
func (h *EntryHistory) Window(window string, entry Entry) *slomodel.SLOWindowData {
	span := h.spans[window]
	if span == nil {
		return nil
	}
	held, from := h.HeldIn(window)
	out := &slomodel.SLOWindowData{Current: []slomodel.IngressSLO{}, Coverage: &slomodel.SLOWindowCoverage{IdleBackends: []string{}, Held: held, FirstAt: from}}
	if from != nil {
		last := time.Unix(span.last, 0).UTC().Add(time.Hour)
		out.Coverage.LastAt = &last
	}
	withPrevious := hoursLong(span.previous) >= slomodel.WindowDuration(window)-FullSpanSlack
	for _, own := range h.assign(entry) {
		name := own.backend
		if slices.Contains(entry.Backends, own.backend) {
			name = entry.Host
		}
		var current, previous siteSum
		for _, e := range own.entries {
			w := e.windows[window]
			if w == nil {
				continue
			}
			current.append(&w.current)
			previous.append(&w.previous)
			out.History = append(out.History, renamed(w.points, own.backend)...)
		}
		if current.requests > 0 {
			out.Current = append(out.Current, current.ingress(own.backend, name, held))
		}
		if withPrevious && previous.requests > 0 {
			out.Previous = append(out.Previous, previous.ingress(own.backend, name, hoursLong(span.previous)))
		}
	}
	return out
}

// Curve 一个入口的错误预算曲线要的各格：看长窗口时一天一格；看 7 天以内时最近几天 6 小时一格，更早的（只为往回看一个目标窗口）仍是一天一格
func (h *EntryHistory) Curve(entry Entry, view string) []slomodel.SLOHistoryPoint {
	var out []slomodel.SLOHistoryPoint
	for _, own := range h.assign(entry) {
		if !slices.Contains(entry.Backends, own.backend) {
			continue
		}
		for _, e := range own.entries {
			daily := e.daily
			if !slomodel.IsLongWindow(view) {
				fineFrom := h.fineFrom()
				daily = daily[:sortedBefore(daily, fineFrom)]
				out = append(out, renamed(e.fine, own.backend)...)
			}
			out = append(out, renamed(daily, own.backend)...)
		}
	}
	slices.SortFunc(out, func(a, b slomodel.SLOHistoryPoint) int {
		return cmp.Or(a.Timestamp.Compare(b.Timestamp), strings.Compare(a.ServiceKey, b.ServiceKey))
	})
	return out
}

func (h *EntryHistory) fineFrom() time.Time { return h.to.Add(-fineSpan).Truncate(oneDay) }

func sortedBefore(points []slomodel.SLOHistoryPoint, at time.Time) int {
	n, _ := slices.BinarySearchFunc(points, at, func(p slomodel.SLOHistoryPoint, at time.Time) int { return p.Timestamp.Compare(at) })
	return n
}

func renamed(points []slomodel.SLOHistoryPoint, backend string) []slomodel.SLOHistoryPoint {
	out := slices.Clone(points)
	for i := range out {
		out[i].ServiceKey = backend
	}
	return out
}

// ownEntries 算在一个后端名下的几份
type ownEntries struct {
	backend string
	entries []*entrySums
}

// assign 哪几份算这个入口的、算在哪个后端名下，按后端排。
//   - 那时候这个域名转到的后端：现在还是它的后端就算自己的；换掉了的算在接手它的后端名下（successorOf）
//   - 那时候没有域名转到的后端（没记下域名）：按现在的路由认；也不是现在的后端的照样列出来，页面写有几个归不到域名
//   - 那时候只转别的域名的：不是这个域名的
func (h *EntryHistory) assign(entry Entry) []ownEntries {
	own := map[string][]*entrySums{}
	var former []*entrySums
	for _, e := range h.entries {
		mine := slices.Contains(e.hosts, entry.Host)
		switch {
		case mine && slices.Contains(entry.Elsewhere, e.backend):
		case mine && !slices.Contains(entry.Backends, e.backend):
			former = append(former, e)
		case mine, len(e.hosts) == 0, e.backend == entry.Host:
			own[e.backend] = append(own[e.backend], e)
		}
	}
	if len(former) > 0 && len(entry.Backends) > 0 {
		heir := successorOf(entry.Backends, own)
		own[heir] = append(own[heir], former...)
	}
	out := make([]ownEntries, 0, len(own))
	for backend, entries := range own {
		out = append(out, ownEntries{backend, entries})
	}
	slices.SortFunc(out, func(a, b ownEntries) int { return strings.Compare(a.backend, b.backend) })
	return out
}

// successorOf 几个后端里最晚才开始有请求的那个（还没有的最晚）：换掉的那个是它接手的
func successorOf(backends []string, own map[string][]*entrySums) string {
	heir, latest := "", int64(-1)
	for _, b := range slices.Sorted(slices.Values(backends)) {
		first := int64(math.MaxInt64)
		for _, e := range own[b] {
			first = min(first, e.first)
		}
		if first > latest {
			heir, latest = b, first
		}
	}
	return heir
}

func hoursLong(n int) time.Duration { return time.Duration(n) * time.Hour }
