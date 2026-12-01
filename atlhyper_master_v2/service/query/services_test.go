package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestServiceStatus(t *testing.T) {
	for name, c := range map[string]struct {
		risk *aiops.EntityRisk
		want model.ViewStatus
	}{
		"没有风险数据":    {nil, model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}},
		"低风险":       {&aiops.EntityRisk{RiskLevel: "low"}, model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}},
		"高风险且自己有信号": {&aiops.EntityRisk{RiskLevel: "high", Signals: []aiops.RiskSignal{{}}}, model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceSlow}},
		"中风险且自己有信号": {&aiops.EntityRisk{RiskLevel: "medium", Signals: []aiops.RiskSignal{{}}}, model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceSlow}},
		"只有传播来的风险":  {&aiops.EntityRisk{RiskLevel: "critical"}, model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}},
	} {
		if got := ServiceStatus(c.risk); got != c.want {
			t.Errorf("%s：%+v", name, got)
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
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Backends: &cluster.ServiceBackends{Summary: cluster.BackendSummary{Ready: 2, Total: 3}}}},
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
		aiops.EntityKey("shop", "service", "checkout"): {RiskLevel: "high", RFinal: 0.8, Signals: []aiops.RiskSignal{{}}},
		aiops.EntityKey("shop", "service", "busy"):     {RiskLevel: "healthy", RFinal: 0.1},
	}
	got := serviceListView(snap, risks)
	order := []string{}
	for _, r := range got.Items {
		order = append(order, r.Name)
	}
	if len(order) != 3 || order[0] != "checkout" || order[1] != "busy" || order[2] != "job" {
		t.Fatalf("按影响排：%v", order)
	}
	c := got.Items[0]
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
}

func TestServicesQuery_NoTraceData(t *testing.T) {
	q := NewServicesQuery(&mockStoreForOverview{snapshots: map[string]*cluster.ClusterSnapshot{"c1": {}}}, nil)
	v, err := q.ListServiceRows(t.Context(), "c1")
	if err != nil || v == nil || len(v.Items) != 0 || v.Items == nil || v.Facets.Namespaces == nil {
		t.Errorf("有快照但没有链路数据：空列表，不是 nil：%+v %v", v, err)
	}
	m, err := q.GetServiceMap(t.Context(), "c1")
	if err != nil || m == nil || len(m.Nodes) != 0 || m.Nodes == nil || m.Edges == nil {
		t.Errorf("有快照但没有拓扑：空图：%+v %v", m, err)
	}
	if v, _ := q.ListServiceRows(t.Context(), "nope"); v != nil {
		t.Error("没有快照时返回 nil")
	}
}
