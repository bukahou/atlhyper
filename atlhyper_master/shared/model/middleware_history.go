package model

import (
	"slices"
	"time"

	"AtlHyper/model/command"
	"AtlHyper/model/middleware"
)

// MiddlewareHistory 一套数据库、缓存最近一段时间的曲线。没有数的那几格没有点
type MiddlewareHistory struct {
	ID     string            `json:"id"`
	Start  string            `json:"start"`
	End    string            `json:"end"`
	Curves []MiddlewareCurve `json:"curves"`
}

// MiddlewareCurve 一条曲线：Key 见 model/middleware 的 Curve*；Pod 是哪一个实例，说的是整套的为空串。
// Quiet 这一样一直是 0、不必占一张图（见 markQuiet）
type MiddlewareCurve struct {
	Pod    string            `json:"pod"`
	Role   string            `json:"role"`
	Key    string            `json:"key"`
	Quiet  bool              `json:"quiet"`
	Points []TimeSeriesPoint `json:"points"`
}

// quietAtZero 一直是 0 就不必画的几样：没有失败、没有淘汰。别的是 0 也要看（没有连接、没有命令）
var quietAtZero = []string{middleware.CurveFailedPct, middleware.CurveEvicted}

// minDrawnPoints 一条曲线画得出来至少要几个点
const minDrawnPoints = 2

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
	markQuiet(out)
	return out
}

// markQuiet 一张图画的是同一样、同一种角色的几条：画得出来的几条都一直是 0 时，这几条都标成不必画。一条都画不出来的不标
func markQuiet(curves []MiddlewareCurve) {
	type chart struct{ key, role string }
	quiet := map[chart]bool{}
	for _, c := range curves {
		if len(c.Points) < minDrawnPoints || !slices.Contains(quietAtZero, c.Key) {
			continue
		}
		of := chart{c.Key, c.Role}
		before, seen := quiet[of]
		moved := slices.ContainsFunc(c.Points, func(p TimeSeriesPoint) bool { return p.Value != 0 })
		quiet[of] = !moved && (before || !seen)
	}
	for i := range curves {
		curves[i].Quiet = quiet[chart{curves[i].Key, curves[i].Role}]
	}
}
