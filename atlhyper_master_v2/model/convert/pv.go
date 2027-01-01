// atlhyper_master_v2/model/convert/pv.go
// cluster.PersistentVolume → model.PVItem 转换函数
package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// PVItem 转换为列表项
func PVItem(src *cluster.PersistentVolume) model.PVItem {
	return model.PVItem{
		Name:          src.Name,
		Capacity:      src.Capacity,
		Phase:         src.Phase,
		Status:        PVStatus(src.Phase),
		StorageClass:  src.StorageClass,
		AccessModes:   src.AccessModes,
		ReclaimPolicy: src.ReclaimPolicy,
		CreatedAt:     src.CreatedAt.Format(timeFormat),
		Age:           formatAge(src.CreatedAt),
	}
}

// PVItems 转换多个 PersistentVolume 为列表项
func PVItems(src []cluster.PersistentVolume) []model.PVItem {
	if src == nil {
		return []model.PVItem{}
	}
	result := make([]model.PVItem, len(src))
	for i := range src {
		result[i] = PVItem(&src[i])
	}
	return result
}
