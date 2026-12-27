package query

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

func TestOverviewSignals_SiteSeries(t *testing.T) {
	end := time.Date(2026, 11, 30, 5, 59, 0, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		SLOTimeSeries: []cluster.SLOServiceTimeSeries{
			{ServiceName: "a", Points: []cluster.SLOTimePoint{
				{Timestamp: end, RPS: 30, ErrorRate: 2, P95Ms: 100},
				{Timestamp: end.Add(-2 * time.Minute), RPS: 0},
			}},
			{ServiceName: "b", Points: []cluster.SLOTimePoint{
				{Timestamp: end.Add(20 * time.Second), RPS: 10, ErrorRate: 10, P95Ms: 500},
			}},
		},
		SLOIngress:   []slo.IngressSLO{{ServiceKey: "a", DisplayName: "shop.example.com", RPS: 30, P95Ms: 100}, {ServiceKey: "b", RPS: 10, P95Ms: 500}},
		SLOSummary:   &slo.SLOSummary{TotalServices: 2, HealthyServices: 1},
		MetricsNodes: []metrics.NodeMetrics{{NodeName: "n1", Memory: metrics.NodeMemory{UsagePct: 40}}, {NodeName: "n2", Memory: metrics.NodeMemory{UsagePct: 71}}},
	}}
	s := overviewSignals(snap)
	if len(s.Minutes) != 60 || !s.Minutes[59].Equal(end) || len(s.RPS) != 60 {
		t.Fatalf("时间轴：%d 点，最后 %v", len(s.Minutes), s.Minutes[len(s.Minutes)-1])
	}
	// 最后一分钟：请求量相加，错误率按请求量加权；旧版 Agent 没带全站时序时 P95 没有（⛔ 不拿各入口 P95 加权平均充数）
	if *s.RPS[59] != 40 || *s.ErrorPct[59] != 4 || s.P95Ms[59] != nil {
		t.Errorf("最后一分钟：%v %v %v", *s.RPS[59], *s.ErrorPct[59], s.P95Ms[59])
	}
	// 有点但没请求：请求量 0，错误率与 P95 没有；没有点的分钟全是 nil
	if *s.RPS[57] != 0 || s.ErrorPct[57] != nil || s.P95Ms[57] != nil || s.RPS[58] != nil {
		t.Errorf("没有请求 / 没有点：%v %v %v %v", s.RPS[57], s.ErrorPct[57], s.P95Ms[57], s.RPS[58])
	}
	if s.Ingresses[0].Name != "b" || s.Ingresses[1].Name != "shop.example.com" {
		t.Errorf("入口按 P95 从高到低、没有显示名用服务键：%+v", s.Ingresses)
	}
	if len(s.Basis) != 1 || s.Basis[0] != "metrics" {
		t.Errorf("依据：%v", s.Basis)
	}
}

func TestOverviewSignals_NoOTel(t *testing.T) {
	s := overviewSignals(&cluster.ClusterSnapshot{Events: []cluster.Event{{Reason: "BackOff"}}})
	if len(s.Minutes) != 0 || len(s.Basis) != 1 || s.Basis[0] != "k8s_events" {
		t.Errorf("%+v", s)
	}
}

// Agent 带了全站时序：全站的三条线都用它（P95 是各入口的延迟桶相加后取的分位）；P95 相加不了的分钟没有
func TestOverviewSignals_AgentSiteSeries(t *testing.T) {
	end := time.Date(2026, 11, 30, 5, 59, 0, 0, time.UTC)
	p95 := 75.0
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		SLOTimeSeries: []cluster.SLOServiceTimeSeries{{ServiceName: "a", Points: []cluster.SLOTimePoint{{Timestamp: end, RPS: 30, P95Ms: 100}}}},
		SLOSiteSeries: []cluster.SLOSitePoint{
			{Timestamp: end, RPS: 10, ErrorRate: 1, P95Ms: &p95},
			{Timestamp: end.Add(-time.Minute), RPS: 8},
		},
	}}
	s := overviewSignals(snap)
	if len(s.Minutes) != 60 || *s.RPS[59] != 10 || *s.ErrorPct[59] != 1 || *s.P95Ms[59] != 75 || *s.RPS[58] != 8 || s.P95Ms[58] != nil || s.RPS[57] != nil {
		t.Errorf("全站时序：%v %v %v / %v %v", *s.RPS[59], *s.ErrorPct[59], s.P95Ms[59], s.RPS[58], s.P95Ms[58])
	}
}

// 入口对应的域名：对得上路由的给，对不上的不在里面
func TestOverviewSignals_EntryHosts(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Ingresses: []cluster.Ingress{{Summary: cluster.IngressSummary{Name: "web", Namespace: "shop"}, Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{
			{Host: "shop.example.com", Paths: []cluster.IngressPath{{Path: "/", Backend: &cluster.IngressBackend{Service: &cluster.IngressServiceBackend{Name: "web"}}}}},
		}}}},
		OTel: &cluster.OTelSnapshot{SLOIngress: []slo.IngressSLO{{ServiceKey: slo.ServiceKey("shop", "web")}, {ServiceKey: slo.ServiceKey("shop", "gone")}}},
	}
	if got := overviewSignals(snap).EntryHosts; len(got) != 1 || got[slo.ServiceKey("shop", "web")] != "shop.example.com" {
		t.Errorf("%v", got)
	}
}

// 主控重启之后：曲线由 Station 随每份快照带来，收到第一份就是完整的一小时，不从头画起
func TestGetOverviewSignals_WholeHourFromFirstSnapshot(t *testing.T) {
	store := datahub.NewStore(datahub.Config{})
	now := time.Now().UTC().Truncate(time.Minute)
	otel := &cluster.OTelSnapshot{}
	for i := 59; i >= 0; i-- {
		p95 := 80.0
		otel.SLOSiteSeries = append(otel.SLOSiteSeries, cluster.SLOSitePoint{Timestamp: now.Add(-time.Duration(i) * time.Minute), RPS: 3, P95Ms: &p95})
	}
	if err := store.SetSnapshot("demo", &cluster.ClusterSnapshot{ClusterID: "demo", FetchedAt: now, OTel: otel}); err != nil {
		t.Fatal(err)
	}
	q := NewQueryService(QueryServiceDeps{Store: store})
	sig, err := q.GetOverviewSignals(t.Context(), "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(sig.P95Ms) != 60 || slices.Contains(sig.P95Ms, nil) || slices.Contains(sig.RPS, nil) {
		t.Errorf("P95 %d 个点：%v", len(sig.P95Ms), sig.P95Ms)
	}
}
