// Package quota 每台机器每分钟最多收多少：超过的不收，数得出丢了多少。
//
// 按数据自己的时刻算在哪一分钟里：断开之后补传的，不会因为一下子到了一堆就丢掉。补传得太快的整批晚点再送，存在它自己的磁盘上，不挤别的。
package quota

import (
	"sync"
	"time"
)

const (
	// arrivingTimes 一台机器一分钟里最多到几分钟的份
	arrivingTimes = 8
	// MaxAge、MaxAhead 太早的、时钟快得离谱的不收
	MaxAge   = 7 * 24 * time.Hour
	MaxAhead = 10 * time.Minute
	// dropsShown 说最近多久里没有收的
	dropsShown = time.Hour
)

// Item 要么整个收、要么整个不收的一份
type Item struct {
	At    time.Time
	Size  int64
	Count int64 // 里面有几个（几段链路、几条日志）
	// Refused 不管还有没有地方都不收，只数进丢了多少里
	Refused bool
}

// Drop 一台机器最近一小时里没有收的
type Drop struct {
	Machine      string
	Count, Bytes int64
	LastAt       time.Time
}

// Quota 一种数据，各台机器收了多少
type Quota struct {
	perMinute int64

	mu       sync.Mutex
	machines map[string]*usage // 机器编号 →
}

type usage struct {
	name     string
	stored   map[int64]int64 // 第几分钟（数据自己的时刻）→ 收了多少字节
	minute   int64           // 现在是第几分钟
	arriving int64           // 这一分钟里到了多少
	dropped  map[int64]*drop // 第几分钟（到的时刻）→ 没收的
}

type drop struct {
	count, bytes int64
	lastAt       time.Time
}

// NewQuota 每台机器每分钟最多 perMinute 字节。零起步；Station 重启之后重新数
func NewQuota(perMinute int64) *Quota {
	return &Quota{perMinute: perMinute, machines: map[string]*usage{}}
}

// Admit 哪几份收得下（次序与 items 相同）。later 为真 = 这一分钟到得太多了，整批晚点再送。
// 没有交出去的要 undo：再送来时不能算两遍
func (q *Quota) Admit(id, name string, items []Item, now time.Time) (keep []bool, undo func(), later bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	u := q.machines[id]
	if u == nil {
		u = &usage{stored: map[int64]int64{}, dropped: map[int64]*drop{}}
		q.machines[id] = u
	}
	u.name = name
	u.tidy(now)
	size := int64(0)
	for _, item := range items {
		size += item.Size
	}
	if u.arriving > 0 && u.arriving+size > arrivingTimes*q.perMinute {
		return nil, nil, true
	}
	u.arriving += size

	keep = make([]bool, len(items))
	taken, missed := map[int64]int64{}, drop{}
	for i, item := range items {
		minute := minuteOf(item.At)
		if item.Refused || u.stored[minute]+taken[minute]+item.Size > q.perMinute {
			missed.count, missed.bytes = missed.count+item.Count, missed.bytes+item.Size
			if item.At.After(missed.lastAt) {
				missed.lastAt = item.At
			}
			continue
		}
		taken[minute] += item.Size
		keep[i] = true
	}
	u.count(taken, missed, minuteOf(now), 1)
	return keep, sync.OnceFunc(func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		u.count(taken, missed, minuteOf(now), -1)
		u.arriving = max(0, u.arriving-size)
	}), false
}

func minuteOf(t time.Time) int64 { return t.Unix() / 60 }

// count 记上（sign 为 1）或退掉（-1）
func (u *usage) count(taken map[int64]int64, missed drop, arrived, sign int64) {
	for minute, size := range taken {
		if u.stored[minute] += sign * size; u.stored[minute] <= 0 {
			delete(u.stored, minute)
		}
	}
	if missed.count == 0 {
		return
	}
	d := u.dropped[arrived]
	if d == nil {
		d = &drop{}
		u.dropped[arrived] = d
	}
	d.count, d.bytes = d.count+sign*missed.count, d.bytes+sign*missed.bytes
	if missed.lastAt.After(d.lastAt) {
		d.lastAt = missed.lastAt
	}
	if d.count <= 0 {
		delete(u.dropped, arrived)
	}
}

// tidy 换了一分钟时，把用不着的清掉
func (u *usage) tidy(now time.Time) {
	minute := minuteOf(now)
	if minute == u.minute {
		return
	}
	u.minute, u.arriving = minute, 0
	for m := range u.stored {
		if m < minuteOf(now.Add(-MaxAge)) {
			delete(u.stored, m)
		}
	}
	for m := range u.dropped {
		if m <= minuteOf(now.Add(-dropsShown)) {
			delete(u.dropped, m)
		}
	}
}

// Drops 最近一小时里各台有多少没有收；都收下了的不列
func (q *Quota) Drops(now time.Time) []Drop {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := []Drop{}
	for _, u := range q.machines {
		one := Drop{Machine: u.name}
		for minute, d := range u.dropped {
			if minute <= minuteOf(now.Add(-dropsShown)) {
				continue
			}
			one.Count, one.Bytes = one.Count+d.count, one.Bytes+d.bytes
			if d.lastAt.After(one.LastAt) {
				one.LastAt = d.lastAt.UTC()
			}
		}
		if one.Count > 0 {
			out = append(out, one)
		}
	}
	return out
}
