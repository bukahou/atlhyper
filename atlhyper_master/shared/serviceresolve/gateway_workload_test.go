package serviceresolve

import (
	"testing"

	"AtlHyper/model_v3/kube"

	"AtlHyper/model_v3/cluster"
)

func TestGatewayWorkload(t *testing.T) {
	s := &cluster.ClusterSnapshot{
		Services: []cluster.Service{
			// 网关实现自己管端点：Service 带标签、没有选择器
			{Summary: cluster.ServiceSummary{Namespace: "gw", Name: "gw-main"}, Labels: map[string]string{GatewayNameLabel: "main"}},
			// 网关实现建了 Deployment：Service 按选择器选中它的 Pod
			{Summary: cluster.ServiceSummary{Namespace: "edge", Name: "gw-inner"}, Labels: map[string]string{GatewayNameLabel: "inner"}, Selector: map[string]string{"app": "inner-proxy"}},
			// 选择器选不中 Pod
			{Summary: cluster.ServiceSummary{Namespace: "edge", Name: "gw-idle"}, Labels: map[string]string{GatewayNameLabel: "idle"}, Selector: map[string]string{"app": "nothing"}},
			// 名字像、但没有标签：不按名字猜
			{Summary: cluster.ServiceSummary{Namespace: "edge", Name: "lookalike"}, Selector: map[string]string{"app": "inner-proxy"}},
		},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "edge", Name: "inner-proxy-7c9", OwnerKind: "Deployment", OwnerName: "inner-proxy"}}},
		Pods: []cluster.Pod{
			{Summary: cluster.PodSummary{Namespace: "edge", Name: "inner-proxy-7c9-a", OwnerKind: "ReplicaSet", OwnerName: "inner-proxy-7c9"}, Labels: map[string]string{"app": "inner-proxy"}},
		},
	}
	if kind, name, why := Of(s).GatewayWorkload("edge", "inner"); kind != "Deployment" || name != "inner-proxy" || why != "" {
		t.Errorf("按选择器认出：%q %q %q", kind, name, why)
	}
	if _, name, why := Of(s).GatewayWorkload("gw", "main"); name != "" || why != GatewayWorkloadNoSelector {
		t.Errorf("没有选择器：%q %q", name, why)
	}
	if _, name, why := Of(s).GatewayWorkload("edge", "idle"); name != "" || why != GatewayWorkloadNoPods {
		t.Errorf("选不中 Pod：%q %q", name, why)
	}
	if _, name, why := Of(s).GatewayWorkload("edge", "lookalike"); name != "" || why != GatewayWorkloadNoService {
		t.Errorf("没有带标签的 Service：%q %q", name, why)
	}
	if _, name, why := Of(s).GatewayWorkload("gw", "inner"); name != "" || why != GatewayWorkloadNoService {
		t.Errorf("别的命名空间的不算：%q %q", name, why)
	}
}
