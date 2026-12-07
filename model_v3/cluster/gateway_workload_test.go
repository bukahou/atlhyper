package cluster

import (
	"testing"

	"AtlHyper/model_v3"
)

func TestGatewayWorkload(t *testing.T) {
	s := &ClusterSnapshot{
		Services: []Service{
			// 网关实现自己管端点：Service 带标签、没有选择器
			{Summary: ServiceSummary{Namespace: "gw", Name: "gw-main"}, Labels: map[string]string{GatewayNameLabel: "main"}},
			// 网关实现建了 Deployment：Service 按选择器选中它的 Pod
			{Summary: ServiceSummary{Namespace: "edge", Name: "gw-inner"}, Labels: map[string]string{GatewayNameLabel: "inner"}, Selector: map[string]string{"app": "inner-proxy"}},
			// 选择器选不中 Pod
			{Summary: ServiceSummary{Namespace: "edge", Name: "gw-idle"}, Labels: map[string]string{GatewayNameLabel: "idle"}, Selector: map[string]string{"app": "nothing"}},
			// 名字像、但没有标签：不按名字猜
			{Summary: ServiceSummary{Namespace: "edge", Name: "lookalike"}, Selector: map[string]string{"app": "inner-proxy"}},
		},
		ReplicaSets: []ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "edge", Name: "inner-proxy-7c9", OwnerKind: "Deployment", OwnerName: "inner-proxy"}}},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "edge", Name: "inner-proxy-7c9-a", OwnerKind: "ReplicaSet", OwnerName: "inner-proxy-7c9"}, Labels: map[string]string{"app": "inner-proxy"}},
		},
	}
	if kind, name, why := s.GatewayWorkload("edge", "inner"); kind != "Deployment" || name != "inner-proxy" || why != "" {
		t.Errorf("按选择器认出：%q %q %q", kind, name, why)
	}
	if _, name, why := s.GatewayWorkload("gw", "main"); name != "" || why != GatewayWorkloadNoSelector {
		t.Errorf("没有选择器：%q %q", name, why)
	}
	if _, name, why := s.GatewayWorkload("edge", "idle"); name != "" || why != GatewayWorkloadNoPods {
		t.Errorf("选不中 Pod：%q %q", name, why)
	}
	if _, name, why := s.GatewayWorkload("edge", "lookalike"); name != "" || why != GatewayWorkloadNoService {
		t.Errorf("没有带标签的 Service：%q %q", name, why)
	}
	if _, name, why := s.GatewayWorkload("gw", "inner"); name != "" || why != GatewayWorkloadNoService {
		t.Errorf("别的命名空间的不算：%q %q", name, why)
	}
}
