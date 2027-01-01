package podmetrics

import (
	"context"
	"fmt"
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

const (
	// cacheTTL kubelet 统计 30 秒采一次，同一份结果在这段时间里共用
	cacheTTL = 30 * time.Second
	// staleAfter 最后一个点离时间范围的终点超过这么久算断（4 个采集间隔）
	staleAfter = 2 * time.Minute
	maxOwners  = command.MaxPodOwners
)

// Service 见 PodMetrics
type Service struct {
	src   Source
	snaps SnapshotReader
	now   func() time.Time
}

var _ PodMetrics = (*Service)(nil)

// NewPodMetricsService 创建 Pod 曲线的组装服务
func NewPodMetricsService(src Source, snaps SnapshotReader) *Service {
	return &Service{src: src, snaps: snaps, now: time.Now}
}

// PodSeries 见 PodMetrics
func (s *Service) PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w Window) (*model.PodSeriesView, error) {
	if !metrics.IsPodMetric(metric) || namespace == "" || pod == "" {
		return nil, fmt.Errorf("%w：须给出命名空间、Pod 与 cpu / memory", ErrInvalidParams)
	}
	w, err := w.aligned()
	if err != nil {
		return nil, err
	}
	var containers []containerResources
	if snap, _ := s.snaps.GetSnapshot(clusterID); snap != nil {
		for i := range snap.Pods {
			if p := &snap.Pods[i]; p.Summary.Namespace == namespace && p.Summary.Name == pod {
				containers = podContainers(p)
			}
		}
	}
	q := command.QueryMetricsParams{SubAction: command.MetricsGetPodSeries, Namespace: namespace, Pod: pod, Metric: metric}
	return s.fetch(ctx, clusterID, q, w, containers)
}

// WorkloadSeries 见 PodMetrics
func (s *Service) WorkloadSeries(ctx context.Context, clusterID, namespace, kind, name, metric string, w Window) (*model.PodSeriesView, error) {
	if !metrics.IsPodMetric(metric) || !workloadKinds[kind] || namespace == "" || name == "" {
		return nil, fmt.Errorf("%w：须给出命名空间、名字、deployment / statefulset / daemonset 与 cpu / memory", ErrInvalidParams)
	}
	w, err := w.aligned()
	if err != nil {
		return nil, err
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	owners, tpl, found := workloadOf(snap, namespace, kind, name)
	if !found {
		return nil, ErrWorkloadNotFound
	}
	containers := templateContainers(tpl)
	if len(owners) == 0 { // Deployment 还没有 ReplicaSet：名下没有 Pod
		return view(metric, w, containers, &metrics.PodSeries{}, s.now()), nil
	}
	q := command.QueryMetricsParams{SubAction: command.MetricsGetWorkloadSeries, Namespace: namespace, Owners: owners, Metric: metric}
	return s.fetch(ctx, clusterID, q, w, containers)
}

func (s *Service) fetch(ctx context.Context, clusterID string, q command.QueryMetricsParams, w Window, containers []containerResources) (*model.PodSeriesView, error) {
	q.StartTime, q.EndTime, q.StepSeconds = w.From.Format(time.RFC3339), w.To.Format(time.RFC3339), int(w.Step/time.Second)
	var data metrics.PodSeries
	if err := s.src.RunInto(ctx, clusterID, command.ActionQueryMetrics, q, cacheTTL, &data); err != nil {
		return nil, err
	}
	return view(q.Metric, w, containers, &data, s.now()), nil
}

// view 组装成页面直接画的样子：占上限的百分比、数据有多新、CPU 有没有被限流
func view(metric string, w Window, containers []containerResources, data *metrics.PodSeries, now time.Time) *model.PodSeriesView {
	request, limit := totals(containers, metric)
	out := &model.PodSeriesView{Metric: metric, Unit: model.PodUnitBytes, Limit: limit, Request: request,
		StepSeconds: int(w.Step / time.Second), Points: make([]model.PodSeriesPoint, 0, len(data.Points))}
	if metric == metrics.PodMetricCPU {
		out.Unit = model.PodUnitCores
		out.Throttling = throttlingView(data, containers)
	}
	for _, p := range data.Points {
		out.Points = append(out.Points, model.PodSeriesPoint{At: p.At, Value: p.Avg, Max: p.Max,
			LimitRatio: ratio(p.Avg, limit), MaxLimitRatio: ratio(p.Max, limit), Pods: p.Pods})
	}
	end := w.To
	if now.Before(end) {
		end = now
	}
	out.Freshness.Stale = true
	if last, err := time.Parse(time.RFC3339, data.LastAt); err == nil {
		at := last.UTC().Format(time.RFC3339)
		out.Freshness.LastAt = &at
		out.Freshness.Stale = end.Sub(last) > staleAfter
	}
	return out
}

// ratio 占上限的百分比（一位小数）；没有上限为 nil
func ratio(v float64, limit *float64) *float64 {
	if limit == nil || *limit <= 0 {
		return nil
	}
	r := math.Round(v / *limit * 1000) / 10
	return &r
}
