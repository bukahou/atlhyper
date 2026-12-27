package releasecompare

import (
	"cmp"
	"math"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/sustained"
	"AtlHyper/atlhyper_master_v2/model"
)

// verdict.go 一次发布带来的变差：之后高过平时，并且不是发布之前就那样。
//
// 发布前怎么样看最后 Lately 这几分钟，不看整个 Side：半小时合成一个数时，早就好了的一段会把它抬高（之后真的变差了却看不出），
// 刚开始坏的又会被前面好的冲淡（十分钟前开始有三成失败的，合起来只有一成，修复的那一版就成了「错误从一成涨到三成」）。
// 这几分钟只在前后有一边高过平时时才查，平常的发布不多查。
//
// 之后怎么样先看整个发布后；看着变差时再看换完之后那一段（switching.go），那一段还差才算。

// Lately 发布前最后几分钟
const Lately = 5 * time.Minute

const (
	// minSlowRequests 至少这么多个请求撑着才算变慢：请求少时 P99 就是最慢的那两三个，碰巧慢几个就高过平时
	minSlowRequests = 5
	// clearlyUp 请求不够多、只能看 P95 与中位数时，比发布前高到这么多倍才算真的慢了：快慢没变时碰巧差出这么多、P99 又过了线的不到百分之二
	clearlyUp = 1.3
)

// verdictMetric 比的一项：错误率（基线里是 apm_error_rate，已换成百分数）、P99（apm_p99_latency，毫秒）
type verdictMetric struct {
	name, baseline string
	value          func(*model.ReleaseWindow) float64
	// clearlyWorse 从 a 到 b 是不是明显又坏了一截
	clearlyWorse func(a, b *model.ReleaseWindow) bool
	// alreadyOver 发布前最后几分钟（lately）是不是真的高过平时最多的 high；before 是整个发布前那一段
	alreadyOver func(lately, before *model.ReleaseWindow, high float64) bool
	// notByChance 这一段高过 high 不只是碰巧；before 是拿来比的发布前那一段，没有可比的为 nil
	notByChance func(w, before *model.ReleaseWindow, high float64) bool
}

var verdictMetrics = []verdictMetric{
	{"errorPct", "apm_error_rate", func(w *model.ReleaseWindow) float64 { return w.ErrorPct }, failsClearlyMore, failingBefore, failsEnough},
	{"p99Ms", aiops.MetricAPMP99Latency, func(w *model.ReleaseWindow) float64 { return w.P99Ms }, clearlySlower, slowBefore, slowAllOver},
}

// failsClearlyMore 已经在出错的，到多少算又差了一截：与「人认下的水平」之上再报用同一条线（sustained.AcceptedErrorLine：1.5 倍，很高时至少再多一成）。
// 不用和平时比的五倍：那是因为平时常常接近零，已经在出错的不会；另外至少多 MinErrorPercent 个百分点
func failsClearlyMore(a, b *model.ReleaseWindow) bool {
	return b.ErrorPct >= max(100*sustained.AcceptedErrorLine(a.ErrorPct/100), a.ErrorPct+sustained.MinErrorPercent)
}

// clearlySlower 已经慢着的，到多少算又慢了一截：P95 与 P99 都到 LatencyTimes 倍（那条线原是按 P95 定的），或只看 P99 时到 OverUsualTimes 倍
// （请求少时 P99 就是最慢的那一两个，自己就会差出一两倍）；都至少慢 MinSlowerMs
func clearlySlower(a, b *model.ReleaseWindow) bool {
	if b.P99Ms < a.P99Ms+sustained.MinSlowerMs {
		return false
	}
	return b.P99Ms >= sustained.OverUsualTimes*a.P99Ms || b.P99Ms >= sustained.LatencyTimes*a.P99Ms && b.P95Ms >= sustained.LatencyTimes*a.P95Ms
}

// failingBefore 几分钟里碰巧错一两个不算：高出的要超过两倍标准差
func failingBefore(lately, _ *model.ReleaseWindow, high float64) bool {
	usual := max(high/100, 0.001)
	return lately.ErrorPct/100-high/100 > 2*math.Sqrt(usual*(1-min(usual, 1))/float64(lately.Requests))
}

// slowBefore 几分钟里碰巧有一个慢的不算：整个发布前那一段的 P99 也要高过平时（真的慢了半分钟以上就会）
func slowBefore(lately, before *model.ReleaseWindow, high float64) bool {
	return lately.P99Ms > high && before.P99Ms > high
}

// slowAllOver 有 minSlowRequests 个以上的请求撑着：请求够多时 P99 以上就有这么多个；不够多时 P95 以上有这么多个的看 P95，
// 再少看中位数（一半的请求，总是够的），都要比发布前高到 clearlyUp 倍。发布前没有几个请求可比的，要高过平时 P99 的上沿
func slowAllOver(w, before *model.ReleaseWindow, high float64) bool {
	up := func(now, was float64) bool {
		if before == nil || was == 0 {
			return now > high
		}
		return now >= clearlyUp*was
	}
	was := model.ReleaseWindow{}
	if before != nil {
		was = *before
	}
	// n 个请求里，P99 以上有 (n-1)/100 个、P95 以上有 (n-1)/20 个，都往上取整
	const fewer = minSlowRequests - 1
	others := w.Requests - 1
	return others > 100*fewer || others > 20*fewer && up(w.P95Ms, was.P95Ms) || up(w.P50Ms, was.P50Ms)
}

// failsEnough 失败的不到 aiops.MinFailures 个不算：几十个请求里错一两个，错误率就高过平时；服务、入口、错误日志用的是同一个数。
// 按错误率折回个数：存下的结果里只有错误率
func failsEnough(w, _ *model.ReleaseWindow, _ float64) bool {
	return math.Round(float64(w.Requests)*w.ErrorPct/100) >= aiops.MinFailures
}

func enoughRequests(w *model.ReleaseWindow) bool {
	return w != nil && w.Requests >= int64(VerdictMinRequests)
}

// justBefore 发布前最后怎么样：最后几分钟请求够数看那几分钟，不够看整个发布前那一段；都不够数时没有可比的，为 nil（只和平时比）
func justBefore(c *model.ReleaseCompare) *model.ReleaseWindow {
	switch {
	case enoughRequests(c.Lately):
		return c.Lately
	case enoughRequests(c.Before):
		return c.Before
	}
	return nil
}

func (m verdictMetric) wasOver(c *model.ReleaseCompare, high float64) bool {
	switch ref := justBefore(c); ref {
	case nil:
		return false
	case c.Lately:
		return m.alreadyOver(ref, c.Before, high)
	default:
		return m.value(ref) > high
	}
}

// from 「从多少」取哪一段：平常是整个发布前那一段；它高过平时（里面坏过一阵）或发布前就在变差的，取最后几分钟的
func (m verdictMetric) from(c *model.ReleaseCompare, high float64) *model.ReleaseWindow {
	if enoughRequests(c.Lately) && (m.value(c.Before) > high || m.wasOver(c, high)) {
		return c.Lately
	}
	return c.Before
}

// startOf 「从多少到多少」的「从」取哪一段；没有可写的为 nil：发布前没有几个请求，或碰巧比之后还高（写到了多少、平时最多多少）
func startOf(c *model.ReleaseCompare, v model.ReleaseVerdictMetric) *model.ReleaseWindow {
	for _, m := range verdictMetrics {
		if m.name != v.Metric || c.Before == nil {
			continue
		}
		if w := m.from(c, v.High); enoughRequests(w) && !(v.Worse && m.value(w) >= v.After) {
			return w
		}
	}
	return nil
}

// looksWorse 这一段（整个发布后，或换完之后）看着变差了：高过平时，并且不是发布前就那样
func (m verdictMetric) looksWorse(c *model.ReleaseCompare, w *model.ReleaseWindow, high float64) bool {
	return m.value(w) > high && (!m.wasOver(c, high) || m.clearlyWorse(justBefore(c), w))
}

// certain 这一段高过平时不只是碰巧
func (m verdictMetric) certain(c *model.ReleaseCompare, w *model.ReleaseWindow, high float64) bool {
	before := m.from(c, high)
	if !enoughRequests(before) {
		before = nil
	}
	return m.notByChance(w, before, high)
}

// extraReads 至少多久才判（0 = VerdictMinDuration）；要用时才查的两段：发布前最后几分钟、换完之后；asUsual 看着变差的这一段，是不是平时就会这样（不查 ClickHouse；nil = 不看）
type extraReads struct {
	least           time.Duration
	lately, settled func() (*model.ReleaseWindow, error)
	asUsual         func(m verdictMetric, w *model.ReleaseWindow, high float64) usualReason
	gone            goneReads
}

// usualReason 高过上沿、可是平时就会这样：前几天这个时候都这样，或只因为慢的（失败多的）接口用得多了
type usualReason struct{ daily, mix bool }

func (r usualReason) any() bool { return r.daily || r.mix }

// judgeCompare 判一次发布（c.Before、c.After 已有）。这次发布没记下当时的范围 → 只给数；发布后不满样本门槛（least、VerdictMinRequests）→ 样本不够；
// 当时没有学好的平时范围 → 判不了；有一项是这次发布带来的变差 → worse；看着变差、换完之后剩下的请求却不够看 → 样本不够；
// 发布前就高过平时、之后没有明显更高的 → already，之后回来了的 → better；只在换版那几分钟高过的 → blip。
// 只看往上走：错误率、延迟变低不算变差。c.Verdict 是先看的那一次判的（没有为 nil）：那时说换版时出过错、慢了一下的，
// 定下来时不因为请求多了、冲淡了就不提
func judgeCompare(c *model.ReleaseCompare, usual map[string]model.ReleaseUsualRange, recorded bool, read extraReads) error {
	first := c.Verdict
	v := &model.ReleaseVerdict{Status: model.ReleaseVerdictNormal, Metrics: []model.ReleaseVerdictMetric{}}
	c.Verdict = v
	if !recorded {
		v.Status = model.ReleaseVerdictNotRecorded
		return nil
	}
	from, err1 := time.Parse(time.RFC3339, c.After.From)
	to, err2 := time.Parse(time.RFC3339, c.After.To)
	short := err1 != nil || err2 != nil || to.Sub(from) < cmp.Or(read.least, VerdictMinDuration)
	var gone *model.ReleaseVerdictMetric
	if !short {
		var err error
		if gone, err = judgeGone(c, read); err != nil {
			c.Verdict = nil
			return err
		}
		if gone == nil { // 先看的那一次没了、后来又接得到了：没了过，不因为合起来又多了就不提（回来了没有另看）
			gone = goneBefore(first)
		}
	}
	if short || !enoughRequests(c.After) {
		if v.Status = model.ReleaseVerdictFewSamples; gone != nil {
			v.Status, v.Metrics = model.ReleaseVerdictWorse, append(v.Metrics, *gone)
		}
		return nil
	}
	known := func(m verdictMetric) (float64, bool) {
		r, ok := usual[m.name]
		return r.High, ok && !r.Learning
	}
	if err := readExtra(c, first, known, read); err != nil {
		c.Verdict = nil
		return err
	}
	excused := func(m verdictMetric, w *model.ReleaseWindow, high float64) (why usualReason) {
		if read.asUsual != nil {
			why = read.asUsual(m, w, high)
		}
		return why
	}
	unsure, still, better, blip := false, false, false, false
	for _, m := range verdictMetrics {
		high, ok := known(m)
		if !ok {
			continue
		}
		one := model.ReleaseVerdictMetric{Metric: m.name, After: m.value(c.After), High: high}
		w := c.After // 说好没好的那一段：看着变差的看换完之后
		if m.looksWorse(c, c.After, high) {
			switch certain := m.certain(c, c.After, high); {
			case !enoughRequests(c.Settled):
				unsure = unsure || certain && !excused(m, c.After, high).any()
			case m.looksWorse(c, c.Settled, high) && m.certain(c, c.Settled, high):
				if why := excused(m, c.Settled, high); why.any() {
					one.Daily, one.Mix, w = why.daily, why.mix, c.Settled
					break
				}
				one.Worse, v.Status = true, model.ReleaseVerdictWorse
			default:
				w = c.Settled
				one.Blip = certain || m.value(w) <= high
			}
		} else if blipped(first, m) && enoughRequests(c.Settled) {
			w, one.Blip = c.Settled, true
		}
		blip = blip || one.Blip
		switch wasOver := m.wasOver(c, high); {
		case one.Worse || !wasOver:
		case m.value(w) > high:
			one.Already, still = true, true
		case m.clearlyWorse(w, justBefore(c)):
			one.Already, better = true, true
		}
		one.ByChance = one.After > high && !one.Worse && !one.Already && !one.Blip && !one.Daily && !one.Mix
		v.Metrics = append(v.Metrics, one)
	}
	if gone != nil {
		v.Status, v.Metrics = model.ReleaseVerdictWorse, append([]model.ReleaseVerdictMetric{*gone}, v.Metrics...)
		return nil
	}
	switch {
	case len(v.Metrics) == 0:
		v.Status = model.ReleaseVerdictNoBaseline
	case v.Status == model.ReleaseVerdictWorse:
	case unsure:
		v.Status, v.Metrics = model.ReleaseVerdictFewSamples, []model.ReleaseVerdictMetric{}
	case still:
		v.Status = model.ReleaseVerdictAlready
	case better:
		v.Status = model.ReleaseVerdictBetter
	case blip:
		v.Status = model.ReleaseVerdictBlip
	}
	return nil
}

// blipped 先看的那一次说这一项只在换版时变差过
func blipped(first *model.ReleaseVerdict, m verdictMetric) bool {
	return first != nil && slices.ContainsFunc(first.Metrics, func(one model.ReleaseVerdictMetric) bool { return one.Metric == m.name && one.Blip })
}

// readExtra 前后有一边高过平时时查发布前最后几分钟；整个发布后看着变差时（或先看的那一次说只在换版时变差过）再查换完之后那一段。
// 平常的发布都不查
func readExtra(c *model.ReleaseCompare, first *model.ReleaseVerdict, known func(verdictMetric) (float64, bool), read extraReads) error {
	some := func(is func(m verdictMetric, high float64) bool) bool {
		return slices.ContainsFunc(verdictMetrics, func(m verdictMetric) bool {
			high, ok := known(m)
			return ok && is(m, high)
		})
	}
	var err error
	if c.Lately == nil && enoughRequests(c.Before) && some(func(m verdictMetric, high float64) bool { return m.value(c.After) > high || m.value(c.Before) > high }) {
		if c.Lately, err = read.lately(); err != nil {
			return err
		}
	}
	if some(func(m verdictMetric, high float64) bool { return m.looksWorse(c, c.After, high) || blipped(first, m) }) {
		if c.Settled, err = read.settled(); err != nil {
			return err
		}
		c.Switching = switchingOf(c.After, c.Settled)
	}
	return nil
}
