// series_step.go 曲线的桶长与每个桶实际覆盖多久：Agent 现查与主控按整点合出来的用同一套。

package apm

import "time"

// 各统计一次最多给多少行：现查的与按整点合出来的同一个上限
const (
	MaxServicesSeriesRows = 6000 // 各服务的曲线一共多少个点
	MaxListOperations     = 5000 // 接口（按请求数从多到少）
	MaxCallerEdges        = 2000 // 调用一侧的组（按调用次数从多到少）
)

// DetailSeriesStep 服务详情曲线的桶长（秒）：随范围变粗，60–180 个点
func DetailSeriesStep(sec int64) int64 {
	switch {
	case sec <= 3600:
		return 60
	case sec <= 21600:
		return 300
	case sec <= 86400:
		return 900
	case sec <= 604800:
		return 3600
	default:
		return 14400
	}
}

// listSeriesSteps 服务列表迷你曲线可取的桶长（秒）：取整的分钟、小时，页面写得出「每点 6 小时」
var listSeriesSteps = []int64{60, 120, 300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400}

// ListSeriesStep 服务列表迷你曲线的桶长（秒）：不少于范围的 1/30（不超过约 30 个点）的最短一档
func ListSeriesStep(sec int64) int64 {
	for _, step := range listSeriesSteps {
		if step*30 >= sec {
			return step
		}
	}
	return listSeriesSteps[len(listSeriesSteps)-1]
}

// BucketSeconds 一个桶在 [from, to] 里实际覆盖的秒数（至少 1 秒）：每秒请求数的分母
func BucketSeconds(bucket time.Time, step int64, from, to time.Time) float64 {
	lo, hi := bucket, bucket.Add(time.Duration(step)*time.Second)
	if from.After(lo) {
		lo = from
	}
	if to.Before(hi) {
		hi = to
	}
	if s := hi.Sub(lo).Seconds(); s > 1 {
		return s
	}
	return 1
}

// ErrorGroupStep 错误合并的分桶宽度（秒）：一个窗口大约 60 个桶
func ErrorGroupStep(window time.Duration) int {
	switch {
	case window <= time.Hour:
		return 60
	case window <= 6*time.Hour:
		return 300
	case window <= 24*time.Hour:
		return 1800
	default:
		return 3 * 3600
	}
}
