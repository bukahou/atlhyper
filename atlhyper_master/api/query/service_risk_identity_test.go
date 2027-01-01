package query

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// K8s Service（shop-dev/checkout）背后的服务在链路里是 shop 命名空间、dev 环境的 checkout：实体键按反查到的身份拼
// （与引擎把 K8s Service 并到链路实体上的同一条）；服务的命名空间就是 K8s 命名空间时与以前一样（阳性对照）
func TestServiceEntityKey_K8sServiceNamespaceDiffers(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout"}}},
		Deployments: twoEnvDeployments(),
		OTel: &cluster.OTelSnapshot{APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "checkout"},
			{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod", WorkloadKind: "Deployment", WorkloadName: "checkout"},
		}},
	}
	if got, want := serviceEntityKey(snap, "shop-dev", "checkout", nil), aiops.ServiceKey("shop", "checkout", "dev"); got != want {
		t.Errorf("K8s Service 的实体键 %q，want %q", got, want)
	}
	prod := "prod"
	if got, want := serviceEntityKey(snap, "shop-prod", "checkout", &prod), aiops.ServiceKey("shop", "checkout", "prod"); got != want {
		t.Errorf("给了环境：%q，want %q", got, want)
	}
	// 链路服务本身（shop/checkout）：几个环境、不给环境时认不准，与以前一样不带环境
	if got, want := serviceEntityKey(snap, "shop", "checkout", nil), aiops.ServiceKey("shop", "checkout", ""); got != want {
		t.Errorf("链路服务本身：%q，want %q", got, want)
	}
	same := &cluster.ClusterSnapshot{
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}}},
		OTel:     &cluster.OTelSnapshot{APMServices: []apm.APMService{{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop"}}},
	}
	if got, want := serviceEntityKey(same, "shop", "checkout", nil), aiops.ServiceKey("shop", "checkout", "dev"); got != want {
		t.Errorf("命名空间相同：%q，want %q", got, want)
	}
}

// 证据里入口一环取接口的范围：入口转给的 K8s Service 按落点反查成服务身份（命名空间、环境）；相同时只按命名空间（阳性对照）
func TestTracedScope(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop-dev", Name: "checkout"}}},
		Deployments: twoEnvDeployments(),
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

// twoEnvDeployments checkout 在两个 K8s 命名空间各一个 Deployment（dev、prod 各自的落点）
func twoEnvDeployments() []cluster.Deployment {
	return []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop-dev", Name: "checkout"}}, {Summary: cluster.DeploymentSummary{Namespace: "shop-prod", Name: "checkout"}}}
}
