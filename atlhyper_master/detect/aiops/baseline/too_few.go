package baseline

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
)

// 个数太少的不判（aiops.MinFailures）：比例与偏离都很大，背后却只有一两个

// detectPoint 学进一点并判它异不异常；个数太少的（TooFew）照学，判定改成不异常，冷启动期触硬线攒的时长也作废
func detectPoint(state *aiops.BaselineState, p aiops.MetricDataPoint, now int64) *aiops.AnomalyResult {
	_, result := Detect(state, p.Value, now)
	if !p.TooFew {
		return result
	}
	state.BreachSince, state.BreachLastAt, state.BreachPoints = 0, 0, 0
	if result == nil {
		return nil
	}
	quiet := *result
	quiet.IsAnomaly, quiet.AbsoluteBreach = false, false
	return &quiet
}

// tooFewFailures 失败不到 aiops.MinFailures 个，或相对请求数太少、碰巧就能凑出来（aiops.FailuresByChance；平时多少在引擎里另比）；次数不可信（旧 Agent 不带、与成功率对不上）时不知道有几个，不拦
func tooFewFailures(svc apm.APMService) bool {
	return svc.SpanCount > 0 && countsMatchRate(svc) && (svc.ErrorCount < aiops.MinFailures || aiops.FailuresByChance(svc.SpanCount, svc.ErrorCount, 0))
}
