package sustained

import (
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

// usual_hours.go 这里的「平时」给别处用（发布之后有没有变差）：前几天这个时候坏过多久、各接口平时的样子，
// 取法与持续变差的检测相同，只读主控存着的按小时的统计，不查 ClickHouse

// UsualHours 一个集群的；读过的小时记着，用完就丢（不并发用）
type UsualHours struct{ hours *hourStore }

// NewUsualHours reader 为 nil 时返回 nil：没有可比的，每一问都答不知道
func NewUsualHours(clusterID string, reader aiops.ServiceHourReader) *UsualHours {
	if reader == nil {
		return nil
	}
	u := &UsualHours{hours: newHourStore(clusterID, reader)}
	u.hours.operations.left = math.MaxInt // 不在处理快照的路上，一次读完
	return u
}

// SameTime 前几天 [from, to) 这个时候，天天都有的样子（取中间的一天）
type SameTime struct {
	// Usually 平时失败的（或比那条线慢的）占请求的几成：这个时候前后与刚才的几个小时里偏低的那些
	Usually float64
	// MoreMinutes 跨到的那几个整点小时里，比 Usually 多出来的合起来有几分钟（占请求的几成 × 时长）
	MoreMinutes float64
	P95, P99    float64 // 那几个小时里最高的，毫秒
}

// SameTimeOf 服务 key（aiops.ServiceKey）前几天 [from, to) 这个时候怎么样；before 之后的不当平时。
// failing 数失败的，否则数比 line 毫秒慢的。可比的不到 knownDays 天时 ok 为假
func (u *UsualHours) SameTimeOf(key string, from, to, before, now time.Time, failing bool, line float64) (out SameTime, ok bool) {
	if u == nil {
		return out, false
	}
	share := func(h *hourOf) float64 {
		if failing {
			return h.errorRate()
		}
		return h.slower(line) / float64(h.stats.Count)
	}
	usual, shares := u.hours.usualAt(key, from, before), []float64{}
	for _, day := range append(slices.Clone(usual.sameTime), usual.earlier) {
		for _, h := range day {
			if h != nil && enoughRequests(h) {
				shares = append(shares, share(h))
			}
		}
	}
	if len(shares) > 0 {
		slices.Sort(shares)
		out.Usually = shares[len(shares)/4] // 几个小时里可能有一半跑着批处理：取偏低的
	}
	var more, p95, p99 []float64
	for day := 1; day <= CompareDays; day++ {
		minutes, high95, high99, counted := 0.0, 0.0, 0.0, false
		for h := from.UTC().Truncate(time.Hour); h.Before(to); h = h.Add(time.Hour) {
			if one := u.hours.table(h.Add(-time.Duration(24*day)*time.Hour), now)[key]; one != nil && enoughRequests(one) {
				counted = true
				minutes, high95, high99 = minutes+60*max(share(one)-out.Usually, 0), max(high95, one.p95), max(high99, one.p99)
			}
		}
		if counted {
			more, p95, p99 = append(more, minutes), append(p95, high95), append(p99, high99)
		}
	}
	out.MoreMinutes, out.P95, out.P99 = middle(more), middle(p95), middle(p99)
	return out, len(more) >= knownDays
}

// Lines 一个服务差到多少算变差：失败的占几成（0–1）、P95 多少毫秒。与持续变差的检测同一条线
type Lines struct{ ErrorRate, P95Ms float64 }

// Lines 服务 key 在 at 这个时刻的线；前几天这个时候与之前的几个小时都没有可比的，ok 为假
func (u *UsualHours) Lines(key string, at, now time.Time) (out Lines, ok bool) {
	if u == nil {
		return out, false
	}
	usual := u.hours.usualAt(key, at, at)
	failing, slow := usual.highest((*hourOf).errorRate, enoughRequests), usual.highest(func(h *hourOf) float64 { return h.p95 }, enoughRequests)
	errors, known := failing.line()
	p95, slowKnown := slow.line()
	if !known || !slowKnown {
		return out, false
	}
	times := 1.0
	if failing.days == 0 {
		times = unknownTimes
	}
	return Lines{ErrorRate: max(MinErrorPercent/100.0, times*ErrorTimes*errors), P95Ms: max(times*LatencyTimes*p95, p95+MinSlowerMs)}, true
}

// QuietAt 前几天 [from, to) 这个时候与紧接着的一个小时，每分钟最少有几个请求（取中间的一天）；可比的不到 knownDays 天时 ok 为假
func (u *UsualHours) QuietAt(key string, from, to, now time.Time) (perMinute float64, ok bool) {
	if u == nil {
		return 0, false
	}
	var each []float64
	for day := 1; day <= CompareDays; day++ {
		least, read := math.Inf(1), false
		for h := from.UTC().Truncate(time.Hour); h.Before(to.Add(time.Hour)); h = h.Add(time.Hour) {
			if table := u.hours.table(h.Add(-time.Duration(24*day)*time.Hour), now); table != nil {
				read = true
				if one := table[key]; one == nil {
					least = 0
				} else {
					least = min(least, float64(one.stats.Count)/60)
				}
			}
		}
		if read {
			each = append(each, least)
		}
	}
	return middle(each), len(each) >= knownDays
}

// middle 从低到高中间那个（偶数个取低的）；没有为 0
func middle(list []float64) float64 {
	if len(list) == 0 {
		return 0
	}
	sorted := slices.Sorted(slices.Values(list))
	return sorted[(len(sorted)-1)/2]
}

// MixLine 坏到什么程度才算过线
type MixLine struct {
	Failing bool
	Ms      float64 // 比它慢的算慢；Failing 时不用
	Share   float64 // 坏的占到几成（P99 是 0.01）
	// Requests 看的那一段一共几个请求，里头至少 Least 个坏的撑着才算
	Requests, Least float64
}

// OnlyMix 这一段里坏的，是不是只因为请求换了一批接口、每个接口和自己平时一样（mix.go 的 byMix），或者去掉它们之后只剩碰巧的一两个。
// requests 服务最近 15 分钟的请求数，operations 同一段里它的各接口；before 之前的几个小时、最近一天与前几天这个时候当平时。
// 接口的数不全、平时的没存着时为假
func (u *UsualHours) OnlyMix(key string, requests int64, operations []*apm.OperationStats, before, now time.Time, line MixLine) bool {
	if u == nil || requests == 0 {
		return false
	}
	usual, _ := u.hours.usualOperations(key, slices.Concat(hoursLike(now, before, nil), lastDay(now, before, nil)), now)
	m := mixtureOf(float64(requests), operations, usual, 1) // 只有几个请求的也算：碰巧的那部分由 blameFor 按请求数让开
	if usual == nil || m == nil {
		return false
	}
	b := m.failing()
	if !line.Failing {
		if m.oneSlower(line.Share) {
			return false
		}
		b = m.slower(line.Ms)
	}
	return b.byMix(line.Share) || b.tooFewLeft(line.Share, line.Requests, line.Least)
}

// oneSlower 有哪个接口整个慢下来了：平时就都在线以上的，数过线的看不出它又慢了几倍
func (m *mixture) oneSlower(share float64) bool {
	return slices.ContainsFunc(m.operations, func(op operation) bool {
		return op.usual != nil && op.now.n >= minBad && op.now.n >= share*m.n && op.now.p50 >= LatencyTimes*op.usual.latency.QuantileMs(0.5) && op.now.p50 >= op.usual.latency.QuantileMs(0.5)+MinSlowerMs
	})
}

// SlowerShare 一段合计里比 line 毫秒慢的占几成（由分位数推，见 reading.slower）
func SlowerShare(p50, p95, p99, line float64) float64 {
	return reading{n: 1, p50: p50, p95: p95, p99: p99}.slower(line)
}
