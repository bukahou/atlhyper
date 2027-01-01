package incidents

import (
	"testing"

	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 证据里入口一环取接口的范围：入口转给的 K8s Service 按落点反查成服务身份（命名空间、环境）；相同时只按命名空间（阳性对照）
func TestTracedScope(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}}, {Summary: cluster.DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	name, scope := tracedScope(snap, "shop-dev", "checkout", "")
	if name != "checkout" || scope.Namespace != "shop" || scope.Env == nil || *scope.Env != "dev" {
		t.Errorf("反查到 shop/checkout@dev：%s %+v", name, scope)
	}
	if _, scope := tracedScope(nil, "shop", "checkout", ""); scope.Namespace != "shop" || scope.Env != nil {
		t.Errorf("没有快照：原样、不分环境：%+v", scope)
	}
	if _, scope := tracedScope(snap, "shop", "checkout", "prod"); scope.Env == nil || *scope.Env != "prod" {
		t.Errorf("键里带的环境优先：%+v", scope)
	}
}
