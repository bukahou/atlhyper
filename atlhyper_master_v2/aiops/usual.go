package aiops

import "math"

// 页面上画「平时的范围」的几项基线指标名（提取器写、读的一侧取，同一份）
const (
	MetricAPMP99Latency     = "apm_p99_latency"
	MetricRuntimeGoroutines = "runtime_goroutines"
	MetricRuntimeHeapBytes  = "runtime_heap_bytes"
	// MetricDBPoolSaturated 占满的数据库连接池有几个
	MetricDBPoolSaturated = "db_pool_saturated"
)

// MinServiceRequests 一个窗口里至少这么多请求，服务的 P99 与错误率才算数：请求太少时 P99 只是最慢的那一两个请求，
// 错误率一个请求就差几十个百分点；低流量服务的窗口里常常只有几个极快、不出错的健康检查，学进基线会把平时的范围压到远离真实请求。
// 基线只学、只判请求够数的窗口；方案成功条件判 P99 / 错误率用同一个门槛（上沿学自哪种窗口，就拿同一种窗口来判）
const MinServiceRequests = 30

// MinFailures 一个窗口里至少这么多个失败（错误日志同样按条数），「错误率高」「比平时多」才算数：请求很少的服务失败一两个，
// 错误率就有百分之几十；平时没有错误的，一两个就偏离平时无穷多倍。服务、入口、错误日志都按它，只写在这里
const MinFailures = 3

// σ 的下限（平时的范围与异常检测的统计判断共用）：基线从没波动过（σ≈0）时范围会收成一条线，
// 任何一点抖动都算出了范围、都按偏离无穷多个 σ 判成异常。日志条数按平方根，累计重启次数不设下限（见 usualSigmaFloor）
const (
	// UsualSigmaFloorRatio 一般指标的 σ 至少取平时值（EMA）的这个比例
	UsualSigmaFloorRatio = 0.05
	// UsualErrorRateSigmaFloor 链路错误率（0–1 的比例）的 σ 至少这么多：错误率平时常是 0
	UsualErrorRateSigmaFloor = 0.005
	// UsualIngressErrorRateSigmaFloor 入口错误率（0–100 的百分数）的 σ 至少这么多，与链路错误率同一个下限
	UsualIngressErrorRateSigmaFloor = UsualErrorRateSigmaFloor * 100
)

// UsualRange 一项指标平时的范围（引擎内部单位）
type UsualRange struct {
	EMA  float64
	Low  float64 // 不低于 0
	High float64
	// Learning 点数还不够（前 ColdStartMinCount 个点只学习不判异常），范围仅供参考
	Learning bool
	Samples  int64
}

// UsualSigma 一项指标平时的波动：基线算出的 σ 与按指标的下限取大。
// 平时的范围与异常检测都用它，页面上的范围两端就是判异常的边界（OnlyHigherIsWorse 的几项只有高的那一端）
func UsualSigma(metric string, ema, variance float64) float64 {
	return math.Max(math.Sqrt(math.Max(variance, 0)), usualSigmaFloor(metric, ema))
}

// OnlyHigherIsWorse 这项指标只有比平时高才算不好（错误率、耗时、错误与警告日志、协程数与堆）：比平时低是在好转，不算异常。
// 协程数与堆是各 Pod 合起来的，副本少了、刚重启过都会低。
// 坏得久了，坏的那段会被学成平时，修好之后回到正常就是「比平时低」
func OnlyHigherIsWorse(metric string) bool {
	switch metric {
	case "error_rate", "avg_latency", "apm_error_rate", MetricAPMP99Latency, "log_error_count", "log_warn_count", MetricRuntimeGoroutines, MetricRuntimeHeapBytes:
		return true
	}
	return false
}

// UsualRangeOf 平时的范围：EMA ± AnomalyThreshold·σ（与异常检测同一个 k、同一个 σ，见 UsualSigma）；
// 异常检测对 OnlyHigherIsWorse 的几项只看高的那一端
func UsualRangeOf(st *BaselineState) UsualRange {
	spread := AnomalyThreshold * UsualSigma(st.MetricName, st.EMA, st.Variance)
	return UsualRange{
		EMA: st.EMA, Low: math.Max(st.EMA-spread, 0), High: st.EMA + spread,
		Learning: st.Count <= int64(ColdStartMinCount), Samples: st.Count,
	}
}

// usualSigmaFloor 错误率按固定值（平时常是 0）；日志条数按平方根；累计重启次数不设下限；其余按平时值的比例，平时值是 0 的（计数类）下限也是 0，一变就算异常
func usualSigmaFloor(metric string, ema float64) float64 {
	switch metric {
	case "apm_error_rate":
		return UsualErrorRateSigmaFloor
	case "error_rate":
		return UsualIngressErrorRateSigmaFloor
	case "log_error_count", "log_warn_count":
		// 数出来的条数，天然的起伏是平均数的平方根：平时 5 分钟六条，碰巧来十一二条是常事
		return math.Max(math.Sqrt(math.Max(ema, 0)), UsualSigmaFloorRatio*ema)
	case "restart_count", "max_container_restarts":
		// 只增不减的累计数：平时值是历史上重启过多少次，与这一次重启的分量无关；按比例给下限，
		// 重启过 7 次以上的 Pod 再重启 1 次就落在 3σ 以内
		return 0
	}
	return UsualSigmaFloorRatio * math.Abs(ema)
}
