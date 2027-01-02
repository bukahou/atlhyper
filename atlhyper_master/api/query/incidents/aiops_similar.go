package incidents

import (
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// similarOf 以前出过的几起（同一主体、这一起之前）：最近几起照列（新的在前）；一般持续多久与最长只按知道何时结束的算，
// 失联关闭的（不知道何时结束）另计 LostCount，不进中位数与最长
func similarOf(self *aiops.Incident, past []*aiops.Incident, windowDays int, now time.Time) *aiops.IncidentSimilar {
	past = slices.Clone(past)
	sort.Slice(past, func(i, j int) bool { return past[i].StartedAt.After(past[j].StartedAt) })
	out := &aiops.IncidentSimilar{WindowDays: windowDays, Count: len(past), Recent: []aiops.IncidentSimilarItem{}}
	durations := make([]int64, 0, len(past))
	for i, inc := range past {
		lost := inc.Recovery().Lost
		if lost {
			out.LostCount++
		} else {
			durations = append(durations, inc.DurationS)
		}
		if i < similarRecent {
			out.Recent = append(out.Recent, aiops.IncidentSimilarItem{ID: inc.ID, StartedAt: inc.StartedAt, DurationS: inc.DurationS, Severity: inc.Severity, State: string(inc.State),
				EndUnknown: lost})
		}
	}
	out.MeasuredCount = len(durations)
	out.MedianDurationS, out.MaxDurationS = durationSpread(durations)
	out.Times = similarTimes(self, out.Recent, now)
	return out
}

// similarTimes 最近的几起与这一起合在一起按开始的先后排：这一起写真的坏着的时长，哪一起都不超过从开始到现在
func similarTimes(self *aiops.Incident, recent []aiops.IncidentSimilarItem, now time.Time) []aiops.IncidentSimilarTime {
	out := make([]aiops.IncidentSimilarTime, 0, len(recent)+1)
	add := func(id string, at time.Time, seconds int64, endUnknown, isSelf bool) {
		out = append(out, aiops.IncidentSimilarTime{ID: id, StartedAt: at, DurationS: min(seconds, max(0, int64(now.Sub(at).Seconds()))), EndUnknown: endUnknown, Self: isSelf})
	}
	for _, r := range recent {
		add(r.ID, r.StartedAt, r.DurationS, r.EndUnknown, false)
	}
	add(self.ID, self.StartedAt, self.ActiveSeconds, self.EndUnknown, true)
	slices.SortStableFunc(out, func(a, b aiops.IncidentSimilarTime) int { return a.StartedAt.Compare(b.StartedAt) })
	return out
}

// durationSpread 几起事件持续时长的中位数与最长：一起很长的不会把「一般持续多久」拉高（平均会）。
// 少于 2 起时中位数为 nil（只有一起时没有「一般」可言）；偶数起取中间两起的平均
func durationSpread(durations []int64) (median *int64, longest int64) {
	if len(durations) == 0 {
		return nil, 0
	}
	sorted := slices.Clone(durations)
	slices.Sort(sorted)
	longest = sorted[len(sorted)-1]
	if len(sorted) < 2 {
		return nil, longest
	}
	mid := len(sorted) / 2
	m := sorted[mid]
	if len(sorted)%2 == 0 {
		m = (sorted[mid-1] + sorted[mid]) / 2
	}
	return &m, longest
}
