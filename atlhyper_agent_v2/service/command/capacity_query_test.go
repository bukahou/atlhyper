package command

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

type fakeCapacityRepo struct {
	since   time.Duration
	daily   bool
	ns, pvc string
	step    time.Duration
}

func (f *fakeCapacityRepo) LatestVolumeUsage(context.Context) ([]metrics.VolumeUsageNow, error) {
	return nil, nil
}

func (f *fakeCapacityRepo) VolumeSeries(_ context.Context, ns, pvc string, since, step time.Duration) ([]metrics.VolumeSeries, error) {
	f.ns, f.pvc, f.since, f.step = ns, pvc, since, step
	return []metrics.VolumeSeries{{Namespace: ns, PVC: "data-db-0", Points: []metrics.VolumePoint{}}}, nil
}

func (f *fakeCapacityRepo) CapacityDaily(_ context.Context, since time.Duration) (*metrics.CapacityDaily, error) {
	f.since, f.daily = since, true
	return &metrics.CapacityDaily{Nodes: []metrics.NodeMemoryDay{{Node: "worker-1", Day: "2026-12-01", MaxPct: 71}}, Volumes: []metrics.VolumeDay{}}, nil
}

func (f *fakeCapacityRepo) CapacityUsage(_ context.Context, since time.Duration) ([]metrics.ContainerUsage, error) {
	f.since = since
	return []metrics.ContainerUsage{{Namespace: "shop", Pod: "checkout-1", Container: "app", MemP95: 1 << 20}}, nil
}

func TestExecute_QueryMetrics_Capacity(t *testing.T) {
	repo := &fakeCapacityRepo{}
	svc := newTestService(nil, nil, &mock.MetricsQueryRepository{})
	svc.capacityQueryRepo = repo
	run := func(params map[string]any) *command.Result {
		return svc.Execute(context.Background(), &command.Command{ID: "c", Action: command.ActionQueryMetrics, Source: command.SourceWeb, Params: params})
	}

	res := run(map[string]any{"sub_action": command.MetricsCapacityDaily, "since": "48h"})
	if !res.Success || !repo.daily || repo.since != 48*time.Hour || !strings.Contains(res.Output, "worker-1") {
		t.Fatalf("每天的最大值：%+v %+v", res, repo)
	}
	res = run(map[string]any{"sub_action": command.MetricsCapacityUsage})
	if !res.Success || repo.since != command.MaxCapacitySince || !strings.Contains(res.Output, "checkout-1") {
		t.Fatalf("实际用量不给窗口时取最长：%+v %+v", res, repo)
	}
	if res := run(map[string]any{"sub_action": command.MetricsCapacityUsage, "since": "240h"}); res.Success {
		t.Error("超过 8 天的窗口要拒绝")
	}

	res = run(map[string]any{"sub_action": command.MetricsVolumeSeries, "namespace": "data", "pvc": "data-db-0", "since": "168h", "step_seconds": 1800})
	if !res.Success || repo.ns != "data" || repo.pvc != "data-db-0" || repo.since != 168*time.Hour || repo.step != 30*time.Minute || !strings.Contains(res.Output, "data-db-0") {
		t.Fatalf("PVC 用量曲线：%+v %+v", res, repo)
	}
	for name, params := range map[string]map[string]any{
		"缺命名空间":   {"sub_action": command.MetricsVolumeSeries, "since": "1h", "step_seconds": 300},
		"格太多":     {"sub_action": command.MetricsVolumeSeries, "namespace": "data", "since": "168h", "step_seconds": 60},
		"格宽不是整分":  {"sub_action": command.MetricsVolumeSeries, "namespace": "data", "since": "1h", "step_seconds": 90},
		"缺 since": {"sub_action": command.MetricsVolumeSeries, "namespace": "data", "step_seconds": 300},
	} {
		if res := run(params); res.Success {
			t.Errorf("%s 要拒绝", name)
		}
	}

	svc.capacityQueryRepo = nil
	if res := run(map[string]any{"sub_action": command.MetricsCapacityDaily}); res.Success {
		t.Error("没有 ClickHouse 时报失败")
	}
}
