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
	since time.Duration
	daily bool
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

	svc.capacityQueryRepo = nil
	if res := run(map[string]any{"sub_action": command.MetricsCapacityDaily}); res.Success {
		t.Error("没有 ClickHouse 时报失败")
	}
}
