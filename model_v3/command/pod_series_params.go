package command

import (
	"errors"
	"fmt"
	"time"

	"AtlHyper/model_v3/metrics"
)

// Pod 资源曲线（get_pod_series / get_workload_series）的取值范围
const (
	MinPodSeriesStep   = 30   // 秒：kubelet 统计 30 秒采一次，再细没有意义
	MaxPodSeriesStep   = 3600 // 秒
	MaxPodSeriesPoints = 1500 // 一次最多几格
	MaxPodOwners       = 20   // 一个工作负载最多带几个控制器（Deployment 名下的 ReplicaSet 默认留 10 个）
	maxK8sNameLength   = 253
)

// validatePodSeries get_pod_series / get_workload_series 的必填项与范围（起止必须给：Master 按格对齐）
func (p QueryMetricsParams) validatePodSeries(action string) error {
	if p.Namespace == "" {
		return fmt.Errorf("%s 须给出 namespace", action)
	}
	if !metrics.IsPodMetric(p.Metric) {
		return fmt.Errorf("%s 的 metric 只能是 %v，收到 %q", action, metrics.PodMetrics, p.Metric)
	}
	switch action {
	case MetricsGetPodSeries:
		if p.Pod == "" || len(p.Pod) > maxK8sNameLength {
			return fmt.Errorf("%s 须给出 pod（不超过 %d 个字符）", action, maxK8sNameLength)
		}
	case MetricsGetWorkloadSeries:
		if len(p.Owners) == 0 || len(p.Owners) > MaxPodOwners {
			return fmt.Errorf("%s 须给出 1–%d 个控制器", action, MaxPodOwners)
		}
		for _, o := range p.Owners {
			if o.Name == "" || len(o.Name) > maxK8sNameLength {
				return fmt.Errorf("%s 的控制器名须为 1–%d 个字符", action, maxK8sNameLength)
			}
		}
	}
	if p.StepSeconds < MinPodSeriesStep || p.StepSeconds > MaxPodSeriesStep {
		return fmt.Errorf("%s 的 step_seconds 须在 %d–%d 之间", action, MinPodSeriesStep, MaxPodSeriesStep)
	}
	if p.StartTime == "" || p.EndTime == "" {
		return fmt.Errorf("%s 须给出 start_time 与 end_time", action)
	}
	start, err1 := time.Parse(time.RFC3339Nano, p.StartTime)
	end, err2 := time.Parse(time.RFC3339Nano, p.EndTime)
	if err1 != nil || err2 != nil {
		return errors.New("start_time / end_time 须为 RFC 3339 时间")
	}
	window := end.Sub(start)
	if window > MaxCapacitySince {
		return fmt.Errorf("%s 的时间范围最多 %s", action, MaxCapacitySince)
	}
	if window/(time.Duration(p.StepSeconds)*time.Second) > MaxPodSeriesPoints {
		return fmt.Errorf("%s 一次最多 %d 格，请放大 step_seconds 或缩短时间范围", action, MaxPodSeriesPoints)
	}
	return nil
}
