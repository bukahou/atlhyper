package slo

import (
	"time"

	slomodel "AtlHyper/model_v3/slo"
)

// 状态条一格的状态（按目标判，前端只按它上色）
const (
	BarOK   = "ok"
	BarWarn = "warn" // 没达标，但出错比例不到允许的两倍
	BarCrit = "crit" // 出错比例超过允许的两倍
	BarNone = "none" // 这一格没有请求
)

// Bar 状态条的一格：开始时间（UTC 的 RFC 3339）与状态 ok / warn / crit / none
type Bar struct {
	From  string `json:"from"`
	State string `json:"state"`
}

// BarStateOf 一格的可用性（0–100）对目标（0–100）的状态
func BarStateOf(availability, target float64) string {
	if availability >= target {
		return BarOK
	}
	allowed := 100 - target
	if allowed <= 0 || 100-availability > 2*allowed {
		return BarCrit
	}
	return BarWarn
}

// DomainBars 某个入口最近 n 格（每格 bucket 长，最后一格含 now）的状态：
// 同一格里这个入口的各后端服务按请求数加权求可用性，再对目标判；没有请求的格子是 none
func DomainBars(history []slomodel.SLOHistoryPoint, keys map[string]bool, target float64, now time.Time, bucket time.Duration, n int) []Bar {
	start := now.Truncate(bucket).Add(-time.Duration(n-1) * bucket)
	good := make([]float64, n)
	total := make([]float64, n)
	for _, p := range history {
		if !keys[p.ServiceKey] || p.TotalRequests <= 0 {
			continue
		}
		i := int(p.Timestamp.Sub(start) / bucket)
		if p.Timestamp.Before(start) || i >= n {
			continue
		}
		total[i] += float64(p.TotalRequests)
		good[i] += float64(p.TotalRequests) * p.Availability / 100
	}
	out := make([]Bar, n)
	for i := range out {
		out[i] = Bar{From: start.Add(time.Duration(i) * bucket).UTC().Format(time.RFC3339), State: BarNone}
		if total[i] > 0 {
			out[i].State = BarStateOf(good[i]/total[i]*100, target)
		}
	}
	return out
}
