package query

import (
	"testing"
	"time"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

func TestServiceDetail(t *testing.T) {
	now := time.Now()
	replicas := int32(3)
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{
			Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 3, Ready: 2, Updated: 3},
			Spec:    cluster.DeploymentSpec{Replicas: &replicas},
			Template: cluster.PodTemplate{
				Containers: []cluster.ContainerDetail{{Name: "app", Image: "app:v2", Requests: map[string]string{"cpu": "200m"}, Limits: map[string]string{"memory": "512Mi"},
					Envs: []cluster.EnvVar{{Name: "A", Value: "1"}, {Name: "B", ValueFrom: "configmap:checkout-env"}, {Name: "C", ValueFrom: "secret:checkout-secret"}}}},
				Volumes: []cluster.VolumeSpec{{Name: "cfg", Type: "ConfigMap", Source: "checkout-config"}, {Name: "s", Type: "Secret", Source: "tls"}},
			},
		}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7d-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-7d"}}},
		Events: []cluster.Event{
			{CommonMeta: model_v3.CommonMeta{Name: "e1"}, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d-a"}, Reason: "Unhealthy", LastTimestamp: now.Add(-time.Minute)},
			{CommonMeta: model_v3.CommonMeta{Name: "e2"}, InvolvedObject: model_v3.ResourceRef{Kind: "Deployment", Namespace: "shop", Name: "checkout"}, Reason: "ScalingReplicaSet", LastTimestamp: now},
			{CommonMeta: model_v3.CommonMeta{Name: "e3"}, InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "other"}, Reason: "Other", LastTimestamp: now},
		},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", RPS: 30, SpanCount: 100, SuccessRate: 0.99, P95Ms: 410}},
			APMOperations: []apm.OperationStats{
				{ServiceName: "checkout", OperationName: "GET /cart", P95Ms: 40, SuccessRate: 1},
				{ServiceName: "checkout", OperationName: "POST /checkout", P95Ms: 410, SuccessRate: 0.91},
				{ServiceName: "gateway", OperationName: "GET /", P95Ms: 999},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{{Id: "shop/gateway", Name: "gateway", Namespace: "shop", Type: "service"}, {Id: "shop/checkout", Name: "checkout", Namespace: "shop", Type: "service"}, {Id: "postgresql:inv", Name: "postgresql:inv", Type: "database"}, {Id: "shop/auth", Name: "auth", Namespace: "shop", Type: "service"}},
				Edges: []apm.TopologyEdge{
					{Source: "shop/gateway", Target: "shop/checkout", RPS: 30, TimeSharePct: 90},
					{Source: "shop/checkout", Target: "shop/auth", RPS: 30, AvgMs: 5, TimeSharePct: 6},
					{Source: "shop/checkout", Target: "postgresql:inv", RPS: 60, AvgMs: 8, ErrorRate: 0.01, TimeSharePct: 38},
				},
			},
		},
	}
	d := serviceDetail(snap, "c1", "shop", "checkout", nil)
	if d == nil {
		t.Fatal("应当找到")
	}
	if len(d.Operations) != 2 || d.Operations[0].Name != "POST /checkout" || d.Operations[0].ErrorPct != 9 {
		t.Errorf("接口只取这个服务的、按 P95 从慢到快：%+v", d.Operations)
	}
	if len(d.Callers) != 1 || d.Callers[0].Name != "gateway" || d.Callers[0].TimeSharePct != 0 {
		t.Errorf("谁调用它（不带时间占比）：%+v", d.Callers)
	}
	if len(d.Callees) != 2 || d.Callees[0].Name != "postgresql:inv" || d.Callees[0].Type != "database" || d.Callees[0].Namespace != "" || d.Callees[0].ErrorPct != 1 {
		t.Errorf("它调用谁，按时间占比：%+v", d.Callees)
	}
	w := d.Workload
	if w == nil || w.Kind != "deployment" || w.Ready != 2 || w.Desired != 3 || w.EnvCount != 3 {
		t.Fatalf("工作负载：%+v", w)
	}
	if len(w.ConfigMaps) != 2 || w.ConfigMaps[0] != "checkout-config" || w.ConfigMaps[1] != "checkout-env" {
		t.Errorf("引用与挂载的 ConfigMap（Secret 不算）：%v", w.ConfigMaps)
	}
	if c := w.Containers[0]; c.CPURequest != "200m" || c.MemoryLimit != "512Mi" || c.CPULimit != "" {
		t.Errorf("容器资源：%+v", c)
	}
	if len(d.Events) != 2 || d.Events[0].Reason != "ScalingReplicaSet" {
		t.Errorf("工作负载自己与名下 Pod 的事件，新的在前：%+v", d.Events)
	}
	if serviceDetail(snap, "c1", "shop", "nope", nil) != nil {
		t.Error("链路里没有的服务返回 nil")
	}
}
