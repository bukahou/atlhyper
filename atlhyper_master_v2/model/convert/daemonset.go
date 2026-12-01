// atlhyper_master_v2/model/convert/daemonset.go
// cluster.DaemonSet → model.DaemonSetDetail 转换函数
package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// DaemonSetItem 转换为列表项（扁平）
func DaemonSetItem(src *cluster.DaemonSet) model.DaemonSetItem { return DaemonSetItemAt(src, nil) }

// DaemonSetItemAt 同上，带变更记录里每个对象最近一次发布的时间
func DaemonSetItemAt(src *cluster.DaemonSet, latest map[string]time.Time) model.DaemonSetItem {
	sm := src.Summary
	return model.DaemonSetItem{
		Name:         src.Summary.Name,
		Namespace:    src.Summary.Namespace,
		Desired:      src.Summary.DesiredNumberScheduled,
		Current:      src.Summary.CurrentNumberScheduled,
		Ready:        src.Summary.NumberReady,
		Available:    src.Summary.NumberAvailable,
		Misscheduled: src.Summary.NumberMisscheduled,
		CreatedAt:    src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Age:          src.Summary.Age,
		ReadyText:    readyText(sm.NumberReady, sm.DesiredNumberScheduled),
		UpdatedAt:    updatedAt(latest, aiops.EntityKey(sm.Namespace, "daemonset", sm.Name), sm.CreatedAt),
		Status:       workloadStatus(sm.DesiredNumberScheduled, sm.NumberReady, sm.UpdatedNumberScheduled),
		Image:        firstImage(src.Template),
	}
}

// DaemonSetItems 转换多个 DaemonSet 为列表项
func DaemonSetItems(src []cluster.DaemonSet) []model.DaemonSetItem { return DaemonSetItemsAt(src, nil) }

// DaemonSetItemsAt 同上，带变更记录里每个对象最近一次发布的时间
func DaemonSetItemsAt(src []cluster.DaemonSet, latest map[string]time.Time) []model.DaemonSetItem {
	if src == nil {
		return []model.DaemonSetItem{}
	}
	result := make([]model.DaemonSetItem, len(src))
	for i := range src {
		result[i] = DaemonSetItemAt(&src[i], latest)
	}
	return result
}

// DaemonSetDetail 转换为详情（扁平顶层 + 嵌套子结构）
func DaemonSetDetail(src *cluster.DaemonSet) model.DaemonSetDetail {
	return model.DaemonSetDetail{
		Name:             src.Summary.Name,
		Namespace:        src.Summary.Namespace,
		Desired:          src.Summary.DesiredNumberScheduled,
		Current:          src.Summary.CurrentNumberScheduled,
		Ready:            src.Summary.NumberReady,
		Available:        src.Summary.NumberAvailable,
		Unavailable:      src.Summary.NumberUnavailable,
		Misscheduled:     src.Summary.NumberMisscheduled,
		UpdatedScheduled: src.Summary.UpdatedNumberScheduled,
		CreatedAt:        src.Summary.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Age:              src.Summary.Age,
		Selector:         src.Summary.Selector,

		Spec:       src.Spec,
		Template:   src.Template,
		Status:     src.Status,
		Conditions: src.Status.Conditions,
		Rollout:    src.Rollout,

		Labels:      src.Labels,
		Annotations: src.Annotations,
	}
}
