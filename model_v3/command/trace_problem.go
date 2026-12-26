package command

import "fmt"

// 链路列表只要有问题的那几条（QueryTracesParams.Problem）
const (
	TraceProblemFailed = "failed" // 有段出错的
	TraceProblemSlow   = "slow"   // 有服务处理得比 SlowOver 里它那条线还慢的
)

// MaxTraceSlowLines 一次最多给几个服务的线
const MaxTraceSlowLines = 200

// TraceSlowLine 一个服务处理一次请求超过多久算慢（主控按这个服务平时的范围给）
type TraceSlowLine struct {
	Service   string  `json:"service"`
	Namespace string  `json:"namespace"`
	Env       string  `json:"env"`
	Ms        float64 `json:"ms"`
}

// TraceProblemParams 旧版 Agent 不认这几项（照样按时间与排序给），主控收到后再核一遍
type TraceProblemParams struct {
	Problem  string          `json:"problem,omitempty"`
	SlowOver []TraceSlowLine `json:"slow_over,omitempty"`
}

func (p TraceProblemParams) validate(action string) error {
	switch p.Problem {
	case "":
		if len(p.SlowOver) > 0 {
			return fmt.Errorf("slow_over 只与 problem=%s 一起给", TraceProblemSlow)
		}
		return nil
	case TraceProblemFailed, TraceProblemSlow:
	default:
		return fmt.Errorf("problem 只能是 %s / %s，收到 %q", TraceProblemFailed, TraceProblemSlow, p.Problem)
	}
	if action != TraceListTraces {
		return fmt.Errorf("problem 只给 %s", TraceListTraces)
	}
	if (p.Problem == TraceProblemSlow) != (len(p.SlowOver) > 0) {
		return fmt.Errorf("problem=%s 须给 slow_over，别的不给", TraceProblemSlow)
	}
	if len(p.SlowOver) > MaxTraceSlowLines {
		return fmt.Errorf("slow_over 最多 %d 个服务", MaxTraceSlowLines)
	}
	for _, l := range p.SlowOver {
		if l.Service == "" || l.Ms <= 0 {
			return fmt.Errorf("slow_over 的每一项须有 service 与大于 0 的 ms")
		}
	}
	return nil
}
