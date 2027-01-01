package memoryfill

import (
	"slices"
	"time"
)

const (
	// Ahead 照现在的样子涨，这么久以内会到上限的才说
	Ahead = 24 * time.Hour
	// TooLate 估着这么快就到的不提前说了：来不及处理，等真的被终止时由那一条说，省得几分钟里连着两条
	TooLate = 15 * time.Minute
	// MinRise 至少连着涨这么久才判：刚启动、跑一批任务都会涨上一两个小时
	MinRise = 3 * time.Hour
	// NearPercent 涨了不到一天的，用到上限的百分之几以上才说；NewNearPercent 认识这个工作负载不满 KnownAfter 的，还不知道它平时涨到哪里会停
	NearPercent, NewNearPercent = 70, 85
	KnownAfter                  = 3 * 24 * time.Hour
	// LongRisePercent 整整涨了一天、中间没有落回来过的，用到上限的百分之几以上就说
	LongRisePercent = 65

	minRisePart = 0.10 // 这一段至少涨了上限的一成
	aboveUsual  = 0.2  // 要比以前自己停下来的最高处再多出剩余的这么多
	evenStep    = 0.4  // 分成六小段，每一段至少涨了平均的这么多：一次跳上去、已经停住的都不满足
	slowing     = 0.9  // 后一段涨的不到前一段的这么多，按它慢下来的样子往后推
	stillRising = 0.7  // 涨了一整天的，最近的快慢不低于一天平均的这么多
	fallback    = 0.3  // 一整天里从高处落回来过的不超过涨的这么多（白天涨夜里回落的不算在涨）
	fullDay     = 144
)

// windows 往回看多少格，从长到短：3 小时到 12 小时、一整天
var windows = []int{fullDay, 72, 48, 36, 24, 18}

// estimate 一次判断：在涨，照这样什么时候到上限
type estimate struct {
	since    time.Time     // 从什么时候起一直在涨
	rate     float64       // 每小时涨上限的几分之几
	middle   time.Duration // 从现在起多久会到：按整段平均的快慢
	from, to time.Duration // 前后各留了余地
	cells    int           // 看的是最近多少格
}

// judge usual 是这个工作负载以前自己停下来过的最高处（占上限的比例，0 = 没见过）；known 认识它够不够久
func (c curve) judge(usual float64, known bool) (estimate, bool) {
	level := c.now()
	top := level + c.swing()
	left := 1 - top
	if left <= 0 || top <= usual+aboveUsual*(1-usual) {
		return estimate{}, false
	}
	for _, cells := range windows {
		if !c.covered(cells) {
			continue
		}
		rise := c.rise(cells, 0)
		if rise < minRisePart {
			continue
		}
		near := NewNearPercent
		recent := cells
		switch {
		case cells == fullDay:
			near = LongRisePercent
			if recent = c.risesAllDay(rise); recent == 0 {
				continue
			}
		case !c.even(cells):
			continue
		case known:
			near = NearPercent
		}
		if level*100 < float64(near) || c.stopsBefore(left, recent) {
			continue
		}
		e := c.reach(left, cells, recent)
		if e.middle > Ahead || e.middle > 2*time.Duration(cells)*Cell {
			continue // 只看了几个小时的，不往后估出两倍以上
		}
		return e, true
	}
	return estimate{}, false
}

// rise 从 cells 格之前到 until 格之前涨了多少
func (c curve) rise(cells, until int) float64 {
	last := len(c.floor) - 1
	return c.floor[last-until] - c.floor[last-cells]
}

// even 最近 cells 格一直在匀着涨：每一小段都涨了
func (c curve) even(cells int) bool {
	part := cells / 6
	least := evenStep * c.rise(cells, 0) / 6
	for i := range 6 {
		if c.rise(cells-i*part, cells-(i+1)*part) < least {
			return false
		}
	}
	return true
}

// risesAllDay 整整一天都在涨：没有从高处落回来过、前半天也涨了、现在还在涨。请求多才漏得快的，夜里会平一阵，所以不要求每一段都涨。
// 返回最近在匀着涨的是多少格；不是为 0
func (c curve) risesAllDay(rise float64) int {
	if c.rise(fullDay, fullDay/2) < 0.2*rise {
		return 0
	}
	for i := len(c.low) - fullDay - 1; i < len(c.low); i++ {
		if c.low[i]-c.floor[i] > fallback*rise {
			return 0
		}
	}
	for _, cells := range windows[1:] {
		if c.even(cells) && c.rise(cells, 0)/float64(cells) >= stillRising*rise/fullDay {
			return cells
		}
	}
	return 0
}

// stopsBefore 越涨越慢，照它慢下来的样子到不了上限（数据库、Java 启动之后涨一段就停住）。
// 看的不只是 cells 这一段：更长的一段里先快后慢的、最近一半里已经慢下来的都算
func (c curve) stopsBefore(left float64, cells int) bool {
	return slices.ContainsFunc(windows[1:], func(span int) bool {
		if 2*span < cells || !c.covered(span) {
			return false
		}
		third := span / 3
		first, second, last := c.mean(3*third, 2*third), c.mean(2*third, third), c.mean(third, 0)
		before, after := second-first, last-second // 前后两个三分之一段里各涨了多少
		if before <= 0 || after >= slowing*before {
			return false
		}
		slower := before - after
		now := after - slower/2
		return now <= 0 || now*now/(2*slower) < left // 慢下来的势头不变，再涨这么多就停了
	})
}

// mean 从 from 格之前到 to 格之前的平均
func (c curve) mean(from, to int) float64 {
	sum, count, last := 0.0, 0, len(c.low)-1
	for i := last - from + 1; i <= last-to; i++ {
		if c.low[i] >= 0 {
			sum, count = sum+c.low[i], count+1
		}
	}
	return sum / float64(max(count, 1))
}

// reach 什么时候到上限：整段的快慢与最近的快慢各估一次，再留出余地
func (c curve) reach(left float64, cells, recent int) estimate {
	hours := func(n int) float64 { return float64(n) * Cell.Hours() }
	whole := c.rise(cells, 0) / hours(cells)
	third := recent / 3
	fast, slow := whole, whole
	for _, r := range []float64{c.rise(recent, 0) / hours(recent), c.rise(third, 0) / hours(third)} {
		if r > 0 {
			fast, slow = max(fast, r), min(slow, r)
		}
	}
	middle := left / whole
	later := 1.2
	if cells == fullDay {
		later = 1.7 // 夜里不怎么漏的，后面还会再停一夜
	}
	from, to := min(left/fast, 0.85*middle), min(max(left/slow, later*middle), 2*middle)
	last := len(c.floor) - 1
	return estimate{since: cellTime(c.from + int64(last-cells)), rate: whole, cells: cells,
		middle: hoursLong(middle), from: hoursLong(from), to: hoursLong(to)}
}

func hoursLong(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

// stopped 最近 cells 格没再涨（涨的不到原来那个速度的两成半），或者落下来了
func (c curve) stopped(cells int, rate float64) bool {
	if !c.covered(cells) {
		return false
	}
	return c.rise(cells, 0) < 0.25*rate*float64(cells)*Cell.Hours()
}
