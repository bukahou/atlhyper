// metrics_params.go query_metrics 的参数。

package command

import (
	"errors"
	"fmt"
	"time"

	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/metrics"
)

// QueryMetricsParams query_metrics 指令的参数
type QueryMetricsParams struct {
	SubAction string `json:"sub_action,omitempty"` // 见 Metrics* 常量；空 = get_summary
	NodeName  string `json:"node_name,omitempty"`
	Metric    string `json:"metric,omitempty"`
	Since     string `json:"since,omitempty"`
	// get_runtime：哪个服务（service.name）、在哪个命名空间（空 = 不筛）、绝对时间（成对，优先于 since）
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	// Env get_runtime：只看这个环境的（不给 = 全部环境，给空串 = 只要没报环境的）。旧版 Agent 不认这一项（按全部环境查）
	Env       *string `json:"env,omitempty"`
	StartTime string  `json:"start_time,omitempty"`
	EndTime   string  `json:"end_time,omitempty"`
	// get_pod_series：哪个 Pod；get_workload_series：名下 Pod 的起名规则。两者的 Metric 是 cpu / memory
	Pod         string             `json:"pod,omitempty"`
	Owners      []metrics.PodOwner `json:"owners,omitempty"`
	StepSeconds int                `json:"step_seconds,omitempty"`
	// volume_series：哪个 PVC（空 = 命名空间里所有，最多 MaxVolumeSeriesPVCs 个）
	PVC string `json:"pvc,omitempty"`
	// middleware_history：命名空间里的哪几个 Pod
	Pods []string `json:"pods,omitempty"`
	// 以下只给 hour_stats 用
	HourStatsParams
}

// Action 子动作（空按默认）
func (p QueryMetricsParams) Action() string {
	if p.SubAction == "" {
		return MetricsSummary
	}
	return p.SubAction
}

// SinceOr since 换成时长；没给时用 def
func (p QueryMetricsParams) SinceOr(def time.Duration) time.Duration {
	return TimeWindow{Since: p.Since}.SinceOr(def)
}

// Range 从什么时候到什么时候：写了起止照写的，没写时是到 now 为止的 Since（也没写时是 def）
func (p QueryMetricsParams) Range(now time.Time, def time.Duration) (from, to time.Time) {
	return TimeWindow{Since: p.Since, StartTime: p.StartTime, EndTime: p.EndTime}.Range(now, def)
}

// ToParams 转成 Command.Params
func (p QueryMetricsParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作与各子动作的必填项
func (p QueryMetricsParams) Validate() error {
	action := p.Action()
	if !metricsSubActions[action] {
		return fmt.Errorf("未知的指标查询 sub_action: %q", p.SubAction)
	}
	if action == MetricsHourStats {
		return p.HourStatsParams.validate(metricHourParts, history.PartMachineCounts, history.PartSiteCounts)
	} else if p.HourStatsParams.given() {
		return fmt.Errorf("parts / ranges / background 只给 %s", MetricsHourStats)
	}
	switch action {
	case MetricsGetNode, MetricsGetHistory, MetricsNodeDiskFullest, MetricsProgramUsage:
		if p.NodeName == "" {
			return fmt.Errorf("%s 须给出 node_name", action)
		}
	case MetricsGetSeries:
		if p.NodeName == "" || p.Metric == "" {
			return fmt.Errorf("%s 须给出 node_name 与 metric", action)
		}
	case MetricsMiddlewareHistory:
		if p.Namespace == "" || len(p.Pods) == 0 {
			return fmt.Errorf("%s 须给出 namespace 与 pods", action)
		}
	case MetricsCapacityDaily, MetricsCapacityUsage:
		if d, err := ParseSince(p.Since); err == nil && d > MaxCapacitySince {
			return fmt.Errorf("%s 的 since 最多 %s，收到 %q", action, MaxCapacitySince, p.Since)
		}
	case MetricsGetRuntime:
		if p.Service == "" {
			return fmt.Errorf("%s 须给出 service", action)
		}
		if p.Env != nil && len(*p.Env) > maxIDLength {
			return errors.New("env 不超过 128 个字符")
		}
	case MetricsGetPodSeries, MetricsGetWorkloadSeries:
		if err := p.validatePodSeries(action); err != nil {
			return err
		}
	case MetricsVolumeSeries:
		if err := p.validateVolumeSeries(); err != nil {
			return err
		}
	case MetricsIngressSeries:
		if err := validateHistoryStep(action, TimeWindow{StartTime: p.StartTime, EndTime: p.EndTime}, p.StepSeconds); err != nil {
			return err
		}
	}
	if len(p.Namespace) > maxNamespaceLength {
		return fmt.Errorf("namespace 不超过 %d 个字符", maxNamespaceLength)
	}
	return TimeWindow{Since: p.Since, StartTime: p.StartTime, EndTime: p.EndTime}.Validate()
}

// volume_series 的上限：最多几个 PVC、几格（7 天按 5 分钟是 2016 格）
const (
	MaxVolumeSeriesPVCs    = 20
	MaxVolumeSeriesBuckets = 2100
)

// validateVolumeSeries 命名空间必填、名字合法；since 不超过容量的回看上限；格宽是整分钟，格数有上限
func (p QueryMetricsParams) validateVolumeSeries() error {
	if p.Namespace == "" {
		return fmt.Errorf("%s 须给出 namespace", MetricsVolumeSeries)
	}
	if err := ValidateTarget(p.Namespace, p.PVC); err != nil {
		return err
	}
	since, err := ParseSince(p.Since)
	if err != nil || since <= 0 || since > MaxCapacitySince {
		return fmt.Errorf("%s 的 since 须在 0–%s 之间，收到 %q", MetricsVolumeSeries, MaxCapacitySince, p.Since)
	}
	if p.StepSeconds < 60 || p.StepSeconds%60 != 0 {
		return fmt.Errorf("%s 的 step_seconds 须是 60 的整数倍，收到 %d", MetricsVolumeSeries, p.StepSeconds)
	}
	if since/(time.Duration(p.StepSeconds)*time.Second) > MaxVolumeSeriesBuckets {
		return fmt.Errorf("%s 最多 %d 格", MetricsVolumeSeries, MaxVolumeSeriesBuckets)
	}
	return nil
}
