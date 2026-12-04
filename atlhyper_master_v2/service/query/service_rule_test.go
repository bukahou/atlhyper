package query

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// renamedSnap 链路里的服务名与 K8s 对象名不同：链路叫 gateway-dev（标了 Deployment gateway），
// K8s 的 Service 与 Deployment 都叫 gateway；入口 api.example.com 转给 Service shop/gateway
func renamedSnap() *cluster.ClusterSnapshot {
	now := time.Now()
	replicas := int32(1)
	ready := []cluster.PodCondition{{Type: "Ready", Status: "True"}}
	return &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}}},
		Deployments: []cluster.Deployment{{
			Summary:  cluster.DeploymentSummary{Namespace: "shop", Name: "gateway", Replicas: 1, Ready: 1, Updated: 1},
			Spec:     cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{Containers: []cluster.ContainerDetail{{Name: "app", Image: "gateway:v1"}}},
		}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-7d", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-7d-a", NodeName: "n1", OwnerKind: "ReplicaSet", OwnerName: "gateway-7d"},
			Labels: map[string]string{"app": "gateway"}, Status: cluster.PodStatus{Phase: "Running", Conditions: ready}}},
		Events: []cluster.Event{
			{CommonMeta: model_v3.CommonMeta{Name: "e1"}, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "gateway-7d-a"}, Reason: "Unhealthy", LastTimestamp: now.Add(-time.Minute)},
			{CommonMeta: model_v3.CommonMeta{Name: "e2"}, InvolvedObject: model_v3.ResourceRef{Kind: "Deployment", Namespace: "shop", Name: "gateway"}, Reason: "ScalingReplicaSet", LastTimestamp: now},
		},
		Routes: []cluster.HostRoute{{Host: "api.example.com", Backends: []string{"shop/gateway"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Name: "gateway-dev", Namespace: "shop", Workload: "gateway", RPS: 5, SpanCount: 100, SuccessRate: 1, P95Ms: 20},
				{Name: "user-dev", Namespace: "shop", RPS: 1, SpanCount: 10, SuccessRate: 1},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{{Id: "shop/gateway-dev", Name: "gateway-dev", Namespace: "shop", Type: "service"}, {Id: "shop/user-dev", Name: "user-dev", Namespace: "shop", Type: "service"}},
				Edges: []apm.TopologyEdge{{Source: "shop/gateway-dev", Target: "shop/user-dev", RPS: 1}},
			},
		},
	}
}

// 服务详情按对应规则找工作负载：链路名与 K8s 名不同也能取到标题的类型与就绪数、配置、K8s 事件
func TestServiceDetail_WorkloadByServiceRule(t *testing.T) {
	d := serviceDetail(renamedSnap(), "c1", "shop", "gateway-dev", nil)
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
	v := serviceListView(renamedSnap(), nil, nil)
	for _, r := range v.Untraced {
		if r.Namespace == "shop" && r.Name == "gateway" {
			t.Errorf("K8s Service gateway 与链路里的 gateway-dev 是同一个服务，不再另列一行：%+v", v.Untraced)
		}
	}
	if len(v.Items) != 2 {
		t.Errorf("链路里的服务照旧：%+v", v.Items)
	}
}

// AIOps 按两种来源建服务实体（K8s Service 名、链路服务名）：名字不同时，服务的状态按对应规则把两个实体一起看
func TestServiceStatus_ByServiceRule(t *testing.T) {
	k8sKey := aiops.EntityKey("shop", "service", "gateway")
	risks := map[string]*aiops.EntityRisk{k8sKey: {EntityKey: k8sKey, EntityType: "service", RFinal: 0.5, RiskLevel: "medium"}}
	snap := renamedSnap()

	v := serviceListView(snap, risks, nil)
	for _, r := range v.Items {
		if r.Name == "gateway-dev" && (r.Status.Tone != model.ToneWarn || r.Status.Code != model.ServiceAffected) {
			t.Errorf("链路名那一行取到 K8s Service 实体的风险：%+v", r.Status)
		}
		if r.Name == "user-dev" && r.Status.Code != model.ServiceUnknown {
			t.Errorf("对不上的照旧是 unknown：%+v", r.Status)
		}
	}
	m := serviceMap(snap, risks)
	for _, n := range m.Nodes {
		if n.ID == "shop/gateway-dev" && n.Status.Code != model.ServiceAffected {
			t.Errorf("依赖图节点同样：%+v", n.Status)
		}
	}
	d := serviceDetail(snap, "c1", "shop", "gateway-dev", newServiceRiskIndex(snap, risks).of("shop", "gateway-dev"))
	if d == nil || d.Service.Status.Code != model.ServiceAffected {
		t.Errorf("服务详情同样：%+v", d)
	}

	// 链路名实体自己有异常信号、风险更高时取它
	traceKey := aiops.EntityKey("shop", "service", "gateway-dev")
	risks[traceKey] = &aiops.EntityRisk{EntityKey: traceKey, EntityType: "service", RFinal: 0.7, RiskLevel: "high", Signals: []aiops.RiskSignal{{Metric: "apm_error_rate"}}}
	if got := newServiceRiskIndex(snap, risks).of("shop", "gateway-dev"); got != risks[traceKey] {
		t.Errorf("取风险最高的那个实体：%+v", got)
	}
}
