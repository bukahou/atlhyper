package services

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// SLO 入口「看 <服务>」：K8s Service 的命名空间与链路服务的不同时，按 K8s 落点反查到链路服务的命名空间与名字；
// 对不上的原样（阳性对照）
func TestServicePageRef_ByK8sPlacement(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop-prod", Name: "checkout-1", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop-prod", Name: "checkout-1-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-1"},
			Labels: map[string]string{"app": "checkout"}}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-prod", Name: "checkout-http"}, Selector: map[string]string{"app": "checkout"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	if got := q.ServicePageRef(context.Background(), "c1", "shop-prod/checkout-http"); got != "shop/checkout" {
		t.Errorf("按 K8s 落点反查：%q", got)
	}
	if got := q.ServicePageRef(context.Background(), "c1", "shop-prod/redis"); got != "shop-prod/redis" {
		t.Errorf("对不上时原样：%q", got)
	}
}
