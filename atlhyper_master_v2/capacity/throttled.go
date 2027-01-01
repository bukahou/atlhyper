// throttled.go CPU 经常被限流（上限偏低）的判断。实际用量是 30 秒一次的平均，看不出几百毫秒的尖峰，要另看被限流的情况。

package capacity

import (
	"math"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// cfsPeriodMinutes K8s 给 CPU 的一段有多长（100 毫秒，换成分钟）
const cfsPeriodMinutes = 0.1 / 60

// throttledPct 一个 Pod 里的一个容器最近一天算不算经常被限流：算的给占百分之几，不算、没有数时是 0
func throttledPct(t *metrics.ContainerThrottling, p model.CapacityParams) float64 {
	if t == nil || t.Periods <= 0 || t.ThrottledPeriods*cfsPeriodMinutes < p.ThrottledMinutes {
		return 0
	}
	if pct := t.ThrottledPeriods / t.Periods * 100; pct >= p.ThrottledPct {
		return round1(pct)
	}
	return 0
}

// withThrottled 一个容器的 CPU 经常被限流时，不管平均用了多少都算上限不够；没设上限的不会被限
func withThrottled(cpu model.ResourceUse, pct float64) model.ResourceUse {
	if pct == 0 || cpu.Limit == nil || cpu.Verdict == model.RightsizeNoData {
		return cpu
	}
	cpu.ThrottledPct, cpu.Verdict = &pct, model.RightsizeTight
	return cpu
}

// raisedForThrottling 因为被限流建议的上限：现在的上限乘 ThrottledLimitFactor；按用量算出来的更高时用那个
func raisedForThrottling(u model.ResourceUse, byUsage, step float64, p model.CapacityParams) float64 {
	return math.Max(byUsage, roundUp(*u.Limit*p.ThrottledLimitFactor, step))
}
