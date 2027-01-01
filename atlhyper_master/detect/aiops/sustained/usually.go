package sustained

import (
	"maps"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// usually.go 过了固定的线的，先看它平时是不是就这样。平时的取法与「持续变差」同一份按小时的统计

// overLine 一个对象从什么时候起过线过得不像平时；这之后的几个小时不当它的平时
type overLine struct {
	since  time.Time
	lately time.Time // 最近一次还是这样；零 = 主控重启前的，还没看过
}

// clusterLogs 集群错误日志那一项的键
const clusterLogs = "logs"

func failingKey(entity string) string { return entity + "|errors" }

// asUsual 和 before 之前的平时比是不是差不多。已经过得不像平时的，before 是那时候，不是现在
func (t *Tracker) asUsual(clusterID, key string, now time.Time, like func(c *clusterTrack, before time.Time) bool) bool {
	if t == nil || t.reader == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	c := t.cluster(clusterID)
	maps.DeleteFunc(c.over, func(_ string, o *overLine) bool { return !o.lately.IsZero() && now.Sub(o.lately) >= forgetAfter })
	before := now
	if o := c.over[key]; o != nil {
		before = o.since
	}
	if like(c, before) {
		return true
	}
	if c.over[key] == nil {
		c.over[key] = &overLine{since: now}
	}
	c.over[key].lately = now
	return false
}

// resumeOver 主控启动：过了固定的线、还没好的那一起，从 since 起不像平时
func (c *clusterTrack) resumeOver(entity, metric string, since time.Time) {
	switch metric {
	case aiops.MetricAPMHighP99Latency:
		c.over[entity] = &overLine{since: since}
	case aiops.MetricLogErrorSpike:
		c.over[clusterLogs] = &overLine{since: since}
	case aiops.MetricAPMHighErrorRate, aiops.MetricAPMErrorRate:
		c.over[failingKey(entity)] = &overLine{since: since}
	}
}

// typical 平时多少：前几天同一时刻各取最高的那一小时，再取中间的一天（哪一天出过故障不算平时），与变差之前的几个小时取高的；
// value 的第二个返回值说这一小时能不能比。没有能比的时 ok 为假
func (u *usual) typical(value func(*hourOf) (float64, bool)) (v float64, ok bool) {
	var days, earlier []float64
	for _, day := range u.sameTime {
		most, any := 0.0, false
		for _, h := range day {
			if one, valid := value(h); valid {
				most, any = max(most, one), true
			}
		}
		if any {
			days = append(days, most)
		}
	}
	for _, h := range u.earlier {
		if h == nil {
			continue
		}
		if one, valid := value(h); valid {
			earlier = append(earlier, one)
		}
	}
	if len(days) > 0 {
		slices.Sort(days)
		v = days[len(days)/2]
	}
	if len(earlier) > 0 {
		if len(days) >= knownDays {
			v = max(v, slices.Min(earlier))
		} else {
			v = max(v, slices.Max(earlier))
		}
	}
	return v, len(days)+len(earlier) > 0
}
