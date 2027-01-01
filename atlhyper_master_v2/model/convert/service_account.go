// atlhyper_master_v2/model/convert/service_account.go
// cluster.ServiceAccount → model.ServiceAccountItem 转换函数
package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// ServiceAccountItem 转换为列表项
func ServiceAccountItem(src *cluster.ServiceAccount) model.ServiceAccountItem {
	return model.ServiceAccountItem{
		Name:                         src.Name,
		Namespace:                    src.Namespace,
		SecretsCount:                 src.SecretsCount,
		ImagePullSecretsCount:        src.ImagePullSecretsCount,
		AutomountServiceAccountToken: src.AutomountServiceAccountToken,
		CreatedAt:                    src.CreatedAt,
		Age:                          src.Age,
	}
}

// ServiceAccountItems 转换多个 ServiceAccount 为列表项
func ServiceAccountItems(src []cluster.ServiceAccount) []model.ServiceAccountItem {
	if src == nil {
		return []model.ServiceAccountItem{}
	}
	result := make([]model.ServiceAccountItem, len(src))
	for i := range src {
		result[i] = ServiceAccountItem(&src[i])
	}
	return result
}
