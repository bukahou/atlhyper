package services

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

func TestServiceStatus(t *testing.T) {
	risk := func(level string, metrics ...string) *aiops.EntityRisk {
		r := &aiops.EntityRisk{RiskLevel: level}
		for _, m := range metrics {
			r.Signals = append(r.Signals, aiops.RiskSignal{Metric: m})
		}
		return r
	}
	for name, c := range map[string]struct {
		risk *aiops.EntityRisk
		want model.ViewStatus
		high [2]bool // 失败偏多、延迟偏高
	}{
		"没有风险数据":      {nil, model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}, [2]bool{}},
		"低风险":         {risk("low", aiops.MetricAPMErrorRate), model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}, [2]bool{}},
		"在失败、延迟和平时一样": {risk("high", aiops.MetricAPMHighErrorRate, aiops.MetricAPMErrorRate), model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceFailing}, [2]bool{true, false}},
		"持续有请求失败":     {risk("medium", aiops.MetricSustainedErrorRate), model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceFailing}, [2]bool{true, false}},
		"变慢、没有失败":     {risk("medium", aiops.MetricAPMP99Latency), model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceSlow}, [2]bool{false, true}},
		"又慢又失败，写失败":   {risk("critical", aiops.MetricAPMHighP99Latency, aiops.MetricAPMErrorRate), model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceFailing}, [2]bool{true, true}},
		"只是请求少了":      {risk("high", aiops.MetricSustainedRequestDrop), model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceAbnormal}, [2]bool{}},
		"只有传播来的风险":    {risk("critical"), model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}, [2]bool{}},
	} {
		if got := ServiceStatus(c.risk); got != c.want {
			t.Errorf("%s：%+v", name, got)
		}
		if row := serviceRow("shop", "cart", nil, nil, nil, c.risk); row.ErrorsHigh != c.high[0] || row.LatencyHigh != c.high[1] || row.Status != c.want {
			t.Errorf("%s 这一行：失败偏多 %v、延迟偏高 %v", name, row.ErrorsHigh, row.LatencyHigh)
		}
	}
}

func TestServiceListView(t *testing.T) {
	now := time.Now()
	points := make([]cluster.APMTimePoint, 70)
	for i := range points {
		points[i] = cluster.APMTimePoint{Timestamp: now.Add(time.Duration(i) * time.Minute), RPS: float64(i), P95Ms: float64(100 + i)}
	}
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Pods:     checkoutPods(2, 3),
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Name: "busy", Namespace: "shop", RPS: 900, SpanCount: 10, SuccessRate: 1},
				{Name: "checkout", Namespace: "shop", RPS: 10, SpanCount: 10, SuccessRate: 0.96, P95Ms: 80},
				{Name: "job", Namespace: "ops", RPS: 1, SpanCount: 0},
			},
			APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "checkout", Namespace: "shop", Points: points}},
		},
	}
	risks := map[string]*aiops.EntityRisk{
		aiops.EntityKey("shop", "service", "checkout"): {RiskLevel: "high", RFinal: 0.8, Signals: []aiops.RiskSignal{{Metric: aiops.MetricAPMHighP99Latency}}},
		aiops.EntityKey("shop", "service", "busy"):     {RiskLevel: "healthy", RFinal: 0.1},
	}
	got := serviceListView(snap, risks, incidentRoots{{id: "inc-9", namespace: "shop", service: "checkout"}}, RecentReleases{}, apm.ServiceScope{})
	order := []string{}
	for _, r := range got.Items {
		order = append(order, r.Name)
	}
	if len(order) != 3 || order[0] != "checkout" || order[1] != "busy" || order[2] != "job" {
		t.Fatalf("按影响排：%v", order)
	}
	c := got.Items[0]
	if c.IncidentID != "inc-9" || got.Items[1].IncidentID != "" {
		t.Errorf("源头标在那起事件上：%q %q", c.IncidentID, got.Items[1].IncidentID)
	}
	if c.ErrorPct != 4 || c.Pods == nil || *c.Pods != (model.ServicePods{Ready: 2, Total: 3}) || c.Status.Code != model.ServiceSlow {
		t.Errorf("checkout 这一行：%+v", c)
	}
	if len(c.Series.RPS) != 60 || c.Series.RPS[0] != 10 || c.Series.P95Ms[59] != 169 {
		t.Errorf("曲线取最近 60 个点：%d %v", len(c.Series.RPS), c.Series.P95Ms[59])
	}
	if b := got.Items[1]; b.Pods != nil || len(b.Series.RPS) != 0 || b.Series.RPS == nil {
		t.Errorf("没有同名 Service 时 pods 为 null，没有曲线时为空数组：%+v", b)
	}
	if j := got.Items[2]; j.ErrorPct != 0 || j.Status.Code != model.ServiceUnknown {
		t.Errorf("没有请求时错误率为 0，没有风险数据为 unknown：%+v", j)
	}
	if ns := got.Facets.Namespaces; len(ns) != 2 || ns[0] != (model.NamespaceFacet{Name: "shop", Count: 2}) || ns[1].Name != "ops" {
		t.Errorf("命名空间按个数从多到少：%+v", ns)
	}
	for _, r := range got.Items {
		if !r.Traced {
			t.Errorf("链路里的服务 traced 为 true：%s", r.Name)
		}
	}
	if got.Untraced == nil || len(got.Untraced) != 0 {
		t.Errorf("链路里已有的不再算没有链路的服务；没有时为空数组：%+v", got.Untraced)
	}
}

// checkoutPods shop 里 app=checkout 的 total 个 Pod，前 ready 个就绪
func checkoutPods(ready, total int) []cluster.Pod {
	out := make([]cluster.Pod, total)
	for i := range out {
		out[i] = cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: fmt.Sprintf("checkout-%d", i)}, Labels: map[string]string{"app": "checkout"}}
		if i < ready {
			out[i].Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: "True"}}
		}
	}
	return out
}

// 没有链路数据的服务：带选择器、链路里没有的 K8s Service，另列一组，按命名空间、名字排
func TestServiceListView_Untraced(t *testing.T) {
	sel := map[string]string{"app": "x"}
	svc := func(ns, name string, selector map[string]string) cluster.Service {
		return cluster.Service{Summary: cluster.ServiceSummary{Namespace: ns, Name: name}, Selector: selector}
	}
	pod := func(ns, name string, ready bool) cluster.Pod {
		p := cluster.Pod{Summary: cluster.PodSummary{Namespace: ns, Name: name}, Labels: sel}
		if ready {
			p.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: "True"}}
		}
		return p
	}
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{svc("shop", "checkout", sel), svc("ops", "worker", sel), svc("ops", "controller", sel), svc("ops", "external", nil), svc("argo", "server", sel)},
		Pods:     []cluster.Pod{pod("ops", "x-1", true), pod("ops", "x-2", false), pod("argo", "x-1", true), pod("argo", "x-2", false)},
		OTel:     &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 1, SpanCount: 1, SuccessRate: 1}}},
	}
	got := serviceListView(snap, nil, nil, RecentReleases{}, apm.ServiceScope{})
	if len(got.Items) != 1 || got.Items[0].Name != "checkout" {
		t.Fatalf("链路里的服务照旧：%+v", got.Items)
	}
	names := []string{}
	for _, r := range got.Untraced {
		names = append(names, r.Namespace+"/"+r.Name)
		if r.Traced || r.Pods == nil || *r.Pods != (model.ServicePods{Ready: 1, Total: 2}) || r.Status.Code != model.ServiceUnknown || r.Series.RPS == nil {
			t.Errorf("没有链路的一行：%+v", r)
		}
	}
	if len(names) != 3 || names[0] != "argo/server" || names[1] != "ops/controller" || names[2] != "ops/worker" {
		t.Errorf("链路里没有、带选择器的 Service，按命名空间、名字排：%v", names)
	}
	if ns := got.Facets.Namespaces; len(ns) != 1 || ns[0].Name != "shop" {
		t.Errorf("命名空间标签只数链路里的服务：%+v", ns)
	}
}

func TestServicesQuery_NoTraceData(t *testing.T) {
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": {}}}, nil)
	v, err := q.ListServiceRows(t.Context(), "c1", nil, apm.ServiceScope{})
	if err != nil || v == nil || len(v.Items) != 0 || v.Items == nil || v.Facets.Namespaces == nil || v.Untraced == nil {
		t.Errorf("有快照但没有链路数据：空列表，不是 nil：%+v %v", v, err)
	}
	withSvc := &cluster.ClusterSnapshot{Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "ops", Name: "controller"}, Selector: map[string]string{"app": "c"}}}}
	q2 := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": withSvc}}, nil)
	if d, err := q2.GetServiceDetail(t.Context(), "c1", "ops", "controller", nil, nil); err != nil || d == nil || d.Service.Traced {
		t.Errorf("快照里完全没有链路数据时，有同名 Service 的详情照样能取：%+v %v", d, err)
	}
	m, err := q.GetServiceMap(t.Context(), "c1", nil)
	if err != nil || m == nil || len(m.Nodes) != 0 || m.Nodes == nil || m.Edges == nil {
		t.Errorf("有快照但没有拓扑：空图：%+v %v", m, err)
	}
	if v, _ := q.ListServiceRows(t.Context(), "nope", nil, apm.ServiceScope{}); v != nil {
		t.Error("没有快照时返回 nil")
	}
}

// 没有链路数据、背后是同一个工作负载的几个 K8s Service（如 -headless、-metrics）并成一行：主名取与工作负载同名的，
// 其余列在 alsoServices；按 Service 的选择器认到的工作负载并，⛔ 不看名字后缀
func TestServiceListView_UntracedMergedByWorkload(t *testing.T) {
	sel := map[string]string{"app": "collector"}
	svc := func(name string, selector map[string]string) cluster.Service {
		return cluster.Service{Summary: cluster.ServiceSummary{Namespace: "ops", Name: name}, Selector: selector}
	}
	snap := &cluster.ClusterSnapshot{
		Services: []cluster.Service{svc("collector-headless", sel), svc("collector", sel), svc("collector-metrics", sel), svc("lonely", map[string]string{"app": "none"})},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "ops", Name: "collector-0", OwnerKind: "StatefulSet", OwnerName: "collector"}, Labels: sel},
			{Summary: cluster.PodSummary{Namespace: "ops", Name: "collector-1", OwnerKind: "StatefulSet", OwnerName: "collector"}, Labels: sel},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "ops", Name: "collector"}}},
		OTel:         &cluster.OTelSnapshot{},
	}
	got := serviceListView(snap, nil, nil, RecentReleases{}, apm.ServiceScope{}).Untraced
	if len(got) != 2 {
		t.Fatalf("同一个工作负载的 3 个 Service 并成一行，另一个照列：%+v", got)
	}
	if got[0].Name != "collector" || len(got[0].AlsoServices) != 2 || got[0].AlsoServices[0] != "collector-headless" || got[0].AlsoServices[1] != "collector-metrics" {
		t.Errorf("主名与同一工作负载的其它 Service：%+v", got[0])
	}
	if got[1].Name != "lonely" || got[1].AlsoServices == nil || len(got[1].AlsoServices) != 0 {
		t.Errorf("认不出工作负载的照旧一行：%+v", got[1])
	}
}

// 有一起没好的事件、眼下的风险分却不高的：不写成正常；风险分已经说得出变慢的照旧；没有事件的不受影响
func TestServiceList_OpenIncidentIsNotOK(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "cart", Namespace: "shop", RPS: 9}, {Name: "checkout", Namespace: "shop", RPS: 1}, {Name: "web", Namespace: "shop", RPS: 5}}}}
	risks := map[string]*aiops.EntityRisk{}
	for name, level := range map[string]string{"cart": "healthy", "checkout": "healthy", "web": "high"} {
		r := &aiops.EntityRisk{EntityKey: "shop/service/" + name, EntityType: "service", Namespace: "shop", Name: name, RiskLevel: level, Signals: []aiops.RiskSignal{{Metric: aiops.MetricAPMHighP99Latency}}}
		risks[r.EntityKey] = r
	}
	got := map[string]model.ViewStatus{}
	order := []string{}
	for _, x := range serviceListView(snap, risks, incidentRoots{{id: "inc-9", namespace: "shop", service: "checkout"}, {id: "inc-8", namespace: "shop", service: "web"}}, RecentReleases{}, apm.ServiceScope{}).Items {
		got[x.Name], order = x.Status, append(order, x.Name)
	}
	if got["checkout"] != (model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}) || got["web"].Code != model.ServiceSlow || got["cart"].Code != model.ServiceOK {
		t.Errorf("%+v", got)
	}
	if !slices.Equal(order, []string{"web", "checkout", "cart"}) {
		t.Errorf("还没好的排在正常的前面：%v", order)
	}
}
