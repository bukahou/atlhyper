package command

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type fakePodSeriesRepo struct {
	namespace, pod, metric string
	owners                 []metrics.PodOwner
	start, end             time.Time
	step                   time.Duration
}

func (f *fakePodSeriesRepo) PodSeries(_ context.Context, namespace, pod, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error) {
	f.namespace, f.pod, f.metric, f.start, f.end, f.step = namespace, pod, metric, start, end, step
	return &metrics.PodSeries{Metric: metric, Points: []metrics.PodSeriesPoint{}}, nil
}

func (f *fakePodSeriesRepo) WorkloadSeries(_ context.Context, namespace string, owners []metrics.PodOwner, metric string, start, end time.Time, step time.Duration) (*metrics.PodSeries, error) {
	f.namespace, f.owners, f.metric, f.start, f.end, f.step = namespace, owners, metric, start, end, step
	return &metrics.PodSeries{Metric: metric, Points: []metrics.PodSeriesPoint{}}, nil
}

func TestExecute_QueryMetrics_PodSeries(t *testing.T) {
	repo := &fakePodSeriesRepo{}
	svc := newTestService(nil, nil, &mock.MetricsQueryRepository{})
	svc.podSeriesQueryRepo = repo
	run := func(params map[string]any) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionQueryMetrics, Source: command.SourceWeb, Params: params})
	}
	window := map[string]any{"namespace": "shop", "metric": "memory", "start_time": "2026-12-01T00:00:00Z", "end_time": "2026-12-01T01:00:00Z", "step_seconds": 60}
	with := func(extra map[string]any) map[string]any {
		m := map[string]any{}
		for k, v := range window {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	if r := run(with(map[string]any{"sub_action": command.MetricsGetPodSeries, "pod": "checkout-1"})); !r.Success || repo.pod != "checkout-1" ||
		repo.metric != metrics.PodMetricMemory || repo.step != time.Minute || !repo.start.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("一个 Pod：%+v %+v", r, repo)
	}
	owners := []any{map[string]any{"name": "db", "ordinal": true}}
	if r := run(with(map[string]any{"sub_action": command.MetricsGetWorkloadSeries, "owners": owners})); !r.Success || len(repo.owners) != 1 || !repo.owners[0].Ordinal {
		t.Fatalf("工作负载：%+v %+v", r, repo)
	}
	if r := run(with(map[string]any{"sub_action": command.MetricsGetPodSeries})); r.Success {
		t.Error("缺 Pod 不执行")
	}
	svc.podSeriesQueryRepo = nil
	if r := run(with(map[string]any{"sub_action": command.MetricsGetPodSeries, "pod": "checkout-1"})); r.Success || r.Code != command.CodeNotConfigured {
		t.Errorf("没接 ClickHouse：%+v", r)
	}
}
