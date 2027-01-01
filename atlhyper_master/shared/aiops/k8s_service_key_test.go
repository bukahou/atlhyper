package aiops

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
)

// K8s Service 的实体并到链路实体：服务的命名空间与 K8s 命名空间不同时按反查到的（命名空间，服务名，环境）；
// 反查没给环境时按这一轮的服务清单认；没有并过去的照旧按 K8s 命名空间与名字（阳性对照）
func TestK8sServiceKey_ByTracedIdentity(t *testing.T) {
	idx := NewServiceKeyIndex([]apm.APMService{
		{Namespace: "shop", Name: "checkout", Environment: "prod", K8sNamespace: "shop-prod"},
		{Namespace: "shop", Name: "checkout", Environment: "dev", K8sNamespace: "shop-dev"},
		{Namespace: "web", Name: "front", Environment: "prod", K8sNamespace: "web"},
	})
	names := ServiceEntityNames{
		"shop-prod/checkout":     {Namespace: "shop", Name: "checkout", Env: "prod"},
		"shop-dev/checkout-http": {Namespace: "shop", Name: "checkout"},
	}
	cases := []struct{ ns, svc, want string }{
		{"shop-prod", "checkout", ServiceKey("shop", "checkout", "prod")},
		{"shop-dev", "checkout-http", ServiceKey("shop", "checkout", "dev")}, // 反查没给环境：按 K8s 落点认
		{"web", "front", ServiceKey("web", "front", "prod")},
		{"web", "other", "web/service/other"},
	}
	for _, c := range cases {
		if got := idx.K8sServiceKey(names, c.ns, c.svc); got != c.want {
			t.Errorf("%s/%s → %s, want %s", c.ns, c.svc, got, c.want)
		}
	}
	if id := names.IdentityOf("web", "front"); id != (ServiceID{Namespace: "web", Name: "front"}) {
		t.Errorf("没有并过去的：%+v", id)
	}
	_ = serviceresolve.TracedIdentity{}
}
