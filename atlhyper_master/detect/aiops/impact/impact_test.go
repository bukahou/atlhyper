package impact

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

const (
	checkoutPod = "shop/pod/checkout-7d-a"
	gatewayPod  = "shop/pod/gateway-5c-a"
	gatewaySvc  = "shop/service/gateway"
	checkoutSvc = "shop/service/checkout"
	catalogSvc  = "shop/service/catalog"
	gatewayIng  = "shop/ingress/gateway"
	shopHost    = "shop.example.com"
	shopHostKey = "_cluster/host/shop.example.com"
)

// failingSnap 与 Agent 报上来的同形：checkout 的 Pod 没起来（链路里没有它自己的段），gateway 与 catalog 调它的出站段按主机记；
// 入口按 K8s Service 的 serviceKey 报 5xx；对外路由把域名转给 gateway。gateway 调 checkout 失败 27 / 600（4.5%），
// catalog 调 checkout 失败 3 / 1000（门槛以下）；入口 5xx 29 / 1700
func failingSnap() *cluster.ClusterSnapshot {
	pod := func(name, app string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, NodeName: "node-a"}, Labels: map[string]string{"app": app}}
	}
	svc := func(name string) cluster.Service {
		return cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: name}, Selector: map[string]string{"app": name}}
	}
	return &cluster.ClusterSnapshot{
		Pods:     []cluster.Pod{pod("checkout-7d-a", "checkout"), pod("gateway-5c-a", "gateway")},
		Services: []cluster.Service{svc("checkout"), svc("gateway"), svc("catalog")},
		Routes:   []cluster.HostRoute{{Host: shopHost, Backends: []string{"shop/gateway"}}},
		OTel: &cluster.OTelSnapshot{
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{
					{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"},
					{Id: "shop/catalog", Name: "catalog", Namespace: "shop", Type: "service"},
				},
				CallerSide: true,
				CallerEdges: []apm.CallerEdge{
					{Namespace: "shop", Service: "gateway", PeerHost: "checkout.shop.svc.cluster.local", PeerPort: "8080", Calls: 600, Errors: 27},
					{Namespace: "shop", Service: "catalog", PeerHost: "checkout", PeerPort: "8080", Calls: 1000, Errors: 3},
				},
			},
			SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/gateway", TotalRequests: 1700, TotalErrors: 29, ErrorRate: 1.7}},
		},
	}
}

func graphOf(snap *cluster.ClusterSnapshot) *aiops.DependencyGraph {
	return correlator.BuildFromSnapshot("c1", snap, snap.OTel, aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames()))
}

func keysOf(findings []Finding) []string {
	var keys []string
	for _, f := range findings {
		keys = append(keys, f.EntityKey)
	}
	return keys
}

func findingOf(findings []Finding, key string) *Finding {
	for i := range findings {
		if findings[i].EntityKey == key {
			return &findings[i]
		}
	}
	return nil
}

var checkoutGroup = []Group{{IncidentID: "inc-co", Members: []string{checkoutPod}}}

// 调用方的失败记下来：gateway 调 checkout 失败过门槛，记在 checkout 那一起下（经 checkout 的服务、calls、调用方的记录）；
// catalog 也调 checkout，但失败在门槛以下，不记
func TestImpact_CallerFailuresRecorded(t *testing.T) {
	snap := failingSnap()
	got := Find(graphOf(snap), checkoutGroup, []string{checkoutPod}, EvidenceFrom(snap, map[string]int{shopHost: 3}, true))
	gw := findingOf(got, gatewaySvc)
	if gw == nil {
		t.Fatalf("gateway 应记为被连带：%v", keysOf(got))
	}
	if gw.IncidentID != "inc-co" || gw.Via != checkoutSvc || gw.Edge != "calls" || gw.Source != aiops.ImpactSourceCallerEdge ||
		gw.Kind != KindService || gw.Failed != 27 || gw.ErrorPct == nil || *gw.ErrorPct != 4.5 {
		t.Errorf("gateway 一行 = %+v (pct %v)", *gw, gw.ErrorPct)
	}
	if findingOf(got, catalogSvc) != nil {
		t.Errorf("失败在门槛以下的 catalog 不记：%v", keysOf(got))
	}
}

// 入口与探测：经 gateway 走到它的入口（5xx 过门槛）、再到经过入口的域名（连续失败 ≥ 2）；
// 对照：探测只失败 1 次不记；没读到探测结果时域名那一类没取到、不记
func TestImpact_IngressAndProbe(t *testing.T) {
	snap := failingSnap()
	graph := graphOf(snap)
	got := Find(graph, checkoutGroup, []string{checkoutPod}, EvidenceFrom(snap, map[string]int{shopHost: 3}, true))
	if want := []string{gatewaySvc, shopHostKey, gatewayIng}; !reflect.DeepEqual(keysOf(got), want) {
		t.Fatalf("被连带的 = %v, want %v", keysOf(got), want)
	}
	ing := findingOf(got, gatewayIng)
	if ing.Via != gatewaySvc || ing.Edge != "routes_to" || ing.Source != aiops.ImpactSourceIngressSLO || ing.Failed != 29 || *ing.ErrorPct != 1.7 {
		t.Errorf("入口一行 = %+v", *ing)
	}
	host := findingOf(got, shopHostKey)
	if host.Via != gatewayIng || host.Edge != EdgeServes || host.Source != aiops.ImpactSourceProbe || host.Failed != 3 || host.ErrorPct != nil {
		t.Errorf("域名一行 = %+v", *host)
	}

	once := Find(graph, checkoutGroup, []string{checkoutPod}, EvidenceFrom(snap, map[string]int{shopHost: 1}, true))
	if findingOf(once, shopHostKey) != nil {
		t.Errorf("探测只失败 1 次不记：%v", keysOf(once))
	}
	ev := EvidenceFrom(snap, nil, false)
	if findingOf(Find(graph, checkoutGroup, []string{checkoutPod}, ev), shopHostKey) != nil {
		t.Error("没读到探测结果时不记域名")
	}
	if want := []string{aiops.ImpactSourceCallerEdge, aiops.ImpactSourceIngressSLO}; !reflect.DeepEqual(ev.Checked(), want) {
		t.Errorf("取到的证据类别 = %v, want %v", ev.Checked(), want)
	}
}

// 已是某起进行中事件成员的对象不记（那一起走归并），也不经它往上走
func TestImpact_MemberOfIncidentNotRecorded(t *testing.T) {
	snap := failingSnap()
	owned := []string{checkoutPod, gatewayPod} // gateway 的工作负载自己也开了一起
	got := Find(graphOf(snap), checkoutGroup, owned, EvidenceFrom(snap, map[string]int{shopHost: 3}, true))
	if len(got) != 0 {
		t.Errorf("gateway 是别的事件的成员：不记它，也不经它记入口与域名：%v", keysOf(got))
	}
}

// 没有拓扑（或旧版 Agent 没有调用一侧的聚合）：调用那一类没取到、不下结论；入口直接转给成员的服务时照样看入口
func TestImpact_NoTopologyNoCallerData(t *testing.T) {
	snap := failingSnap()
	snap.OTel.APMTopology.CallerSide = false
	ev := EvidenceFrom(snap, nil, false)
	if ev.Calls != nil {
		t.Fatal("旧版 Agent：调用一侧的证据应为 nil（没取到）")
	}
	if got := Find(graphOf(snap), checkoutGroup, []string{checkoutPod}, ev); len(got) != 0 {
		t.Errorf("没有调用一侧的数据时不记服务：%v", keysOf(got))
	}
	snap.OTel = nil
	if got := EvidenceFrom(snap, nil, false).Checked(); len(got) != 0 {
		t.Errorf("快照没带 OTel：一类都没取到，got %v", got)
	}
	// 阳性对照：成员就是 gateway 时，它的入口直接转给它，没有调用数据也看得到入口
	snap = failingSnap()
	snap.OTel.APMTopology = nil
	got := Find(graphOf(snap), []Group{{IncidentID: "inc-gw", Members: []string{gatewayPod}}}, []string{gatewayPod}, EvidenceFrom(snap, nil, false))
	if !reflect.DeepEqual(keysOf(got), []string{gatewayIng}) {
		t.Errorf("成员背后的服务的入口 = %v", keysOf(got))
	}
}

// 归到源头下的事件的成员也是出发点，被连带对象记在源头下；源头之外的组照常
func TestGroupsOf_LinkedMembersJoinRoot(t *testing.T) {
	candidates := []grouping.Candidate{
		{IncidentID: "inc-co", Members: []string{checkoutPod}},
		{IncidentID: "inc-gw", Members: []string{gatewaySvc}},
		{IncidentID: "inc-x", Members: []string{"pay/pod/ledger-1"}},
	}
	groups, owned := GroupsOf(candidates, map[string]grouping.Link{"inc-gw": {RootIncidentID: "inc-co"}})
	want := []Group{{IncidentID: "inc-co", Members: []string{checkoutPod, gatewaySvc}}, {IncidentID: "inc-x", Members: []string{"pay/pod/ledger-1"}}}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("组 = %+v, want %+v", groups, want)
	}
	if !reflect.DeepEqual(owned, []string{checkoutPod, gatewaySvc, "pay/pod/ledger-1"}) {
		t.Errorf("成员 = %v", owned)
	}
}

// 同一个对象多轮只有一行（第一次算时另记「算过」与取到的证据类别）：首次是第一次过门槛的那一轮，最近、失败次数、峰值取大；没有变大时一分钟内不重写；
// 只在多了对象时发出；这一轮不在组里的事件（恢复观察、关闭）不再更新
func TestTracker_OneRowPerObject(t *testing.T) {
	tr := NewTracker()
	t0 := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	pct := func(v float64) *float64 { return &v }
	gw := Finding{IncidentID: "inc-co", EntityKey: gatewaySvc, Kind: KindService, Via: checkoutSvc, Edge: "calls", Source: aiops.ImpactSourceCallerEdge, Failed: 6, ErrorPct: pct(1.2)}
	checked := []string{aiops.ImpactSourceCallerEdge}

	r1 := tr.Observe("c1", []string{"inc-co"}, checked, []Finding{gw}, t0)
	if len(r1.Impacts) != 1 || len(r1.Checks) != 2 || r1.Checks[0].Source != aiops.ImpactRoundEvaluated || len(r1.Changed) != 1 ||
		!reflect.DeepEqual(r1.Changed[0].EntityKeys, []string{gatewaySvc}) {
		t.Fatalf("第一轮：%+v", r1)
	}
	r2 := tr.Observe("c1", []string{"inc-co"}, checked, []Finding{gw}, t0.Add(10*time.Second))
	if len(r2.Impacts) != 0 || len(r2.Checks) != 0 || len(r2.Changed) != 0 {
		t.Errorf("没有变大、不到一分钟：不写不发：%+v", r2)
	}
	bigger := gw
	bigger.Failed, bigger.ErrorPct = 27, pct(4.4)
	r3 := tr.Observe("c1", []string{"inc-co"}, checked, []Finding{bigger}, t0.Add(20*time.Second))
	if len(r3.Impacts) != 1 || len(r3.Changed) != 0 {
		t.Fatalf("变大了写一次、对象没多不发：%+v", r3)
	}
	row := r3.Impacts[0]
	if !row.FirstSeen.Equal(t0) || !row.LastSeen.Equal(t0.Add(20*time.Second)) || row.FailedCalls != 27 || *row.PeakErrorPct != 4.4 {
		t.Errorf("合并后的一行 = %+v", *row)
	}
	smaller := gw
	smaller.Failed, smaller.ErrorPct = 5, pct(1.0)
	r4 := tr.Observe("c1", []string{"inc-co"}, checked, []Finding{smaller}, t0.Add(90*time.Second))
	if len(r4.Impacts) != 1 || r4.Impacts[0].FailedCalls != 27 || *r4.Impacts[0].PeakErrorPct != 4.4 || !r4.Impacts[0].LastSeen.Equal(t0.Add(90*time.Second)) {
		t.Errorf("满一分钟只挪最近，失败次数与峰值不变小：%+v", r4.Impacts)
	}
	r5 := tr.Observe("c1", nil, checked, []Finding{bigger}, t0.Add(3*time.Minute))
	if len(r5.Impacts) != 0 || len(r5.Checks) != 0 {
		t.Errorf("事件不在组里（恢复观察 / 关闭）之后不再更新：%+v", r5)
	}
}

// 被连带对象每起最多 aiops.IncidentImpactsMax 个：到上限后新对象不记、记一笔 capped（只一次），已有的照常更新；
// 对照：没到上限时与原来一样（上面 TestTracker_OneRowPerObject，不出 capped）
func TestTracker_CapNewObjects(t *testing.T) {
	tr := NewTracker()
	t0 := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	checked := []string{aiops.ImpactSourceCallerEdge}
	var findings []Finding
	for i := 0; i <= aiops.IncidentImpactsMax; i++ {
		findings = append(findings, Finding{IncidentID: "inc-co", EntityKey: fmt.Sprintf("shop/service/caller-%03d", i), Kind: KindService,
			Via: checkoutSvc, Edge: "calls", Source: aiops.ImpactSourceCallerEdge, Failed: 6})
	}
	r1 := tr.Observe("c1", []string{"inc-co"}, checked, findings, t0)
	capped := 0
	for _, c := range r1.Checks {
		if c.Source == aiops.ImpactRoundCapped {
			capped++
		}
	}
	if len(r1.Impacts) != aiops.IncidentImpactsMax || capped != 1 || len(r1.Changed) != 1 || len(r1.Changed[0].EntityKeys) != aiops.IncidentImpactsMax {
		t.Fatalf("到上限：记 %d 个、capped %d 次、发出 %+v", len(r1.Impacts), capped, len(r1.Changed))
	}
	for _, row := range r1.Impacts {
		if row.EntityKey == findings[aiops.IncidentImpactsMax].EntityKey {
			t.Fatalf("第 %d 个不该记", aiops.IncidentImpactsMax+1)
		}
	}
	first := findings[0]
	first.Failed = 27
	r2 := tr.Observe("c1", []string{"inc-co"}, checked, []Finding{first, findings[aiops.IncidentImpactsMax]}, t0.Add(10*time.Second))
	if len(r2.Impacts) != 1 || r2.Impacts[0].EntityKey != first.EntityKey || r2.Impacts[0].FailedCalls != 27 || len(r2.Checks) != 0 {
		t.Errorf("到上限后已有的照常更新、capped 不重复记：%+v", r2)
	}
}
