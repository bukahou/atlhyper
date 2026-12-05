package aiops

import "math"

// 页面上画「平时的范围」的几项基线指标名（提取器写、读的一侧取，同一份）
const (
	MetricAPMP99Latency     = "apm_p99_latency"
	MetricRuntimeGoroutines = "runtime_goroutines"
	MetricRuntimeHeapBytes  = "runtime_heap_bytes"
)

// MinServiceRequests 一个窗口里至少这么多请求，服务的 P99 与错误率才算数：请求太少时 P99 只是最慢的那一两个请求，
// 错误率一个请求就差几十个百分点；低流量服务的窗口里常常只有几个极快、不出错的健康检查，学进基线会把平时的范围压到远离真实请求。
// 基线只学、只判请求够数的窗口；方案成功条件判 P99 / 错误率用同一个门槛（上沿学自哪种窗口，就拿同一种窗口来判）
const MinServiceRequests = 30

// 平时范围的 σ 下限：基线从没波动过（σ≈0）时范围会收成一条线，任何一点抖动都算出了范围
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

// UsualRangeOf 平时的范围：EMA ± AnomalyThreshold·σ（与异常检测同一个 k），σ 按指标取下限
func UsualRangeOf(st *BaselineState) UsualRange {
	sigma := math.Max(math.Sqrt(math.Max(st.Variance, 0)), usualSigmaFloor(st.MetricName, st.EMA))
	spread := AnomalyThreshold * sigma
	return UsualRange{
		EMA: st.EMA, Low: math.Max(st.EMA-spread, 0), High: st.EMA + spread,
		Learning: st.Count <= int64(ColdStartMinCount), Samples: st.Count,
	}
}

func usualSigmaFloor(metric string, ema float64) float64 {
	switch metric {
	case "apm_error_rate":
		return UsualErrorRateSigmaFloor
	case "error_rate":
		return UsualIngressErrorRateSigmaFloor
	}
	return UsualSigmaFloorRatio * math.Abs(ema)
}
