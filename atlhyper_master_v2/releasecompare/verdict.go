package releasecompare

import (
	"math"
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

// Lately 发布前最后几分钟
const Lately = 5 * time.Minute

// verdictMetric 比的一项：错误率（基线里是 apm_error_rate，已换成百分数）、P99（apm_p99_latency，毫秒）
type verdictMetric struct {
	name, baseline string
	value          func(*model.ReleaseWindow) float64
	// clearlyWorse 从 a 到 b 是不是明显又坏了一截
	clearlyWorse func(a, b *model.ReleaseWindow) bool
	// alreadyOver 发布前最后几分钟（lately）是不是真的高过平时最多的 high；before 是整个发布前那一段
	alreadyOver func(lately, before *model.ReleaseWindow, high float64) bool
}

var verdictMetrics = []verdictMetric{
	{"errorPct", "apm_error_rate", func(w *model.ReleaseWindow) float64 { return w.ErrorPct }, failsClearlyMore, failingBefore},
	{"p99Ms", aiops.MetricAPMP99Latency, func(w *model.ReleaseWindow) float64 { return w.P99Ms }, clearlySlower, slowBefore},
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

// judgeCompare 判一次发布（c.Before、c.After 已有）。这次发布没记下当时的范围 → 只给数；发布后不满样本门槛 → 样本不够；
// 当时没有学好的平时范围 → 判不了；有一项是这次发布带来的变差 → worse；发布前就高过平时、之后没有明显更高的 → already，之后回来了的 → better。
// 只看往上走：错误率、延迟变低不算变差。readLately 查发布前最后几分钟（要用时才调）
func judgeCompare(c *model.ReleaseCompare, usual map[string]model.ReleaseUsualRange, recorded bool, readLately func() (*model.ReleaseWindow, error)) error {
	v := &model.ReleaseVerdict{Status: model.ReleaseVerdictNormal, Metrics: []model.ReleaseVerdictMetric{}}
	if !recorded {
		v.Status = model.ReleaseVerdictNotRecorded
		c.Verdict = v
		return nil
	}
	from, err1 := time.Parse(time.RFC3339, c.After.From)
	to, err2 := time.Parse(time.RFC3339, c.After.To)
	if err1 != nil || err2 != nil || to.Sub(from) < VerdictMinDuration || !enoughRequests(c.After) {
		v.Status = model.ReleaseVerdictFewSamples
		c.Verdict = v
		return nil
	}
	known := func(m verdictMetric) (float64, bool) {
		r, ok := usual[m.name]
		return r.High, ok && !r.Learning
	}
	if c.Lately == nil && enoughRequests(c.Before) {
		for _, m := range verdictMetrics {
			if high, ok := known(m); ok && (m.value(c.After) > high || m.value(c.Before) > high) {
				w, err := readLately()
				if err != nil {
					return err
				}
				c.Lately = w
				break
			}
		}
	}
	still, better := false, false
	for _, m := range verdictMetrics {
		high, ok := known(m)
		if !ok {
			continue
		}
		one := model.ReleaseVerdictMetric{Metric: m.name, After: m.value(c.After), High: high}
		over := one.After > high
		switch wasOver := m.wasOver(c, high); {
		case over && (!wasOver || m.clearlyWorse(justBefore(c), c.After)):
			one.Worse, v.Status = true, model.ReleaseVerdictWorse
		case over:
			one.Already, still = true, true
		case wasOver && m.clearlyWorse(c.After, justBefore(c)):
			one.Already, better = true, true
		}
		v.Metrics = append(v.Metrics, one)
	}
	switch {
	case len(v.Metrics) == 0:
		v.Status = model.ReleaseVerdictNoBaseline
	case v.Status == model.ReleaseVerdictWorse:
	case still:
		v.Status = model.ReleaseVerdictAlready
	case better:
		v.Status = model.ReleaseVerdictBetter
	}
	c.Verdict = v
	return nil
}
