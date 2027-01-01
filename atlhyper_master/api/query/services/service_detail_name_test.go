package services

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// renamedDetailSnap querytest.RenamedSnap 加上 gateway-dev 的接口统计：K8s Service 叫 gateway，链路里叫 gateway-dev
func renamedDetailSnap() *cluster.ClusterSnapshot {
	snap := querytest.RenamedSnap()
	for i := range snap.OTel.APMServices {
		if a := &snap.OTel.APMServices[i]; a.Name == "gateway-dev" {
			a.RPS, a.SpanCount, a.SuccessRate, a.P50Ms, a.P95Ms, a.P99Ms = 12, 720, 0.95, 20, 90, 180
		}
	}
	snap.OTel.APMOperations = []apm.OperationStats{{ServiceName: "gateway-dev", Namespace: "shop", OperationName: "GET /cart", RPS: 12, SuccessRate: 0.95, P95Ms: 90}}
	return snap
}

func detailOf(t *testing.T, snap *cluster.ClusterSnapshot, ns, name string, env *string) *model.ServiceDetailView {
	t.Helper()
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	d, err := q.GetServiceDetail(context.Background(), "c1", ns, name, nil, env)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 按 K8s Service 名与按链路名打开的是同一份详情（统计、接口、调用关系、工作负载），只多写一句是按哪个 K8s Service 认到的
func TestServiceDetail_SameByEitherName(t *testing.T) {
	traced := detailOf(t, renamedDetailSnap(), "shop", "gateway-dev", nil)
	byK8s := detailOf(t, renamedDetailSnap(), "shop", "gateway", nil)
	if traced == nil || byK8s == nil {
		t.Fatalf("两个名字都能打开：%v %v", traced, byK8s)
	}
	if !traced.Service.Traced || traced.Service.RPS != 12 || len(traced.Operations) != 1 || len(traced.Callers)+len(traced.Callees) == 0 {
		t.Fatalf("链路名（对照）：%+v", traced)
	}
	if traced.ViaK8sService != nil || !traced.SeenInTraces {
		t.Errorf("本来就是链路名：%+v %v", traced.ViaK8sService, traced.SeenInTraces)
	}
	if v := byK8s.ViaK8sService; v == nil || *v != (model.ServiceNameRef{Namespace: "shop", Name: "gateway"}) {
		t.Errorf("写明按哪个 K8s Service 认到：%+v", v)
	}
	byK8s.ViaK8sService = nil
	if a, b := asJSON(t, traced), asJSON(t, byK8s); a != b {
		t.Errorf("两个名字的详情不同：\n链路名 %s\nK8s 名 %s", a, b)
	}
}

// K8s Service 的落点认得出是哪个环境时直接看那个环境（链路服务有几个环境）；按链路名打开仍先选环境
func TestServiceDetail_K8sNameKnowsEnvironment(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Deployments: twoEnvDeployments(),
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "dev", RPS: 1, SpanCount: 10, SuccessRate: 1, K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Namespace: "shop", Name: "checkout", Environment: "prod", RPS: 100, SpanCount: 1000, SuccessRate: 1, K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	d := detailOf(t, snap, "shop-dev", "checkout", nil)
	if d == nil || d.EnvironmentRequired || d.Service.Namespace != "shop" || d.Service.Environment != "dev" || d.Service.RPS != 1 {
		t.Errorf("K8s Service shop-dev/checkout → shop/checkout 的 dev：%+v", d)
	}
	if d := detailOf(t, snap, "shop", "checkout", nil); d == nil || !d.EnvironmentRequired || !d.SeenInTraces || d.ViaK8sService != nil {
		t.Errorf("按链路名照旧先选环境：%+v", d)
	}
}

// 对不上链路里任何服务的 K8s Service：没有链路数据；链路里见过、这段时间没有请求的是另一回事
func TestServiceDetail_UntracedOrIdle(t *testing.T) {
	snap := renamedDetailSnap()
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "queue"}, Selector: map[string]string{"app": "queue"}})
	d := detailOf(t, snap, "shop", "queue", nil)
	if d == nil || d.Service.Traced || d.SeenInTraces || d.ViaK8sService != nil || d.Service.Name != "queue" {
		t.Errorf("没有链路数据：%+v", d)
	}
	idle := renamedDetailSnap()
	idle.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}}
	d = detailOf(t, idle, "shop", "gateway", nil)
	if d == nil || d.Service.Traced || !d.SeenInTraces || d.Service.Name != "gateway-dev" {
		t.Errorf("见过、这段时间没有请求：%+v", d)
	}
}
