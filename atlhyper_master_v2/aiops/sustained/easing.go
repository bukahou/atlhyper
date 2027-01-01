package sustained

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 「在好转」：坏的停了以后，最近 5 分钟的合计还要几分钟才回得来（15 分钟的合计要更久），这几分钟里看上去还差着，其实没有新的坏的进来。
// 在好转时不开、也不往升级（告诉人）推进；计时留着：又坏了接着算，一阵多一阵少的照样会到

const (
	// easedTo 现在不到最近这一阵最多时的几成，算在好转
	easedTo = 0.6
	// easingWithin 与最近多久里最多的时候比：先坏得厉害、后来停在一个轻一些的水平上的，过了这么久就不再算在好转
	easingWithin = 10 * time.Minute
	easingEvery  = time.Minute
)

// eased 5 分钟里来的坏的从 most 个降到了 now 个：少了四成以上，并且不是碰巧少几个（差两倍标准差以上）
func eased(now, most float64) bool {
	return now < easedTo*most && most-now >= 2*math.Sqrt(most)
}

// easing 最近 5 分钟来的坏的（value 数的那一种）比前十分钟里最多的时候少得多
func (r ring) easing(value func(reading) float64) bool {
	if len(r) == 0 {
		return false
	}
	last := r[len(r)-1].at
	now, most, next := r.recent(value), 0.0, last.Add(-easingEvery)
	for i := len(r) - 2; i >= 0 && last.Sub(r[i].at) <= easingWithin; i-- {
		if r[i].at.After(next) {
			continue
		}
		most, next = max(most, r[:i+1].recent(value)), next.Add(-easingEvery)
	}
	return eased(now, most)
}

// Amounts 一项本来就是最近 5 分钟合计的数，最近这一阵的各份
type Amounts []amount

type amount struct {
	at time.Time
	n  float64
}

// Push 收下一份
func (a *Amounts) Push(at time.Time, n float64) {
	keep := 0
	for keep < len(*a) && at.Sub((*a)[keep].at) > easingWithin {
		keep++
	}
	*a = append((*a)[keep:], amount{at, n})
}

// Easing 现在比最近这一阵里最多的时候少得多
func (a Amounts) Easing() bool {
	most := 0.0
	for _, one := range a {
		most = max(most, one.n)
	}
	return len(a) > 0 && eased(a[len(a)-1].n, most)
}

// Easing 一个服务的失败（metric 是错误率）或一共花的时间（metric 是耗时）是不是在好转。
// 看的是同一份「最近 15 分钟」的统计：坏三四分钟就好了的，那份合计还要再差十几分钟。没看过这个服务、别的指标时为假
func (t *Tracker) Easing(clusterID, serviceKey, metric string) bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.clusters[clusterID]
	if c == nil || c.tracks[serviceKey] == nil {
		return false
	}
	if w := c.tracks[serviceKey].watches[metricWatch(metric)]; w != nil && !w.look.Going {
		return true // 请求少的，每分钟的数还说不清时照旧看下面的
	}
	r := c.tracks[serviceKey].ring
	switch {
	case aiops.IsServiceErrorMetric(metric):
		return r.easing(errorsOf)
	case aiops.IsServiceLatencyMetric(metric):
		return r.easing(totalMs)
	}
	return false
}
