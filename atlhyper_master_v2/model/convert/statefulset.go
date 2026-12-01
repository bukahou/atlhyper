// atlhyper_master_v2/model/convert/statefulset.go
// cluster.StatefulSet → model.StatefulSetDetail 转换函数
package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// StatefulSetItem 转换为列表项（扁平）
func StatefulSetItem(src *cluster.StatefulSet) model.StatefulSetItem {
	return StatefulSetItemAt(src, nil)
}

// StatefulSetItemAt 同上，带变更记录里每个对象最近一次发布的时间
func StatefulSetItemAt(src *cluster.StatefulSet, latest map[string]time.Time) model.StatefulSetItem {
	want := desired(src.Spec.Replicas, src.Summary.Replicas)
	return model.StatefulSetItem{
		Name:        src.Summary.Name,
		Namespace:   src.Summary.Namespace,
		Replicas:    src.Summary.Replicas,
		Ready:       src.Summary.Ready,
		Current:     src.Summary.Current,
		Updated:     src.Summary.Updated,
		Available:   src.Summary.Available,
		CreatedAt:   src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Age:         src.Summary.Age,
		ServiceName: src.Summary.ServiceName,
		ReadyText:   readyText(src.Summary.Ready, want),
		UpdatedAt:   updatedAt(latest, aiops.EntityKey(src.Summary.Namespace, "statefulset", src.Summary.Name), src.Summary.CreatedAt),
		Status:      workloadStatus(want, src.Summary.Ready, src.Summary.Updated),
		Image:       firstImage(src.Template),
		Storage:     claimStorage(src.Spec.VolumeClaimTemplates),
	}
}

// StatefulSetItems 转换多个 StatefulSet 为列表项
func StatefulSetItems(src []cluster.StatefulSet) []model.StatefulSetItem {
	return StatefulSetItemsAt(src, nil)
}

// StatefulSetItemsAt 同上，带变更记录里每个对象最近一次发布的时间
func StatefulSetItemsAt(src []cluster.StatefulSet, latest map[string]time.Time) []model.StatefulSetItem {
	if src == nil {
		return []model.StatefulSetItem{}
	}
	result := make([]model.StatefulSetItem, len(src))
	for i := range src {
		result[i] = StatefulSetItemAt(&src[i], latest)
	}
	return result
}

// StatefulSetDetail 转换为详情（扁平顶层 + 嵌套子结构）
func StatefulSetDetail(src *cluster.StatefulSet) model.StatefulSetDetail {
	return model.StatefulSetDetail{
		Name:        src.Summary.Name,
		Namespace:   src.Summary.Namespace,
		Replicas:    src.Summary.Replicas,
		Ready:       src.Summary.Ready,
		Current:     src.Summary.Current,
		Updated:     src.Summary.Updated,
		Available:   src.Summary.Available,
		CreatedAt:   src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Age:         src.Summary.Age,
		ServiceName: src.Summary.ServiceName,
		Selector:    src.Summary.Selector,

		Spec:       src.Spec,
		Template:   src.Template,
		Status:     src.Status,
		Conditions: src.Status.Conditions,
		Rollout:    src.Rollout,

		Labels:      src.Labels,
		Annotations: src.Annotations,
	}
}
