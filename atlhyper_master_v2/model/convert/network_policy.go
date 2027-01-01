// atlhyper_master_v2/model/convert/network_policy.go
// cluster.NetworkPolicy → model.NetworkPolicyItem 转换函数
package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// NetworkPolicyItem 转换为列表项
func NetworkPolicyItem(src *cluster.NetworkPolicy) model.NetworkPolicyItem {
	return model.NetworkPolicyItem{
		Name:             src.Name,
		Namespace:        src.Namespace,
		PodSelector:      src.PodSelector,
		PolicyTypes:      src.PolicyTypes,
		IngressRuleCount: src.IngressRuleCount,
		EgressRuleCount:  src.EgressRuleCount,
		CreatedAt:        src.CreatedAt,
		Age:              src.Age,
	}
}

// NetworkPolicyItems 转换多个 NetworkPolicy 为列表项
func NetworkPolicyItems(src []cluster.NetworkPolicy) []model.NetworkPolicyItem {
	if src == nil {
		return []model.NetworkPolicyItem{}
	}
	result := make([]model.NetworkPolicyItem, len(src))
	for i := range src {
		result[i] = NetworkPolicyItem(&src[i])
	}
	return result
}
