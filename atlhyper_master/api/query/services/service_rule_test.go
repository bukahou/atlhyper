package services

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 服务详情按对应规则找工作负载：链路名与 K8s 名不同也能取到标题的类型与就绪数、配置、K8s 事件
func TestServiceDetail_WorkloadByServiceRule(t *testing.T) {
	d := serviceDetail(querytest.RenamedSnap(), "c1", "shop", "gateway-dev", nil, nil)
	if d == nil {
		t.Fatal("链路里有的服务应当找到")
	}
	w := d.Workload
	if w == nil || w.Kind != "deployment" || w.Name != "gateway" || w.Ready != 1 || w.Desired != 1 || len(w.Containers) != 1 {
		t.Fatalf("工作负载按链路里标的 Deployment 找，名字是 K8s 里的名字：%+v", w)
	}
	if len(d.Events) != 2 || d.Events[0].Reason != "ScalingReplicaSet" {
		t.Errorf("工作负载与名下 Pod 的事件：%+v", d.Events)
	}
}

// 服务列表：链路里的服务与「没有链路数据的服务」按对应规则去重，同一个服务只出现一次
func TestServiceListView_UntracedDedupByRule(t *testing.T) {
	v := serviceListView(querytest.RenamedSnap(), nil, nil, RecentReleases{}, apm.ServiceScope{})
	for _, r := range v.Untraced {
		if r.Namespace == "shop" && r.Name == "gateway" {
			t.Errorf("K8s Service gateway 与链路里的 gateway-dev 是同一个服务，不再另列一行：%+v", v.Untraced)
		}
	}
	if len(v.Items) != 2 {
		t.Errorf("链路里的服务照旧：%+v", v.Items)
	}
}

// AIOps 引擎里一个服务只有一个实体（K8s Service 并到链路名上）：服务的状态按 TracedName 取那一个实体，
// 页面上用链路名还是 K8s 名都一样（所选时段里服务闲着时，它以 K8s 名列在「没有链路数据的服务」里）
func TestServiceStatus_ByServiceRule(t *testing.T) {
	traceKey := aiops.EntityKey("shop", "service", "gateway-dev")
	risks := map[string]*aiops.EntityRisk{traceKey: {EntityKey: traceKey, EntityType: "service", RFinal: 0.5, RiskLevel: "medium"}}
	snap := querytest.RenamedSnap()

	v := serviceListView(snap, risks, nil, RecentReleases{}, apm.ServiceScope{})
	for _, r := range v.Items {
		if r.Name == "gateway-dev" && (r.Status.Tone != model.ToneWarn || r.Status.Code != model.ServiceAffected) {
			t.Errorf("链路名那一行：%+v", r.Status)
		}
		if r.Name == "user-dev" && r.Status.Code != model.ServiceUnknown {
			t.Errorf("没有实体的照旧是 unknown：%+v", r.Status)
		}
	}
	m := serviceMap(snap, risks, nil)
	for _, n := range m.Nodes {
		if n.ID == "shop/gateway-dev" && n.Status.Code != model.ServiceAffected {
			t.Errorf("依赖图节点同样：%+v", n.Status)
		}
	}
	d := serviceDetail(snap, "c1", "shop", "gateway-dev", newServiceRiskIndex(snap, risks).of("shop", "gateway-dev", nil), nil)
	if d == nil || d.Service.Status.Code != model.ServiceAffected {
		t.Errorf("服务详情同样：%+v", d)
	}

	// 服务闲着：所选时段的服务列表里没有它，Agent / Master 记着对应；K8s 名那一行取到链路名实体
	idle := querytest.RenamedSnap()
	idle.OTel.APMServices = idle.OTel.APMServices[1:]
	idle.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}
	found := false
	for _, r := range serviceListView(idle, risks, nil, RecentReleases{}, apm.ServiceScope{}).Untraced {
		if r.Namespace == "shop" && r.Name == "gateway" {
			found = true
			if r.Status.Code != model.ServiceAffected {
				t.Errorf("K8s 名那一行取到链路名实体的风险：%+v", r.Status)
			}
		}
	}
	if !found {
		t.Error("闲着时 K8s 名那一行应列在「没有链路数据的服务」里")
	}

	// 只认一个实体：引擎里已不存在的 K8s 名实体不再拿来比
	k8sKey := aiops.EntityKey("shop", "service", "gateway")
	stale := map[string]*aiops.EntityRisk{k8sKey: {EntityKey: k8sKey, EntityType: "service", RFinal: 0.9, RiskLevel: "high"}}
	if got := newServiceRiskIndex(snap, stale).of("shop", "gateway-dev", nil); got != nil {
		t.Errorf("链路名的状态不取 K8s 名实体：%+v", got)
	}
}

// 依赖图入口层：路由的后端是 K8s Service 名，按对应规则连到链路里的服务，它排在「网关与前端」层
func TestServiceMap_EntryByServiceRule(t *testing.T) {
	m := serviceMap(querytest.RenamedSnap(), nil, nil)
	entry, linked := false, false
	for _, n := range m.Nodes {
		if n.ID == "entry:api.example.com" {
			entry = true
		}
		if n.ID == "shop/gateway-dev" && n.Tier != model.MapTierEdge {
			t.Errorf("入口直接转给的服务在「网关与前端」层：%+v", n)
		}
	}
	for _, e := range m.Edges {
		if e.Source == "entry:api.example.com" && e.Target == "shop/gateway-dev" {
			linked = true
		}
	}
	if !entry || !linked {
		t.Errorf("入口 api.example.com 连到 gateway-dev：%+v %+v", m.Nodes, m.Edges)
	}
}

// 源头：事件的主体是工作负载、或源头是 K8s Service 名时，按对应规则落到链路名那一行 / 那个节点
func TestIncidentRoots_ByServiceRule(t *testing.T) {
	snap := querytest.RenamedSnap()
	byWorkload := rootsOf([]*aiops.Incident{{ID: "inc-1", RootCause: "shop/pod/gateway-7d-a", Subject: "shop/deployment/gateway"}})
	if id := byWorkload.idOf(snap, "shop", "gateway-dev", nil); id != "inc-1" {
		t.Errorf("主体是 Deployment gateway：落到 gateway-dev，得到 %q", id)
	}
	if id := byWorkload.idOf(snap, "shop", "user-dev", nil); id != "" {
		t.Errorf("别的服务不算：%q", id)
	}
	byK8sName := rootsOf([]*aiops.Incident{{ID: "inc-2", RootCause: "shop/service/gateway", Subject: "shop/service/gateway"}})
	if id := byK8sName.idOf(snap, "shop", "gateway-dev", nil); id != "inc-2" {
		t.Errorf("源头是 K8s Service gateway：落到 gateway-dev，得到 %q", id)
	}
	v := serviceListView(snap, nil, byWorkload, RecentReleases{}, apm.ServiceScope{})
	for _, r := range v.Items {
		if r.Name == "gateway-dev" && r.IncidentID != "inc-1" {
			t.Errorf("列表行标源头：%+v", r)
		}
	}
	m := serviceMap(snap, nil, nil)
	markIncidentPath(m, byWorkload.byNode(snap, m))
	for _, n := range m.Nodes {
		if n.ID == "shop/gateway-dev" && n.IncidentID != "inc-1" {
			t.Errorf("依赖图节点标源头：%+v", n)
		}
	}
}

type fakeSLOTargets []model.SLOTargetResponse

func (f fakeSLOTargets) GetSLOTargets(context.Context, string) ([]model.SLOTargetResponse, error) {
	return f, nil
}

// 延迟图的目标线：路由后端写的是 K8s Service 名，链路名那个服务照样取到所在域名的目标
func TestServiceDetail_LatencyTargetByServiceRule(t *testing.T) {
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": querytest.RenamedSnap()}}, nil)
	q.SLOTargets = fakeSLOTargets{{Host: "api.example.com", P95LatencyTarget: 300}}
	d, err := q.GetServiceDetail(context.Background(), "c1", "shop", "gateway-dev", nil, nil)
	if err != nil || d == nil {
		t.Fatalf("%v %v", d, err)
	}
	if d.LatencyTarget == nil || d.LatencyTarget.Host != "api.example.com" || d.LatencyTarget.P95Ms != 300 {
		t.Errorf("目标线按对应规则找到域名：%+v", d.LatencyTarget)
	}
	// 入口背后的服务：写出来自哪些入口（与目标线同一套对应规则），没有别的服务调它时页面也说得出请求从哪来
	if len(d.EntryHosts) != 1 || d.EntryHosts[0] != "api.example.com" {
		t.Errorf("来自入口：%v", d.EntryHosts)
	}
}

// 链路名的服务在所选时段里没有请求：最近 7 天见过（Agent 记下的对应里有）就照样能打开详情（没有链路数据的样子），
// 运行时、剖析页签才有地方显示
func TestServiceDetail_IdleTracedService(t *testing.T) {
	snap := querytest.RenamedSnap()
	snap.OTel = &cluster.OTelSnapshot{ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "gateway-dev", Workload: "gateway"}}}
	d := serviceDetail(snap, "c1", "shop", "gateway-dev", nil, nil)
	if d == nil {
		t.Fatal("最近 7 天见过的链路名应当能打开")
	}
	if d.Service.Traced || d.Workload == nil || d.Workload.Name != "gateway" || d.Service.Pods == nil || d.Service.Pods.Total != 1 {
		t.Errorf("没有链路数据的样子，工作负载与 Pod 照样认：%+v %+v", d.Service, d.Workload)
	}
	if serviceDetail(snap, "c1", "shop", "never-seen", nil, nil) != nil {
		t.Error("没见过的名字照旧找不到")
	}
}
