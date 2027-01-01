package sustained

import "time"

// arriving_late.go 一个服务的请求总要晚几分钟才到得齐：有的副本在时钟慢的节点上，记下的时刻早几分钟；或采集器攒着没发。
// 最近几分钟的个数还会往上补，不能拿来判请求少了 —— 看补到齐了的那几分钟。
// 不必知道是钟慢还是送得慢：以前就看得到的一分钟后来又多出来不少，就是没到齐

const (
	// lateShare 补进来的占到这么多，这一分钟才算原来没到齐
	lateShare = 0.2
	// lateRemembered 最近一次这样补过之后记多久
	lateRemembered = 15 * time.Minute
)

// lateness 过完多久的一分钟还在往上补
type lateness struct {
	by     time.Duration
	seenAt time.Time
}

// note 过完了 age 的一分钟从 before 个补到 after 个；before 是上一份里看到的
func (l *lateness) note(before, after int64, age time.Duration, now time.Time) {
	if age <= arrivesWithin || after-before < minFew || float64(after-before) < lateShare*float64(after) {
		return
	}
	if l.expired(now) || age > l.by {
		l.by = age
	}
	l.seenAt = now
}

// minFew 多出来不到这么多个的，碰巧晚到的几个，不算
const minFew = 5

func (l *lateness) expired(now time.Time) bool {
	return l.seenAt.IsZero() || now.Sub(l.seenAt) > lateRemembered
}

// settledUpTo 到哪一刻为止的请求已经到齐了
func (t *track) settledUpTo(at time.Time) time.Time {
	if t.late.expired(at) {
		return at
	}
	return at.Add(-t.late.by).Truncate(time.Minute)
}

// lateBy 请求晚多久才到得齐；一般的那几十秒不算，为 0
func (t *track) lateBy(at time.Time) time.Duration { return at.Sub(t.settledUpTo(at)) }

// ratePerSecond 现在每秒一共几个请求（只送一部分链路的按比例乘回去）；总要晚到的，看到齐了的那几分钟
func (t *track) ratePerSecond() float64 {
	last := t.ring[len(t.ring)-1]
	if len(t.minutes) > 0 && t.lateBy(last.at) > 0 {
		return t.settledRate(last.at) * last.per()
	}
	return t.traffic().total
}

// settledRate 按每分钟的数，最近 5 分钟（到齐了的）每秒收到几个
func (t *track) settledRate(at time.Time) float64 {
	settled := t.settledUpTo(at)
	line, seconds := t.minutes.lately(settled)
	if settled.Before(at) {
		line = line.until(settled)
	}
	return line.reading(at).n / seconds
}
