package alertcond

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// exitRule 事件进行中怎样算回到线内
type exitRule struct {
	hold time.Duration // 回到线内持续多久进入恢复观察
	// dirty 没过线、但这一刻（或两轮之间）有过一次不正常：严格恢复的指标不算回到线内，重新计时
	dirty bool
}

// recoveryOf 事件进行中回到线内多久进入恢复观察；strict = 这段时间里每一次都要正常，不只是没过线。
// 看探测连续失败（高于线）的：每一次都打得开满 ProbeRecoverSeconds（成功一次连续失败就清零，只看过没过线时
// 时好时坏会被当成反复恢复）；说一台机器、它上面一样东西的几项满 machineBackHold；说一套中间件的满 MiddlewareBackAfter；其余回到线内满 clearHold
func recoveryOf(metric, op string) (time.Duration, bool) {
	if metric == MetricProbeFailures && op != model.ConditionOpBelow {
		return time.Duration(model.ProbeRecoverSeconds) * time.Second, true
	}
	switch metric {
	case metricMachineSilent, metricScriptFailed, metricScriptLate, metricContainerStopped, metricDiskFilling, metricHardware:
		return machineBackHold, false
	case metricMiddleware:
		return model.MiddlewareBackAfter, false
	}
	return clearHold, false
}
