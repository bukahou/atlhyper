package sustained

import (
	"slices"
	"time"
)

// usual 一个服务平时的样子：前几天同一时刻的几个小时，与变差之前的几个小时
type usual struct {
	sameTime  [][]*hourOf // 每天一组：前后各放宽一小时；那几个小时一个都没备好的那天不在里面，备好了但没有这个服务的是空组
	hoursRead []int       // sameTime 里各天读到了几个小时（含没有这个服务的）
	weekAgo   []*hourOf   // sameTime 里七天前的那一组；没有为 nil
	earlier   []*hourOf   // 变差之前备好的几个小时，从近到远；没有这个服务的那一小时是 nil

	above map[int]float64 // slowerInHour 算过的
}

// usualAt 一个服务在 now 这个时刻平时的样子；只用 before 之前就过完的小时（出事之后的坏值不当平时），
// 不用 bad 那几段里的
func (s *hourStore) usualAt(key string, now, before time.Time, bad ...span) *usual {
	return usualFrom(func(h time.Time) (*hourOf, bool) {
		t := s.table(h, now)
		return t[key], t != nil
	}, now, before, bad...)
}

// usualFrom 同 usualAt；at 给一个整点小时，known 为假 = 那个小时还没备好
func usualFrom(at func(hour time.Time) (one *hourOf, known bool), now, before time.Time, bad ...span) *usual {
	u, hour := &usual{above: map[int]float64{}}, now.UTC().Truncate(time.Hour)
	inBad := func(h time.Time) bool { return slices.ContainsFunc(bad, func(s span) bool { return s.covers(h) }) }
	for day := 1; day <= CompareDays; day++ {
		group, read := []*hourOf{}, 0
		for around := -1; around <= 1; around++ {
			h := hour.Add(time.Duration(around-24*day) * time.Hour)
			if h.Add(time.Hour).After(before) || inBad(h) {
				continue
			}
			one, known := at(h)
			if !known {
				continue
			}
			read++
			if one != nil {
				group = append(group, one)
			}
		}
		if read == 0 {
			continue
		}
		u.sameTime, u.hoursRead = append(u.sameTime, group), append(u.hoursRead, read)
		if day == CompareDays {
			u.weekAgo = group
		}
	}
	for back := 1; back <= earlierHours+1 && len(u.earlier) < earlierHours; back++ {
		h := before.UTC().Truncate(time.Hour).Add(-time.Duration(back) * time.Hour)
		if inBad(h) {
			continue
		}
		if one, known := at(h); known {
			u.earlier = append(u.earlier, one)
		}
	}
	return u
}

// level 一项平时多高：前几天同一时刻里最高的，与变差之前的
type level struct {
	sameTime, earlier *float64
	days              int
	peak              *hourOf // 前几天里最高的那一小时（没有时取变差之前的）
}

// line 两边都要超：取高的那个；ok 为假时一边都没有
func (l level) line() (v float64, ok bool) {
	for _, one := range []*float64{l.sameTime, l.earlier} {
		if one != nil {
			v, ok = max(v, *one), true
		}
	}
	return v, ok
}

// highest 按 value 取平时多高；valid 说一个小时能不能比（请求太少的不能）
func (u *usual) highest(value func(*hourOf) float64, valid func(*hourOf) bool) level {
	var out level
	for _, day := range u.sameTime {
		counted := false
		for _, h := range day {
			if !valid(h) {
				continue
			}
			counted = true
			if v := value(h); out.sameTime == nil || v > *out.sameTime {
				out.sameTime, out.peak = &v, h
			}
		}
		if counted {
			out.days++
		}
	}
	for _, h := range u.earlier {
		if h == nil || !valid(h) {
			continue
		}
		v := value(h)
		lower := out.earlier != nil && v < *out.earlier
		if out.earlier == nil || lower == (out.days >= knownDays) { // 前几天够多时取最低的，不够时取最高的
			out.earlier = &v
		}
		if out.peak == nil {
			out.peak = h
		}
	}
	return out
}

// mostInHour 平时一整个小时里最多有几个（失败、慢请求、错误日志）
func (u *usual) mostInHour(count func(*hourOf) float64) float64 {
	most := 0.0
	for _, day := range append(slices.Clone(u.sameTime), u.earlier) {
		for _, h := range day {
			if h != nil {
				most = max(most, count(h))
			}
		}
	}
	return most
}

// slowerInHour 平时一整个小时里比 ms 毫秒慢的最多有几个
func (u *usual) slowerInHour(ms float64) float64 {
	key := int(ms * 10)
	if v, ok := u.above[key]; ok {
		return v
	}
	v := u.mostInHour(func(h *hourOf) float64 { return h.slower(ms) })
	u.above[key] = v
	return v
}

// moreSlow 比 ms 毫秒慢的比平时多出来几个：平时占几成取各小时里偏低的（从低到高四分之一处：几个小时里可能有一半跑着批处理）；一共要多出来多少才够，按平时一整个小时里多出来最多的，
// 与前几天同一时刻、[since, until] 跨到的那几个小时加起来最多的（每天一次的批处理会跨两个小时）
func (u *usual) moreSlow(ms float64, since, until time.Time) (count func(reading) float64, need float64) {
	var shares []float64
	slow := map[*hourOf]float64{}
	for _, day := range append(slices.Clone(u.sameTime), u.earlier) {
		for _, h := range day {
			if h != nil && enoughRequests(h) {
				slow[h] = h.slower(ms)
				shares = append(shares, slow[h]/float64(h.stats.Count))
			}
		}
	}
	usually := 0.0
	if len(shares) > 0 {
		slices.Sort(shares)
		usually = shares[len(shares)/4]
	}
	more := func(h *hourOf) float64 { return max(slow[h]-usually*float64(h.stats.Count), 0) }
	for h := range slow {
		need = max(need, more(h))
	}
	for _, day := range u.sameTime {
		sum := 0.0
		for _, h := range day {
			at := time.Unix(h.at, 0)
			at = at.Add(until.Sub(at).Round(24 * time.Hour)) // 挪到今天
			if _, ok := slow[h]; ok && at.Before(until) && at.Add(time.Hour).After(since) {
				sum += more(h)
			}
		}
		need = max(need, sum)
	}
	return func(r reading) float64 { return r.slower(ms) - usually*r.n }, need
}

// slowerShare 平时那几个小时合起来，比 ms 毫秒慢的占几成
func (u *usual) slowerShare(ms float64) float64 {
	slow, all := 0.0, 0.0
	for _, day := range append(slices.Clone(u.sameTime), u.earlier) {
		for _, h := range day {
			if h != nil && enoughRequests(h) {
				slow, all = slow+h.slower(ms), all+float64(h.stats.Count)
			}
		}
	}
	return slow / max(all, 1)
}

func enoughRequests(h *hourOf) bool { return h.stats.Count >= minHour }

// busiest 平时每秒最多几个请求（按整点小时算）。它与 quietest、before、even 说的是一共几个，应用只送一部分链路的按比例乘回去了
func (u *usual) busiest() float64 {
	return u.mostInHour(func(h *hourOf) float64 { return h.stats.Total() }) / 3600
}

// quietest 平时这个时候每秒至少有几个请求：前几天各取那几个小时里最少的，再取中间的一天，不高于七天前那天的（每周只有几天忙的按同一个星期几）。
// 天数不够时 ok 为假
func (u *usual) quietest() (perSecond float64, days int, ok bool) {
	least := func(day []*hourOf) float64 {
		if len(day) == 0 {
			return 0
		}
		v := day[0].stats.Total()
		for _, h := range day[1:] {
			v = min(v, h.stats.Total())
		}
		return v
	}
	if len(u.sameTime) < knownDays {
		return 0, len(u.sameTime), false
	}
	each := make([]float64, len(u.sameTime))
	for i, day := range u.sameTime {
		each[i] = least(day)
	}
	slices.Sort(each)
	v := each[(len(each)-1)/2]
	if u.weekAgo != nil {
		v = min(v, least(u.weekAgo))
	}
	return v / 3600, len(each), true
}

// even 前几天这个时候一直有人来：各小时的请求数差得不多（没人用的那几天不算）
func (u *usual) even() bool {
	busiest := func(day []*hourOf) (most float64) {
		for _, h := range day {
			most = max(most, h.stats.Total())
		}
		return most
	}
	each := make([]float64, len(u.sameTime))
	for i, day := range u.sameTime {
		each[i] = busiest(day)
	}
	top := 0.0
	if len(each) > 0 {
		top = slices.Max(each)
	}
	var counts []float64
	for i, day := range u.sameTime {
		if each[i] < idleShare*top {
			continue
		}
		for _, h := range day {
			counts = append(counts, h.stats.Total())
		}
		if len(day) < min(2, u.hoursRead[i]) { // 有的小时一个请求都没有；出事那一刻之后的小时本来就不看，不算
			counts = append(counts, 0)
		}
	}
	if len(counts) == 0 {
		return false
	}
	slices.Sort(counts)
	return counts[0] >= evenShare*counts[len(counts)/2]
}

// before 变差之前最近的那个整点小时，每秒几个请求；没有备好的小时时 ok 为假。不取更早的：早上请求在往上走，早两个小时的少得多，
// 拿它比，掉到两成也看不出
func (u *usual) before() (perSecond float64, ok bool) {
	if len(u.earlier) == 0 || u.earlier[0] == nil {
		return 0, len(u.earlier) > 0
	}
	return u.earlier[0].stats.Total() / 3600, true
}
