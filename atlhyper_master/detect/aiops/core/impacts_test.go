package core

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/impact"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

const (
	impactCluster  = "c1"
	coSubject      = "shop/deployment/checkout"
	coPod          = "shop/pod/checkout-7d-a"
	coIncident     = "inc-co"
	impactHost     = "shop.example.com"
	impactHostKey  = "_cluster/host/shop.example.com"
	impactGateway  = "shop/service/gateway"
	impactIngress  = "shop/ingress/gateway"
	impactCheckout = "shop/service/checkout"
)

type fixedProbes map[string]int

func (f fixedProbes) RecentProbeFailures(string, time.Duration) (map[string]int, bool) {
	return f, f != nil
}

// impactSnap 与 Agent 报上来的同形：checkout 的 Pod 没起来（链路里没有它自己的段），gateway 调它的出站段按主机记，
// 失败 gatewayErrors / 600；入口按 K8s Service 的 serviceKey 报 5xx；对外路由把域名转给 gateway
func impactSnap(gatewayErrors int64) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7d-a"}, Labels: map[string]string{"app": "checkout"}}},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
		},
		Routes: []cluster.HostRoute{{Host: impactHost, Backends: []string{"shop/gateway"}}},
		OTel: &cluster.OTelSnapshot{
			APMTopology: &apm.Topology{
				Nodes:       []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}},
				CallerSide:  true,
				CallerEdges: []apm.CallerEdge{{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", Calls: 600, Errors: gatewayErrors}},
			},
			SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/gateway", TotalRequests: 1700, TotalErrors: 29, ErrorRate: 1.7}},
		},
	}
}

// impactEngine 事件存储（真实 SQLite）+ 状态机；checkout 的工作负载开了一起（事件中）
func impactEngine(t *testing.T, probes aiops.ProbeFailureSource, t0 time.Time) *engine {
	t.Helper()
	e := &engine{incidentStore: incident.NewStore(openIncidentRepo(t)), corr: correlator.NewCorrelator(), bgCtx: context.Background(),
		impacts: impact.NewTracker(), probes: probes}
	e.sm = statemachine.NewStateMachine(smTransitions{e}, incident.NewIncidentID)
	risk := &aiops.SubjectRisk{SubjectKey: coSubject, RFinal: 0.8, Lead: podRisk(coPod, 0.8), Members: []*aiops.EntityRisk{podRisk(coPod, 0.8)}}
	e.OnTransition(e.bgCtx, aiops.IncidentTransition{
		Kind: aiops.TransitionCreated, IncidentID: coIncident, ClusterID: impactCluster, SubjectKey: coSubject, RootCause: coPod,
		FromState: aiops.StateHealthy, ToState: aiops.StateIncident, Severity: "high", RFinal: 0.8, PeakRisk: 0.8,
		EpisodeStartedAt: t0, At: t0,
	}, risk)
	e.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: impactCluster, SubjectKey: coSubject, CurrentState: aiops.StateIncident,
		IncidentID: coIncident, EpisodeStartedAt: t0.Unix(), LastRFinal: 0.8, RootCause: coPod})
	return e
}

// impactRound 一轮：按这份快照建依赖图，归并之后算被连带对象
func impactRound(e *engine, snap *cluster.ClusterSnapshot, at time.Time) {
	e.corr.Update(impactCluster, correlator.BuildFromSnapshot(impactCluster, snap, snap.OTel, nil))
	e.updateImpacts(impactCluster, snap, e.updateLinks(impactCluster, map[string]string{coPod: coSubject}, at), at)
}

// 调用方的失败、入口、域名记进源头的 impacts：同一个对象多轮只有一行，首次与最近的时刻、失败次数与峰值取大；
// 三类证据都取到过 ⇒ ok；只在多了对象时发给订阅者；事件进入恢复观察后不再更新
func TestImpacts_RecordedUnderIncident(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, fixedProbes{impactHost: 3}, t0)
	var published []aiops.IncidentAffectedUpdate
	e.SubscribeImpacts(func(u aiops.IncidentAffectedUpdate) { published = append(published, u) })
	ctx := context.Background()

	impactRound(e, impactSnap(6), t0.Add(10*time.Second))
	impactRound(e, impactSnap(27), t0.Add(20*time.Second))
	impactRound(e, impactSnap(10), t0.Add(30*time.Second))

	detail, _ := e.incidentStore.GetIncident(ctx, coIncident)
	if detail.ImpactsStatus != aiops.ImpactsStatusOK || len(detail.ImpactsUnchecked) != 0 {
		t.Fatalf("三类证据都取到过：status %q unchecked %v", detail.ImpactsStatus, detail.ImpactsUnchecked)
	}
	byKey := map[string]aiops.IncidentAffected{}
	for _, a := range detail.Impacts {
		byKey[a.EntityKey] = a
	}
	if len(detail.Impacts) != 3 || detail.ImpactsLimit != nil {
		t.Fatalf("被连带的 = %+v（没到上限 impactsLimit 为空：%v）", detail.Impacts, detail.ImpactsLimit)
	}
	gw := byKey[impactGateway]
	if gw.Via != impactCheckout || gw.Edge != "calls" || gw.Source != aiops.ImpactSourceCallerEdge || gw.FailedCalls != 27 ||
		gw.PeakErrorPct == nil || *gw.PeakErrorPct != 4.5 || !gw.FirstSeen.Equal(t0.Add(10*time.Second)) || !gw.LastSeen.Equal(t0.Add(20*time.Second)) {
		t.Errorf("gateway 一行 = %+v", gw)
	}
	if ing := byKey[impactIngress]; ing.Via != impactGateway || ing.FailedCalls != 29 || ing.Source != aiops.ImpactSourceIngressSLO {
		t.Errorf("入口一行 = %+v", ing)
	}
	if host := byKey[impactHostKey]; host.Via != impactIngress || host.FailedCalls != 3 || host.PeakErrorPct != nil || host.Edge != impact.EdgeServes {
		t.Errorf("域名一行 = %+v", host)
	}
	if len(published) != 1 || !reflect.DeepEqual(published[0].EntityKeys, []string{impactHostKey, impactIngress, impactGateway}) {
		t.Errorf("只在多了对象时发一次：%+v", published)
	}

	// 进入恢复观察：不在进行中 ⇒ 之后的轮不再更新（失败更多也不写）
	e.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: impactCluster, SubjectKey: coSubject, CurrentState: aiops.StateRecovery,
		IncidentID: coIncident, EpisodeStartedAt: t0.Unix(), RootCause: coPod})
	impactRound(e, impactSnap(300), t0.Add(5*time.Minute))
	after, _ := e.incidentStore.GetIncident(ctx, coIncident)
	for _, a := range after.Impacts {
		if a.EntityKey == impactGateway && (a.FailedCalls != 27 || !a.LastSeen.Equal(t0.Add(20*time.Second))) {
			t.Errorf("恢复观察后不再更新：%+v", a)
		}
	}
}

// 门槛以下不记：gateway 调 checkout 只失败 4 次；没有被连带的对象但取到过证据 ⇒ ok、列表为空（「没有被连带的」）
func TestImpacts_BelowThresholdNotRecorded(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, fixedProbes{impactHost: 0}, t0)
	snap := impactSnap(4)
	snap.OTel.SLOIngress[0].TotalErrors, snap.OTel.SLOIngress[0].ErrorRate = 2, 0.1
	impactRound(e, snap, t0.Add(10*time.Second))
	detail, _ := e.incidentStore.GetIncident(context.Background(), coIncident)
	if len(detail.Impacts) != 0 || detail.ImpactsStatus != aiops.ImpactsStatusOK {
		t.Errorf("门槛以下不记：%+v status %q", detail.Impacts, detail.ImpactsStatus)
	}
}

// 没有拓扑、没有入口统计、没读到探测结果：一类证据都没取到 ⇒ no_data（不是「没有被连带的」），三类都列为没取到
func TestImpacts_NoTopologyIsNoData(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, nil, t0)
	snap := impactSnap(27)
	snap.OTel = nil
	impactRound(e, snap, t0.Add(10*time.Second))
	detail, _ := e.incidentStore.GetIncident(context.Background(), coIncident)
	if detail.ImpactsStatus != aiops.ImpactsStatusNoData || !reflect.DeepEqual(detail.ImpactsUnchecked, aiops.ImpactSources) || len(detail.Impacts) != 0 {
		t.Errorf("没取到：status %q unchecked %v impacts %+v", detail.ImpactsStatus, detail.ImpactsUnchecked, detail.Impacts)
	}
}

// 读进行中事件的被连带对象（错误分组挂事件用）：只有还在进行的事件的
func TestImpacts_ActiveOwners(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, fixedProbes{impactHost: 3}, t0)
	impactRound(e, impactSnap(27), t0.Add(10*time.Second))
	owners := e.ActiveImpactOwners(context.Background(), impactCluster)
	if owners[impactGateway] != coIncident || owners[impactIngress] != coIncident {
		t.Errorf("进行中事件的被连带对象 = %v", owners)
	}
}
