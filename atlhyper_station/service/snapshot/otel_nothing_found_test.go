package snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
	"AtlHyper/model/metrics"
	"AtlHyper/model/slo"
)

// listsRepo 概览的每一路这一轮怎样：有、查到了但一行都没有、没查到
type listsRepo struct {
	repository.OTelDashboardRepository
	found, fail bool
	// sampledAt 入口指标这段时间最晚的样本；nil = 一个样本都没有
	sampledAt *time.Time
}

func answer[T any](q *listsRepo, one T) (none T, err error) {
	switch {
	case q.fail:
		return none, errors.New("timeout")
	case q.found:
		return one, nil
	}
	return none, nil
}

func (q *listsRepo) ListAPMOperations(context.Context) ([]apm.OperationStats, error) {
	return answer(q, []apm.OperationStats{{ServiceName: "checkout"}})
}

func (q *listsRepo) ListRecentTraces(context.Context, int) ([]apm.TraceSummary, error) {
	return answer(q, []apm.TraceSummary{{TraceId: "t1"}})
}

func (q *listsRepo) ListAllNodeMetrics(context.Context) ([]metrics.NodeMetrics, error) {
	return answer(q, []metrics.NodeMetrics{{NodeName: "node-1"}})
}

func (q *listsRepo) ListIngressSLO(context.Context, time.Duration) ([]slo.IngressSLO, *slo.SLOWindowCoverage, error) {
	list, err := answer(q, []slo.IngressSLO{{ServiceKey: "shop/checkout", TotalRequests: 4, TotalErrors: 4, ErrorRate: 100}})
	return list, &slo.SLOWindowCoverage{IdleBackends: []string{}, LastAt: q.sampledAt}, err
}

func (q *listsRepo) LatestRuntimeByService(context.Context) ([]apm.ServiceRuntimeNow, error) {
	return answer(q, []apm.ServiceRuntimeNow{{Service: "checkout"}})
}

func (q *listsRepo) LatestVolumeUsage(context.Context) ([]metrics.VolumeUsageNow, error) {
	return answer(q, []metrics.VolumeUsageNow{{PVC: "data"}})
}

func (q *listsRepo) ListMachineMetrics(context.Context) ([]metrics.NodeMetrics, error) {
	return answer(q, []metrics.NodeMetrics{{NodeName: "mac-1"}})
}

func (q *listsRepo) ListMachineScripts(context.Context) ([]machine.Script, error) {
	return answer(q, []machine.Script{{Machine: "mac-1"}})
}

func (q *listsRepo) ListMachineContainers(context.Context) ([]machine.Containers, error) {
	return answer(q, []machine.Containers{{Machine: "mac-1"}})
}

func (q *listsRepo) RecentTelemetryIntake(context.Context) (*cluster.TelemetryIntake, error) {
	return answer(q, &cluster.TelemetryIntake{QueuePct: 3})
}

func (q *listsRepo) MachineLogDrops() []machine.LogDrop { return []machine.LogDrop{{Machine: "mac-1"}} }
func (q *listsRepo) MachineAppDrops() []machine.AppDrop { return []machine.AppDrop{{Machine: "mac-1"}} }

func newListsService(q *listsRepo) *snapshotService {
	s := newDedupService(&dedupCounters{}, nil, nil)
	q.OTelDashboardRepository, s.dashboardRepo, s.runtimeNow = s.dashboardRepo, q, q
	WithVolumesNow(q)(s)
	WithTelemetryIntake(q)(s)
	WithMachines(MachineSources{Metrics: q, Scripts: q, Containers: q, Drops: q})(s)
	return s
}

// rowsOf 各路这一份里有几行
func rowsOf(snap *cluster.OTelSnapshot) map[string]int {
	intake := 0
	if snap.Intake != nil {
		intake = 1
	}
	return map[string]int{
		"接口统计": len(snap.APMOperations), "最近的请求": len(snap.RecentTraces), "节点": len(snap.MetricsNodes), "入口": len(snap.SLOIngress),
		"运行时": len(snap.RuntimeNow), "存储卷": len(snap.VolumesNow), "机器": len(snap.Machines), "脚本": len(snap.MachineScripts),
		"容器": len(snap.MachineContainers), "收与写": intake,
	}
}

// 每一路都一样：没查到才沿用上一份；查到了、一行都没有就是没有（不停在最后一次有的样子）。命中缓存的轮次与缓存里的那一份一样
func TestGetOTelSnapshot_NothingFoundIsNotLastFound(t *testing.T) {
	q := &listsRepo{found: true}
	s := newListsService(q)
	for _, step := range []struct {
		name        string
		found, fail bool
		cached      bool
		rows        int
	}{
		{name: "有", found: true, rows: 1},
		{name: "命中缓存", cached: true, rows: 1},
		{name: "没查到", fail: true, rows: 1},
		{name: "没查到之后命中缓存", cached: true, rows: 1},
		{name: "查到了，一行都没有", rows: 0},
		{name: "一行都没有之后没查到", fail: true, rows: 0},
	} {
		q.found, q.fail = step.found, step.fail
		if !step.cached {
			s.otelDashboardCacheTime = time.Time{}
		}
		snap := s.getOTelSnapshot(t.Context())
		for list, rows := range rowsOf(snap) {
			if rows != step.rows {
				t.Errorf("%s：%s 有 %d 行，要 %d 行", step.name, list, rows, step.rows)
			}
		}
		if len(snap.MachineLogDrops) != 1 || len(snap.MachineAppDrops) != 1 {
			t.Errorf("%s：没收下的数每一份都要带：%v %v", step.name, snap.MachineLogDrops, snap.MachineAppDrops)
		}
	}
}

// 沿用上一份的每一路都标出来，带上最后一次查到的时刻；从来没查到过的标没有可沿用的
func TestGetOTelSnapshot_EveryReusedListIsMarked(t *testing.T) {
	signals := []string{cluster.OTelSignalAPMOperations, cluster.OTelSignalRecentTraces, cluster.OTelSignalVolumes, cluster.OTelSignalMachines,
		cluster.OTelSignalMachineScripts, cluster.OTelSignalMachineContainers, cluster.OTelSignalIntake}
	q := &listsRepo{fail: true}
	s := newListsService(q)
	never := s.getOTelSnapshot(t.Context())
	q.found, q.fail, s.otelDashboardCacheTime = true, false, time.Time{}
	s.getOTelSnapshot(t.Context())
	okAt := s.otelDashboardCacheTime
	q.fail, s.otelDashboardCacheTime = true, time.Time{}
	reused := s.getOTelSnapshot(t.Context())
	for _, signal := range signals {
		if k := staleOf(never, signal); k == nil || !k.Unavailable {
			t.Errorf("%s 一次都没查到过，应标没有可沿用的：%+v", signal, k)
		}
		if at, ok := reused.ReusedFrom(signal); !ok || !at.Equal(okAt) {
			t.Errorf("%s 沿用着上一份，应标出来并带上 %v：%v %v", signal, okAt, at, ok)
		}
	}
}

// 入口：指标在来、只是没有请求，送一份空的；这段时间一个样本都没有的不送，主控照「不知道」算
func TestGetOTelSnapshot_IngressWithoutRequests(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		name string
		q    listsRepo
		sent bool
	}{
		{"有请求", listsRepo{found: true, sampledAt: &now}, true},
		{"没有请求", listsRepo{sampledAt: &now}, true},
		{"一个样本都没有", listsRepo{}, false},
		{"没查到，也没有上一份", listsRepo{fail: true, sampledAt: &now}, false},
	} {
		snap := newListsService(&c.q).getOTelSnapshot(t.Context())
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatal(err)
		}
		if sent := strings.Contains(string(raw), `"sloIngress":[`); sent != c.sent {
			t.Errorf("%s：送出去的带不带入口 %v，要 %v", c.name, sent, c.sent)
		}
	}
}
