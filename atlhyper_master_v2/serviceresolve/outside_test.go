package serviceresolve

import (
	"testing"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 跑在外面的机器上的服务，不管数据里带着什么落点，都不认成集群里的工作负载；集群里同名的照样认
func TestResolveService_OutsideIsNeverAWorkload(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout"}}},
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "_outside.shop", Name: "checkout", K8sNamespace: "shop", Workload: "checkout", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Namespace: "shop", Name: "checkout", K8sNamespace: "shop"},
		}},
	}
	if got := Of(snap).ResolveService("_outside.shop", "checkout"); got.Workload != "" || got.K8sNamespace != "" || got.Pods != nil {
		t.Errorf("外面的认成了 %+v", got)
	}
	if got := Of(snap).ResolveService("shop", "checkout"); got.Workload != "checkout" {
		t.Errorf("集群里的认不出了：%+v", got)
	}
}
