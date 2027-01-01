// atlhyper_master_v2/model/convert/namespace.go
// cluster.Namespace → model.NamespaceItem / model.NamespaceDetail 转换函数
package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// NamespaceItem 转换为列表项（扁平）
func NamespaceItem(src *cluster.Namespace) model.NamespaceItem {
	return model.NamespaceItem{
		Name:            src.Summary.Name,
		Status:          src.Status.Phase,
		StatusLevel:     namespaceStatusLevel(src.Status.Phase),
		PodCount:        src.Resources.Pods,
		LabelCount:      len(src.Labels),
		AnnotationCount: len(src.Annotations),
		CreatedAt:       src.Summary.CreatedAt,
	}
}

// NamespaceItems 转换多个 Namespace 为列表项
func NamespaceItems(src []cluster.Namespace) []model.NamespaceItem {
	if src == nil {
		return []model.NamespaceItem{}
	}
	result := make([]model.NamespaceItem, len(src))
	for i := range src {
		result[i] = NamespaceItem(&src[i])
	}
	return result
}
