package memoryfill

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

const (
	// UsualDays 「以前自己停下来过的最高处」看最近几天
	UsualDays = 8
	day       = 24 * time.Hour
	// stillCells 三个小时没再涨（不超过上限的 1%）算自己停下来了
	stillCells = 18
	stillRise  = 0.01
)

// level 一个工作负载的一个容器以前涨到哪里会自己停下来：落回来过的尖、平着的地方。重启、换 Pod、换版本都留着
type level struct {
	Since int64          // 从什么时候起认识它（Unix 秒）
	Day   int64          // Peaks[0] 是哪一天
	Peaks [UsualDays]int // 最近几天各天的最高处（KiB）
	Seen  int64
	Image string // 最近一次起来时的镜像与上限
	Limit int64
}

func (c *clusterMemory) levelOf(owner, container string, now time.Time) *level {
	key := owner + "\x00" + container
	l := c.levels[key]
	if l == nil {
		l = &level{Since: now.Unix(), Day: now.Unix() / int64(day/time.Second)}
		c.levels[key] = l
	}
	l.Seen = now.Unix()
	return l
}

func (l *level) known(now time.Time) bool { return now.Unix()-l.Since >= int64(KnownAfter/time.Second) }

func (l *level) note(bytes float64, now time.Time) {
	l.roll(now)
	l.Peaks[0] = max(l.Peaks[0], int(bytes/1024))
}

func (l *level) usual(now time.Time) float64 {
	l.roll(now)
	highest := 0
	for _, p := range l.Peaks {
		highest = max(highest, p)
	}
	return float64(highest) * 1024
}

// roll 过了几天就往后挪几天
func (l *level) roll(now time.Time) {
	for today := now.Unix() / int64(day/time.Second); l.Day < today; l.Day++ {
		copy(l.Peaks[1:], l.Peaks[:UsualDays-1])
		l.Peaks[0] = 0
	}
}

// stoppedAt 最近三个小时没再涨：这三个小时里最高到过哪里
func (c curve) stoppedAt() (high float64, ok bool) {
	last := len(c.low) - 1
	if !c.covered(stillCells) || c.low[last-stillCells] < 0 || c.low[last] > c.low[last-stillCells]+stillRise {
		return 0, false
	}
	for i := last - stillCells; i <= last; i++ {
		high = max(high, c.high[i])
	}
	return high, true
}

// forget 很久没见过的工作负载、早就结束了的不再记
func (c *clusterMemory) forget(now time.Time) {
	if c.round%360 != 1 {
		return
	}
	for key, l := range c.levels {
		if now.Unix()-l.Seen > int64(UsualDays*day/time.Second) {
			delete(c.levels, key)
		}
	}
	for key, e := range c.ends {
		if now.Sub(e.At) > endKept {
			delete(c.ends, key)
		}
	}
}

// facts 给人看的那几个数
func (s *series) facts(view curve, e estimate, now time.Time) aiops.MemoryFilling {
	bytes := func(ratio float64) int64 { return int64(ratio * float64(s.Limit)) }
	curve := aiops.MemoryCurve{From: cellTime(s.First), StepSeconds: int(Cell / time.Second), Bytes: make([]int64, 0, len(s.High))}
	for _, v := range s.High[:max(len(s.High)-1, 0)] { // 最后一格刚开始记
		curve.Bytes = append(curve.Bytes, bytes(float64(v)/fullScale))
	}
	from := now.Add(e.from).UTC().Truncate(time.Hour)
	to := now.Add(e.to).UTC()
	if up := to.Truncate(time.Hour); up.Before(to) {
		to = up.Add(time.Hour)
	}
	if !to.After(from) {
		to = from.Add(time.Hour)
	}
	return aiops.MemoryFilling{
		Pod: s.Pod, Container: s.Container, Pods: 1, LimitBytes: s.Limit, NowBytes: bytes(min(view.now()+view.swing(), 1)), PerHourBytes: bytes(e.rate),
		Since: e.since, FullFrom: from, FullTo: to, Curve: curve,
	}
}
