package logshape

import (
	"sync"
	"time"

	"AtlHyper/model_v3/machine"
)

const (
	// maxArrivingPerMinute 一台机器一分钟里最多到多少（压缩前）。断开之后补传的一下子来一堆，超过的让它晚点再送：
	// 存在它自己的磁盘上，不挤别的
	maxArrivingPerMinute = 8 * machine.MaxLogBytesPerMinute
	// dropsShown 说最近多久里没有收的
	dropsShown = time.Hour
)

// Limits 各台机器收了多少日志
type Limits struct {
	mu       sync.Mutex
	machines map[string]*usage // 机器编号 →
}

type usage struct {
	name     string
	stored   map[int64]int64 // 第几分钟（日志自己的时刻）→ 收了多少字节
	minute   int64           // 现在是第几分钟
	arriving int64           // 这一分钟里到了多少
	dropped  map[int64]*drop // 第几分钟（到的时刻）→ 没收的
}

type drop struct {
	lines, bytes int64
	lastAt       time.Time
}

// NewLimits 零起步；Station 重启之后重新数
func NewLimits() *Limits { return &Limits{machines: map[string]*usage{}} }

// Admit 这一批里收得下的留在 b 里。later 为真 = 这一分钟到得太多了，整批晚点再送。
// 没有交出去的要 undo：再送来时不能算两遍
func (l *Limits) Admit(id, name string, b *Batch, now time.Time) (undo func(), later bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	u := l.machines[id]
	if u == nil {
		u = &usage{stored: map[int64]int64{}, dropped: map[int64]*drop{}}
		l.machines[id] = u
	}
	u.name = name
	u.tidy(now)
	size := int64(0)
	for _, r := range b.Records {
		size += r.Size
	}
	if u.arriving > 0 && u.arriving+size > maxArrivingPerMinute {
		return nil, true
	}
	u.arriving += size

	kept, taken, missed := make([]Record, 0, len(b.Records)), map[int64]int64{}, drop{}
	for _, r := range b.Records {
		minute := minuteOf(r.At)
		if u.stored[minute]+taken[minute]+r.Size > machine.MaxLogBytesPerMinute {
			missed.lines, missed.bytes = missed.lines+1, missed.bytes+r.Size
			if r.At.After(missed.lastAt) {
				missed.lastAt = r.At
			}
			continue
		}
		taken[minute] += r.Size
		kept = append(kept, r)
	}
	b.Records = kept
	u.count(taken, missed, minuteOf(now), 1)
	return sync.OnceFunc(func() {
		l.mu.Lock()
		defer l.mu.Unlock()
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
	if missed.lines == 0 {
		return
	}
	d := u.dropped[arrived]
	if d == nil {
		d = &drop{}
		u.dropped[arrived] = d
	}
	d.lines, d.bytes = d.lines+sign*missed.lines, d.bytes+sign*missed.bytes
	if missed.lastAt.After(d.lastAt) {
		d.lastAt = missed.lastAt
	}
	if d.lines <= 0 {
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
		if m < minuteOf(now.Add(-maxAge)) {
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
func (l *Limits) Drops(now time.Time) []machine.LogDrop {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []machine.LogDrop{}
	for _, u := range l.machines {
		one := machine.LogDrop{Machine: u.name}
		for minute, d := range u.dropped {
			if minute <= minuteOf(now.Add(-dropsShown)) {
				continue
			}
			one.Lines, one.Bytes = one.Lines+d.lines, one.Bytes+d.bytes
			if d.lastAt.After(one.LastAt) {
				one.LastAt = d.lastAt.UTC()
			}
		}
		if one.Lines > 0 {
			out = append(out, one)
		}
	}
	return out
}
