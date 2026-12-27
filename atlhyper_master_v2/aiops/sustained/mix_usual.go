package sustained

import (
	"slices"
	"time"
)

// mix_usual.go 各接口平时什么样：前几天同一时刻与之前的几个小时合起来

// usualOperations 一个服务各接口在这几个小时里合起来的样子；不到 least 个请求的接口说不出平时什么样，不在里面。
// 一个小时都没存着时为 nil；waiting = 这一份快照的读数用完了，下一份再问
func (s *hourStore) usualOperations(key string, hours []time.Time, now time.Time, least float64) (out map[string]*usualOperation, waiting bool) {
	out = map[string]*usualOperation{}
	read := false
	for _, hour := range hours {
		rows, known, wait := s.operationsAt(hour, key, now)
		if wait {
			return nil, true
		}
		read = read || known
		for i := range rows {
			row := &rows[i]
			one := out[row.Operation]
			if one == nil {
				one = &usualOperation{}
				out[row.Operation] = one
			}
			if one.latency.Add(row.Latency, row.MinNs, row.MaxNs) != nil {
				continue // 读不了的不算进平时
			}
			one.requests, one.failed = one.requests+float64(row.Count), one.failed+float64(row.Errors)
		}
	}
	if !read {
		return nil, false
	}
	for name, one := range out {
		if one.requests < least {
			delete(out, name)
		}
	}
	return out, false
}

// hoursLike 平时看哪几个整点小时：前几天同一时刻前后各放宽一小时，与 before 之前的几个小时（取法同 usualAt）
func hoursLike(now, before time.Time, bad []span) (hours []time.Time) {
	add := func(h time.Time) {
		if !h.Add(time.Hour).After(before) && !slices.ContainsFunc(bad, func(s span) bool { return s.covers(h) }) {
			hours = append(hours, h)
		}
	}
	for day := 1; day <= CompareDays; day++ {
		for around := -1; around <= 1; around++ {
			add(now.UTC().Truncate(time.Hour).Add(time.Duration(around-24*day) * time.Hour))
		}
	}
	for back := 1; back <= earlierHours; back++ {
		add(before.UTC().Truncate(time.Hour).Add(-time.Duration(back) * time.Hour))
	}
	return hours
}
