package snapshot

import (
	"context"
	"sync/atomic"
	"testing"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/testutil/mock"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

type switchStore struct{ ready bool }

func (s *switchStore) Ready(context.Context) bool { return s.ready }

// 存储还没就绪：K8s 的状态照常上报；链路、日志、指标、SLO 各路标「没查到」，一个数都不给（空、0 都会被当成真的），也不去一条条查。
// 就绪之后下一轮就有数，不用重启
func TestCollect_StoreNotReady(t *testing.T) {
	var counts dedupCounters
	store := &switchStore{}
	s := newTestService(func(s *snapshotService) {
		s.podRepo = &mock.PodRepository{ListFn: func(context.Context, string, model.ListOptions) ([]cluster.Pod, error) {
			return []cluster.Pod{{Summary: cluster.PodSummary{Name: "checkout-1", Namespace: "shop"}}}, nil
		}}
		with := newDedupService(&counts, []metrics.NodeMetrics{{NodeName: "node-1"}}, nil)
		s.dashboardRepo, s.sloWindowCaches = with.dashboardRepo, with.sloWindowCaches
	})
	for _, opt := range []SnapshotOption{WithStore(store), WithTelemetry(true), WithNodeAgents(true)} {
		opt(s)
	}

	s.RefreshOTel(t.Context())
	snap, err := s.Collect(t.Context())
	if err != nil || len(snap.Pods) != 1 {
		t.Fatalf("K8s 的状态要照常：%v，%d 个 Pod", err, len(snap.Pods))
	}
	otel := snap.OTel
	if otel == nil {
		t.Fatal("要说得出是没查到，不能整份不带")
	}
	for _, signal := range trackedOTelSignals {
		if k := staleOf(otel, signal); k == nil || !k.Unavailable || !k.LastSuccessAt.IsZero() {
			t.Errorf("%s 应标成没查到：%+v", signal, k)
		}
	}
	if otel.MetricsNodes != nil || otel.APMServices != nil || otel.LogsSummary != nil || otel.SLOIngress != nil || otel.MetricsSummary != nil || otel.Freshness != nil {
		t.Errorf("没查到的不能给空的一份：%+v", otel)
	}
	if !otel.NodeAgentsInstalled || otel.NodeMetricsOverdue {
		t.Errorf("装了各台节点的 Agent，没查到时不说它们送不到：%+v", otel)
	}
	if n := atomic.LoadInt32(&counts.listNodes); n != 0 {
		t.Errorf("没就绪时不该一条条去查，查了 %d 次", n)
	}

	store.ready = true
	s.RefreshOTel(t.Context())
	if snap, err = s.Collect(t.Context()); err != nil || len(snap.OTel.MetricsNodes) != 1 || len(snap.OTel.StaleSignals) != 0 {
		t.Errorf("就绪之后下一轮就该有数：%v %+v", err, snap.OTel)
	}
}
