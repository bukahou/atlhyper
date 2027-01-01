package command

import (
	"errors"
	"fmt"
	"time"
)

// 按一段绝对时间、指定格宽取曲线（故障链按事件自己的时间轴取历史）
const (
	// TraceEdgeSeries 调用关系（调用方 → 下游服务 / 数据库）按格的 P95 与调用次数；namespace 给了只看这个命名空间里的调用方
	TraceEdgeSeries = "edge_series"
	// MetricsIngressSeries 各入口（按后端服务）按格的请求数与错误率
	MetricsIngressSeries = "ingress_series"
)

const (
	// TelemetryRetention ClickHouse 里遥测数据（链路、指标、探测）留多久：早于它的段取不到
	TelemetryRetention = 7 * 24 * time.Hour
	// MaxHistoryBuckets 按格取曲线一次最多几格（5 分钟一格约 5 天）
	MaxHistoryBuckets = 1500
	// MinHistoryStepSeconds 格宽最细 1 分钟，且须是它的整数倍
	MinHistoryStepSeconds = 60
)

// validateHistoryStep 按格取曲线：起止成对给出（格对齐到确定的时刻）、格宽是整分钟、格数有上限
func validateHistoryStep(action string, w TimeWindow, stepSeconds int) error {
	if w.StartTime == "" {
		return fmt.Errorf("%s 指定格宽时须给出 start_time 与 end_time", action)
	}
	if stepSeconds < MinHistoryStepSeconds || stepSeconds%MinHistoryStepSeconds != 0 {
		return fmt.Errorf("%s 的 step_seconds 须是 %d 的整数倍，收到 %d", action, MinHistoryStepSeconds, stepSeconds)
	}
	start, _ := time.Parse(time.RFC3339Nano, w.StartTime) // 格式已由 TimeWindow.validate 核对
	end, _ := time.Parse(time.RFC3339Nano, w.EndTime)
	if end.Sub(start)/(time.Duration(stepSeconds)*time.Second) > MaxHistoryBuckets {
		return fmt.Errorf("%s 一次最多 %d 格", action, MaxHistoryBuckets)
	}
	return nil
}

// validateTraceStep 链路查询的格宽：error_groups 另有规则；service_series 可给（给了须配起止）；edge_series 必给；其余不收
func (p QueryTracesParams) validateTraceStep(action string) error {
	switch action {
	case TraceErrorGroups:
		return nil
	case TraceEdgeSeries:
		return validateHistoryStep(action, p.TimeWindow, p.StepSeconds)
	case TraceServiceSeries:
		if p.StepSeconds == 0 {
			return nil
		}
		return validateHistoryStep(action, p.TimeWindow, p.StepSeconds)
	}
	if p.StepSeconds != 0 {
		return errors.New("step_seconds 只给 error_groups、service_series、edge_series")
	}
	return nil
}
