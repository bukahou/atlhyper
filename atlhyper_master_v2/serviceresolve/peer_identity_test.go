package serviceresolve

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"

	"AtlHyper/model_v3/cluster"
)

// K8s Service 背后的服务身份按 K8s 落点反查：服务的命名空间（shop）与 K8s 命名空间（shop-dev）不同时，
// 闲下来（这一轮服务清单里没有它）也给服务的命名空间，不给 K8s 命名空间
func TestServiceAt_ServiceNamespaceDiffers(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop-dev", Name: "checkout-7d", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop-dev", Name: "checkout-1", OwnerKind: "ReplicaSet", OwnerName: "checkout-7d"},
			Labels: map[string]string{"app": "checkout"}}},
		OTel: &cluster.OTelSnapshot{
			KnownServiceEnvs: []apm.KnownServiceEnv{{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"}},
			ServiceWorkloads: []apm.ServiceWorkload{{Namespace: "shop", Service: "checkout", Environment: "dev", K8sNamespace: "shop-dev", Workload: "checkout"}},
		},
	}
	if got := Of(s).ServiceAt("shop-dev", "checkout"); got.Namespace != "shop" || got.Name != "checkout" {
		t.Errorf("闲下来的服务：%+v", got)
	}
	// 在服务清单里、两个环境都落在这个 K8s 命名空间：命名空间取它们共同的，环境认不准为空
	s.OTel.APMServices = []apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		{Namespace: "shop", Name: "checkout", Environment: "canary", K8sNamespace: "shop-dev"},
	}
	if got := Of(s).ServiceAt("shop-dev", "checkout"); got != (PeerTarget{Namespace: "shop", Name: "checkout"}) {
		t.Errorf("两个环境：%+v", got)
	}
	// 阳性对照：服务的命名空间就是 K8s 命名空间时与以前一样
	s.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop-dev", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"}}}
	if got := Of(s).ServiceAt("shop-dev", "checkout"); got != (PeerTarget{Namespace: "shop-dev", Name: "checkout", Env: "dev"}) {
		t.Errorf("命名空间相同：%+v", got)
	}
}
