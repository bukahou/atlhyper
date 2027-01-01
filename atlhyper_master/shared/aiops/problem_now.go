// problem_now.go 出了什么事、现在怎样：给人的那一句（通知、事件页）要写的数

package aiops

import (
	"math"
	"strconv"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// SignalLevel 一条信号现在的数，与它平时的数；平时不知道（按固定的线判的）时 Usual 为 nil
type SignalLevel struct {
	Unit  UsualUnit `json:"unit"`
	Now   float64   `json:"now"`
	Usual *float64  `json:"usual,omitempty"`
}

// levelUnits 哪些指标写得出现在的数：单位，与读数换成这个单位要乘的倍数；fixed 是按固定的线判的（那时的「基线」是那条线，不是平时）
var levelUnits = map[string]struct {
	unit  UsualUnit
	times float64
	fixed bool
}{
	MetricAPMErrorRate:      {UsualPercent, 100, false},
	MetricAPMHighErrorRate:  {UsualPercent, 100, true},
	"error_rate":            {UsualPercent, 1, false}, // 入口的错误率本来就是百分数
	MetricAPMP99Latency:     {UsualP99Ms, 1, false},
	MetricAPMHighP99Latency: {UsualP99Ms, 1, true},
	"avg_latency":           {UsualAverageMs, 1, false},
	MetricAPMRequests:       {UsualPerSecond, 1, false},
	"log_error_count":       {UsualPer5Min, 1, false},
	MetricLogErrorSpike:     {UsualPer5Min, 1, true},
}

// LevelOf 一条异常现在的数；写不出数的指标为 nil
func LevelOf(a *AnomalyResult) *SignalLevel {
	how, ok := levelUnits[a.MetricName]
	if !ok {
		return nil
	}
	level := &SignalLevel{Unit: how.unit, Now: a.CurrentValue * how.times}
	if !how.fixed {
		usual := a.Baseline * how.times
		level.Usual = &usual
	}
	return level
}

// levelIn 现在的数：「12% 的请求失败」「P95 1.4 秒」
func (unit UsualUnit) levelIn(c *wording.Copy, v float64) string {
	return wording.Fill(c.Now.LevelNow[string(unit)], "v", unit.AmountIn(c, v))
}

// AmountIn 一个数带上单位；一秒以上的耗时写秒，最多两位小数
func (unit UsualUnit) AmountIn(c *wording.Copy, v float64) string {
	if (unit == UsualMs || unit == UsualP99Ms || unit == UsualAverageMs) && v >= 1000 {
		return wording.Fill(c.Now.Seconds, "v", strconv.FormatFloat(math.Round(v/10)/100, 'f', -1, 64))
	}
	return wording.Fill(c.Summary.WorseAmount[string(unit)], "v", unit.number(v))
}

// WordsIn 「12% 的请求失败，平时 0.3%」；不知道平时的只写现在
func (l *SignalLevel) WordsIn(c *wording.Copy) string {
	now := l.Unit.levelIn(c, l.Now)
	if l.Usual == nil {
		return now
	}
	if times := l.Unit.manyTimes(l.Now, *l.Usual); times > 0 {
		return wording.Fill(c.Now.TimesUsual, "now", now, "n", times, "usual", l.Unit.AmountIn(c, *l.Usual))
	}
	return wording.Fill(c.Now.WithUsual, "now", now, "usual", l.Unit.AmountIn(c, *l.Usual))
}

// manyTimes 条数是平时的几倍（写得出「多了多少」才看得懂 726 条算不算多）；不是条数、平时不到一条、不到三倍的为 0。上百倍的只留两位有效数字
func (unit UsualUnit) manyTimes(now, usual float64) int {
	if unit != UsualPer5Min || usual < 1 || now < 3*usual {
		return 0
	}
	times := int(math.Round(now / math.Round(usual))) // 按写出来的那个数算，看的人自己除得出来
	for size := 10; times >= 10*size; size *= 10 {
		times = int(math.Round(float64(times)/float64(size))) * size
	}
	return times
}

// EntryBehind 从外面打不开的入口背后，一个能接请求的副本都没有的工作负载
type EntryBehind struct {
	Subject string `json:"subject"` // 主体键
	Desired int    `json:"desired"`
}

// BriefIn 比平时差的一句：现在多少、平时最多（请求量是至少）多少；说得出是哪个接口的写上
func (u *WorseThanUsual) BriefIn(c *wording.Copy) string {
	t, unit := &c.Summary, string(u.Unit)
	usual, known := u.usualBound()
	now := ""
	switch {
	case u.Now == nil:
		return wording.Fill(t.WorseOnly, "item", u.whose(c, t.WorseItem[unit]))
	case u.Unit == UsualPerMinute && *u.Now == 0:
		now = c.Now.NoRequests
	default:
		now = u.whose(c, u.Unit.levelIn(c, *u.Now))
	}
	if !known {
		return now
	}
	amount := u.Unit.AmountIn(c, usual)
	if times := u.Unit.manyTimes(*u.Now, usual); times > 0 && u.Accepted == nil {
		return wording.Fill(c.Now.TimesUsual, "now", now, "n", times, "usual", amount)
	}
	sentence := c.Now.WithUsualMost
	switch {
	case u.Accepted != nil:
		sentence = c.Now.WithAccepted
	case u.Unit == UsualPerMinute && *u.Now == 0:
		sentence = c.Now.NoneWithUsual
	case u.Unit == UsualPerMinute:
		sentence = c.Now.WithUsualLeast
	}
	return wording.Fill(sentence, "now", now, "usual", amount)
}

// usualBound 「平时」只写一个数时写哪个：请求量取两个里低的，其余取高的；人认过的取认的那个
func (u *WorseThanUsual) usualBound() (float64, bool) {
	if u.Accepted != nil {
		return *u.Accepted, true
	}
	var bound float64
	known := false
	for _, v := range []*float64{u.SameTime, u.Earlier} {
		switch {
		case v == nil:
		case !known:
			bound, known = *v, true
		case u.Unit == UsualPerMinute:
			bound = min(bound, *v)
		default:
			bound = max(bound, *v)
		}
	}
	return bound, known
}

// OperationIn 「主要是接口 GET /cart：现在 1400 毫秒，平时 180 毫秒」；说不出是哪个接口的为空串。
// 只有一个接口慢的，前面那一句说的就是它，这里说整个服务看不出来
func (u *WorseThanUsual) OperationIn(c *wording.Copy) string {
	if u == nil || u.Operation == nil {
		return ""
	}
	if u.OnlyOperation {
		return c.Now.WholeServiceFine
	}
	op := u.Operation
	amount := func(v float64) string { return u.Unit.AmountIn(c, v) }
	if op.Usual == nil {
		if op.Seldom > 0 {
			return wording.Fill(c.Now.OperationSeldom, "operation", op.Name, "now", amount(op.Now), "times", op.Seldom)
		}
		return wording.Fill(c.Now.OperationNew, "operation", op.Name, "now", amount(op.Now))
	}
	return wording.Fill(c.Now.Operation, "operation", op.Name, "now", amount(op.Now), "usual", amount(*op.Usual))
}

// UsualIn 「平时」是怎么来的：「前 7 天这个时候最高 0.3%，变差之前的几小时 0.2%」；人认过的、没有可比的为空串
func (u *WorseThanUsual) UsualIn(c *wording.Copy) string {
	if u == nil || u.Accepted != nil {
		return ""
	}
	return u.usualWords(c)
}

// TracesKept 一个集群的链路只剩平时的几成
type TracesKept struct {
	Share float64 // 0–1
	Since time.Time
	// Unsure 没有入口可对：可能是改成了只采一部分，也可能是真的没人访问了
	Unsure bool
}
