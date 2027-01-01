package model

import (
	"slices"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/middleware"
)

// MiddlewareHistory 一套数据库、缓存最近一段时间的曲线。没有数的那几格没有点
type MiddlewareHistory struct {
	ID     string            `json:"id"`
	Start  string            `json:"start"`
	End    string            `json:"end"`
	Curves []MiddlewareCurve `json:"curves"`
}

// MiddlewareCurve 一条曲线：Key 见 model_v3/middleware 的 Curve*；Pod 是哪一个实例，说的是整套的为空串
type MiddlewareCurve struct {
	Pod    string            `json:"pod"`
	Role   string            `json:"role"`
	Key    string            `json:"key"`
	Points []TimeSeriesPoint `json:"points"`
}

// HistoryParams 问 Station 要这一套各实例window 那一段的曲线；同一个 Pod 里的几个实例只问一次
func (s *MiddlewareSystem) HistoryParams(window command.TimeWindow) command.QueryMetricsParams {
	params := command.QueryMetricsParams{SubAction: command.MetricsMiddlewareHistory, Namespace: s.Namespace, Since: window.Since, StartTime: window.StartTime, EndTime: window.EndTime}
	for i := range s.Instances {
		if pod := s.Instances[i].Pod; !slices.Contains(params.Pods, pod) {
			params.Pods = append(params.Pods, pod)
		}
	}
	return params
}

// MiddlewareCurvesOf 按清单里实例的先后（主在前）排，整套的在最前
func MiddlewareCurvesOf(instances []MiddlewareInstance, curves []middleware.Curve) []MiddlewareCurve {
	out := []MiddlewareCurve{}
	take := func(pod, role string) {
		for _, c := range curves {
			if c.Pod != pod {
				continue
			}
			one := MiddlewareCurve{Pod: pod, Role: role, Key: c.Key, Points: make([]TimeSeriesPoint, len(c.Points))}
			for i, p := range c.Points {
				one.Points[i] = TimeSeriesPoint{Timestamp: p.Timestamp.UTC().Format(time.RFC3339), Value: p.Value}
			}
			out = append(out, one)
		}
	}
	take("", "")
	for _, i := range instances {
		if i.Role != middleware.RoleSentinel { // 与 Redis 在同一个 Pod 里的，数是 Redis 的
			take(i.Pod, i.Role)
		}
	}
	return out
}
