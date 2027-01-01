// atlhyper_master_v2/model/convert/pvc.go
// cluster.PersistentVolumeClaim → model.PVCItem 转换函数
package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// PVCItem 转换为列表项
func PVCItem(src *cluster.PersistentVolumeClaim) model.PVCItem {
	return model.PVCItem{
		Name:              src.Name,
		Namespace:         src.Namespace,
		Phase:             src.Phase,
		Status:            PVCStatus(src.Phase),
		VolumeName:        src.VolumeName,
		StorageClass:      src.StorageClass,
		AccessModes:       src.AccessModes,
		RequestedCapacity: src.RequestedCapacity,
		ActualCapacity:    src.ActualCapacity,
		CreatedAt:         src.CreatedAt.Format(timeFormat),
		Age:               formatAge(src.CreatedAt),
	}
}

// PVCItems 转换多个 PersistentVolumeClaim 为列表项
func PVCItems(src []cluster.PersistentVolumeClaim) []model.PVCItem {
	if src == nil {
		return []model.PVCItem{}
	}
	result := make([]model.PVCItem, len(src))
	for i := range src {
		result[i] = PVCItem(&src[i])
	}
	return result
}
